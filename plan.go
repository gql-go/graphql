package graphql

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// Plan is a precomputed execution shape for a (schema, document,
// operationName) triple. Same triple → same Plan; cache + reuse.
//
// PlanQuery does once-per-query work that Execute otherwise repeats
// every request: identify the operation, collect fragments, resolve
// every selection's *FieldDefinition, walk the selection tree to
// build per-level field lists, pre-coerce literal arguments, and
// evaluate @include/@skip (once per combination of the variables they
// use, when they use any). ExecutePlan walks the plan and only does work that's
// inherently per-request: variable substitution, abstract type
// runtime resolution, resolver invocation, and result materialization.
//
// Plans are bound to the *Schema pointer they were planned against.
// If the schema is rebuilt, plans become stale (the *Schema pointer
// changes) and callers should re-plan.
type Plan struct {
	schema     *Schema
	operation  *ast.OperationDefinition
	fragments  map[string]ast.Definition
	rootType   *Object
	root       *selectionPlan
	isMutation bool

	// directiveVars lists, sorted, the variables that @include or @skip
	// depend on. When it is empty, root is the plan for every request;
	// otherwise each combination of their values gets its own variant,
	// planned on first use, so the directives are constants inside it.
	directiveVars []string
	variantsMu    sync.RWMutex
	variants      map[string]*selectionPlan

	// abstractMu guards lazy population of fieldPlan.ahead and of
	// fieldPlan.abstractAlternatives,
	// which happens at execute time (concurrently across fields) the
	// first time each concrete type is encountered for an abstract field.
	abstractMu sync.Mutex
	// planning is that of the operation, unless it has variants.
	planning planning
	// examined counts the selections of the levels kept in fieldPlan.ahead.
	// abstractMu guards it.
	examined int

	// argPlansMu guards argPlans, the plans of arguments that a field planned
	// more than once shares; see planArguments.
	argPlansMu sync.Mutex
	argPlans   map[fieldArguments]*argPlan

	// document and operationName are what the plan was made from, and cache
	// holds what a ResponseCache needs of them, computed on first use.
	document      *ast.Document
	operationName string
	cache         atomic.Pointer[planCacheInfo]
}

// selectionPlan is a pre-collected, source-ordered list of fields to
// emit for one selection set under a known parent runtime type. The
// plan tree mirrors the document, with one selectionPlan per object-
// returning field's sub-selection.
type selectionPlan struct {
	parentType *Object
	fields     []*fieldPlan
}

// fieldPlan is one entry in a selectionPlan: enough to resolve, run,
// and complete a single field without re-walking the schema or the
// AST. Sub-selections are pre-planned for object returns; abstract
// returns lazily plan per-concrete-type at execute time (cached on
// abstractAlternatives).
type fieldPlan struct {
	responseKey string
	fieldName   string
	fieldDef    *FieldDefinition
	fieldASTs   []*ast.Field // [0] is the canonical AST for arg lookup; full slice flows into ResolveInfo
	args        argPlan
	returnType  Output
	// resolve is the resolver of the field within the schema's field
	// middleware, settled when the plan is built so that the rows of a list
	// do not look it up again; nil without middleware, where execution reads
	// the field's resolver as it is then.
	resolve FieldResolveFn

	// sub is set when returnType (after unwrapping NonNull and List)
	// resolves to a single concrete *Object; abstractAlternatives is
	// set when it resolves to an Interface or Union; both nil for
	// leaf fields (Scalar/Enum) and for fields whose sub-selection
	// the planner couldn't analyse (e.g. Object returns whose own
	// sub-selection contained inputs we don't yet handle — falls
	// back to runtime collectFields).
	sub                  *selectionPlan
	abstractAlternatives map[*Object]abstractPlan
	// ahead holds what is selected below the field for values of a type, and
	// of any type under nil, planned when a resolver looks ahead at it; see
	// Plan.fieldsAhead.
	ahead map[*Object]aheadLevel
	// unplanned is set on the field of a look-ahead, whose sub is not planned.
	unplanned bool
	// subDepth is the depth of the field's own selection set where it was
	// planned first, from which look-aheads count.
	subDepth int
	// run is set with abstractAlternatives' types, which are planned with it.
	run *planning
	// pathKey is responseKey as the Key of a ResponsePath, converted once.
	pathKey interface{}
}

// argPlan separates static arg values (resolvable once, at plan
// time) from dynamic ones (referenced via variables). The common
// case — all literal args, or no args — yields a fully-built `static`
// map and skips getArgumentValues at execute time, except for those in compound.
type argPlan struct {
	// static holds the resolved arg map for the all-literals case.
	// Read-only; the executor copies before handing to the resolver
	// so the resolver can mutate without aliasing the plan.
	static map[string]interface{}

	// compound lists the arguments whose literal gave static a value that
	// holds a reference, such as a map, whose contents a resolver could
	// change: each request coerces its own, on first use.
	compound []*Argument

	// hasVariables forces the executor to fall through to the
	// runtime getArgumentValues path. This is correct but slower; the
	// goal is for the common literal-args case to skip it.
	hasVariables bool

	// small tells that coercing the arguments for each call of the field is
	// cheap; see smallArguments.
	small bool

	// fieldDefArgs / argASTs are kept for the dynamic fallback path, for
	// the report and spec coercion modes.
	fieldDefArgs []*Argument
	argASTs      []*ast.Argument
}

// PlanQuery walks the document, picks the named operation (or the
// only one), pre-resolves fragments + the entire selection tree, and
// returns a Plan ready to be executed against the same schema.
//
// Errors are spec-aligned: missing operation name, unknown operation
// name, ambiguous operation, and document containing a non-operation
// non-fragment definition all surface here. Field-level errors (e.g.
// "no such field on type X") that the existing executor surfaces as
// dispatch-time errors continue to surface there — PlanQuery only
// fails on document-level errors.
func PlanQuery(schema *Schema, doc *ast.Document, operationName string) (*Plan, error) {
	if schema == nil {
		return nil, errors.New("graphql: PlanQuery: schema is nil")
	}
	if doc == nil {
		return nil, errors.New("graphql: PlanQuery: document is nil")
	}

	var operation *ast.OperationDefinition
	fragments := map[string]ast.Definition{}
	for _, definition := range doc.Definitions {
		switch d := definition.(type) {
		case *ast.OperationDefinition:
			if operationName == "" && operation != nil {
				return nil, errors.New("Must provide operation name if query contains multiple operations.")
			}
			if operationName == "" || (d.GetName() != nil && d.GetName().Value == operationName) {
				operation = d
			}
		case *ast.FragmentDefinition:
			key := ""
			if d.GetName() != nil && d.GetName().Value != "" {
				key = d.GetName().Value
			}
			fragments[key] = d
		default:
			return nil, fmt.Errorf("GraphQL cannot execute a request containing a %v", definition.GetKind())
		}
	}
	if operation == nil {
		if operationName != "" {
			return nil, fmt.Errorf(`Unknown operation named "%v".`, operationName)
		}
		return nil, errors.New("Must provide an operation.")
	}

	rootType, err := getOperationRootType(*schema, operation)
	if err != nil {
		return nil, err
	}

	plan := &Plan{
		schema:     schema,
		operation:  operation,
		fragments:  fragments,
		rootType:   rootType,
		isMutation: operation.GetOperation() == ast.OperationTypeMutation,

		document:      doc,
		operationName: operationName,
	}
	plan.directiveVars = directiveVariables(operation, fragments)
	if len(plan.directiveVars) == 0 {
		if plan.root, err = plan.planRoot(nil); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

// errPlanTooDeep is the panic value with which planning stops at
// parser.DefaultMaxDepth levels; node is where it stopped.
type errPlanTooDeep struct {
	node ast.Node
	// tooMany is set when it stopped past maxPlannedSelections instead.
	tooMany bool
}

func (e errPlanTooDeep) Error() string {
	if e.tooMany {
		return fmt.Sprintf("Repeated fragments add more than %d fields and fragments to the operation; it is too costly to plan.", maxPlannedSelections)
	}
	return fmt.Sprintf("Operation is nested deeper than %d levels, counting fragment spreads.", parser.DefaultMaxDepth)
}

// checkPlanDepth stops planning past parser.DefaultMaxDepth levels. Planning
// and execution recurse once per level, and fragments can nest an operation
// far deeper than the parser's limit on its text, so without a bound a
// document could exhaust the stack, which ends the process.
func checkPlanDepth(depth int, node ast.Node) {
	if depth > parser.DefaultMaxDepth {
		panic(errPlanTooDeep{node: node})
	}
}

// planRoot plans the operation's selection set, returning the depth error as
// a located error.
func (p *Plan) planRoot(vars map[string]interface{}) (root *selectionPlan, err error) {
	defer func() {
		if r := recover(); r != nil {
			tooDeep := planTooDeep(r)
			err = NewLocatedError(tooDeep.Error(), []ast.Node{tooDeep.node})
		}
	}()
	run := &p.planning
	if len(p.directiveVars) > 0 {
		run = &planning{vars: vars}
	}
	root = p.planSelectionSet(p.rootType, p.operation.GetSelectionSet(), nil, run)
	if !run.inUse {
		*run = planning{}
	}
	run.before = run.examined
	// Other requests use run with their variables.
	run.vars = nil
	return root, nil
}

// planTooDeep returns r, recovered from planning, as the depth error, and
// panics again with any other value.
func planTooDeep(r interface{}) errPlanTooDeep {
	tooDeep, ok := r.(errPlanTooDeep)
	if !ok {
		panic(r)
	}
	return tooDeep
}

// maxPlanVariants bounds the variants a plan keeps. Requests with other
// combinations of directive variables are planned without being stored.
const maxPlanVariants = 32

// rootFor returns the root selection plan for a request's variables.
func (p *Plan) rootFor(vars map[string]interface{}) (*selectionPlan, error) {
	if len(p.directiveVars) == 0 {
		return p.root, nil
	}
	key := variantKey(p.directiveVars, vars)
	p.variantsMu.RLock()
	root, ok := p.variants[key]
	full := len(p.variants) >= maxPlanVariants
	p.variantsMu.RUnlock()
	if ok {
		return root, nil
	}
	// Plan outside the lock, so that requests for stored variants never
	// wait for a new one. Concurrent first requests may plan the same
	// variant twice; the plans are equivalent and the first one stored is
	// kept.
	root, err := p.planRoot(vars)
	if err != nil || full {
		return root, err
	}
	p.variantsMu.Lock()
	defer p.variantsMu.Unlock()
	if _, stored := p.variants[key]; !stored && len(p.variants) < maxPlanVariants {
		if p.variants == nil {
			p.variants = map[string]*selectionPlan{}
		}
		p.variants[key] = root
	}
	return root, nil
}

// variantKey identifies the values of the directive variables. Requests
// with the same key include exactly the same selections.
func variantKey(names []string, vars map[string]interface{}) string {
	var b strings.Builder
	for _, name := range names {
		switch v := vars[name]; v {
		case true:
			b.WriteByte('t')
		case false:
			b.WriteByte('f')
		default:
			// Only documents that skipped validation get here; keep
			// every other value apart.
			fmt.Fprintf(&b, "(%T %v)", v, v)
		}
		b.WriteByte(',')
	}
	return b.String()
}

// directiveVariables returns, sorted, the variables used by @include and
// @skip anywhere in the operation or its fragments.
func directiveVariables(op *ast.OperationDefinition, fragments map[string]ast.Definition) []string {
	seen := map[string]bool{}
	collect := func(directives []*ast.Directive) {
		for _, d := range directives {
			if d == nil || d.Name == nil {
				continue
			}
			if d.Name.Value != SkipDirective.Name && d.Name.Value != IncludeDirective.Name {
				continue
			}
			// The if argument is a Boolean, so only a variable given to
			// it directly can change whether a selection is included.
			for _, arg := range d.Arguments {
				if arg == nil {
					continue
				}
				if v, ok := arg.Value.(*ast.Variable); ok && v.Name != nil {
					seen[v.Name.Value] = true
				}
			}
		}
	}
	var walk func(*ast.SelectionSet)
	walk = func(selectionSet *ast.SelectionSet) {
		if selectionSet == nil {
			return
		}
		for _, selection := range selectionSet.Selections {
			switch sel := selection.(type) {
			case *ast.Field:
				collect(sel.Directives)
				walk(sel.SelectionSet)
			case *ast.InlineFragment:
				collect(sel.Directives)
				walk(sel.SelectionSet)
			case *ast.FragmentSpread:
				collect(sel.Directives)
			}
		}
	}
	walk(op.GetSelectionSet())
	for _, def := range fragments {
		if fragDef, ok := def.(*ast.FragmentDefinition); ok {
			walk(fragDef.GetSelectionSet())
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// maxPlannedSelections is how many selections planning may examine besides those
// that the document has, because fragments are spread in several places with
// other selections. The same selections are planned once, and do not count again.
const maxPlannedSelections = 100_000

// planning is the state of the planner for an operation, or for one variant of
// it. Fields of abstract types keep it, to plan what is below them during
// execution with what is already planned; Plan.abstractMu guards it then.
type planning struct {
	// vars are the variables that @include and @skip are evaluated with.
	vars map[string]interface{}
	// entered has the first fragments met, and others the ones after them.
	entered [8]*ast.FragmentDefinition
	others  map[*ast.FragmentDefinition]bool
	// repeated is set once a fragment is met in a second place. From then on
	// selections are counted in examined, up to limit, and kept in shared, so
	// that a document that repeats none is planned without that work. examined
	// starts from what the request has used when planning during execution.
	repeated bool
	examined int
	limit    int
	// before is what planning counted before execution, for every request.
	before int
	shared map[selectionsKey]sharedSelections
	lists  map[fieldListKey]int
	// deepest is the depth reached by the selections being planned.
	deepest int
	// inUse is set when a field of an abstract type keeps the planning.
	inUse bool
}

// selectionsKey identifies what is selected on a type by a list of fields.
type selectionsKey struct {
	parentType *Object
	fields     int
}

// fieldListKey is the list of fields numbered before followed by one that
// selects what node has: the field, or the fragment that is all it selects.
type fieldListKey struct {
	before int
	node   ast.Node
}

// abstractPlan is what is planned below a field of an abstract type for one
// object type. examined is what planning it counted. tooDeepAt is set instead
// when planning went past the depth limit from that depth.
type abstractPlan struct {
	sharedSelections
	examined  int
	tooDeepAt int
}

// abstractPlanKey identifies an abstractPlan in a request.
type abstractPlanKey struct {
	field  *fieldPlan
	object *Object
}

// sharedSelections is a plan used in each place that selects the same. levels
// is how much deeper than that place its selections go.
type sharedSelections struct {
	plan   *selectionPlan
	levels int
}

// enter notes that planning follows a spread of fragment.
func (p *Plan) enter(run *planning, fragment *ast.FragmentDefinition) {
	if run.repeated {
		return
	}
	for i, known := range run.entered {
		if known == nil {
			run.entered[i] = fragment
			return
		}
		if known == fragment {
			p.countFrom(run)
			return
		}
	}
	if run.others[fragment] {
		p.countFrom(run)
		return
	}
	if run.others == nil {
		run.others = map[*ast.FragmentDefinition]bool{}
	}
	run.others[fragment] = true
}

// countFrom makes run count and share selections. What the document has is
// within the limit, so that only what its fragments add can go past it.
func (p *Plan) countFrom(run *planning) {
	run.repeated = true
	run.limit = maxPlannedSelections + selectionsWeight(p.operation.GetSelectionSet())
	for _, definition := range p.fragments {
		if fragment, ok := definition.(*ast.FragmentDefinition); ok {
			run.limit += selectionsWeight(fragment.SelectionSet)
		}
	}
}

// selectionsWeight is what the selections of set, at every level, count.
func selectionsWeight(set *ast.SelectionSet) int {
	if set == nil {
		return 0
	}
	weight := 0
	for _, selection := range set.Selections {
		weight += selectionWeight(selection)
		switch selection := selection.(type) {
		case *ast.Field:
			weight += selectionsWeight(selection.SelectionSet)
		case *ast.InlineFragment:
			weight += selectionsWeight(selection.SelectionSet)
		}
	}
	return weight
}

// selectionWeight is what selection counts: one, and more with many directives
// or with long names, which planning goes over each time.
func selectionWeight(selection ast.Selection) int {
	var directives []*ast.Directive
	letters := 0
	switch selection := selection.(type) {
	case *ast.Field:
		directives, letters = selection.Directives, len(getFieldEntryKey(selection))
		if selection.Alias != nil && selection.Name != nil {
			letters += len(selection.Name.Value)
		}
	case *ast.InlineFragment:
		directives, letters = selection.Directives, typeConditionLength(selection.TypeCondition)
	case *ast.FragmentSpread:
		directives = selection.Directives
		if selection.Name != nil {
			letters = len(selection.Name.Value)
		}
	}
	steps := len(directives)
	for _, directive := range directives {
		if directive == nil {
			continue
		}
		steps += len(directive.Arguments)
		for _, argument := range directive.Arguments {
			if argument == nil {
				continue
			}
			if argument.Name != nil {
				letters += len(argument.Name.Value)
			}
			if variable, ok := argument.Value.(*ast.Variable); ok && variable.Name != nil {
				letters += len(variable.Name.Value)
			}
		}
	}
	return 1 + steps/8 + letters/100
}

func typeConditionLength(condition *ast.Named) int {
	if condition == nil || condition.Name == nil {
		return 0
	}
	return len(condition.Name.Value)
}

// examine counts selection, and stops planning past the limit.
func (run *planning) examine(selection ast.Selection) {
	if run.repeated {
		node, _ := selection.(ast.Node)
		run.count(selectionWeight(selection), node)
	}
}

// count counts weight for node, once a fragment is repeated.
func (run *planning) count(weight int, node ast.Node) {
	if !run.repeated {
		return
	}
	if run.examined += weight; run.examined > run.limit {
		panic(errPlanTooDeep{node: node, tooMany: true})
	}
}

// planKey returns the key of what fields select on parentType.
func (p *Plan) planKey(run *planning, parentType *Object, fields []*ast.Field) selectionsKey {
	key := selectionsKey{parentType: parentType}
	for _, field := range fields {
		if field == nil || field.SelectionSet == nil {
			continue
		}
		next := fieldListKey{before: key.fields, node: field}
		if fragment := p.onlyFragment(run, field.SelectionSet); fragment != nil {
			next.node = fragment
		}
		number, ok := run.lists[next]
		if !ok {
			if run.lists == nil {
				run.lists = map[fieldListKey]int{}
			}
			number = len(run.lists) + 1
			run.lists[next] = number
		}
		key.fields = number
	}
	return key
}

// onlyFragment returns the fragment that is all that set selects, or nil.
func (p *Plan) onlyFragment(run *planning, set *ast.SelectionSet) *ast.FragmentDefinition {
	if len(set.Selections) != 1 {
		return nil
	}
	spread, ok := set.Selections[0].(*ast.FragmentSpread)
	if !ok || len(spread.Directives) > 0 || spread.Name == nil {
		return nil
	}
	// The lookup reads the name, also when the plan of the fragment is shared.
	run.count(len(spread.Name.Value)/100, spread)
	fragment, _ := p.fragments[spread.Name.Value].(*ast.FragmentDefinition)
	return fragment
}

// planSelectionSet pre-collects the fields under one selection-set
// for a known parent type, recursing into sub-selections. Two-phase:
//
//  1. collectInto walks the selection set + fragments, grouping
//     fields by responseKey and merging their ASTs.
//  2. For each grouped field, planFieldChildren walks the union of
//     all merged ASTs' sub-selections — ensuring fragments that name
//     the same response key contribute their sub-fields. Without
//     this, `... { x { a } } ... { x { b } }` would only see one
//     fragment's `x.{...}`.
//
// visitedFragmentNames is threaded along to avoid infinite recursion
// in mutually-referencing fragments — same shape as the runtime
// collectFields uses.
func (p *Plan) planSelectionSet(parentType *Object, selectionSet *ast.SelectionSet, visitedFragmentNames map[string]bool, run *planning) *selectionPlan {
	if selectionSet == nil {
		return nil
	}
	if visitedFragmentNames == nil {
		visitedFragmentNames = map[string]bool{}
	}
	sp := &selectionPlan{parentType: parentType}
	keyed := map[string]int{}
	p.collectInto(parentType, selectionSet, visitedFragmentNames, sp, keyed, run, 1)
	if len(sp.fields) == 0 {
		return nil
	}
	// Phase 2: plan sub-selections for each merged field group.
	for _, fp := range sp.fields {
		if fp.fieldDef == nil {
			continue
		}
		p.planMergedFieldChildren(fp, run, 2)
	}
	return sp
}

// planMergedFieldChildren walks every AST in fp.fieldASTs to merge
// their sub-selections into a single sub-plan (or per-concrete-type
// abstract alternatives). Mirrors completeObjectValue's loop over
// fieldASTs, but at plan time so the executor can use the result
// directly.
func (p *Plan) planMergedFieldChildren(fp *fieldPlan, run *planning, depth int) {
	fp.subDepth = depth
	// Object returns resolve to a single concrete type, so plan their
	// sub-selection eagerly.
	if obj, ok := unwrapNamedType(fp.returnType).(*Object); ok {
		fp.sub = p.planMergedSelectionsForType(obj, fp.fieldASTs, run, depth)
		return
	}
	switch unwrapNamedType(fp.returnType).(type) {
	case *Interface, *Union:
		fp.run, run.inUse = run, true
	}
	// Abstract returns (Interface / Union) are planned lazily, per
	// concrete type, the first time that type is actually encountered at
	// execute time (see Plan.abstractAlternative). Eagerly expanding
	// every possible type here is O(possibleTypes) per abstract field;
	// because each expanded type's sub-selection can contain further
	// abstract fields, it compounds to O(possibleTypes ^ nesting-depth)
	// — which makes deeply-nested polymorphic queries on large schemas
	// take minutes to plan, even though a single request only ever
	// resolves one concrete type per level.
}

// keepAbstract keeps plan for the values of type object of fp.
func (fp *fieldPlan) keepAbstract(object *Object, plan abstractPlan) {
	if fp.abstractAlternatives == nil {
		fp.abstractAlternatives = map[*Object]abstractPlan{}
	}
	fp.abstractAlternatives[object] = plan
}

// abandon notes that planning below fp for object, at depth, stopped with r.
func (p *Plan) abandon(eCtx *executionContext, fp *fieldPlan, object *Object, depth int, r interface{}) {
	run := fp.run
	eCtx.examinedSelections = max(eCtx.examinedSelections, run.examined-run.before)
	// What was planned until here would let a later request go further than
	// this one.
	run.shared, run.lists = nil, nil
	if stopped, ok := r.(errPlanTooDeep); ok && !stopped.tooMany {
		fp.keepAbstract(object, abstractPlan{tooDeepAt: depth})
	}
}

// selectionDepth is the depth at which what is selected below the field at path
// is planned: one more than the fields that lead to it. The same plan may be used
// at several depths.
func selectionDepth(path *ResponsePath) int {
	depth := 1
	for ; path != nil; path = path.Prev {
		if _, index := path.Key.(int); !index {
			depth++
		}
	}
	return depth
}

// abstractAlternative returns the planned sub-selection for an abstract
// field's runtime concrete type, planning (and caching) it on first use.
// Concurrency-safe: ExecutePlan resolves fields concurrently, so several
// goroutines may reach the same abstract field at once. vars are the
// request's variables; they include the same selections for every request
// that reaches fp, since fp belongs to one variant.
func (p *Plan) abstractAlternative(eCtx *executionContext, fp *fieldPlan, runtimeType *Object, path *ResponsePath) *selectionPlan {
	p.abstractMu.Lock()
	defer p.abstractMu.Unlock()
	run := fp.run
	depth := selectionDepth(path)
	planning := false
	defer func() {
		run.vars = nil
		// Too deep is a field error here, located at the field.
		if r := recover(); r != nil {
			if planning {
				p.abandon(eCtx, fp, runtimeType, depth, r)
			}
			panic(raised{value: errors.New(planTooDeep(r).Error()), kind: gqlerrors.KindExecution})
		}
	}()
	key := abstractPlanKey{field: fp, object: runtimeType}
	known, ok := fp.abstractAlternatives[runtimeType]
	if known.tooDeepAt > 0 {
		if depth >= known.tooDeepAt {
			panic(errPlanTooDeep{})
		}
		known, ok = abstractPlan{}, false
	}
	if ok && depth+known.levels > parser.DefaultMaxDepth {
		panic(errPlanTooDeep{})
	}
	if ok && (known.examined == 0 || eCtx.abstractPlans[key]) {
		return known.plan
	}
	if !ok {
		run.vars = eCtx.VariableValues
		run.examined = run.before + eCtx.examinedSelections
		run.deepest = depth
		planning = true
		known.plan = p.planMergedSelectionsForType(runtimeType, fp.fieldASTs, run, depth)
		planning = false
		known.levels = run.deepest - depth
		known.examined = run.examined - run.before - eCtx.examinedSelections
		fp.keepAbstract(runtimeType, known)
	}
	if known.examined == 0 {
		return known.plan
	}
	// The request counts a plan that another one made too, so that its result
	// does not depend on which came first.
	if eCtx.examinedSelections += known.examined; run.before+eCtx.examinedSelections > run.limit {
		panic(errPlanTooDeep{tooMany: true})
	}
	if eCtx.abstractPlans == nil {
		eCtx.abstractPlans = map[abstractPlanKey]bool{}
	}
	eCtx.abstractPlans[key] = true
	return known.plan
}

// planMergedSelectionsForType collects the union of every AST's
// SelectionSet under one concrete parent type, returning a
// selectionPlan that mirrors what completeObjectValue's runtime
// collectFields loop would produce.
func (p *Plan) planMergedSelectionsForType(parentType *Object, fieldASTs []*ast.Field, run *planning, depth int) *selectionPlan {
	keyed := run.repeated
	var key selectionsKey
	if keyed {
		key = p.planKey(run, parentType, fieldASTs)
		// Selections that may go past the depth limit here are planned again,
		// to report where they do.
		if known, ok := run.shared[key]; ok && depth+known.levels <= parser.DefaultMaxDepth {
			run.deepest = max(run.deepest, depth+known.levels)
			return known.plan
		}
	}
	deepest := run.deepest
	run.deepest = depth
	sp := p.planSelectionsOf(parentType, fieldASTs, run, depth)
	if run.repeated {
		if !keyed {
			key = p.planKey(run, parentType, fieldASTs)
		}
		if run.shared == nil {
			run.shared = map[selectionsKey]sharedSelections{}
		}
		run.shared[key] = sharedSelections{plan: sp, levels: run.deepest - depth}
	}
	run.deepest = max(run.deepest, deepest)
	return sp
}

// planSelectionsOf is planMergedSelectionsForType for selections that no plan is
// kept for.
func (p *Plan) planSelectionsOf(parentType *Object, fieldASTs []*ast.Field, run *planning, depth int) *selectionPlan {
	sp := &selectionPlan{parentType: parentType}
	keyed := map[string]int{}
	visited := map[string]bool{}
	for _, f := range fieldASTs {
		if f == nil || f.SelectionSet == nil {
			continue
		}
		checkPlanDepth(depth, f)
		p.collectInto(parentType, f.SelectionSet, visited, sp, keyed, run, depth)
	}
	if len(sp.fields) == 0 {
		return nil
	}
	for _, fp := range sp.fields {
		if fp.fieldDef == nil {
			continue
		}
		p.planMergedFieldChildren(fp, run, depth+1)
	}
	return sp
}

// collectInto mirrors executor.collectFields: walks selections and
// follows fragment spreads and inline fragments, evaluating @include and
// @skip with the variant's variables, so each selection is kept or
// dropped on its own. keyed maps responseKey to its index in sp.fields
// so repeated selections of a response key merge their fieldASTs. nesting
// is the depth of selectionSet, counting the inline fragments and fragment
// spreads that led to it.
func (p *Plan) collectInto(parentType *Object, selectionSet *ast.SelectionSet, visitedFragmentNames map[string]bool, sp *selectionPlan, keyed map[string]int, run *planning, nesting int) {
	run.deepest = max(run.deepest, nesting)
	eCtx := &executionContext{VariableValues: run.vars}
	for _, iSelection := range selectionSet.Selections {
		run.examine(iSelection)
		switch sel := iSelection.(type) {
		case *ast.Field:
			if !shouldIncludeNode(eCtx, sel.Directives) {
				continue
			}
			responseKey := getFieldEntryKey(sel)
			if idx, ok := keyed[responseKey]; ok {
				// Validation guarantees the same field and arguments, so
				// the first AST stays canonical for arguments.
				sp.fields[idx].fieldASTs = append(sp.fields[idx].fieldASTs, sel)
				continue
			}
			fieldName := ""
			if sel.Name != nil {
				fieldName = sel.Name.Value
			}
			fieldDef := getFieldDef(*p.schema, parentType, fieldName)
			// An unknown field stays in the plan with a nil fieldDef so
			// ExecutePlan can skip its response key, as executeFields does.
			fp := &fieldPlan{
				responseKey: responseKey,
				pathKey:     responseKey,
				fieldName:   fieldName,
				fieldDef:    fieldDef,
				fieldASTs:   []*ast.Field{sel},
			}
			if fieldDef != nil {
				fp.returnType = fieldDef.Type
				fp.args = p.planArguments(fieldDef.Args, sel.Arguments)
				if p.schema.fieldMiddleware() != nil {
					resolve := fieldDef.Resolve
					if resolve == nil {
						resolve = p.schema.defaultResolveFn(parentType)
					}
					fp.resolve = p.schema.resolverOf(parentType, fieldDef, resolve)
				}
			}
			keyed[responseKey] = len(sp.fields)
			sp.fields = append(sp.fields, fp)

		case *ast.InlineFragment:
			if !shouldIncludeNode(eCtx, sel.Directives) {
				continue
			}
			if !planFragmentMatches(*p.schema, sel.TypeCondition, parentType) {
				continue
			}
			if sel.SelectionSet != nil {
				checkPlanDepth(nesting+1, sel)
				p.collectInto(parentType, sel.SelectionSet, visitedFragmentNames, sp, keyed, run, nesting+1)
			}

		case *ast.FragmentSpread:
			fragName := ""
			if sel.Name != nil {
				fragName = sel.Name.Value
			}
			if visitedFragmentNames[fragName] || !shouldIncludeNode(eCtx, sel.Directives) {
				continue
			}
			visitedFragmentNames[fragName] = true
			frag, ok := p.fragments[fragName]
			if !ok {
				continue
			}
			fragDef, ok := frag.(*ast.FragmentDefinition)
			if !ok {
				continue
			}
			p.enter(run, fragDef)
			run.count(typeConditionLength(fragDef.TypeCondition)/100, sel)
			if !planFragmentMatches(*p.schema, fragDef.TypeCondition, parentType) {
				continue
			}
			if fragDef.GetSelectionSet() != nil {
				checkPlanDepth(nesting+1, sel)
				p.collectInto(parentType, fragDef.GetSelectionSet(), visitedFragmentNames, sp, keyed, run, nesting+1)
			}
		}
	}
}

// unwrapNamedType peels NonNull and List wrappers to expose the
// underlying named type (Object / Interface / Union / Scalar / Enum).
func unwrapNamedType(t Output) Output {
	for {
		switch tt := t.(type) {
		case *NonNull:
			t = tt.OfType.(Output)
		case *List:
			t = tt.OfType.(Output)
		default:
			return tt
		}
	}
}

// planArguments separates static arguments (all-literals → fully
// resolvable at plan time) from dynamic ones (any variable reference
// → defer to per-request getArgumentValues).
//
// We deliberately don't try to do partial pre-coercion (e.g.
// literal-args mixed with one variable arg → coerce the literals
// only) in this first cut: the all-or-nothing split is correct,
// trivial, and captures the common case (the bench query has all
// literal args).
func planArguments(argDefs []*Argument, argASTs []*ast.Argument) argPlan {
	if len(argDefs) == 0 {
		return argPlan{}
	}
	small := smallArguments(argASTs)
	if astHasVariables(argASTs) {
		return argPlan{
			hasVariables: true,
			small:        small,
			fieldDefArgs: argDefs,
			argASTs:      argASTs,
		}
	}
	// All-literal: coerce once. Pass nil variableValues — guaranteed
	// no variable refs.
	var static map[string]interface{}
	if err := catchPanic(func() { static = getArgumentValues(argDefs, argASTs, nil) }); err != nil {
		// A custom scalar panicked: coerce per request instead, where the
		// panic becomes an error on the field.
		return argPlan{hasVariables: true, small: small, fieldDefArgs: argDefs, argASTs: argASTs}
	}
	if len(static) == 0 {
		static = nil
	}
	plan := argPlan{static: static, small: small, fieldDefArgs: argDefs, argASTs: argASTs}
	for _, arg := range argASTs {
		if arg.Name == nil {
			continue
		}
		if value := static[arg.Name.Value]; value != nil && holdsReference(reflect.TypeOf(value)) {
			// A document that was not validated may repeat the argument.
			if def := argumentNamed(argDefs, arg.Name.Value); !slices.Contains(plan.compound, def) {
				plan.compound = append(plan.compound, def)
			}
		}
	}
	return plan
}

// holdsReference reports whether a copy of a value of type t may share memory
// with the original, going by the type alone: a nil pointer counts, and so
// does the *Location of a time.Time.
func holdsReference(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
		return false
	case reflect.Array:
		return holdsReference(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if holdsReference(t.Field(i).Type) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// maxSmallLiteral is the length up to which a literal of a scalar or an enum
// is small.
const maxSmallLiteral = 64

// maxSmallArguments is the number up to which arguments are small. Those of a
// document that was not validated may be repeated.
const maxSmallArguments = 64

// smallArguments reports whether the arguments are few and each is a variable,
// which is already coerced, or a short literal of a scalar or an enum, so that
// coercing them again costs no more than looking up their values.
func smallArguments(argASTs []*ast.Argument) bool {
	if len(argASTs) > maxSmallArguments {
		return false
	}
	for _, arg := range argASTs {
		if arg != nil && arg.Name != nil && len(arg.Name.Value) > maxSmallLiteral {
			return false
		}
		if arg == nil {
			continue
		}
		literal := ""
		switch value := arg.Value.(type) {
		case *ast.ListValue, *ast.ObjectValue:
			return false
		case *ast.StringValue:
			literal = value.Value
		case *ast.IntValue:
			literal = value.Value
		case *ast.FloatValue:
			literal = value.Value
		case *ast.EnumValue:
			literal = value.Value
		case *ast.Variable:
			if value.Name != nil {
				literal = value.Name.Value
			}
		}
		if len(literal) > maxSmallLiteral {
			return false
		}
	}
	return true
}

// fieldArguments identifies the arguments written in a document for a field
// by their slice, since a document built by hand may use one argument node in
// several fields, and by the first argument the field defines.
type fieldArguments struct {
	written **ast.Argument
	count   int
	defined *Argument
}

// argumentsKey returns the key of the arguments of a field. Neither slice is
// empty.
func argumentsKey(argDefs []*Argument, argASTs []*ast.Argument) fieldArguments {
	return fieldArguments{written: &argASTs[0], count: len(argASTs), defined: argDefs[0]}
}

// planArguments returns the plan of the arguments of a field. A field is
// planned once for each place that spreads its fragment and for each path of
// concrete types that leads to it, which share the plan of arguments that are
// not small.
func (p *Plan) planArguments(argDefs []*Argument, argASTs []*ast.Argument) argPlan {
	if len(argDefs) == 0 || smallArguments(argASTs) {
		return planArguments(argDefs, argASTs)
	}
	key := argumentsKey(argDefs, argASTs)
	p.argPlansMu.Lock()
	plan, ok := p.argPlans[key]
	p.argPlansMu.Unlock()
	if ok {
		return *plan
	}
	// Coerced outside the lock, since it calls the ParseLiteral of scalars.
	planned := planArguments(argDefs, argASTs)
	p.argPlansMu.Lock()
	defer p.argPlansMu.Unlock()
	if p.argPlans == nil {
		p.argPlans = map[fieldArguments]*argPlan{}
	}
	p.argPlans[key] = &planned
	return planned
}

// requestArguments holds the arguments written for a field as one request
// coerces them, each on first use.
type requestArguments struct {
	legacy coerced[map[string]interface{}]
	spec   coerced[specArguments]
}

// coerced holds the result of a coercion, or the panic of a scalar in it,
// which each use raises again.
type coerced[T any] struct {
	done     bool
	value    T
	panicked interface{}
}

// get returns the value, which the first call obtains from coerce.
func (c *coerced[T]) get(coerce func() T) T {
	return c.getReporting(coerce, nil)
}

// getReporting is get that passes a panic to report, when it is not nil, and
// raises what it returns.
func (c *coerced[T]) getReporting(coerce func() T, report func(r interface{}) interface{}) T {
	if !c.done {
		c.done = true
		func() {
			defer func() {
				c.panicked = recover()
				if c.panicked != nil && report != nil {
					c.panicked = report(c.panicked)
				}
			}()
			c.value = coerce()
		}()
	}
	if c.panicked != nil {
		panic(c.panicked)
	}
	return c.value
}

// catchPanicValue runs f and returns the value it panics with, or nil.
func catchPanicValue(f func()) (value interface{}) {
	defer func() { value = recover() }()
	f()
	return nil
}

// sharedArguments returns the arguments of a plan that every use of the same
// literals in the request shares, as uses of a variable share its value. The
// plan has definitions and literals.
func (eCtx *executionContext) sharedArguments(plan *argPlan) *requestArguments {
	key := argumentsKey(plan.fieldDefArgs, plan.argASTs)
	args, ok := eCtx.coercedArgs[key]
	if !ok {
		args = &requestArguments{}
		if eCtx.coercedArgs == nil {
			eCtx.coercedArgs = map[fieldArguments]*requestArguments{}
		}
		eCtx.coercedArgs[key] = args
	}
	return args
}

// legacyArguments returns the arguments of a plan with the legacy rules, in a
// map of the caller's own, which is never nil: a resolver may change it. path is
// that of the field.
func (eCtx *executionContext) legacyArguments(plan *argPlan, path *ResponsePath) map[string]interface{} {
	switch {
	case plan.hasVariables && plan.small:
		return eCtx.coerceArguments(plan)
	case plan.hasVariables, len(plan.compound) > 0:
		shared := eCtx.sharedArguments(plan)
		return maps.Clone(shared.legacy.getReporting(
			func() map[string]interface{} { return eCtx.coerceArguments(plan) },
			func(r interface{}) interface{} { return eCtx.reportPanic(eCtx.Context, r, path) }))
	case plan.static != nil:
		return maps.Clone(plan.static)
	}
	return map[string]interface{}{}
}

// coerceArguments coerces the arguments of a plan that has variables or
// compound values with the legacy rules. The compound values of a plan without
// variables are the request's own and not the plan's.
func (eCtx *executionContext) coerceArguments(plan *argPlan) map[string]interface{} {
	if plan.hasVariables {
		return getArgumentValues(plan.fieldDefArgs, plan.argASTs, eCtx.VariableValues)
	}
	own := getArgumentValues(plan.compound, plan.argASTs, nil)
	args := maps.Clone(plan.static)
	for _, def := range plan.compound {
		if value, ok := own[def.PrivateName]; ok {
			args[def.PrivateName] = value
		} else {
			delete(args, def.PrivateName)
		}
	}
	return args
}

// astHasVariables walks the argument AST tree looking for any
// ast.Variable node. Returns true on the first hit.
func astHasVariables(argASTs []*ast.Argument) bool {
	for _, a := range argASTs {
		if a == nil {
			continue
		}
		if valueHasVariables(a.Value) {
			return true
		}
	}
	return false
}

// valueOmitsDefault reports whether an input object literal inside a value
// omits a field that has a default value.
func valueOmitsDefault(v ast.Value, t Input) bool {
	switch t := t.(type) {
	case *NonNull:
		return valueOmitsDefault(v, t.OfType)
	case *List:
		if list, ok := v.(*ast.ListValue); ok {
			for _, item := range list.Values {
				if valueOmitsDefault(item, t.OfType) {
					return true
				}
			}
			return false
		}
		return valueOmitsDefault(v, t.OfType)
	case *InputObject:
		object, ok := v.(*ast.ObjectValue)
		if !ok {
			return false
		}
		given := make(map[string]ast.Value, len(object.Fields))
		for _, f := range object.Fields {
			if f != nil && f.Name != nil {
				given[f.Name.Value] = f.Value
			}
		}
		for name, field := range t.Fields() {
			value, ok := given[name]
			if !ok && field.DefaultValue != nil {
				return true
			}
			if ok && valueOmitsDefault(value, field.Type) {
				return true
			}
		}
	}
	return false
}

// valueHasNull reports whether a value AST contains a null literal.
func valueHasNull(v ast.Value) bool {
	switch n := v.(type) {
	case *ast.NullValue:
		return true
	case *ast.ListValue:
		for _, item := range n.Values {
			if valueHasNull(item) {
				return true
			}
		}
	case *ast.ObjectValue:
		for _, f := range n.Fields {
			if f != nil && valueHasNull(f.Value) {
				return true
			}
		}
	}
	return false
}

func valueHasVariables(v ast.Value) bool {
	switch n := v.(type) {
	case nil:
		return false
	case *ast.Variable:
		return true
	case *ast.ListValue:
		for _, item := range n.Values {
			if valueHasVariables(item) {
				return true
			}
		}
	case *ast.ObjectValue:
		for _, f := range n.Fields {
			if f != nil && valueHasVariables(f.Value) {
				return true
			}
		}
	}
	return false
}

// planFragmentMatches mirrors doesFragmentConditionMatch: a missing
// type condition matches anything; otherwise the condition resolves
// against the schema and must equal — or, for abstract types,
// include — the runtime parent type.
func planFragmentMatches(schema Schema, typeConditionAST *ast.Named, runtime *Object) bool {
	if typeConditionAST == nil {
		return true
	}
	conditionalType, err := typeFromAST(schema, typeConditionAST)
	if err != nil || conditionalType == nil {
		return false
	}
	if conditionalType == runtime {
		return true
	}
	if conditionalType.Name() == runtime.Name() {
		return true
	}
	switch ct := conditionalType.(type) {
	case *Interface:
		return schema.IsPossibleType(ct, runtime)
	case *Union:
		return schema.IsPossibleType(ct, runtime)
	}
	return false
}

// ExecutePlan runs a planned operation. Args / Root / Context still
// flow in per-request; everything else (selection shape, field
// resolution, literal args, directive predicates, sub-plans) is
// taken from the plan.
//
// The walker mirrors executor.executeOperation → executeFields →
// resolveField → completeValue, but skips collectFields and
// getFieldDef on the hot path. Per-field arguments come from the
// argPlan: static (no variables) bypasses getArgumentValues entirely.
func ExecutePlan(plan *Plan, p ExecuteParams) (result *Result) {
	schema := &p.Schema
	if plan != nil {
		schema = plan.schema
	}
	return presentErrors(p.Context, schema, p.ErrorPresenter, executePlan(plan, p))
}

// executePlan is ExecutePlan without presenting the errors.
func executePlan(plan *Plan, p ExecuteParams) (result *Result) {
	if plan == nil {
		return failedWith(errors.New("graphql: ExecutePlan: plan is nil"), gqlerrors.KindOperation)
	}
	// Execution uses the plan's schema, so the extension hooks come from it
	// too, whatever ExecuteParams.Schema holds.
	p.Schema = *plan.schema
	// Match resolvers and Do: unset Context becomes Background before
	// ExecutionDidStart so extension hooks never see a nil parent.
	if p.Context == nil {
		p.Context = context.Background()
	}
	ctx := p.Context

	extErrs, executionFinishFn := handleExtensionsExecutionDidStart(&p, plan.operation)
	if len(extErrs) != 0 {
		// The execution ends here for the extensions that did start.
		result = &Result{Errors: extErrs}
		// Called first, since a finish function may change result.Errors.
		finishErrs := executionFinishFn(result)
		result.Errors = append(result.Errors, finishErrs...)
		return result
	}
	// Resolvers get the context returned by the extensions; the wait below
	// watches the caller's context (or Background when none was given).
	execCtx := p.Context
	if execCtx == nil {
		execCtx = ctx
	}
	var cached *cachedRequest
	defer func() {
		// Encoded before the hooks, which may change the data for this
		// request alone, and stored after them, since their errors keep a
		// result out of the cache, even when one of them panics, so that
		// requests waiting for this one are released.
		if cached != nil {
			defer func() { cached.finish(result) }()
			cached.snapshot(result)
		}
		extErrs := executionFinishFn(result)
		if len(extErrs) != 0 {
			result.Errors = append(result.Errors, extErrs...)
		}
		addExtensionResults(&p, result)
	}()
	if p.ResponseCache != nil {
		var hit *Result
		if hit, cached = p.ResponseCache.begin(execCtx, ctx, plan, &p); hit != nil {
			return hit
		}
	}

	ended := ctx.Done()
	if p.WaitForResolvers {
		ended = nil
		defer func() {
			// The result of a context that ended is its error, as below.
			if err := ctx.Err(); err != nil {
				*result = *failedWith(err, gqlerrors.KindContext)
			}
		}()
	}
	if ended == nil && !p.ownGoroutine {
		result = &Result{}
		runPlan(result, plan, &p, ctx, execCtx, nil)
		return result
	}

	// The context may end while a resolver that does not watch it runs, so
	// the plan runs in a goroutine that can be left behind, or that a
	// resolver can end alone.
	resultChannel := make(chan *Result, 1)
	// A copy, so that p stays on the stack of a request that runs above.
	params := p
	go func() {
		growStack(0)
		runPlan(&Result{}, plan, &params, ctx, execCtx, resultChannel)
	}()

	select {
	case <-ended:
	case r := <-resultChannel:
		// When both are ready, select picks one at random.
		if ctx.Err() == nil {
			return r
		}
	}
	return failedWith(ctx.Err(), gqlerrors.KindContext)
}

// growStack makes room on the stack of a new goroutine for a small request at
// once, while there is little to copy, instead of doubling it, and copying
// what it holds, as the execution goes deeper.
//
//go:noinline
func growStack(i int) byte {
	var frame [5 << 10]byte
	return frame[i]
}

// runPlan runs plan on the calling goroutine and fills out with the result,
// also when a panic, or runtime.Goexit in a resolver, ends the execution. It
// then sends out to done, unless done is nil. ctx is the caller's context and
// execCtx the one resolvers receive.
func runPlan(out *Result, plan *Plan, p *ExecuteParams, ctx, execCtx context.Context, done chan<- *Result) {
	exited := true
	handler := p.PanicHandler
	if handler == nil {
		handler = plan.schema.panicHandler()
	}
	defer func() {
		if r := recover(); r != nil {
			report := panicReport{handler: handler, ctx: execCtx}.at(r)
			value, kind := failureOf(report.of(r))
			out.Errors = append(out.Errors, formatFailure(value, kind, report))
		} else if exited {
			out.Errors = append(out.Errors, formatKind(errResolverExited, gqlerrors.KindExecution))
		}
		if done != nil {
			done <- out
		}
	}()

	// The caller already has the context's error; resolvers do not run.
	if err := ctx.Err(); err != nil {
		out.Errors = append(out.Errors, formatKind(err, gqlerrors.KindContext))
		exited = false
		return
	}

	// Plan is bound to plan.schema (sub-plans, abstractAlternatives,
	// and field defs were resolved against it). Use that same schema
	// here so variable coercion and abstract-type resolution stay
	// consistent with what the plan was built against — p.Schema is
	// ignored to avoid silent drift if the caller passes a rebuilt
	// schema with the same shape but different *Object pointers.
	execSchema := *plan.schema
	variableValues, err := coerceVariables(execCtx, execSchema, plan.operation, plan.fragments, p.Args)
	if err != nil {
		out.Errors = append(out.Errors, formatKind(err, gqlerrors.KindVariables))
		exited = false
		return
	}

	eCtx := &executionContext{
		Schema:         execSchema,
		Fragments:      plan.fragments,
		Root:           p.Root,
		Operation:      plan.operation,
		VariableValues: variableValues,
		Context:        execCtx,
		plan:           plan,
		rawVariables:   p.Args,
		callerContext:  ctx,
		panicHandler:   handler,

		requestExtensions: p.RequestExtensions,

		fieldExtensions: p.fieldExtensions,
		batchExtensions: p.batchExtensions,
		waits:           p.WaitForResolvers,
	}
	if len(eCtx.batchExtensions) > 0 {
		eCtx.hookOwner = &hookOwner{}
	}
	// Runs once the resolvers that WaitForResolvers waits for returned.
	defer func() { out.Extensions = eCtx.responseExtensions.take() }()
	eCtx.setConcurrency(execSchema.concurrencyOptions(), p.MaxConcurrency)
	defer func() {
		// After the hooks below, which may end the context of a discarded
		// field that its resolver waits for.
		if p.WaitForResolvers {
			eCtx.concurrency.running.Wait()
		}
		out.Errors = append(out.Errors, eCtx.takeHookErrors()...)
	}()
	// Before out is sent, so that the errors of the hooks are in it, and those
	// collected before a failure that ends the execution.
	defer func() {
		reported := len(eCtx.Errors)
		if exited {
			reported = 0
		}
		eCtx.finishDiscarded()
		out.Errors = append(out.Errors, eCtx.Errors[reported:]...)
	}()

	root, err := plan.rootFor(variableValues)
	if err != nil {
		out.Errors = append(out.Errors, formatKind(err, gqlerrors.KindOperation))
		exited = false
		return
	}
	// A mutation completes each root field, the functions in its result
	// included, before it resolves the next one. A query resolves every
	// field and then calls the functions, one level after the other.
	data := executePlannedFields(eCtx, root, p.Root, plan.rootType, nil, plan.isMutation)
	eCtx.callPending()
	out.Data = data
	out.Errors = append(out.Errors, eCtx.Errors...)
	exited = false
}

// executePlannedSelection runs one selection plan against a parent
// source value, returning the assembled response map. Walks fields
// in source order (sp.fields is built that way at plan time).
func executePlannedSelection(eCtx *executionContext, sp *selectionPlan, source interface{}, parentType *Object, path *ResponsePath) map[string]interface{} {
	return executePlannedFields(eCtx, sp, source, parentType, path, false)
}

// executePlannedFields is executePlannedSelection, and with serial set, as
// for the root fields of a mutation, it calls the functions in the result
// of each field before it resolves the next one.
func executePlannedFields(eCtx *executionContext, sp *selectionPlan, source interface{}, parentType *Object, path *ResponsePath, serial bool) map[string]interface{} {
	if sp == nil {
		return map[string]interface{}{}
	}
	if source == nil {
		source = map[string]interface{}{}
	}
	finalResults := make(map[string]interface{}, len(sp.fields))
	if path == nil {
		eCtx.data = finalResults
	}
	var paths pathBlock
	for i, fp := range sp.fields {
		if fp.fieldDef == nil {
			// Mirrors executeSubFields' hasNoFieldDefs branch: silently
			// skip unknown fields. Validation should have rejected
			// these but we match runtime behavior for safety.
			continue
		}
		fieldPath := paths.next(len(sp.fields)-i, path, fp.pathKey)
		noted := eCtx.noted
		resolved, ok := resolvePlannedField(eCtx, parentType, source, fp, fieldPath, serial)
		if !ok {
			continue
		}
		finalResults[fp.responseKey] = resolved
		if eCtx.thunks {
			if call, raw, ok := resultFunction(resolved); ok {
				eCtx.note(pathDepth(fieldPath), eCtx.nextPosition(), pendingFunc{call: call, raw: raw, fields: finalResults, fp: fp, path: fieldPath})
			}
			if eCtx.noted != noted {
				eCtx.noteNonNull(fp.returnType, fieldPath)
			}
			if serial {
				eCtx.callPending()
			}
		}
	}
	return finalResults
}

// resultFunc is the function plannedThunk leaves in the result for a field
// whose resolver returned a function: it completes the value of the field. A
// function of the plain type func() interface{} in the result is one a scalar
// serialized to.
type resultFunc func() interface{}

// resultFunction returns value as a function for the executor to call, and
// whether it is raw, one a scalar serialized to, whose value is taken as it
// comes.
func resultFunction(value interface{}) (call func() interface{}, raw, ok bool) {
	switch f := value.(type) {
	case resultFunc:
		return f, false, true
	case func() interface{}:
		return f, true, true
	}
	return nil, false, false
}

// pendingFunc is a function left in the result for the executor to call once
// the fields that could be resolved without it have been: where its value
// goes, in fields or in items, under the key of path, or, for what a scalar
// serialized to, the map or list that holds functions of its own. seq is its
// number among the functions noted. position places it in the result: the
// position of the function whose value brought it, if any, then a number
// that grows in the order of the fields in the document and of the items in
// a list. fp and path are the field and the place in the result of the value.
type pendingFunc struct {
	call     func() interface{}
	raw      bool
	fields   map[string]interface{}
	items    []interface{}
	holder   interface{}
	seq      int
	position []int
	fp       *fieldPlan
	path     *ResponsePath
}

// pathDepth returns how deep in the result the value at path is: 1 for a
// root field.
func pathDepth(path *ResponsePath) int {
	depth := 0
	for ; path != nil; path = path.Prev {
		depth++
	}
	return depth
}

// nextPosition returns a number greater than those returned before, for the
// position of a function that is noted now or, as an item of a list still
// being completed, later.
func (eCtx *executionContext) nextPosition() int {
	eCtx.noted++
	return eCtx.noted - 1
}

// note adds a function found at depth to the functions to call, at position
// among those the function being called brings.
func (eCtx *executionContext) note(depth, position int, p pendingFunc) {
	for len(eCtx.pending) <= depth {
		eCtx.pending = append(eCtx.pending, nil)
	}
	p.seq = eCtx.nextPosition()
	p.position = append(eCtx.bringing[:len(eCtx.bringing):len(eCtx.bringing)], position)
	eCtx.pending[depth] = append(eCtx.pending[depth], p)
}

// inResultOrder compares two pending functions by their place in the result.
func inResultOrder(a, b pendingFunc) int {
	return slices.Compare(a.position, b.position)
}

// forgetNotedSince drops the functions noted since noted was mark, which are
// those of a value that failed and is not in the result.
func (eCtx *executionContext) forgetNotedSince(mark int) {
	if eCtx.noted == mark {
		return
	}
	for depth, noted := range eCtx.pending {
		for len(noted) > 0 && noted[len(noted)-1].seq >= mark {
			noted[len(noted)-1] = pendingFunc{}
			noted = noted[:len(noted)-1]
		}
		eCtx.pending[depth] = noted
	}
}

// callPending calls the functions noted, the shallowest in the result first
// and, at one depth, in the order of their place in the result, which is
// that of the fields in the document and of the items in a list. It puts
// each value where its function was. A value brings functions only deeper
// than its own, so that every function of a level is called before those of
// the next, as graphql-js awaits the promises of a level together.
func (eCtx *executionContext) callPending() {
	eCtx.bringing = nil
	for depth := 0; depth < len(eCtx.pending); depth++ {
		eCtx.callBatches(depth)
		// The functions of this depth were noted in two orders: those found
		// while the fields were resolved, then those the functions of the
		// depths above brought.
		if !slices.IsSortedFunc(eCtx.pending[depth], inResultOrder) {
			slices.SortStableFunc(eCtx.pending[depth], inResultOrder)
		}
		for i := 0; i < len(eCtx.pending[depth]); i++ {
			p := eCtx.pending[depth][i]
			// The function is let go of, and seq kept for forgetNotedSince.
			eCtx.pending[depth][i] = pendingFunc{seq: p.seq}
			if len(eCtx.nulled) > 0 && eCtx.inNulled(p.path) {
				continue
			}
			eCtx.bringing = p.position
			eCtx.callNoted(depth, p)
		}
		eCtx.pending[depth] = eCtx.pending[depth][:0]
	}
	eCtx.bringing = nil
}

// callNoted calls the function p, noted at depth, and puts its value where
// the function was. A failure that the function did not turn into null and an
// error is that of a non-null value, or of what a scalar serialized to: null
// goes to the nearest nullable value above it, as when a resolver fails, and
// with none the failure goes on to the caller.
func (eCtx *executionContext) callNoted(depth int, p pendingFunc) {
	defer func() {
		if r := recover(); r != nil {
			nodes := FieldASTsToNodeASTs(p.fp.fieldASTs)
			report := panicReport{handler: eCtx.panicHandler, ctx: eCtx.Context, path: p.path, nodes: nodes}.at(r)
			value, kind := failureOf(report.of(r))
			err, kind := locateFailure(value, kind, nodes, p.path.AsArray(), report)
			// The paths noted move to a set, for the lookups of this and
			// of later failures.
			if eCtx.nonNullSet == nil {
				eCtx.nonNullSet = make(map[*ResponsePath]struct{}, len(eCtx.nonNull))
			}
			for _, path := range eCtx.nonNull {
				eCtx.nonNullSet[path] = struct{}{}
			}
			eCtx.nonNull = eCtx.nonNull[:0]
			at := p.path
			for ; at != nil; at = at.Prev {
				if _, ok := eCtx.nonNullSet[at]; !ok {
					break
				}
			}
			if at == nil {
				failed := report // A copy, so that report stays on the stack.
				panic(raised{value: err, kind: kind, at: &failed})
			}
			eCtx.setNull(at)
			eCtx.Errors = append(eCtx.Errors, formatFailure(err, kind, report))
		}
	}()
	switch holder := p.holder.(type) {
	case map[string]interface{}:
		dethunkMapDepthFirst(holder)
		return
	case []interface{}:
		dethunkListDepthFirst(holder)
		return
	}
	value := p.call()
	// A leaf may serialize to a function, and the function of a field may
	// end in one: it is called until a value comes back, which may in turn
	// hold functions.
	if _, more := value.(func() interface{}); more || p.raw {
		for f, ok := value.(func() interface{}); ok; f, ok = value.(func() interface{}) {
			value = f()
		}
		eCtx.noteHolder(depth, p.fp, p.path, value)
	}
	if p.fields != nil {
		p.fields[p.path.Key.(string)] = value
	} else {
		p.items[p.path.Key.(int)] = value
	}
}

// noteNonNull notes that the value at path, in which functions were noted,
// is of a non-null type, when valueType is one.
func (eCtx *executionContext) noteNonNull(valueType Type, path *ResponsePath) {
	if _, ok := valueType.(*NonNull); ok {
		eCtx.nonNull = append(eCtx.nonNull, path)
	}
}

// setNull puts null in the result at path, which it reaches from the root,
// and notes that the functions pending below it are not to be called.
func (eCtx *executionContext) setNull(path *ResponsePath) {
	keys := path.AsArray()
	var parent interface{} = eCtx.data
	for _, key := range keys[:len(keys)-1] {
		switch key := key.(type) {
		case string:
			parent = parent.(map[string]interface{})[key]
		case int:
			parent = parent.([]interface{})[key]
		}
	}
	switch key := path.Key.(type) {
	case string:
		parent.(map[string]interface{})[key] = nil
	case int:
		parent.([]interface{})[key] = nil
	}
	if eCtx.nulled == nil {
		eCtx.nulled = map[*ResponsePath]struct{}{}
	}
	eCtx.nulled[path] = struct{}{}
}

// inNulled reports whether the value at path is one a failure replaced by
// null, or is in one.
func (eCtx *executionContext) inNulled(path *ResponsePath) bool {
	for ; path != nil; path = path.Prev {
		if _, ok := eCtx.nulled[path]; ok {
			return true
		}
	}
	return false
}

// pathBlockSize is the most paths a pathBlock allocates at once, which a
// path that a resolver keeps after the execution keeps alive with it.
const pathBlockSize = 64

// pathBlock hands out the paths of the fields of a selection or the items
// of a list from blocks of up to pathBlockSize, allocated as needed. A
// block is never reused, so a path that a resolver keeps stays valid.
type pathBlock []ResponsePath

// next returns a path with prev and key, from the current block or from a
// new one sized for the remaining paths still to hand out.
func (b *pathBlock) next(remaining int, prev *ResponsePath, key interface{}) *ResponsePath {
	if len(*b) == 0 {
		*b = make([]ResponsePath, max(1, min(remaining, pathBlockSize)))
	}
	p := &(*b)[0]
	*b = (*b)[1:]
	p.Prev, p.Key = prev, key
	return p
}

// stopIfCallerDone fails the field with the context's error, through the
// caller's recover, once the context ExecutePlan waits on is done, so that a
// cancelled request starts no new resolver. Resolvers already running finish,
// and so do the functions concurrent resolvers returned, which continue work
// already started and may be the only receiver its goroutine waits for.
func (eCtx *executionContext) stopIfCallerDone() {
	if eCtx.callerContext == nil {
		return
	}
	if err := eCtx.callerContext.Err(); err != nil {
		panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindContext})
	}
}

// resolvePlannedField mirrors resolveField but uses the plan's
// pre-resolved fieldDef + pre-coerced static args + pre-decided
// returnType. The arguments come from legacyArguments and
// resolveArguments.
func resolvePlannedField(eCtx *executionContext, parentType *Object, source interface{}, fp *fieldPlan, path *ResponsePath, serial bool) (result interface{}, ok bool) {
	var returnType Output
	noted := eCtx.noted
	// The context of the field, which is no longer that of eCtx once the
	// field has failed.
	fieldCtx := eCtx.Context
	parentCtx := fieldCtx
	// The finish hooks of the field until they are called, or left to the
	// function that waits for its result.
	var resolveFieldFinishFn resolveFieldFinishFuncHandler
	defer func() {
		r := recover()
		if r == nil && resolveFieldFinishFn == nil {
			return
		}
		if r != nil {
			// The resolver may have set another for the fields below.
			eCtx.Context = parentCtx
			eCtx.forgetNotedSince(noted)
			r = eCtx.reportPanic(fieldCtx, r, path)
		}
		// For a nil r, the resolver ended its goroutine.
		if resolveFieldFinishFn != nil {
			eCtx.finishField(resolveFieldFinishFn, nil, hookFailure(r))
		}
		if r != nil {
			handleFieldErrorWithContext(fieldCtx, r, FieldASTsToNodeASTs(fp.fieldASTs), path, returnType, eCtx)
			ok = true
		}
	}()
	returnType = fp.returnType
	eCtx.stopIfCallerDone()
	batched := fp.fieldDef.BatchResolve != nil
	resolveFn := fp.resolve
	argsUnused := false
	if resolveFn == nil && !batched {
		resolveFn = fp.fieldDef.Resolve
		if resolveFn == nil {
			resolveFn = eCtx.Schema.defaultResolveFn(parentType)
			argsUnused = len(fp.fieldDef.Args) == 0 && eCtx.Schema.ignoresArguments(parentType, source)
		}
	}

	// Resolvers expect a non-nil Args map (the existing resolveField
	// path always passes the result of getArgumentValues, which is
	// never nil even when empty). Match that contract.
	var args map[string]interface{}
	if !argsUnused {
		args = eCtx.legacyArguments(&fp.args, path)
		var argsErr error
		args, argsErr = resolveArguments(eCtx, args, &fp.args, path, parentType.Name(), fp.fieldName)
		if argsErr != nil {
			panic(raised{value: argsErr, kind: gqlerrors.KindExecution})
		}
	}

	info := ResolveInfo{
		FieldName:      fp.fieldName,
		FieldASTs:      fp.fieldASTs,
		Path:           path,
		ReturnType:     returnType,
		ParentType:     parentType,
		Schema:         eCtx.Schema,
		Fragments:      eCtx.Fragments,
		RootValue:      eCtx.Root,
		Operation:      eCtx.Operation,
		VariableValues: eCtx.VariableValues,

		RequestExtensions: eCtx.requestExtensions,
	}

	// Extensions allocate a per-field slice + closure even when none are
	// registered. Skip entirely on the common no-extensions schema —
	// saves ~22% of allocs per resolved field on hot paths.
	//
	// The hooks take the info by pointer and may change it; they get a copy,
	// so that info stays off the heap when there are none, and their changes
	// are read back before the resolver and the completion use it.
	var extInfo *ResolveInfo
	if len(eCtx.fieldExtensions) > 0 {
		// The context ResolveFieldDidStart returns applies to this field:
		// restored after the sub-fields are completed, so that they see it
		// and the next field starts from the parent's.
		defer func() { eCtx.Context = parentCtx }()
		extInfo = new(ResolveInfo)
		*extInfo = info
		var extErrs []gqlerrors.FormattedError
		extErrs, resolveFieldFinishFn = handleExtensionsResolveFieldDidStart(eCtx.fieldExtensions, eCtx, extInfo)
		info = *extInfo
		fieldCtx = eCtx.Context
		if len(extErrs) != 0 {
			eCtx.Errors = append(eCtx.Errors, extErrs...)
		}
	}
	// Again after the hooks, which may take long enough for the context to
	// end, or end it.
	eCtx.stopIfCallerDone()

	if batched {
		// The call joins the batch of its level, unless field middleware
		// answers in its place.
		params := ResolveParams{
			Source:  source,
			Args:    args,
			Info:    info,
			Context: eCtx.Context,
			exec:    eCtx,
			field:   fp,
			path:    path,
		}
		concurrent := !serial && eCtx.runsConcurrently(parentType, fp.fieldDef, resolveFn)
		var resolveFnError error
		result, resolveFnError = callBatchField(fp.fieldDef, resolveFn, params, pathDepth(path), concurrent)
		if call, ok := result.(*batchCall); ok {
			if resolveFnError == nil {
				finish := resolveFieldFinishFn
				resolveFieldFinishFn = nil
				return eCtx.resolveBatched(call, fp, info, path, extInfo, finish), true
			}
			// With an error, the place in a batch is not a value.
			result = nil
		}
		if finish := resolveFieldFinishFn; finish != nil {
			resolveFieldFinishFn = nil
			eCtx.finishField(finish, result, resolveFnError)
			info = *extInfo
		}
		if resolveFnError != nil {
			panic(raised{value: resolveFnError, kind: gqlerrors.KindResolver})
		}
		leave := eCtx.enterChildContext(returnType, path, result)
		completed := completePlannedValueCatchingError(eCtx, returnType, fp, info, path, result)
		if leave != nil {
			leave()
		}
		return completed, true
	}

	// The root fields of a mutation run one after the other.
	if !serial && eCtx.runsConcurrently(parentType, fp.fieldDef, resolveFn) {
		finish := resolveFieldFinishFn
		resolveFieldFinishFn = nil
		return eCtx.resolveConcurrently(resolveFn, ResolveParams{
			Source:  source,
			Args:    args,
			Info:    info,
			Context: eCtx.Context,
			exec:    eCtx,
			field:   fp,
			path:    path,
		}, fp, path, extInfo, finish), true
	}

	var resolveFnError error
	result, resolveFnError = resolveFn(ResolveParams{
		Source:  source,
		Args:    args,
		Info:    info,
		Context: eCtx.Context,
		exec:    eCtx,
		field:   fp,
		path:    path,
	})
	// A resolver that loaded through a Loader returns its place in the
	// batch of its level, which the field waits for as a batch field does.
	if call, ok := result.(*batchCall); ok {
		if resolveFnError == nil {
			finish := resolveFieldFinishFn
			resolveFieldFinishFn = nil
			return eCtx.resolveBatched(call, fp, info, path, extInfo, finish), true
		}
		// With an error, the place in a batch is not a value.
		result = nil
	}

	if finish := resolveFieldFinishFn; finish != nil {
		resolveFieldFinishFn = nil
		eCtx.finishField(finish, result, resolveFnError)
		info = *extInfo
	}
	if resolveFnError != nil {
		panic(raised{value: resolveFnError, kind: gqlerrors.KindResolver})
	}

	if isPlainValue(returnType, result) {
		eCtx.takeChildContext(path)
		return result, true
	}
	// Not deferred, since more defers make each field slower.
	leave := eCtx.enterChildContext(returnType, path, result)
	completed := completePlannedValueCatchingError(eCtx, returnType, fp, info, path, result)
	if leave != nil {
		leave()
	}
	return completed, true
}

func completePlannedValueCatchingError(eCtx *executionContext, returnType Type, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) (completed interface{}) {
	noted := eCtx.noted
	defer func() {
		if r := recover(); r != nil {
			eCtx.forgetNotedSince(noted)
			handleFieldError(r, FieldASTsToNodeASTs(fp.fieldASTs), path, returnType, eCtx)
		}
	}()
	if rt, ok := returnType.(*NonNull); ok {
		return completePlannedValue(eCtx, rt, fp, info, path, result)
	}
	return completePlannedValue(eCtx, returnType, fp, info, path, result)
}

func completePlannedValue(eCtx *executionContext, returnType Type, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) interface{} {
	resultVal := reflect.ValueOf(result)
	if resultVal.IsValid() && resultVal.Kind() == reflect.Func {
		return plannedThunk(eCtx, returnType, fp, info, path, result)
	}
	// A value that Load returned, such as an item of a list, is waited for
	// as a function is.
	if _, ok := result.(*batchCall); ok {
		return plannedThunk(eCtx, returnType, fp, info, path, result)
	}
	if rt, ok := returnType.(*NonNull); ok {
		completed := completePlannedValue(eCtx, rt.OfType, fp, info, path, result)
		if completed == nil {
			err := NewLocatedErrorWithPath(
				fmt.Sprintf("Cannot return null for non-nullable field %v.%v.", info.ParentType, info.FieldName),
				FieldASTsToNodeASTs(fp.fieldASTs),
				path.AsArray(),
			)
			panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindExecution})
		}
		return completed
	}
	if isNullish(result) && !reportsNaN(eCtx, returnType, result) {
		return nil
	}
	if completesAsNull(eCtx.Schema.completionConfig(), returnType, resultVal) {
		return nil
	}
	if rt, ok := returnType.(*List); ok {
		return completePlannedListValue(eCtx, rt, fp, info, path, result)
	}
	if rt, ok := returnType.(*Scalar); ok {
		return eCtx.noteFuncs(fp, path, completePlannedLeafValue(eCtx, rt, fp, info, path, result))
	}
	if rt, ok := returnType.(*Enum); ok {
		return eCtx.noteFuncs(fp, path, completePlannedLeafValue(eCtx, rt, fp, info, path, result))
	}
	if rt, ok := returnType.(*Union); ok {
		return completePlannedAbstractValue(eCtx, rt, fp, info, path, result)
	}
	if rt, ok := returnType.(*Interface); ok {
		return completePlannedAbstractValue(eCtx, rt, fp, info, path, result)
	}
	if rt, ok := returnType.(*Object); ok {
		return completePlannedObjectValue(eCtx, rt, fp, info, path, result)
	}
	err := invariantf(false, `Cannot complete value of unexpected type "%v."`, returnType)
	if err != nil {
		panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindExecution})
	}
	return nil
}

// noteFuncs returns the value of the leaf at path. When the value is a
// function, as a scalar may serialize to, it sets thunks, so that the
// function is noted where the value is stored; when it is a map or list that
// holds functions, it notes the map or list itself.
func (eCtx *executionContext) noteFuncs(fp *fieldPlan, path *ResponsePath, value interface{}) interface{} {
	switch value.(type) {
	case func() interface{}:
		eCtx.thunks = true
	case map[string]interface{}, []interface{}:
		eCtx.noteHolder(pathDepth(path), fp, path, value)
	}
	return value
}

// noteHolder notes value, the value of the field fp found at depth and at
// path, when it is a map or list that holds functions, as a scalar may
// serialize to.
func (eCtx *executionContext) noteHolder(depth int, fp *fieldPlan, path *ResponsePath, value interface{}) {
	switch value.(type) {
	case map[string]interface{}, []interface{}:
		if holdsFunc(value) {
			eCtx.thunks = true
			eCtx.note(depth, eCtx.nextPosition(), pendingFunc{holder: value, fp: fp, path: path})
		}
	}
}

// holdsFunc reports whether value is a function the dethunk pass calls, or
// a map or list that holds one at any depth. It walks with a stack of its
// own, one frame per level of nesting, so that neither a deep nor a wide
// value can exhaust memory or the goroutine's stack.
func holdsFunc(value interface{}) bool {
	// holdsFuncFrame is the position of the walk in one map or list.
	type holdsFuncFrame struct {
		list []interface{}
		next int
		iter *reflect.MapIter
	}
	var stack []holdsFuncFrame
	// visit reports whether v is a function, and stacks a frame when it is
	// a map or list.
	visit := func(v interface{}) bool {
		switch v := v.(type) {
		case func() interface{}:
			return true
		case map[string]interface{}:
			stack = append(stack, holdsFuncFrame{iter: reflect.ValueOf(v).MapRange()})
		case []interface{}:
			stack = append(stack, holdsFuncFrame{list: v})
		}
		return false
	}
	if visit(value) {
		return true
	}
	// Map values are read into one reusable value, which allocates none.
	var mapValue reflect.Value
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		var e interface{}
		switch {
		case top.iter != nil && top.iter.Next():
			if !mapValue.IsValid() {
				mapValue = reflect.New(reflect.TypeFor[interface{}]()).Elem()
			}
			mapValue.SetIterValue(top.iter)
			e = mapValue.Interface()
		case top.iter == nil && top.next < len(top.list):
			e = top.list[top.next]
			top.next++
		default:
			stack = stack[:len(stack)-1]
			continue
		}
		if visit(e) {
			return true
		}
	}
	return false
}

// plannedThunk returns the function that completes result, a function a
// resolver returned, once its field has returned. It is a function of its
// own so that only its copies of info and path, which the returned function
// keeps, move to the heap, and only when there is a thunk; inlined, it would
// move those of its caller on every call.
//
//go:noinline
func plannedThunk(eCtx *executionContext, returnType Type, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) resultFunc {
	eCtx.thunks = true
	// The thunk is completed after its field returns, so it carries the
	// field's context, which extensions, or a resolver above, may have set,
	// for its sub-fields.
	var fieldCtx context.Context
	carries := len(eCtx.fieldExtensions) > 0 || eCtx.childContexts.used.Load()
	if carries {
		fieldCtx = eCtx.Context
	}
	return func() interface{} {
		if carries {
			parentCtx := eCtx.Context
			eCtx.Context = fieldCtx
			defer func() { eCtx.Context = parentCtx }()
		}
		return completePlannedThunkValueCatchingError(eCtx, returnType, fp, info, path, result)
	}
}

func completePlannedThunkValueCatchingError(eCtx *executionContext, returnType Type, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) (completed interface{}) {
	noted := eCtx.noted
	// After the failure below is handled, with the context that the function
	// that failed had.
	var leave func()
	defer func() {
		if leave != nil {
			leave()
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			eCtx.forgetNotedSince(noted)
			handleFieldError(r, FieldASTsToNodeASTs(fp.fieldASTs), path, returnType, eCtx)
		}
	}()
	// A function may return another function, as a resolver that wraps a
	// concurrent one does; call them until a value comes back, as graphql-js
	// flattens a promise that resolves to a promise.
	var chain loadChain
	for {
		// Field middleware may return, from a function, what the resolver
		// of a batch field gave it: the value is the result of that call.
		if call, ok := result.(*batchCall); ok {
			if err := chain.visit(call); err != nil {
				panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindExecution})
			}
			result = eCtx.batchCallValue(call)
			continue
		}
		if resultVal := reflect.ValueOf(result); !resultVal.IsValid() || resultVal.Kind() != reflect.Func {
			break
		}
		propertyFn, ok := result.(func() (interface{}, error))
		if !ok {
			err := gqlerrors.NewFormattedError("Error resolving func. Expected `func() (interface{}, error)` signature")
			panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindExecution})
		}
		fnResult, err := propertyFn()
		if err != nil {
			panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindResolver})
		}
		result = fnResult
	}
	leave = eCtx.enterChildContext(returnType, path, result)
	if rt, ok := returnType.(*NonNull); ok {
		return completePlannedValue(eCtx, rt, fp, info, path, result)
	}
	return completePlannedValue(eCtx, returnType, fp, info, path, result)
}

func completePlannedListValue(eCtx *executionContext, returnType *List, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) interface{} {
	resultVal := reflect.ValueOf(result)
	if resultVal.Kind() == reflect.Ptr {
		resultVal = resultVal.Elem()
	}
	parentTypeName := ""
	if info.ParentType != nil {
		parentTypeName = info.ParentType.Name()
	}
	err := invariantf(
		resultVal.IsValid() && isIterable(result),
		"User Error: expected iterable, but did not find one "+
			"for field %v.%v.", parentTypeName, info.FieldName)
	if err != nil {
		panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindExecution})
	}
	itemType := returnType.OfType
	completedResults := make([]interface{}, 0, resultVal.Len())
	var paths pathBlock
	var positions []int
	var itemPaths []*ResponsePath
	for i := 0; i < resultVal.Len(); i++ {
		val := resultVal.Index(i).Interface()
		// The length is read again: an item may grow a list it reaches
		// through a pointer, and the loop completes the new items too.
		fieldPath := paths.next(resultVal.Len()-i, path, i)
		noted := eCtx.noted
		completedItem := val
		if !isPlainValue(itemType, val) {
			completedItem = completePlannedValueCatchingError(eCtx, itemType, fp, info, fieldPath, val)
		}
		completedResults = append(completedResults, completedItem)
		if eCtx.thunks {
			if _, _, ok := resultFunction(completedItem); ok {
				// Its place among what the items before and after it
				// note; the function itself is noted below.
				positions = append(positions, eCtx.nextPosition())
				itemPaths = append(itemPaths, fieldPath)
			}
			if eCtx.noted != noted {
				eCtx.noteNonNull(itemType, fieldPath)
			}
		}
	}
	// Noted once the list has its final length, since growing it may move
	// its items.
	if len(positions) > 0 {
		depth := pathDepth(path) + 1
		for _, item := range completedResults {
			if call, raw, ok := resultFunction(item); ok {
				eCtx.note(depth, positions[0], pendingFunc{call: call, raw: raw, items: completedResults, fp: fp, path: itemPaths[0]})
				positions = positions[1:]
				itemPaths = itemPaths[1:]
			}
		}
	}
	return completedResults
}

func completePlannedObjectValue(eCtx *executionContext, returnType *Object, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) interface{} {
	if returnType.IsTypeOf != nil {
		p := IsTypeOfParams{Value: result, Info: info, Context: eCtx.Context}
		if !returnType.IsTypeOf(p) {
			panic(raised{value: gqlerrors.NewFormattedError(
				fmt.Sprintf(`Expected value of type "%v" but got: %T.`, returnType, result),
			), kind: kindOpaque})
		}
	}
	if fp.sub != nil {
		return executePlannedSelection(eCtx, fp.sub, result, returnType, path)
	}
	// Fallback: planner didn't precompute (e.g. selection set was
	// empty per validation, which shouldn't reach here for object
	// types). Surface no-data with a defensive empty map.
	return map[string]interface{}{}
}

func completePlannedAbstractValue(eCtx *executionContext, returnType Abstract, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) interface{} {
	var runtimeType *Object
	rtParams := ResolveTypeParams{Value: result, Info: info, Context: eCtx.Context}
	if u, ok := returnType.(*Union); ok && u.ResolveType != nil {
		runtimeType = u.ResolveType(rtParams)
	} else if i, ok := returnType.(*Interface); ok && i.ResolveType != nil {
		runtimeType = i.ResolveType(rtParams)
	} else {
		runtimeType = defaultResolveTypeFn(rtParams, returnType)
	}
	if err := invariantf(runtimeType != nil,
		`Abstract type %v must resolve to an Object type at runtime `+
			`for field %v.%v with value "%v", received "%v".`,
		returnType, info.ParentType, info.FieldName, result, runtimeType,
	); err != nil {
		panic(raised{value: err, kind: kindOpaque})
	}
	if !eCtx.Schema.IsPossibleType(returnType, runtimeType) {
		panic(raised{value: gqlerrors.NewFormattedError(
			fmt.Sprintf(`Runtime Object type "%v" is not a possible type for "%v".`, runtimeType, returnType),
		), kind: kindOpaque})
	}
	// Plan (and cache) the concrete type's sub-selection on first use.
	// Abstract alternatives are planned lazily so that only the types a
	// request actually resolves are ever planned — see
	// planMergedFieldChildren.
	if eCtx.plan != nil {
		if sub := eCtx.plan.abstractAlternative(eCtx, fp, runtimeType, path); sub != nil {
			return executePlannedSelection(eCtx, sub, result, runtimeType, path)
		}
	}
	// The concrete type contributes no selectable fields (e.g. only
	// inline fragments on other types matched). Surface an empty object.
	return map[string]interface{}{}
}
