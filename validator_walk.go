package graphql

import (
	"reflect"
	"sync/atomic"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

// maxWalkDepth is how many nodes documentWalk nests, so that a deeper
// document, which only a caller that lifts ParseOptions.MaxDepth or builds
// the AST makes, cannot exhaust the goroutine's stack.
const maxWalkDepth = 4 * parser.DefaultMaxDepth

// walkedKind is a kind of node that documentWalk visits. Names and scalar
// values, other than those of enums, are left out, as no rule of the library has something to check there.
type walkedKind int

const (
	walkedDocument walkedKind = iota
	walkedOperationDefinition
	walkedVariableDefinition
	walkedVariable
	walkedSelectionSet
	walkedField
	walkedArgument
	walkedFragmentSpread
	walkedInlineFragment
	walkedFragmentDefinition
	walkedListValue
	walkedObjectValue
	walkedObjectField
	walkedEnumValue
	walkedDirective
	walkedNamed
	walkedList
	walkedNonNull
	walkedKinds
)

var walkedKindNames = [walkedKinds]string{
	walkedDocument:            kinds.Document,
	walkedOperationDefinition: kinds.OperationDefinition,
	walkedVariableDefinition:  kinds.VariableDefinition,
	walkedVariable:            kinds.Variable,
	walkedSelectionSet:        kinds.SelectionSet,
	walkedField:               kinds.Field,
	walkedArgument:            kinds.Argument,
	walkedFragmentSpread:      kinds.FragmentSpread,
	walkedInlineFragment:      kinds.InlineFragment,
	walkedFragmentDefinition:  kinds.FragmentDefinition,
	walkedListValue:           kinds.ListValue,
	walkedObjectValue:         kinds.ObjectValue,
	walkedObjectField:         kinds.ObjectField,
	walkedEnumValue:           kinds.EnumValue,
	walkedDirective:           kinds.Directive,
	walkedNamed:               kinds.Named,
	walkedList:                kinds.List,
	walkedNonNull:             kinds.NonNull,
}

// libraryRule is what documentWalk knows of a rule before a document.
type libraryRule struct {
	// id is one bit, different for each rule.
	id uint64
	// kinds is the set of kinds the rule visits, one bit for each walkedKind.
	kinds uint32
	// enter and leave are the functions of a rule written as ruleVisits. A
	// rule that is not, with static false, is built for each document.
	static       bool
	enter, leave [walkedKinds]ruleVisitFunc
}

// walkedRules holds, by code pointer, the rules that documentWalk can run.
// The rules for type system documents are not among them: some read
// VisitFuncParams.Path.
var walkedRules = describeRules(append(append([]ValidationRuleFn{}, SpecifiedRules...),
	MaxDepthRule(1), MaxAliasesRule(1), NoSchemaIntrospectionRule, NoDeprecatedRule))

// staticRules returns the rules written as ruleVisits, by code pointer.
func staticRules() map[uintptr]ruleVisits {
	visits := map[uintptr]ruleVisits{}
	for _, rule := range []struct {
		fn     ValidationRuleFn
		visits ruleVisits
	}{
		{ArgumentsOfCorrectTypeRule, argumentsOfCorrectTypeVisits},
		{DefaultValuesOfCorrectTypeRule, defaultValuesOfCorrectTypeVisits},
		{FieldsOnCorrectTypeRule, fieldsOnCorrectTypeVisits},
		{FragmentsOnCompositeTypesRule, fragmentsOnCompositeTypesVisits},
		{KnownArgumentNamesRule, knownArgumentNamesVisits},
		{KnownDirectivesRule, knownDirectivesVisits},
		{KnownFragmentNamesRule, knownFragmentNamesVisits},
		{KnownTypeNamesRule, knownTypeNamesVisits},
		{PossibleFragmentSpreadsRule, possibleFragmentSpreadsVisits},
		{ProvidedNonNullArgumentsRule, providedNonNullArgumentsVisits},
		{ScalarLeafsRule, scalarLeafsVisits},
		{VariablesAreInputTypesRule, variablesAreInputTypesVisits},
		{ExecutableDefinitionsRule, executableDefinitionsVisits},
		{LoneAnonymousOperationRule, loneAnonymousOperationVisits},
		{NoFragmentCyclesRule, noFragmentCyclesVisits},
		{NoUndefinedVariablesRule, noUndefinedVariablesVisits},
		{NoUnusedFragmentsRule, noUnusedFragmentsVisits},
		{NoUnusedVariablesRule, noUnusedVariablesVisits},
		{UniqueArgumentNamesRule, uniqueArgumentNamesVisits},
		{UniqueFragmentNamesRule, uniqueFragmentNamesVisits},
		{UniqueInputFieldNamesRule, uniqueInputFieldNamesVisits},
		{UniqueOperationNamesRule, uniqueOperationNamesVisits},
		{UniqueVariableNamesRule, uniqueVariableNamesVisits},
		{VariablesInAllowedPositionRule, variablesInAllowedPositionVisits},
		{NoSchemaIntrospectionRule, noSchemaIntrospectionVisits},
		{NoDeprecatedRule, noDeprecatedVisits},
		{OverlappingFieldsCanBeMergedRule, overlappingFieldsCanBeMergedVisits},
		{SingleFieldSubscriptionsRule, singleFieldSubscriptionsVisits},
		{UniqueDirectivesPerLocationRule, uniqueDirectivesPerLocationVisits},
		{MaxIntrospectionDepthRule, maxIntrospectionDepthVisits},
	} {
		visits[reflect.ValueOf(rule.fn).Pointer()] = rule.visits
	}
	return visits
}

func describeRules(rules []ValidationRuleFn) map[uintptr]*libraryRule {
	context := NewValidationContext(&Schema{}, &ast.Document{}, NewTypeInfo(&TypeInfoConfig{}))
	static := staticRules()
	described := make(map[uintptr]*libraryRule, len(rules))
	for _, fn := range rules {
		pointer := reflect.ValueOf(fn).Pointer()
		rule := &libraryRule{id: 1 << len(described)}
		visits, isStatic := static[pointer]
		rule.static = isStatic
		opts := fn(context).VisitorOpts
		for kind, name := range walkedKindNames {
			visit, visited := visits[name]
			if !isStatic {
				visited = visitor.GetVisitFn(opts, name, false) != nil || visitor.GetVisitFn(opts, name, true) != nil
			}
			if visited {
				rule.kinds |= 1 << kind
			}
			rule.enter[kind], rule.leave[kind] = visit.Kind, visit.Leave
			if visit.Kind == nil {
				rule.enter[kind] = visit.Enter
			}
		}
		described[pointer] = rule
	}
	return described
}

// walkedCall is a visit function of a rule, by its index: static, or fn for
// a rule built for the document.
type walkedCall struct {
	rule   int
	static ruleVisitFunc
	fn     visitor.VisitFunc
}

// walkedRule is a rule of a documentWalk.
type walkedRule struct {
	*libraryRule
	// built tells that the rule is built for the document, with a state of
	// its own: it is not static, or it appears earlier in the set.
	built bool
	// opts is nil until the first node that a rule to build visits.
	opts *visitor.VisitorOptions
}

// walkedCalls holds the visit functions of a set of rules by kind, in the
// order of the set.
type walkedCalls struct {
	// prepared is the set of kinds whose functions were looked for.
	prepared     uint32
	enter, leave [walkedKinds][]walkedCall
}

// ruleTable is the walkedCalls of a set of static rules in which none appears
// twice, which serve every document. It does not change once made.
type ruleTable struct {
	// pointers are the code pointers of the rules.
	pointers []uintptr
	calls    walkedCalls
}

// lastRuleTable is the table of the last set that has one: an application
// validates with one set, most often SpecifiedRules.
var lastRuleTable atomic.Pointer[ruleTable]

func (t *ruleTable) isOf(rules []ValidationRuleFn) bool {
	if t == nil || len(t.pointers) != len(rules) {
		return false
	}
	for i, rule := range rules {
		if t.pointers[i] != reflect.ValueOf(rule).Pointer() {
			return false
		}
	}
	return true
}

// documentWalk visits an executable document with rules of the library, as
// visitor.Visit does with visitor.VisitInParallel and visitor.VisitWithTypeInfo.
// It relies on what those rules do: they never edit the document or stop the
// visit, and read only Node, Parent and Ancestors of VisitFuncParams.
type documentWalk struct {
	context  *ValidationContext
	typeInfo *TypeInfo
	fns      []ValidationRuleFn
	state    ruleState
	// rules is nil when calls is that of a ruleTable.
	rules []walkedRule
	calls *walkedCalls
	// skipped holds, for each rule, the depth of the node whose children it
	// skips, or -1.
	skipped []int
	// skipping counts the rules that skip the children of a node.
	skipping int
	depth    int
	// ancestors holds nil for a list, as the ancestors of visitor.Visit do.
	ancestors []ast.Node
	// checking makes the walk look for unsupported nodes only, before a rule
	// is called: a rule may call a scalar of the application, which must not
	// see the document again from visitor.Visit.
	checking bool
	// unsupported is set by a node the walk does not know, or too deep.
	unsupported bool
}

// walkDocument returns the errors of rules in doc. ok is false when a rule is
// not of the library or doc is not supported, and the document has to be
// validated with visitor.Visit.
func walkDocument(schema *Schema, doc *ast.Document, rules []ValidationRuleFn, options ValidationOptions) (errs []gqlerrors.FormattedError, ok bool) {
	var walked []walkedRule
	var calls *walkedCalls
	if table := lastRuleTable.Load(); table.isOf(rules) {
		calls = &table.calls
	} else if walked, calls = describeSet(rules); calls == nil {
		return nil, false
	}
	context := NewValidationContext(schema, doc, NewTypeInfo(&TypeInfoConfig{Schema: schema}))
	context.options = options
	w := &documentWalk{
		context:   context,
		typeInfo:  context.typeInfo,
		fns:       rules,
		state:     ruleState{context: context},
		rules:     walked,
		calls:     calls,
		skipped:   make([]int, len(rules)),
		ancestors: make([]ast.Node, 0, 16),
	}
	for i := range w.skipped {
		w.skipped[i] = -1
	}
	w.checking = true
	w.node(walkedDocument, doc, nil)
	if w.unsupported {
		return nil, false
	}
	w.checking = false
	w.node(walkedDocument, doc, nil)
	return context.errors, !w.unsupported
}

// describeSet returns the rules of a set and where their visit functions go,
// or a nil calls when one is not of the library. For a set that has a
// ruleTable, it returns no rules and the calls of the table, which it keeps.
func describeSet(rules []ValidationRuleFn) (walked []walkedRule, calls *walkedCalls) {
	walked = make([]walkedRule, len(rules))
	table := &ruleTable{pointers: make([]uintptr, len(rules))}
	var seen uint64
	building := false
	for i, rule := range rules {
		pointer := reflect.ValueOf(rule).Pointer()
		described, ok := walkedRules[pointer]
		if !ok {
			return nil, nil
		}
		table.pointers[i] = pointer
		walked[i] = walkedRule{libraryRule: described, built: !described.static || seen&described.id != 0}
		seen |= described.id
		building = building || walked[i].built
	}
	if building {
		return walked, &walkedCalls{}
	}
	w := &documentWalk{fns: rules, rules: walked, calls: &table.calls}
	for kind := range walkedKinds {
		w.prepare(kind)
	}
	lastRuleTable.Store(table)
	return nil, &table.calls
}

// prepare finds the visit functions for kind, building the rules that have
// not visited a node before.
func (w *documentWalk) prepare(kind walkedKind) {
	w.calls.prepared |= 1 << kind
	visiting := 0
	for i := range w.rules {
		if w.rules[i].kinds&(1<<kind) != 0 {
			visiting++
		}
	}
	if visiting == 0 {
		return
	}
	calls := make([]walkedCall, 0, 2*visiting)
	entering := 0
	for _, leaving := range [2]bool{false, true} {
		for i := range w.rules {
			rule := &w.rules[i]
			if rule.kinds&(1<<kind) == 0 {
				continue
			}
			if !rule.built {
				visit := rule.enter[kind]
				if leaving {
					visit = rule.leave[kind]
				}
				if visit != nil {
					calls = append(calls, walkedCall{rule: i, static: visit})
				}
				continue
			}
			if rule.opts == nil {
				rule.opts = w.fns[i](w.context).VisitorOpts
			}
			if fn := visitor.GetVisitFn(rule.opts, walkedKindNames[kind], leaving); fn != nil {
				calls = append(calls, walkedCall{rule: i, fn: fn})
			}
		}
		if !leaving {
			entering = len(calls)
		}
	}
	w.calls.enter[kind], w.calls.leave[kind] = calls[:entering], calls[entering:]
}

// stopped reports whether the walk is over: the errors reached
// ValidationOptions.MaxErrors, or the document is not supported.
func (w *documentWalk) stopped() bool {
	return w.context.aborted || w.unsupported
}

// node visits a node that is not nil and its children. parent is nil for a
// node in a list.
func (w *documentWalk) node(kind walkedKind, node, parent ast.Node) {
	if w.stopped() {
		return
	}
	// visitor.Visit goes by the kind a node states, which an AST built by
	// hand may leave empty.
	if w.depth == maxWalkDepth || node.GetKind() != walkedKindNames[kind] {
		w.unsupported = true
		return
	}
	if w.checking {
		w.depth++
		w.children(node)
		w.depth--
		return
	}
	if w.calls.prepared&(1<<kind) == 0 {
		w.prepare(kind)
	}
	w.typeInfo.Enter(node)
	if calls := w.calls.enter[kind]; len(calls) > 0 {
		p := w.params(node, parent)
		for _, call := range calls {
			if w.skipped[call.rule] >= 0 {
				continue
			}
			if action := w.call(call, p); action == visitor.ActionSkip {
				w.skipped[call.rule] = w.depth
				w.skipping++
			}
		}
	}

	w.ancestors = append(w.ancestors, parent)
	w.depth++
	w.children(node)
	w.depth--
	w.ancestors = w.ancestors[:len(w.ancestors)-1]
	if w.stopped() {
		return
	}

	if calls := w.calls.leave[kind]; len(calls) > 0 {
		p := w.params(node, parent)
		for _, call := range calls {
			if w.skipped[call.rule] < 0 {
				w.call(call, p)
			}
		}
	}
	if w.skipping > 0 {
		for i, depth := range w.skipped {
			if depth == w.depth {
				w.skipped[i] = -1
				w.skipping--
			}
		}
	}
	w.typeInfo.Leave(node)
}

func (w *documentWalk) call(call walkedCall, p visitor.VisitFuncParams) (action string) {
	if call.static != nil {
		action, _ = call.static(&w.state, p)
	} else {
		action, _ = call.fn(p)
	}
	return action
}

func (w *documentWalk) params(node, parent ast.Node) visitor.VisitFuncParams {
	return visitor.VisitFuncParams{Node: node, Parent: parent, Ancestors: w.ancestors[:len(w.ancestors):len(w.ancestors)]}
}

// children visits what node holds, in the order of visitor.QueryDocumentKeys.
func (w *documentWalk) children(node ast.Node) {
	switch n := node.(type) {
	case *ast.Document:
		w.ancestors = append(w.ancestors, n)
		for i := 0; i < len(n.Definitions) && !w.stopped(); i++ {
			w.definition(n.Definitions[i])
		}
		w.ancestors = w.ancestors[:len(w.ancestors)-1]
	case *ast.OperationDefinition:
		w.name(n.Name)
		walkList(w, walkedVariableDefinition, n.VariableDefinitions, n)
		walkList(w, walkedDirective, n.Directives, n)
		walkChild(w, walkedSelectionSet, n.SelectionSet, n)
	case *ast.VariableDefinition:
		walkChild(w, walkedVariable, n.Variable, n)
		w.typeReference(n.Type, n)
		w.value(n.DefaultValue, n)
		if n.Directives != nil {
			walkList(w, walkedDirective, *n.Directives, n)
		}
	case *ast.SelectionSet:
		w.ancestors = append(w.ancestors, n)
		for i := 0; i < len(n.Selections) && !w.stopped(); i++ {
			w.selection(n.Selections[i])
		}
		w.ancestors = w.ancestors[:len(w.ancestors)-1]
	case *ast.Field:
		w.name(n.Alias)
		w.name(n.Name)
		walkList(w, walkedArgument, n.Arguments, n)
		walkList(w, walkedDirective, n.Directives, n)
		walkChild(w, walkedSelectionSet, n.SelectionSet, n)
	case *ast.Argument:
		w.name(n.Name)
		w.value(n.Value, n)
	case *ast.FragmentSpread:
		w.name(n.Name)
		walkList(w, walkedDirective, n.Directives, n)
	case *ast.InlineFragment:
		walkChild(w, walkedNamed, n.TypeCondition, n)
		walkList(w, walkedDirective, n.Directives, n)
		walkChild(w, walkedSelectionSet, n.SelectionSet, n)
	case *ast.FragmentDefinition:
		w.name(n.Name)
		walkChild(w, walkedNamed, n.TypeCondition, n)
		walkList(w, walkedDirective, n.Directives, n)
		walkChild(w, walkedSelectionSet, n.SelectionSet, n)
	case *ast.Variable:
		w.name(n.Name)
	case *ast.Named:
		w.name(n.Name)
	case *ast.Directive:
		w.name(n.Name)
		walkList(w, walkedArgument, n.Arguments, n)
	case *ast.List:
		w.typeReference(n.Type, n)
	case *ast.NonNull:
		w.typeReference(n.Type, n)
	case *ast.ListValue:
		w.ancestors = append(w.ancestors, n)
		for i := 0; i < len(n.Values) && !w.stopped(); i++ {
			w.value(n.Values[i], nil)
		}
		w.ancestors = w.ancestors[:len(w.ancestors)-1]
	case *ast.ObjectValue:
		walkList(w, walkedObjectField, n.Fields, n)
	case *ast.ObjectField:
		w.name(n.Name)
		w.value(n.Value, n)
	}
}

// nodePointer is a pointer to a type of node.
type nodePointer[N any] interface {
	*N
	ast.Node
}

func walkChild[N any, P nodePointer[N]](w *documentWalk, kind walkedKind, node P, parent ast.Node) {
	if node != nil {
		w.node(kind, node, parent)
	}
}

func walkList[N any, P nodePointer[N]](w *documentWalk, kind walkedKind, nodes []P, of ast.Node) {
	if len(nodes) == 0 {
		return
	}
	w.ancestors = append(w.ancestors, of)
	for i := 0; i < len(nodes) && !w.stopped(); i++ {
		walkChild(w, kind, nodes[i], nil)
	}
	w.ancestors = w.ancestors[:len(w.ancestors)-1]
}

// name checks a name, which is not visited: with the kind of another node,
// visitor.Visit would treat it as that node.
func (w *documentWalk) name(name *ast.Name) {
	if name != nil && name.Kind != kinds.Name && name.Kind != "" {
		w.unsupported = true
	}
}

// scalar does for a value without children what name does for a name.
func scalar[N any, P nodePointer[N]](w *documentWalk, kind string, value P) {
	if value != nil && value.GetKind() != kind {
		w.unsupported = true
	}
}

func (w *documentWalk) definition(definition ast.Node) {
	switch n := definition.(type) {
	case *ast.OperationDefinition:
		walkChild(w, walkedOperationDefinition, n, nil)
	case *ast.FragmentDefinition:
		walkChild(w, walkedFragmentDefinition, n, nil)
	default:
		w.unsupported = true
	}
}

func (w *documentWalk) selection(selection ast.Selection) {
	switch n := selection.(type) {
	case *ast.Field:
		walkChild(w, walkedField, n, nil)
	case *ast.FragmentSpread:
		walkChild(w, walkedFragmentSpread, n, nil)
	case *ast.InlineFragment:
		walkChild(w, walkedInlineFragment, n, nil)
	default:
		w.unsupported = true
	}
}

func (w *documentWalk) typeReference(reference ast.Type, parent ast.Node) {
	switch n := reference.(type) {
	case nil:
	case *ast.Named:
		walkChild(w, walkedNamed, n, parent)
	case *ast.List:
		walkChild(w, walkedList, n, parent)
	case *ast.NonNull:
		walkChild(w, walkedNonNull, n, parent)
	default:
		w.unsupported = true
	}
}

func (w *documentWalk) value(value ast.Value, parent ast.Node) {
	switch n := value.(type) {
	case nil:
	case *ast.IntValue:
		scalar(w, kinds.IntValue, n)
	case *ast.FloatValue:
		scalar(w, kinds.FloatValue, n)
	case *ast.StringValue:
		scalar(w, kinds.StringValue, n)
	case *ast.BooleanValue:
		scalar(w, kinds.BooleanValue, n)
	case *ast.NullValue:
		scalar(w, kinds.NullValue, n)
	case *ast.EnumValue:
		walkChild(w, walkedEnumValue, n, parent)
	case *ast.Variable:
		walkChild(w, walkedVariable, n, parent)
	case *ast.ListValue:
		walkChild(w, walkedListValue, n, parent)
	case *ast.ObjectValue:
		walkChild(w, walkedObjectValue, n, parent)
	default:
		w.unsupported = true
	}
}
