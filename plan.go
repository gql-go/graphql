package graphql

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"sync"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
)

// Plan is a precomputed execution shape for a (schema, document,
// operationName) triple. Same triple → same Plan; cache + reuse.
//
// PlanQuery does once-per-query work that Execute otherwise repeats
// every request: identify the operation, collect fragments, resolve
// every selection's *FieldDefinition, walk the selection tree to
// build per-level field lists, pre-coerce literal arguments, and
// pre-compute @include/@skip predicates that don't reference
// variables. ExecutePlan walks the plan and only does work that's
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

	// abstractMu guards lazy population of fieldPlan.abstractAlternatives,
	// which happens at execute time (concurrently across fields) the
	// first time each concrete type is encountered for an abstract field.
	abstractMu sync.Mutex
	// planning is the state of the planner for the operation.
	planning planning

	// argPlansMu guards argPlans, the plans of arguments that a field planned
	// more than once shares; see planArguments.
	argPlansMu sync.Mutex
	argPlans   map[fieldArguments]*argPlan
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

	// skipPredicate evaluates the field's combined @skip / @include
	// directives against request variables. nil ⇒ always include
	// (constant-true at plan time, the common case).
	skipPredicate func(map[string]interface{}) bool

	// sub is set when returnType (after unwrapping NonNull and List)
	// resolves to a single concrete *Object; abstractAlternatives is
	// set when it resolves to an Interface or Union; both nil for
	// leaf fields (Scalar/Enum) and for fields whose sub-selection
	// the planner couldn't analyse (e.g. Object returns whose own
	// sub-selection contained inputs we don't yet handle — falls
	// back to runtime collectFields).
	sub                  *selectionPlan
	abstractAlternatives map[*Object]abstractPlan
	// run is set with abstractAlternatives' types, which are planned with it.
	run *planning
}

// argPlan separates static arg values (resolvable once, at plan
// time) from dynamic ones (referenced via variables). The common
// case — all literal args, or no args — yields a fully-built `static`
// map and skips getArgumentValues at execute time entirely.
type argPlan struct {
	// static holds the resolved arg map for the all-literals case.
	// Read-only; the executor copies before handing to the resolver
	// so the resolver can mutate without aliasing the plan.
	static map[string]interface{}

	// hasVariables is also set for literals whose scalar panicked. It
	// forces the executor to fall through to the
	// runtime getArgumentValues path. This is correct but slower; the
	// goal is for the common literal-args case to skip it.
	hasVariables bool

	// small tells that coercing the arguments for each call of the field is
	// cheap; see smallArguments.
	small bool

	// fieldDefArgs / argASTs are kept for the dynamic fallback path;
	// nil when hasVariables is false.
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
	}
	if plan.root, err = plan.planRoot(); err != nil {
		return nil, err
	}
	return plan, nil
}

// maxOperationDepth bounds how deeply planning and execution recurse into
// an operation: its levels of fields once fragments are expanded, plus the
// fragment spreads and inline fragments nested within a level. Fragments can
// nest an operation far deeper than the parser's limit on its text, so
// without a bound a document could exhaust the stack, which ends the process.
const maxOperationDepth = 1000

// errPlanTooDeep is the panic value with which planning stops at
// maxOperationDepth levels; node is where it stopped.
type errPlanTooDeep struct {
	node ast.Node
	// tooMany is set when it stopped past maxPlannedSelections instead.
	tooMany bool
}

func (e errPlanTooDeep) Error() string {
	if e.tooMany {
		return fmt.Sprintf("Repeated fragments add more than %d fields and fragments to the operation; it is too costly to plan.", maxPlannedSelections)
	}
	return fmt.Sprintf("Operation is nested deeper than %d levels, counting fragment spreads.", maxOperationDepth)
}

func checkPlanDepth(depth int, node ast.Node) {
	if depth > maxOperationDepth {
		panic(errPlanTooDeep{node: node})
	}
}

// planRoot plans the operation's selection set, returning the depth error as
// a located error.
func (p *Plan) planRoot() (root *selectionPlan, err error) {
	defer func() {
		if r := recover(); r != nil {
			tooDeep, ok := r.(errPlanTooDeep)
			if !ok {
				panic(r)
			}
			err = NewLocatedError(tooDeep.Error(), []ast.Node{tooDeep.node})
		}
	}()
	root = p.planSelectionSet(p.rootType, p.operation.GetSelectionSet(), nil, &p.planning)
	if !p.planning.inUse {
		p.planning = planning{}
	}
	p.planning.before = p.planning.examined
	return root, nil
}

// maxPlannedSelections is how many selections planning may examine besides those
// that the document has, because fragments are spread in several places with
// other selections. The same selections are planned once, and do not count again.
const maxPlannedSelections = 100_000

// planning is the state of the planner for an operation. Fields of abstract types keep it, to plan what is below them during
// execution with what is already planned; Plan.abstractMu guards it then.
type planning struct {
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
	p.collectInto(parentType, selectionSet, visitedFragmentNames, sp, keyed, nil, run, 1)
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
// goroutines may reach the same abstract field at once.
func (p *Plan) abstractAlternative(eCtx *executionContext, fp *fieldPlan, runtimeType *Object, path *ResponsePath) *selectionPlan {
	p.abstractMu.Lock()
	defer p.abstractMu.Unlock()
	run := fp.run
	depth := selectionDepth(path)
	planning := false
	defer func() {
		// Too deep is a field error here, located at the field.
		if r := recover(); r != nil {
			if planning {
				p.abandon(eCtx, fp, runtimeType, depth, r)
			}
			if tooDeep, ok := r.(errPlanTooDeep); ok {
				panic(errors.New(tooDeep.Error()))
			}
			panic(r)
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
	if ok && depth+known.levels > maxOperationDepth {
		panic(errPlanTooDeep{})
	}
	if ok && (known.examined == 0 || eCtx.abstractPlans[key]) {
		return known.plan
	}
	if !ok {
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
		if known, ok := run.shared[key]; ok && depth+known.levels <= maxOperationDepth {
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
		p.collectInto(parentType, f.SelectionSet, visited, sp, keyed, nil, run, depth)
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

// collectInto mirrors executor.collectFields: walks selections,
// follows fragment spreads + inline fragments, evaluates @include /
// @skip directives at plan time when constant. Per-field
// skipPredicates carry the dynamic part forward to ExecutePlan.
//
// parentPred carries variable-driven @skip / @include from any
// enclosing inline fragment or fragment spread. It is AND-composed
// with each field's own predicate when a new fieldPlan is created so
// that fragment-level gates are honored at execute time.
//
// keyed maps responseKey → index in sp.fields so repeat selections
// of the same response key merge their fieldASTs (matches
// collectFields's `fields[name] = append(fields[name], selection)`).
//
// nesting is the depth of selectionSet, counting the inline fragments and
// fragment spreads that led to it.
func (p *Plan) collectInto(parentType *Object, selectionSet *ast.SelectionSet, visitedFragmentNames map[string]bool, sp *selectionPlan, keyed map[string]int, parentPred func(map[string]interface{}) bool, run *planning, nesting int) {
	run.deepest = max(run.deepest, nesting)
	for _, iSelection := range selectionSet.Selections {
		run.examine(iSelection)
		switch sel := iSelection.(type) {
		case *ast.Field:
			pred, alwaysSkip := planDirectives(sel.Directives)
			if alwaysSkip {
				continue
			}
			responseKey := getFieldEntryKey(sel)
			if idx, ok := keyed[responseKey]; ok {
				// Merge with an earlier same-key field (sub-selection
				// merging happens at execute time via collectFields on
				// the sub-selection — for now we just keep all ASTs and
				// let the runtime path stitch sub-selections; the
				// plan-time precompute conservatively re-plans the
				// first AST's sub-selection, which is correct because
				// validation rules guarantee mergeable selections refer
				// to the same field).
				sp.fields[idx].fieldASTs = append(sp.fields[idx].fieldASTs, sel)
				continue
			}
			fieldName := ""
			if sel.Name != nil {
				fieldName = sel.Name.Value
			}
			fieldDef := getFieldDef(*p.schema, parentType, fieldName)
			if fieldDef == nil {
				// Unknown field: keep it in the plan with a nil
				// fieldDef so ExecutePlan can mirror the
				// hasNoFieldDefs branch (skip the response key).
			}
			fp := &fieldPlan{
				responseKey:   responseKey,
				fieldName:     fieldName,
				fieldDef:      fieldDef,
				fieldASTs:     []*ast.Field{sel},
				skipPredicate: andPredicates(parentPred, pred),
			}
			if fieldDef != nil {
				fp.returnType = fieldDef.Type
				fp.args = p.planArguments(fieldDef.Args, sel.Arguments)
			}
			keyed[responseKey] = len(sp.fields)
			sp.fields = append(sp.fields, fp)

		case *ast.InlineFragment:
			pred, alwaysSkip := planDirectives(sel.Directives)
			if alwaysSkip {
				continue
			}
			if !planFragmentMatches(*p.schema, sel.TypeCondition, parentType) {
				continue
			}
			if sel.SelectionSet != nil {
				checkPlanDepth(nesting+1, sel)
				p.collectInto(parentType, sel.SelectionSet, visitedFragmentNames, sp, keyed, andPredicates(parentPred, pred), run, nesting+1)
			}

		case *ast.FragmentSpread:
			pred, alwaysSkip := planDirectives(sel.Directives)
			if alwaysSkip {
				continue
			}
			fragName := ""
			if sel.Name != nil {
				fragName = sel.Name.Value
			}
			if visitedFragmentNames[fragName] {
				continue
			}
			frag, ok := p.fragments[fragName]
			if !ok {
				continue
			}
			fragDef, ok := frag.(*ast.FragmentDefinition)
			if !ok {
				continue
			}
			visitedFragmentNames[fragName] = true
			p.enter(run, fragDef)
			run.count(typeConditionLength(fragDef.TypeCondition)/100, sel)
			if !planFragmentMatches(*p.schema, fragDef.TypeCondition, parentType) {
				continue
			}
			if fragDef.GetSelectionSet() != nil {
				checkPlanDepth(nesting+1, sel)
				p.collectInto(parentType, fragDef.GetSelectionSet(), visitedFragmentNames, sp, keyed, andPredicates(parentPred, pred), run, nesting+1)
			}
		}
	}
}

// andPredicates returns a predicate that is true only when both inputs
// are true. nil is treated as the constant-true predicate, so the
// common "no enclosing gate" / "no field-level directive" cases avoid
// allocating a closure.
func andPredicates(a, b func(map[string]interface{}) bool) func(map[string]interface{}) bool {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return func(vars map[string]interface{}) bool {
		if !a(vars) {
			return false
		}
		return b(vars)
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

// requestArguments holds the arguments with variables written for a field as
// one request coerced them, or the panic of a scalar in doing so, which each
// use raises again.
type requestArguments struct {
	values   map[string]interface{}
	panicked interface{}
}

// argumentsOf returns the arguments of a plan in a map of the caller's own,
// which is never nil: a resolver may change it. The contents of its lists and
// input objects are shared by every call of the request.
func (eCtx *executionContext) argumentsOf(plan *argPlan) map[string]interface{} {
	if !plan.hasVariables {
		if plan.static == nil {
			return map[string]interface{}{}
		}
		return maps.Clone(plan.static)
	}
	if plan.small {
		return getArgumentValues(plan.fieldDefArgs, plan.argASTs, eCtx.VariableValues)
	}
	key := argumentsKey(plan.fieldDefArgs, plan.argASTs)
	args, ok := eCtx.coercedArgs[key]
	if !ok {
		args = &requestArguments{}
		func() {
			defer func() { args.panicked = recover() }()
			args.values = getArgumentValues(plan.fieldDefArgs, plan.argASTs, eCtx.VariableValues)
		}()
		if eCtx.coercedArgs == nil {
			eCtx.coercedArgs = map[fieldArguments]*requestArguments{}
		}
		eCtx.coercedArgs[key] = args
	}
	if args.values == nil {
		panic(args.panicked)
	}
	return maps.Clone(args.values)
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
	if astHasVariables(argASTs) {
		return argPlan{
			hasVariables: true,
			small:        smallArguments(argASTs),
			fieldDefArgs: argDefs,
			argASTs:      argASTs,
		}
	}
	// All-literal: coerce once. Pass nil variableValues — guaranteed
	// no variable refs.
	var static map[string]interface{}
	func() {
		defer func() { _ = recover() }()
		static = getArgumentValues(argDefs, argASTs, nil)
	}()
	if static == nil {
		// A custom scalar panicked: coerce per request instead, where the
		// panic becomes an error on the field.
		return argPlan{hasVariables: true, small: smallArguments(argASTs), fieldDefArgs: argDefs, argASTs: argASTs}
	}
	if len(static) == 0 {
		return argPlan{}
	}
	return argPlan{static: static}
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

// planDirectives evaluates @include and @skip directives at plan
// time when their `if` argument is a literal; returns a
// skipPredicate (nil if always-include) and an alwaysSkip flag (true
// if literal evaluation produced a definitive skip).
func planDirectives(directives []*ast.Directive) (pred func(map[string]interface{}) bool, alwaysSkip bool) {
	var skipDir, includeDir *ast.Directive
	for _, d := range directives {
		if d == nil || d.Name == nil {
			continue
		}
		switch d.Name.Value {
		case SkipDirective.Name:
			skipDir = d
		case IncludeDirective.Name:
			includeDir = d
		}
	}
	if skipDir == nil && includeDir == nil {
		return nil, false
	}
	// Evaluate constants where possible; surface a runtime predicate
	// for the variable-driven cases.
	var skipDyn, includeDyn *ast.Directive
	if skipDir != nil {
		if astHasVariables(skipDir.Arguments) {
			skipDyn = skipDir
		} else {
			vals := getArgumentValues(SkipDirective.Args, skipDir.Arguments, nil)
			if v, ok := vals["if"].(bool); ok && v {
				return nil, true
			}
		}
	}
	if includeDir != nil {
		if astHasVariables(includeDir.Arguments) {
			includeDyn = includeDir
		} else {
			vals := getArgumentValues(IncludeDirective.Args, includeDir.Arguments, nil)
			if v, ok := vals["if"].(bool); ok && !v {
				return nil, true
			}
		}
	}
	if skipDyn == nil && includeDyn == nil {
		return nil, false
	}
	return func(vars map[string]interface{}) bool {
		if skipDyn != nil {
			vals := getArgumentValues(SkipDirective.Args, skipDyn.Arguments, vars)
			if v, ok := vals["if"].(bool); ok && v {
				return false // excluded
			}
		}
		if includeDyn != nil {
			vals := getArgumentValues(IncludeDirective.Args, includeDyn.Arguments, vars)
			if v, ok := vals["if"].(bool); ok && !v {
				return false // excluded
			}
		}
		return true
	}, false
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
	if err != nil {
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
	if plan == nil {
		return &Result{Errors: gqlerrors.FormatErrors(errors.New("graphql: ExecutePlan: plan is nil"))}
	}
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}

	extErrs, executionFinishFn := handleExtensionsExecutionDidStart(&p)
	if len(extErrs) != 0 {
		return &Result{Errors: extErrs}
	}
	defer func() {
		extErrs := executionFinishFn(result)
		if len(extErrs) != 0 {
			result.Errors = append(result.Errors, extErrs...)
		}
		addExtensionResults(&p, result)
	}()

	resultChannel := make(chan *Result, 2)
	go func() {
		out := &Result{}
		defer func() {
			if err := recover(); err != nil {
				if e, ok := err.(error); ok {
					out.Errors = append(out.Errors, gqlerrors.FormatError(e))
				} else {
					out.Errors = append(out.Errors, gqlerrors.FormatError(fmt.Errorf("%v", err)))
				}
			}
			resultChannel <- out
		}()

		// Plan is bound to plan.schema (sub-plans, abstractAlternatives,
		// and field defs were resolved against it). Use that same schema
		// here so variable coercion and abstract-type resolution stay
		// consistent with what the plan was built against — p.Schema is
		// ignored to avoid silent drift if the caller passes a rebuilt
		// schema with the same shape but different *Object pointers.
		execSchema := *plan.schema
		variableValues, err := getVariableValues(execSchema, plan.operation.GetVariableDefinitions(), p.Args)
		if err != nil {
			out.Errors = append(out.Errors, gqlerrors.FormatError(err))
			return
		}

		eCtx := &executionContext{
			Schema:         execSchema,
			Fragments:      plan.fragments,
			Root:           p.Root,
			Operation:      plan.operation,
			VariableValues: variableValues,
			Context:        ctx,
			plan:           plan,
		}

		data := executePlannedSelection(eCtx, plan.root, p.Root, plan.rootType, nil)
		// Mutations run serially with each field's result
		// dethunked depth-first; queries run all then dethunk
		// breadth-first. The traversal here just runs the appropriate
		// dethunker on the assembled map.
		if plan.isMutation {
			dethunkMapDepthFirst(data)
		} else {
			dethunkMapWithBreadthFirstTraversal(data)
		}
		out.Data = data
		out.Errors = append(out.Errors, eCtx.Errors...)
	}()

	select {
	case <-ctx.Done():
		r := &Result{}
		r.Errors = append(r.Errors, gqlerrors.FormatError(ctx.Err()))
		return r
	case r := <-resultChannel:
		return r
	}
}

// executePlannedSelection runs one selection plan against a parent
// source value, returning the assembled response map. Walks fields
// in source order (sp.fields is built that way at plan time).
//
// Mutation vs. query traversal is handled at the top level in
// ExecutePlan via dethunkMapDepthFirst / dethunkMapWithBreadthFirstTraversal,
// so this walker is the same for both.
func executePlannedSelection(eCtx *executionContext, sp *selectionPlan, source interface{}, parentType *Object, path *ResponsePath) map[string]interface{} {
	if sp == nil {
		return map[string]interface{}{}
	}
	if source == nil {
		source = map[string]interface{}{}
	}
	finalResults := make(map[string]interface{}, len(sp.fields))
	for _, fp := range sp.fields {
		if fp.skipPredicate != nil && !fp.skipPredicate(eCtx.VariableValues) {
			continue
		}
		if fp.fieldDef == nil {
			// Mirrors executeSubFields' hasNoFieldDefs branch: silently
			// skip unknown fields. Validation should have rejected
			// these but we match runtime behavior for safety.
			continue
		}
		fieldPath := path.WithKey(fp.responseKey)
		resolved, ok := resolvePlannedField(eCtx, parentType, source, fp, fieldPath)
		if !ok {
			continue
		}
		finalResults[fp.responseKey] = resolved
	}
	return finalResults
}

// resolvePlannedField mirrors resolveField but uses the plan's
// pre-resolved fieldDef + pre-coerced static args + pre-decided
// returnType. The arguments come from argumentsOf: pure-literal ones skip
// getArgumentValues entirely;
// variable-bearing args fall through to the existing per-request
// coercion.
func resolvePlannedField(eCtx *executionContext, parentType *Object, source interface{}, fp *fieldPlan, path *ResponsePath) (result interface{}, ok bool) {
	var returnType Output
	defer func() {
		if r := recover(); r != nil {
			handleFieldError(r, FieldASTsToNodeASTs(fp.fieldASTs), path, returnType, eCtx)
			ok = true
		}
	}()
	fieldDef := fp.fieldDef
	returnType = fp.returnType
	resolveFn := fieldDef.Resolve
	if resolveFn == nil {
		resolveFn = DefaultResolveFn
	}

	// Resolvers expect a non-nil Args map (the existing resolveField
	// path always passes the result of getArgumentValues, which is
	// never nil even when empty). Match that contract.
	args := eCtx.argumentsOf(&fp.args)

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
	}

	// Extensions allocate a per-field map + closure even when none are
	// registered. Skip entirely on the common no-extensions schema —
	// saves ~22% of allocs per resolved field on hot paths.
	var resolveFieldFinishFn resolveFieldFinishFuncHandler
	if len(eCtx.Schema.extensions) > 0 {
		var extErrs []gqlerrors.FormattedError
		extErrs, resolveFieldFinishFn = handleExtensionsResolveFieldDidStart(eCtx.Schema.extensions, eCtx, &info)
		if len(extErrs) != 0 {
			eCtx.Errors = append(eCtx.Errors, extErrs...)
		}
	}

	var resolveFnError error
	result, resolveFnError = resolveFn(ResolveParams{
		Source:  source,
		Args:    args,
		Info:    info,
		Context: eCtx.Context,
	})

	if resolveFieldFinishFn != nil {
		extErrs := resolveFieldFinishFn(result, resolveFnError)
		if len(extErrs) != 0 {
			eCtx.Errors = append(eCtx.Errors, extErrs...)
		}
	}
	if resolveFnError != nil {
		panic(resolveFnError)
	}

	completed := completePlannedValueCatchingError(eCtx, returnType, fp, info, path, result)
	return completed, true
}

func completePlannedValueCatchingError(eCtx *executionContext, returnType Type, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) (completed interface{}) {
	defer func() {
		if r := recover(); r != nil {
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
		return func() interface{} {
			return completePlannedThunkValueCatchingError(eCtx, returnType, fp, info, path, result)
		}
	}
	if rt, ok := returnType.(*NonNull); ok {
		completed := completePlannedValue(eCtx, rt.OfType, fp, info, path, result)
		if completed == nil {
			err := NewLocatedErrorWithPath(
				fmt.Sprintf("Cannot return null for non-nullable field %v.%v.", info.ParentType, info.FieldName),
				FieldASTsToNodeASTs(fp.fieldASTs),
				path.AsArray(),
			)
			panic(gqlerrors.FormatError(err))
		}
		return completed
	}
	if isNullish(result) {
		return nil
	}
	if rt, ok := returnType.(*List); ok {
		return completePlannedListValue(eCtx, rt, fp, info, path, result)
	}
	if rt, ok := returnType.(*Scalar); ok {
		return completeLeafValue(rt, result)
	}
	if rt, ok := returnType.(*Enum); ok {
		return completeLeafValue(rt, result)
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
		panic(gqlerrors.FormatError(err))
	}
	return nil
}

func completePlannedThunkValueCatchingError(eCtx *executionContext, returnType Type, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) (completed interface{}) {
	defer func() {
		if r := recover(); r != nil {
			handleFieldError(r, FieldASTsToNodeASTs(fp.fieldASTs), path, returnType, eCtx)
		}
	}()
	propertyFn, ok := result.(func() (interface{}, error))
	if !ok {
		err := gqlerrors.NewFormattedError("Error resolving func. Expected `func() (interface{}, error)` signature")
		panic(gqlerrors.FormatError(err))
	}
	fnResult, err := propertyFn()
	if err != nil {
		panic(gqlerrors.FormatError(err))
	}
	result = fnResult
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
		panic(gqlerrors.FormatError(err))
	}
	itemType := returnType.OfType
	completedResults := make([]interface{}, 0, resultVal.Len())
	for i := 0; i < resultVal.Len(); i++ {
		val := resultVal.Index(i).Interface()
		fieldPath := path.WithKey(i)
		completedItem := completePlannedValueCatchingError(eCtx, itemType, fp, info, fieldPath, val)
		completedResults = append(completedResults, completedItem)
	}
	return completedResults
}

func completePlannedObjectValue(eCtx *executionContext, returnType *Object, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) interface{} {
	if returnType.IsTypeOf != nil {
		p := IsTypeOfParams{Value: result, Info: info, Context: eCtx.Context}
		if !returnType.IsTypeOf(p) {
			panic(gqlerrors.NewFormattedError(
				fmt.Sprintf(`Expected value of type "%v" but got: %T.`, returnType, result),
			))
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
		panic(err)
	}
	if !eCtx.Schema.IsPossibleType(returnType, runtimeType) {
		panic(gqlerrors.NewFormattedError(
			fmt.Sprintf(`Runtime Object type "%v" is not a possible type for "%v".`, runtimeType, returnType),
		))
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
