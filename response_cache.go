package graphql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gql-go/graphql/language/parser"
)

// ResponseStore is the storage of a ResponseCache, implemented by the
// application, for example over a remote key-value store. It must be safe
// for concurrent use. An error or a panic of either method is counted in
// ResponseCacheStats.StoreErrors and never fails the request, which is
// executed as without a cache.
type ResponseStore interface {
	// Get returns the value stored under key and whether there is one. The
	// caller owns the slice it returns, so a store that keeps values in
	// memory returns a copy.
	Get(ctx context.Context, key string) (value []byte, found bool, err error)
	// Set stores value under key for ttl. It must not change value, even
	// for a moment, and may keep it only if nothing changes it later.
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
}

// ResponseCacheConfig configures a ResponseCache.
type ResponseCacheConfig struct {
	// Store keeps the cached values. It is required.
	Store ResponseStore

	// Scopes gives, for each scope level the schema's cache hints use other
	// than CacheShared, the function that returns the scope of a request at
	// that level, such as the caller's identifier for CachePerCaller. The
	// scope must tell apart every caller that may see different data. When
	// the function of any level of a response's policy returns false or an
	// empty scope, the request is not cached. A response whose policy has a
	// level without a function is not cached either and is counted in
	// ResponseCacheStats.Misconfigured. A panic counts as returning false.
	Scopes map[CacheScope]func(ctx context.Context) (scope string, ok bool)

	// Version, when set, returns a string that enters the key of a response,
	// derived from what its plan selects, so that changing the version of a
	// type makes the entries that selected it unreachable. It runs for every
	// cacheable request, before the lookup. An error or a panic leaves the
	// request uncached. The selection is shared: do not change it.
	Version func(ctx context.Context, selection CacheSelection) (string, error)

	// Namespace enters every key. Change it, for example to the build
	// version, when what the resolvers return changes while the schema
	// stays the same.
	Namespace string

	// SingleFlight makes identical requests that arrive at the same time,
	// in this process, share one lookup and, on a miss, one execution: the
	// others wait for it, or for their own context, and receive a copy of
	// its encoded result. When that result cannot be cached, each one
	// executes.
	SingleFlight bool

	// MaxValueBytes is the largest encoded result that is stored. Zero
	// means 1 MiB and a negative value means no limit.
	MaxValueBytes int

	// AllowRoot caches requests that carry a root value. The root is not
	// part of the key, so without AllowRoot a request with Params.Root, a
	// non-empty Params.RootObject or ExecuteParams.Root is not cached. Set
	// it only when Scopes cover whatever the root holds that changes the
	// result.
	AllowRoot bool

	// AllowExtensions caches requests of a schema that has extensions,
	// which are otherwise counted in ResponseCacheStats.Misconfigured. Set
	// it when every execution finish hook that changes Data handles a
	// cached result: the data from before the hooks, as a json.RawMessage
	// unless DecodeHits is set.
	AllowExtensions bool

	// DecodeHits makes Result.Data of a result served from the cache a
	// decoded value, in which objects are map[string]interface{} and
	// numbers are json.Number, instead of the stored JSON as a
	// json.RawMessage.
	DecodeHits bool

	// OnDecision, when set, is called once for each request the cache
	// sees, when its outcome is known. It may run concurrently. A panic in
	// it is discarded.
	OnDecision func(ctx context.Context, decision CacheDecision)
}

// CacheOutcome is what a ResponseCache did with a request.
type CacheOutcome int

const (
	// CacheOutcomeHit is a result served from the store.
	CacheOutcomeHit CacheOutcome = iota + 1
	// CacheOutcomeMiss is a cacheable request that was executed.
	CacheOutcomeMiss
	// CacheOutcomeShared is a result taken from an identical request that
	// ran at the same time, with ResponseCacheConfig.SingleFlight.
	CacheOutcomeShared
	// CacheOutcomeUncacheable is a request whose plan has no cacheable
	// policy; CacheDecision.Policy.Blocker tells why.
	CacheOutcomeUncacheable
	// CacheOutcomeBypassed is a cacheable request left out of the cache:
	// a scope function or Version declined, it carries a root value, or its
	// variables cannot be encoded.
	CacheOutcomeBypassed
	// CacheOutcomeMisconfigured is a request whose policy has a scope level
	// without a function in ResponseCacheConfig.Scopes, or whose schema has
	// extensions without ResponseCacheConfig.AllowExtensions.
	CacheOutcomeMisconfigured
)

// String returns the name of the outcome.
func (o CacheOutcome) String() string {
	switch o {
	case CacheOutcomeHit:
		return "hit"
	case CacheOutcomeMiss:
		return "miss"
	case CacheOutcomeShared:
		return "shared"
	case CacheOutcomeUncacheable:
		return "uncacheable"
	case CacheOutcomeBypassed:
		return "bypassed"
	case CacheOutcomeMisconfigured:
		return "misconfigured"
	}
	return fmt.Sprintf("CacheOutcome(%d)", int(o))
}

// CacheDecision describes what a ResponseCache did with one request.
type CacheDecision struct {
	// OperationName is the name of the operation, empty for an anonymous
	// one.
	OperationName string
	Outcome       CacheOutcome
	// Policy is the cache policy of the request's plan.
	Policy CachePolicy
	// Reason tells why a request was bypassed or is misconfigured.
	Reason string
	// Stored tells that the result of a miss was stored.
	Stored bool
	// Err is the error of the store, of Version, or of encoding or decoding
	// a value, if any.
	Err error
}

// ResponseCacheStats holds the counters of a ResponseCache. Each request the
// cache sees adds to one of Hits, Misses, Shared, Uncacheable, Bypassed and
// Misconfigured, named after the CacheOutcome values.
type ResponseCacheStats struct {
	Hits          uint64
	Misses        uint64
	Shared        uint64
	Uncacheable   uint64
	Bypassed      uint64
	Misconfigured uint64
	// Stored counts the results written to the store.
	Stored uint64
	// StoreErrors counts the errors and panics of the store, and the stored
	// values that were not a JSON object.
	StoreErrors uint64
}

// ResponseCache serves the results of queries from a store the application
// provides, as the cache hints of the schema allow. Only queries without
// errors, and without response extensions added by resolvers, are cached, as
// execution gave them, before the hooks of extensions,
// under a key made of the schema, the document, the operation name, the
// variables, the scopes of the request and the version.
// Enable it with Params.ResponseCache or ExecuteParams.ResponseCache. It is
// safe for concurrent use. Schemas with the same SDL share entries, so those
// whose resolvers differ need caches with different Namespaces.
type ResponseCache struct {
	config ResponseCacheConfig
	plans  *PlanCache

	hits, misses, shared, uncacheable, bypassed, misconfigured atomic.Uint64
	stored, storeErrors                                        atomic.Uint64

	// schemas holds the fingerprint of the schemas seen, by the types of
	// their generation: extensions do not change the SDL.
	schemasMu sync.Mutex
	schemas   map[interface{}][sha256.Size]byte

	// flights holds the misses in progress, by key, with SingleFlight.
	flightsMu sync.Mutex
	flights   map[string]*cacheFlight
}

// cacheFlight is a lookup and, on a miss, an execution that identical
// requests wait for. value is the encoded result they copy, nil when there is
// none to share, and is set before done is closed. waiters counts them, under
// the cache's flightsMu.
type cacheFlight struct {
	done    chan struct{}
	value   []byte
	waiters int
}

const (
	extensionsNotAllowed = "graphql: the schema has extensions, whose execution finish hooks receive a cached result as it was stored; set ResponseCacheConfig.AllowExtensions when they handle it"

	defaultResponseCacheMaxValueBytes = 1 << 20
	// maxResponseCacheSchemas bounds the schema fingerprints kept.
	maxResponseCacheSchemas = 8
)

// NewResponseCache returns a ResponseCache. It returns an error when the
// config has no Store, or when Scopes has a nil function or an entry for
// CacheShared, which is never scoped.
func NewResponseCache(config ResponseCacheConfig) (*ResponseCache, error) {
	if config.Store == nil {
		return nil, errors.New("graphql: NewResponseCache: Store is nil")
	}
	for level, scope := range config.Scopes {
		if level == CacheShared {
			return nil, fmt.Errorf("graphql: NewResponseCache: Scopes has a function for %q, which is the name of CacheShared", level)
		}
		if scope == nil {
			return nil, fmt.Errorf("graphql: NewResponseCache: the function of scope %q is nil", level)
		}
	}
	// The cache's own, so that the caller may change its map afterwards.
	config.Scopes = maps.Clone(config.Scopes)
	if config.MaxValueBytes == 0 {
		config.MaxValueBytes = defaultResponseCacheMaxValueBytes
	}
	return &ResponseCache{
		config:  config,
		plans:   NewPlanCache(PlanCacheOptions{Normalize: true}),
		schemas: map[interface{}][sha256.Size]byte{},
		flights: map[string]*cacheFlight{},
	}, nil
}

// Stats returns the counters of the cache. A nil cache has none.
func (c *ResponseCache) Stats() ResponseCacheStats {
	if c == nil {
		return ResponseCacheStats{}
	}
	return ResponseCacheStats{
		Hits:          c.hits.Load(),
		Misses:        c.misses.Load(),
		Shared:        c.shared.Load(),
		Uncacheable:   c.uncacheable.Load(),
		Bypassed:      c.bypassed.Load(),
		Misconfigured: c.misconfigured.Load(),
		Stored:        c.stored.Load(),
		StoreErrors:   c.storeErrors.Load(),
	}
}

// CheckSchema returns an error that lists the fields and object types of
// schema whose cache hint uses a scope level with no function in
// ResponseCacheConfig.Scopes, and tells when schema has extensions without
// ResponseCacheConfig.AllowExtensions, or nil when it finds neither. Call it
// when the application starts: at request time such a response is only left
// uncached.
func (c *ResponseCache) CheckSchema(schema *Schema) error {
	if c == nil || schema == nil {
		return nil
	}
	var errs []error
	if len(schema.extensions) != 0 && !c.config.AllowExtensions {
		errs = append(errs, errors.New(extensionsNotAllowed))
	}
	check := func(where string, hint *CacheHint) {
		if hint == nil || hint.MaxAge <= 0 || hint.Scope == CacheShared {
			return
		}
		if _, ok := c.config.Scopes[hint.Scope]; !ok {
			errs = append(errs, fmt.Errorf("graphql: %v is cached with scope %q, which has no function in ResponseCacheConfig.Scopes", where, hint.Scope))
		}
	}
	types := schema.TypeMap()
	names := make([]string, 0, len(types))
	for name := range types {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		object, ok := types[name].(*Object)
		if !ok || isIntrospectionObject(object) {
			continue
		}
		check(name, object.typeConfig.CacheHint)
		fields := object.Fields()
		fieldNames := make([]string, 0, len(fields))
		for fieldName := range fields {
			fieldNames = append(fieldNames, fieldName)
		}
		slices.Sort(fieldNames)
		for _, fieldName := range fieldNames {
			check(name+"."+fieldName, fields[fieldName].CacheHint)
		}
	}
	return errors.Join(errs...)
}

// cachedRequest is a miss whose result finish stores.
type cachedRequest struct {
	cache    *ResponseCache
	ctx      context.Context
	key      string
	decision CacheDecision
	// noStore tells that the store failed for this request already.
	noStore bool
	// flight is the flight this request leads, if any.
	flight *cacheFlight
	// encoded is the data of the result as execution gave it, nil when it
	// cannot be cached.
	encoded []byte
}

// begin looks up the request of p, to be executed with plan. It returns the
// result when the cache has it, and otherwise the request to finish with the
// result of the execution, nil when the request is not cacheable. ctx is the
// context of the extensions, which the callbacks receive, and caller the one
// the request was given, whose end execution reports.
func (c *ResponseCache) begin(ctx, caller context.Context, plan *Plan, p *ExecuteParams) (*Result, *cachedRequest) {
	info := plan.cacheInfo()
	decision := CacheDecision{Policy: info.policy}
	if name := plan.operation.GetName(); name != nil {
		decision.OperationName = name.Value
	}
	if !info.policy.Cacheable() {
		c.decide(ctx, &c.uncacheable, CacheOutcomeUncacheable, decision)
		return nil, nil
	}
	// A hook that changes the data of a map would leave the stored bytes
	// of a hit as they are, so the application states that none does.
	if len(plan.schema.extensions) != 0 && !c.config.AllowExtensions {
		decision.Reason = extensionsNotAllowed
		c.decide(ctx, &c.misconfigured, CacheOutcomeMisconfigured, decision)
		return nil, nil
	}
	if !c.config.AllowRoot && hasRoot(p.Root) {
		decision.Reason = "the request has a root value"
		c.decide(ctx, &c.bypassed, CacheOutcomeBypassed, decision)
		return nil, nil
	}

	h := sha256.New()
	writeKeyPart(h, "gqlrc1")
	writeKeyPart(h, c.config.Namespace)
	schema := c.schemaFingerprint(plan.schema)
	writeKeyPart(h, string(schema[:]))
	writeKeyPart(h, string(info.document[:]))
	writeKeyPart(h, plan.operationName)
	// A hint whose MaxAge changed does not reach entries stored for the
	// time it gave before.
	writeKeyPart(h, strconv.FormatInt(int64(info.policy.MaxAge), 10))
	// A resolver can tell no root, the nil map Do gives by default and an
	// empty map apart, and with AllowRoot a root may hold values.
	writeKeyPart(h, rootKind(p.Root))

	variables, err := encodeCacheVariables(plan, p.Args)
	if err != nil {
		decision.Reason, decision.Err = "the variables cannot be encoded", err
		c.decide(ctx, &c.bypassed, CacheOutcomeBypassed, decision)
		return nil, nil
	}
	writeKeyPart(h, string(variables))

	// The number of levels first, so that a scope is never read as the
	// version.
	writeKeyPart(h, strconv.Itoa(len(info.policy.Scopes)))
	for _, level := range info.policy.Scopes {
		scopeOf, ok := c.config.Scopes[level]
		if !ok {
			decision.Reason = fmt.Sprintf("scope %q has no function", level)
			c.decide(ctx, &c.misconfigured, CacheOutcomeMisconfigured, decision)
			return nil, nil
		}
		scope, ok := callScope(ctx, scopeOf)
		if !ok || scope == "" {
			decision.Reason = fmt.Sprintf("scope %q declined", level)
			c.decide(ctx, &c.bypassed, CacheOutcomeBypassed, decision)
			return nil, nil
		}
		writeKeyPart(h, string(level))
		writeKeyPart(h, scope)
	}
	if c.config.Version != nil {
		version, err := callVersion(ctx, c.config.Version, info.selection)
		if err != nil {
			decision.Reason, decision.Err = "Version failed", err
			c.decide(ctx, &c.bypassed, CacheOutcomeBypassed, decision)
			return nil, nil
		}
		writeKeyPart(h, version)
	}
	key := hex.EncodeToString(h.Sum(nil))
	request := &cachedRequest{cache: c, ctx: ctx, key: key, decision: decision}

	if c.config.SingleFlight {
		// Joined before the lookup: a request that looked up first could
		// miss, find the flight gone, and execute what was just stored.
		c.flightsMu.Lock()
		flight, waiting := c.flights[key]
		if waiting {
			flight.waiters++
		} else {
			request.flight = &cacheFlight{done: make(chan struct{})}
			c.flights[key] = request.flight
		}
		c.flightsMu.Unlock()
		if waiting {
			select {
			case <-flight.done:
			case <-caller.Done():
				// Execution reports the context's error.
				return nil, request
			}
			// A request whose context ended is left to execution, which
			// reports it, as without a cache.
			if flight.value != nil && caller.Err() == nil {
				// A copy, so that no two results hold the same bytes.
				if result, err := c.resultOf(bytes.Clone(flight.value)); err == nil {
					c.decide(ctx, &c.shared, CacheOutcomeShared, decision)
					return result, nil
				}
			}
			return nil, request
		}
	}

	value, found, err := c.get(ctx, key)
	if err != nil {
		c.storeErrors.Add(1)
		request.decision.Err = err
		request.noStore = true
		return nil, request
	}
	if found && caller.Err() != nil {
		return nil, request
	}
	if found {
		result, err := c.resultOf(value)
		if err == nil {
			request.release(value, true)
			c.decide(ctx, &c.hits, CacheOutcomeHit, decision)
			return result, nil
		}
		// Executed, and stored over the value that cannot be served.
		c.storeErrors.Add(1)
		request.decision.Err = err
	}
	return nil, request
}

// release ends the flight r leads, if any, and gives value to the requests
// that wait for it. held tells that a result holds value, so that they get
// a copy of it.
func (r *cachedRequest) release(value []byte, held bool) {
	if r.flight == nil {
		return
	}
	c := r.cache
	c.flightsMu.Lock()
	r.leave()
	waiters := r.flight.waiters
	c.flightsMu.Unlock()
	if waiters > 0 && value != nil {
		if held {
			value = bytes.Clone(value)
		}
		r.flight.value = value
	}
	close(r.flight.done)
}

// leave takes the flight r leads out of the flights, so that no request
// joins it, unless a later one already took its place. The caller holds
// flightsMu.
func (r *cachedRequest) leave() {
	if r.cache.flights[r.key] == r.flight {
		delete(r.cache.flights, r.key)
	}
}

// snapshot encodes the data of result as execution gave it, before the
// hooks of extensions, which may change it for this request alone.
func (r *cachedRequest) snapshot(result *Result) {
	// No request joins the flight from here on: a hook that ran this same
	// request would wait for it, while it waits for the hook. Those that
	// joined already are released after the hooks.
	if r.flight != nil {
		r.cache.flightsMu.Lock()
		r.leave()
		r.cache.flightsMu.Unlock()
	}
	// Only resolvers have written extensions by now. They tell about this
	// execution, and a hit would lose them.
	if result == nil || len(result.Errors) != 0 || result.Data == nil || len(result.Extensions) != 0 {
		return
	}
	encoded, err := encodeCacheData(result.Data)
	if err != nil {
		r.decision.Err = err
		return
	}
	if limit := r.cache.config.MaxValueBytes; limit > 0 && len(encoded) > limit {
		return
	}
	r.encoded = encoded
}

// finish stores what snapshot encoded, unless result, the outcome of
// executing r and of the hooks, has errors, and releases the requests that
// wait for it, after storing, so that none of them misses.
func (r *cachedRequest) finish(result *Result) {
	c := r.cache
	value := r.encoded
	if result == nil || len(result.Errors) != 0 {
		value = nil
	}
	if value != nil && !r.noStore {
		if err := c.set(r.ctx, r.key, value, r.decision.Policy.MaxAge); err != nil {
			c.storeErrors.Add(1)
			r.decision.Err = err
		} else {
			c.stored.Add(1)
			r.decision.Stored = true
		}
	}
	r.release(value, false)
	c.decide(r.ctx, &c.misses, CacheOutcomeMiss, r.decision)
}

// encodeCacheData encodes the data of a result, which may hold a value of
// the application that panics in its MarshalJSON.
func encodeCacheData(data interface{}) (encoded []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			encoded, err = nil, fmt.Errorf("graphql: response cache: encoding the result panicked: %v", r)
		}
	}()
	return json.Marshal(data)
}

// decide counts a request and reports it to OnDecision.
func (c *ResponseCache) decide(ctx context.Context, counter *atomic.Uint64, outcome CacheOutcome, decision CacheDecision) {
	counter.Add(1)
	if c.config.OnDecision == nil {
		return
	}
	decision.Outcome = outcome
	// The callback gets its own slice: the plan's enters every key.
	decision.Policy.Scopes = slices.Clone(decision.Policy.Scopes)
	defer func() { _ = recover() }()
	c.config.OnDecision(ctx, decision)
}

// resultOf returns the result that serves value, which is checked first: a
// store may return anything, and invalid JSON would fail the encoding of the
// whole response.
func (c *ResponseCache) resultOf(value []byte) (*Result, error) {
	invalid := errors.New("graphql: response cache: the stored value is not a JSON object")
	// The data of an operation is an object.
	if len(value) == 0 || value[0] != '{' {
		return nil, invalid
	}
	if !c.config.DecodeHits {
		if !json.Valid(value) {
			return nil, invalid
		}
		return &Result{Data: json.RawMessage(value), fromCache: true}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()
	var data interface{}
	if err := decoder.Decode(&data); err != nil {
		return nil, invalid
	}
	// Nothing may follow the object.
	if _, err := decoder.Token(); err != io.EOF {
		return nil, invalid
	}
	return &Result{Data: data, fromCache: true}, nil
}

func (c *ResponseCache) get(ctx context.Context, key string) (value []byte, found bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			value, found, err = nil, false, fmt.Errorf("graphql: response cache: Store.Get panicked: %v", r)
		}
	}()
	return c.config.Store.Get(ctx, key)
}

func (c *ResponseCache) set(ctx context.Context, key string, value []byte, ttl time.Duration) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("graphql: response cache: Store.Set panicked: %v", r)
		}
	}()
	return c.config.Store.Set(ctx, key, value, ttl)
}

func callScope(ctx context.Context, scopeOf func(context.Context) (string, bool)) (scope string, ok bool) {
	defer func() {
		if recover() != nil {
			scope, ok = "", false
		}
	}()
	return scopeOf(ctx)
}

func callVersion(ctx context.Context, versionOf func(context.Context, CacheSelection) (string, error), selection CacheSelection) (version string, err error) {
	defer func() {
		if r := recover(); r != nil {
			version, err = "", fmt.Errorf("graphql: response cache: Version panicked: %v", r)
		}
	}()
	return versionOf(ctx, selection)
}

// schemaFingerprint returns the hash of the SDL of schema, computed once
// for each schema generation, so that processes with the same schema share
// entries and a changed schema does not reach those of the old one.
func (c *ResponseCache) schemaFingerprint(schema *Schema) [sha256.Size]byte {
	types := schemaGeneration(schema).types
	c.schemasMu.Lock()
	sum, ok := c.schemas[types]
	c.schemasMu.Unlock()
	if ok {
		return sum
	}
	// Outside the lock, so that printing a large schema holds up no
	// request of another one.
	sum = sha256.Sum256([]byte(PrintSchema(*schema)))
	c.schemasMu.Lock()
	defer c.schemasMu.Unlock()
	if len(c.schemas) >= maxResponseCacheSchemas {
		for old := range c.schemas {
			delete(c.schemas, old)
			break
		}
	}
	c.schemas[types] = sum
	return sum
}

// rootKind names what a root that carries no value is.
func rootKind(root interface{}) string {
	if m, ok := root.(map[string]interface{}); ok && m == nil {
		return "nil map"
	} else if ok && len(m) == 0 {
		return "empty map"
	}
	if root == nil {
		return "none"
	}
	return "value"
}

// hasRoot reports whether root carries a value: the default root of Do, an
// empty map, does not.
func hasRoot(root interface{}) bool {
	if m, ok := root.(map[string]interface{}); ok {
		return len(m) != 0
	}
	return root != nil
}

// encodeCacheVariables encodes the variables the operation of plan declares,
// those that normalization added included, whatever the order of their
// keys. Other entries of args do not change the result.
func encodeCacheVariables(plan *Plan, args map[string]interface{}) (encoded []byte, err error) {
	// A value of the caller's may panic in its MarshalJSON.
	defer func() {
		if r := recover(); r != nil {
			encoded, err = nil, fmt.Errorf("graphql: response cache: encoding the variables panicked: %v", r)
		}
	}()
	definitions := plan.operation.GetVariableDefinitions()
	declared := make(map[string]interface{}, len(definitions))
	for _, definition := range definitions {
		if definition == nil || definition.Variable == nil || definition.Variable.Name == nil {
			continue
		}
		name := definition.Variable.Name.Value
		if value, ok := args[name]; ok {
			declared[name] = value
		}
	}
	var b bytes.Buffer
	if err := writeCacheValue(&b, declared, 0); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// writeCacheValue writes value with the Go type of each value that is not a
// map or a list: values that encode to the same JSON, such as int(1) and
// float64(1), may be coerced differently by a scalar. Its work is linear in
// the value, plus the sorting of the keys of each map. A value nested deeper
// than parser.DefaultMaxDepth, as one that contains itself is, is an error.
func writeCacheValue(b *bytes.Buffer, value interface{}, depth int) error {
	if depth > parser.DefaultMaxDepth {
		return errors.New("graphql: response cache: the variables are nested too deep")
	}
	switch value := value.(type) {
	case nil:
		b.WriteString("n;")
	case string:
		// As it is: JSON would write every invalid byte the same way.
		fmt.Fprintf(b, "s%d:%s", len(value), value)
	case map[string]interface{}:
		// A scalar can tell a nil map or list from an empty one.
		if value == nil {
			b.WriteString("nil{;")
			return nil
		}
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		fmt.Fprintf(b, "{%d;", len(keys))
		for _, key := range keys {
			fmt.Fprintf(b, "%d:%s", len(key), key)
			if err := writeCacheValue(b, value[key], depth+1); err != nil {
				return err
			}
		}
	case []interface{}:
		if value == nil {
			b.WriteString("nil[;")
			return nil
		}
		fmt.Fprintf(b, "[%d;", len(value))
		for _, item := range value {
			if err := writeCacheValue(b, item, depth+1); err != nil {
				return err
			}
		}
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		fmt.Fprintf(b, "%T %d:", value, len(encoded))
		b.Write(encoded)
	}
	return nil
}

// writeKeyPart writes part with its length, so that no two lists of parts
// write the same bytes.
func writeKeyPart(h hash.Hash, part string) {
	var length [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(length[:], uint64(len(part)))
	_, _ = h.Write(length[:n])
	_, _ = io.WriteString(h, part)
}
