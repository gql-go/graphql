package graphql

import (
	"container/list"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/source"
)

// PlanCache is a bounded, schema-aware LRU of parsed + validated +
// planned query state. Drop-in: a server's hot loop becomes
//
//   pr := cache.Get(schema, queryString, opName)
//   if len(pr.Errors) > 0 { return errorResponse(pr.Errors) }
//   args := mergeArgs(requestArgs, pr.SynthArgs)
//   result := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{
//       Schema: *schema, Args: args, Context: ctx,
//   })
//
// Each entry holds the *Plan plus any validation errors that arose
// at parse/validate/plan time. Entries are bound to the schema they
// were planned against, shared by its copies: a rebuilt schema, or
// one changed by AppendType, does not match them, and stale entries
// fall out at lookup.
//
// The cache is safe for concurrent use.
type PlanCache struct {
	opts PlanCacheOptions

	mu      sync.Mutex
	entries map[planCacheKey]*list.Element
	order   *list.List

	hits   atomic.Uint64
	misses atomic.Uint64
}

// PlanCacheOptions tunes the cache. Zero values get sensible
// defaults. MaxEntries bounds the entry count (LRU eviction past
// it); MaxQueryBytes bypasses the cache for over-cap queries (large
// queries plus unbounded entry retention is the easy way to OOM a
// gateway). Normalize triggers literal→variable rewriting before
// keying, so two queries that differ only in literal values
// collapse to one cache entry.
type PlanCacheOptions struct {
	MaxEntries    int
	MaxQueryBytes int
	Normalize     bool

	// ParseOptions are passed to the parser for every query the cache
	// parses, for example to limit its tokens and nesting depth. The zero
	// value, like a nil *PlanCache, has no token limit and the default
	// depth limit, parser.DefaultMaxDepth.
	ParseOptions parser.ParseOptions

	// ValidationOptions limit the work of validating the queries Get
	// validates; Do with Params.PlanCache validates with
	// Params.ValidationOptions instead. The zero value, like a nil
	// *PlanCache, has the default limits, and NoValidationLimits removes them.
	ValidationOptions ValidationOptions
}

const (
	defaultPlanCacheMaxEntries    = 1024
	defaultPlanCacheMaxQueryBytes = 64 * 1024
)

// PlanResult is what PlanCache.Get returns. On a successful build,
// Plan is non-nil and Errors is empty; on failure, Plan is nil and
// Errors holds the parse/validate/plan errors in the order they
// were detected. SynthArgs is populated when normalization extracted
// literals into synthetic variables — callers must merge it into
// the request's Args before ExecutePlan.
type PlanResult struct {
	Plan      *Plan
	SynthArgs map[string]interface{}
	Errors    []gqlerrors.FormattedError

	// planFailed tells that Errors come from planning, after the
	// document was valid, so that Do reports them as execution did.
	planFailed bool
	// parseFailed tells that Errors come from parsing, which Get caches
	// and Do does again, so that its parse hooks receive the error.
	parseFailed bool
	// asSent marks the entry of a normalized document that is not valid. The
	// request as it was sent may be, so its result is under its own text.
	asSent bool
	// errorsFor is the query whose validation produced Errors: with
	// Normalize, queries that share an entry may differ in layout, and the
	// errors carry the locations of that one.
	errorsFor string
	// parsedWith holds the parser options the document was parsed with,
	// whose limits a later hit, which does not parse, must not escape.
	parsedWith parser.ParseOptions
	// validatedWith identifies the rules, besides the specified ones, the
	// document was validated with, which a later hit must not escape either.
	validatedWith validationRulesID
	// validatedWithin holds the validation options the document was
	// validated with, whose limits a later hit must not escape.
	validatedWithin ValidationOptions
	// fields is the count of fieldChanges from before the validation.
	fields uint64
}

// validationRulesID identifies a slice of validation rules by its first
// element and its length, since functions cannot be compared by value; the
// zero value stands for no rules.
type validationRulesID struct {
	first *ValidationRuleFn
	n     int
}

func rulesID(rules []ValidationRuleFn) validationRulesID {
	if len(rules) == 0 {
		return validationRulesID{}
	}
	return validationRulesID{first: &rules[0], n: len(rules)}
}

// validationFailed reports whether pr holds validation errors.
func (pr PlanResult) validationFailed() bool {
	return pr.Plan == nil && !pr.planFailed && !pr.parseFailed && !pr.asSent
}

// reusableFor reports whether a cached pr answers query parsed with opts:
// it was parsed with the same options, whose limits a hit does not check
// again, and validation errors recorded for another query text, which
// carry that query's locations, do not answer it.
func (pr PlanResult) reusableFor(query string, opts parser.ParseOptions, rules validationRulesID, within ValidationOptions) bool {
	if !pr.validationFailed() {
		// It has no error with a suggestion to hide or show.
		pr.validatedWithin.HideSuggestions = within.HideSuggestions
	}
	if pr.parsedWith != opts || pr.validatedWith != rules || pr.validatedWithin != within {
		return false
	}
	return !pr.validationFailed() || pr.errorsFor == query
}

// internal cache entry layout. Stored as the value of a list.Element;
// the list owns LRU order, the map owns key-to-element lookup.
type planCacheEntry struct {
	schema planCacheSchemaKey
	result PlanResult
}

// schemaGeneration identifies schema and its state for the cache: the
// possible-type map, which the copies of a schema share and which NewSchema
// and AppendType replace, or the schema itself when it has none; and its
// extensions, which AddExtensions changes on one copy only, and which a plan
// runs with.
func schemaGeneration(schema *Schema) planCacheSchemaKey {
	if schema == nil {
		return planCacheSchemaKey{}
	}
	key := typesGeneration(schema)
	if key.types == nil {
		key.types = schema
	}
	return key
}

// typesGeneration is schemaGeneration that leaves types nil for a schema
// without a record of its types, and does not let schema escape.
func typesGeneration(schema *Schema) planCacheSchemaKey {
	key := planCacheSchemaKey{extensions: len(schema.extensions)}
	if schema.possibleTypes != nil {
		if names := schema.possibleTypes.names.Load(); names != nil {
			key.types = names
		}
	}
	if len(schema.extensions) > 0 {
		key.firstExtension = &schema.extensions[0]
	}
	return key
}

// planCacheSchemaKey is what schemaGeneration returns.
type planCacheSchemaKey struct {
	types          interface{}
	firstExtension *Extension
	extensions     int
}

// planCacheKey identifies a request in the cache: its operation name and
// its text, or, with normalized set, the key of its normalized document.
type planCacheKey struct {
	normalized bool
	operation  string
	query      string
}

type planCacheItem struct {
	key planCacheKey
	e   *planCacheEntry
}

// NewPlanCache returns a PlanCache with the given options. Pass
// PlanCacheOptions{} to take all defaults.
func NewPlanCache(opts PlanCacheOptions) *PlanCache {
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = defaultPlanCacheMaxEntries
	}
	if opts.MaxQueryBytes <= 0 {
		opts.MaxQueryBytes = defaultPlanCacheMaxQueryBytes
	}
	return &PlanCache{
		opts:    opts,
		entries: make(map[planCacheKey]*list.Element, opts.MaxEntries),
		order:   list.New(),
	}
}

// Get parses+validates+plans `query` against `schema`, or returns a
// cached entry if the query has been seen before with the same schema:
// the one it was planned against or a copy of it with the same
// extensions, not changed by AppendType since.
//
// Behavior on miss:
//  1. Parse the query string. Parse errors → PlanResult{Errors}, no
//     cache (parse failures are usually client bugs that don't
//     repeat).
//  2. (When opts.Normalize is true) rewrite leaf literal arguments
//     into synth variables; the printed normalized doc becomes the
//     cache key, so two queries that differ only in literal values
//     collapse to one entry.
//  3. Validate the (normalized) document against the schema.
//     Validation errors → PlanResult{Errors}, cached so
//     repeat-bad-queries don't hammer the validator. With Normalize
//     they are reused for the same query text only, since queries
//     that share an entry may differ in layout and the errors carry
//     locations. A query that is not valid once normalized is validated
//     and planned as it is, without SynthArgs.
//  4. Plan the operation. Plan errors → cached as PlanResult{Errors}.
//
// On a hit with normalize=true, the synthetic arguments extracted at
// THIS call's parse+normalize step are returned in PlanResult.SynthArgs;
// the cached *Plan itself is shared across all calls. PlanResult.Errors is
// the caller's own copy: changing it does not change the cache.
func (c *PlanCache) Get(schema *Schema, query, operationName string) PlanResult {
	pr := c.get(schema, query, operationName)
	// The cache keeps the errors; the caller gets its own copy.
	pr.Errors = copyErrors(pr.Errors)
	return pr
}

// get is Get without copying the errors.
func (c *PlanCache) get(schema *Schema, query, operationName string) PlanResult {
	if c == nil {
		// Nil-receiver convenience: caller can pass nil and still
		// get a working (uncached) path. Useful for tests +
		// "off by default" deployments.
		return planAndValidate(schema, query, operationName, parser.ParseOptions{}, ValidationOptions{})
	}
	if !c.shouldCache(len(query)) {
		// Over-cap queries bypass the cache entirely.
		return planAndValidate(schema, query, operationName, c.opts.ParseOptions, c.opts.ValidationOptions)
	}

	if !c.opts.Normalize {
		// Plain cache: raw query string is the key.
		key := planCacheKey{operation: operationName, query: query}
		gen := schemaGeneration(schema)
		if pr, ok := c.lookup(gen, key, c.reusable(query, c.opts.ParseOptions, validationRulesID{}, c.opts.ValidationOptions)); ok {
			return pr
		}
		pr := planAndValidate(schema, query, operationName, c.opts.ParseOptions, c.opts.ValidationOptions)
		c.store(gen, key, pr)
		return pr
	}

	// Normalized cache: parse first (the AST is the input to
	// normalization), then key the cache on the printed normalized
	// document. Each call carries its own synth-args even when the
	// underlying *Plan is shared.
	src := source.NewSource(&source.Source{Body: []byte(query), Name: "GraphQL request"})
	doc, parseErr := parser.Parse(parser.ParseParams{Source: src, Options: c.opts.ParseOptions})
	if parseErr != nil {
		return PlanResult{Errors: failedWith(parseErr, gqlerrors.KindSyntax).Errors}
	}
	normKey, synthArgs, normalized, normErr := normalizedKey(schema, doc, query, operationName)
	if normErr != nil {
		return PlanResult{Errors: failedWith(normErr, gqlerrors.KindOperation).Errors}
	}
	cacheKey := planCacheKey{normalized: true, operation: operationName, query: normKey}
	gen := schemaGeneration(schema)
	pr, asSent, ok := c.lookupNormalized(gen, cacheKey, query, c.reusable(query, c.opts.ParseOptions, validationRulesID{}, c.opts.ValidationOptions))
	if ok {
		// Stash this call's synthArgs onto the returned result.
		// The cached PlanResult deliberately stores no synthArgs
		// — those are per-call, derived freshly from the literals
		// in the incoming query.
		if !asSent {
			pr.SynthArgs = synthArgs
		}
		return pr
	}
	if !asSent {
		pr = validateAndPlan(schema, normalized(), query, operationName, c.opts.ParseOptions, nil, c.opts.ValidationOptions)
		if !pr.validationFailed() || len(synthArgs) == 0 {
			c.store(gen, cacheKey, pr)
			if pr.Plan != nil {
				pr.SynthArgs = synthArgs
			}
			return pr
		}
		c.store(gen, cacheKey, pr.markAsSent())
	}
	pr = validateAndPlan(schema, doc, query, operationName, c.opts.ParseOptions, nil, c.opts.ValidationOptions)
	c.store(gen, planCacheKey{operation: operationName, query: query}, pr)
	return pr
}

// markAsSent returns the entry of a normalized document whose validation gave
// pr.
func (pr PlanResult) markAsSent() PlanResult {
	pr.Errors, pr.errorsFor, pr.asSent = nil, "", true
	return pr
}

// normalizedKey returns the cache key of doc once normalized, with the
// synthetic arguments it takes, and a function that returns the normalized
// document, which only a miss needs.
func normalizedKey(schema *Schema, doc *ast.Document, query, operationName string) (string, map[string]interface{}, func() *ast.Document, error) {
	n, err := newNormalization(schema, doc, query, operationName)
	if err != nil {
		return "", nil, nil, err
	}
	if n == nil {
		// Normalization isn't applicable (op-not-found, ambiguous
		// multi-op without operationName). Fingerprint the raw query
		// so unrelated docs don't collide on the empty key: otherwise
		// any cached parse/validate/plan error from the first such
		// query would be returned for every subsequent malformed
		// query under the same operationName.
		return "raw:" + query, nil, func() *ast.Document { return doc }, nil
	}
	key, synthArgs := n.key(operationName)
	return key, synthArgs, n.document, nil
}

// HitsMisses returns the cumulative hit and miss counts. Useful for
// surfacing as Prometheus counters.
func (c *PlanCache) HitsMisses() (hits, misses uint64) {
	if c == nil {
		return 0, 0
	}
	return c.hits.Load(), c.misses.Load()
}

// Reset drops every entry. Operators rebuilding the schema can call
// this to reclaim memory immediately rather than waiting for the
// schema-pointer mismatch to evict entries one at a time.
func (c *PlanCache) Reset() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[planCacheKey]*list.Element, c.opts.MaxEntries)
	c.order = list.New()
}

func (c *PlanCache) shouldCache(querySize int) bool {
	return c.opts.MaxQueryBytes <= 0 || querySize <= c.opts.MaxQueryBytes
}

// reusable reports whether an entry answers query parsed with opts and
// validated with rules.
func (c *PlanCache) reusable(query string, opts parser.ParseOptions, rules validationRulesID, within ValidationOptions) func(PlanResult) bool {
	return func(pr PlanResult) bool { return pr.reusableFor(query, opts, rules, within) }
}

// lookup returns the entry for key made against schema generation gen, if
// reuse accepts it; an entry it rejects counts as a miss.
func (c *PlanCache) lookup(gen planCacheSchemaKey, key planCacheKey, reuse func(PlanResult) bool) (PlanResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pr, ok := c.entry(gen, key, reuse)
	c.count(ok)
	return pr, ok
}

// lookupNormalized is lookup for query, whose normalized document has key. When
// that document is known not to be valid, asSent is true and the result, if any,
// is that of query as it was sent.
func (c *PlanCache) lookupNormalized(gen planCacheSchemaKey, key planCacheKey, query string, reuse func(PlanResult) bool) (pr PlanResult, asSent, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pr, ok = c.entry(gen, key, reuse)
	if !ok || pr.asSent {
		// Without the mark, which a full cache may have dropped first, an
		// entry of the text tells the same.
		marked := ok
		pr, ok = c.entry(gen, planCacheKey{operation: key.operation, query: query}, reuse)
		asSent = marked || ok
	}
	c.count(ok)
	return pr, asSent, ok
}

func (c *PlanCache) count(hit bool) {
	if hit {
		c.hits.Add(1)
	} else {
		c.misses.Add(1)
	}
}

// entry is lookup without the count, for a caller that holds c.mu.
func (c *PlanCache) entry(gen planCacheSchemaKey, key planCacheKey, reuse func(PlanResult) bool) (PlanResult, bool) {
	el, ok := c.entries[key]
	if !ok {
		return PlanResult{}, false
	}
	item := el.Value.(*planCacheItem)
	if item.e.schema != gen {
		c.order.Remove(el)
		delete(c.entries, key)
		return PlanResult{}, false
	}
	if !reuse(item.e.result) {
		return PlanResult{}, false
	}
	c.order.MoveToFront(el)
	return item.e.result, true
}

// store keeps pr for key, made against schema generation gen, which the
// caller takes before the work: a schema changed during it does not match.
func (c *PlanCache) store(gen planCacheSchemaKey, key planCacheKey, pr PlanResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		item := el.Value.(*planCacheItem)
		item.e.schema = gen
		item.e.result = pr
		c.order.MoveToFront(el)
		return
	}
	item := &planCacheItem{key: key, e: &planCacheEntry{schema: gen, result: pr}}
	el := c.order.PushFront(item)
	c.entries[key] = el
	for c.order.Len() > c.opts.MaxEntries {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		oi := oldest.Value.(*planCacheItem)
		c.order.Remove(oldest)
		delete(c.entries, oi.key)
	}
}

// doCached is do with a plan cache: a request seen before skips validation
// and planning, and parsing unless the cache normalizes, and the extensions'
// parse and validation hooks see the result the cache keeps, as they would
// see the work.
//
// It must not let p escape, and shared is &p.Schema or nil; see doRequest.
func doCached(p *Params, shared *Schema, c *PlanCache) *Result {
	extErrs, parseFinishFn := handleExtensionsParseDidStart(p)
	if len(extErrs) != 0 {
		return &Result{Errors: extErrs}
	}
	r := c.find(p, false)
	extErrs = parseFinishFn(r.parseErr)
	if r.parseErr != nil {
		return &Result{Errors: append(extErrs, formatKind(r.parseErr, gqlerrors.KindSyntax))}
	}
	if len(extErrs) != 0 {
		return &Result{Errors: extErrs}
	}

	extErrs, validationFinishFn := handleExtensionsValidationDidStart(p)
	if len(extErrs) != 0 {
		return &Result{Errors: extErrs}
	}
	c.complete(&r, p, shared)
	pr := &r.pr
	// The cache keeps the errors; callers and extensions get their own
	// copy, which the error presenter, for one, changes.
	var validationErrs []gqlerrors.FormattedError
	if !pr.planFailed {
		validationErrs = copyErrors(pr.Errors)
	}
	extErrs = validationFinishFn(validationErrs)
	if len(validationErrs) != 0 {
		return &Result{Errors: append(extErrs, validationErrs...)}
	}
	if len(extErrs) != 0 {
		return &Result{Errors: extErrs}
	}
	if pr.planFailed {
		return rejectOperation(p.Context, &p.Schema, copyErrors(pr.Errors))
	}

	return executePlan(pr.Plan, ExecuteParams{
		Schema:        p.Schema,
		Root:          p.rootValue(),
		AST:           r.doc,
		OperationName: p.OperationName,
		Args:          r.arguments(p),
		Context:       p.Context,

		PanicHandler:     p.PanicHandler,
		MaxConcurrency:   p.MaxConcurrency,
		WaitForResolvers: p.WaitForResolvers,
		ResponseCache:    p.ResponseCache,
		planCached:       r.hit,

		RequestExtensions: p.RequestExtensions,
	})
}

// foundRequest is a request as find leaves it: with its entry of the cache, or
// parsed, for complete to validate and plan.
type foundRequest struct {
	pr       PlanResult
	hit      bool
	parseErr error
	// doc is the document to validate and plan, or, after a hit, that of the
	// request as it was sent, nil when it was not parsed. synthArgs holds the
	// values of the literals that normalization took from it.
	doc       *ast.Document
	synthArgs map[string]interface{}
	// sent is the document as it was sent, when doc is another one, made by
	// normalization.
	sent *ast.Document
	// rules are those complete validates with, besides the specified ones.
	rules []ValidationRuleFn
	// key and gen are where the result is kept, when cached is set.
	cached bool
	key    planCacheKey
	gen    planCacheSchemaKey
}

// find looks the request up, and parses it when it is not there or when the
// cache normalizes. For Subscribe, it leaves the rules of the caller's out of
// the entry, and does not use one made before a field of a type changed. It
// must not let p escape.
func (c *PlanCache) find(p *Params, subscribe bool) (r foundRequest) {
	if !subscribe {
		r.rules = p.ValidationRules
	}
	r.gen = typesGeneration(&p.Schema)
	if r.gen.types == nil {
		// An address on the stack could be that of another schema later.
		r.gen.types = copySchema(&p.Schema)
	}
	reuse := c.reusable(p.RequestString, p.ParseOptions, rulesID(r.rules), p.ValidationOptions)
	if subscribe {
		fields, usable := fieldChanges.Load(), reuse
		reuse = func(pr PlanResult) bool { return pr.fields == fields && usable(pr) }
	}
	// Rules of the caller's may read the literals that normalization turns
	// into variables, so with them the request is cached as it is.
	if c.opts.Normalize && len(p.ValidationRules) == 0 {
		// The cache key is the normalized document, so the request is
		// parsed on every call.
		r.doc, r.parseErr = parseRequest(p.RequestString, p.ParseOptions)
		if r.parseErr == nil {
			normKey, args, normalized, normErr := normalizedKey(copySchema(&p.Schema), r.doc, p.RequestString, p.OperationName)
			// A document that cannot be normalized is run as it is, uncached.
			if normErr == nil {
				r.synthArgs, r.key, r.cached = args, planCacheKey{normalized: true, operation: p.OperationName, query: normKey}, true
				var asSent bool
				r.pr, asSent, r.hit = c.lookupNormalized(r.gen, r.key, p.RequestString, reuse)
				switch {
				case asSent:
					r.asSent(p)
				case !r.hit:
					// Another layout of the query is validated again.
					if len(args) != 0 {
						r.sent = r.doc
					}
					r.doc = normalized()
				}
			}
		}
		return r
	}
	r.key, r.cached = planCacheKey{operation: p.OperationName, query: p.RequestString}, true
	// A document Get could not parse is parsed again, so that the
	// parse hooks receive the error.
	if r.pr, r.hit = c.lookup(r.gen, r.key, func(pr PlanResult) bool { return !pr.parseFailed && reuse(pr) }); !r.hit {
		r.doc, r.parseErr = parseRequest(p.RequestString, p.ParseOptions)
	}
	return r
}

// asSent makes r the request without normalization.
func (r *foundRequest) asSent(p *Params) {
	r.synthArgs, r.key = nil, planCacheKey{operation: p.OperationName, query: p.RequestString}
}

// complete sets the result of a request that find parsed, which it validates,
// plans and stores, and does nothing after a hit. shared is &p.Schema or nil;
// see doRequest.
func (c *PlanCache) complete(r *foundRequest, p *Params, shared *Schema) {
	if r.hit {
		return
	}
	if shared == nil {
		shared = copySchema(&p.Schema)
	}
	r.pr = validateAndPlan(shared, r.doc, p.RequestString, p.OperationName, p.ParseOptions, r.rules, p.ValidationOptions)
	if r.sent != nil && r.pr.validationFailed() {
		c.store(r.gen, r.key, r.pr.markAsSent())
		r.asSent(p)
		r.doc = r.sent
		r.pr = validateAndPlan(shared, r.doc, p.RequestString, p.OperationName, p.ParseOptions, r.rules, p.ValidationOptions)
	}
	if r.cached {
		c.store(r.gen, r.key, r.pr)
	}
}

// arguments returns the variables of the request with those that normalization
// made.
func (r *foundRequest) arguments(p *Params) map[string]interface{} {
	if len(r.synthArgs) == 0 {
		return p.VariableValues
	}
	args := make(map[string]interface{}, len(p.VariableValues)+len(r.synthArgs))
	for name, value := range p.VariableValues {
		args[name] = value
	}
	for name, value := range r.synthArgs {
		args[name] = value
	}
	return args
}

// copySchema returns a copy of schema on the heap, for what may keep it.
func copySchema(schema *Schema) *Schema {
	c := *schema
	return &c
}

// copyErrors returns a copy of errs whose slices and maps can be changed
// without changing errs.
func copyErrors(errs []gqlerrors.FormattedError) []gqlerrors.FormattedError {
	if errs == nil {
		return nil
	}
	out := make([]gqlerrors.FormattedError, len(errs))
	for i, err := range errs {
		err.Locations = slices.Clone(err.Locations)
		err.Path = slices.Clone(err.Path)
		if err.Extensions != nil {
			err.Extensions = copyValue(err.Extensions).(map[string]interface{})
		}
		out[i] = err
	}
	return out
}

// copyValue returns v with its maps and slices copied, at any depth.
func copyValue(v interface{}) interface{} {
	switch v := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for k, e := range v {
			out[k] = copyValue(e)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, e := range v {
			out[i] = copyValue(e)
		}
		return out
	}
	return v
}

// planSnapshot plans doc against a copy of schema, so that the plan runs
// with the extensions the schema has now, which its cache key records,
// whatever AddExtensions does later to the caller's schema. schema is not
// nil: validation, which comes first, rejects a nil schema.
func planSnapshot(schema *Schema, doc *ast.Document, operationName string) (*Plan, error) {
	snapshot := *schema
	return PlanQuery(&snapshot, doc, operationName)
}

// parseRequest parses a request string with opts, as Do and the cache name
// it.
func parseRequest(query string, opts parser.ParseOptions) (*ast.Document, error) {
	src := source.NewSource(&source.Source{Body: []byte(query), Name: "GraphQL request"})
	return parser.Parse(parser.ParseParams{Source: src, Options: opts})
}

// validateAndPlan validates doc, which is query parsed with opts, against
// schema, with the specified rules and rules, and plans its operation.
func validateAndPlan(schema *Schema, doc *ast.Document, query, operationName string, opts parser.ParseOptions, rules []ValidationRuleFn, within ValidationOptions) PlanResult {
	pr := PlanResult{parsedWith: opts, validatedWith: rulesID(rules), validatedWithin: within, fields: fieldChanges.Load()}
	if vr := validateDocument(schema, doc, withSpecifiedRules(rules), within); !vr.IsValid {
		// Kept for this query text only, since the errors carry its
		// locations; repeating it, a costly query included, is a hit.
		pr.Errors, pr.errorsFor = vr.Errors, query
		return pr
	}
	plan, err := planSnapshot(schema, doc, operationName)
	if err != nil {
		pr.Errors, pr.planFailed = failedWith(err, gqlerrors.KindOperation).Errors, true
		return pr
	}
	pr.Plan = plan
	return pr
}

// planAndValidate is the cache-miss path: parse, validate, plan,
// returning a PlanResult ready to store. Exposed as a free function
// (no receiver) so the nil-receiver Get can fall through to it
// without re-implementing the pipeline.
func planAndValidate(schema *Schema, query, operationName string, opts parser.ParseOptions, within ValidationOptions) PlanResult {
	doc, parseErr := parseRequest(query, opts)
	if parseErr != nil {
		return PlanResult{Errors: failedWith(parseErr, gqlerrors.KindSyntax).Errors, parseFailed: true, parsedWith: opts, validatedWithin: within}
	}
	return validateAndPlan(schema, doc, query, operationName, opts, nil, within)
}
