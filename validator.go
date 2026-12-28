package graphql

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/internal/visitshare"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

type ValidationResult struct {
	IsValid bool
	Errors  []gqlerrors.FormattedError
}

/**
 * Implements the "Validation" section of the spec.
 *
 * Validation runs synchronously, returning an array of encountered errors, or
 * an empty array if no errors were encountered and the document is valid.
 *
 * A list of specific validation rules may be provided. If not provided, the
 * default list of rules defined by the GraphQL specification will be used.
 *
 * Each validation rules is a function which returns a visitor
 * (see the language/visitor API). Visitor methods are expected to return
 * GraphQLErrors, or Arrays of GraphQLErrors when invalid.
 */

func ValidateDocument(schema *Schema, astDoc *ast.Document, rules []ValidationRuleFn) (vr ValidationResult) {
	if len(rules) == 0 {
		rules = SpecifiedRules
	}

	if schema == nil {
		vr.Errors = append(vr.Errors, gqlerrors.NewFormattedError("Must provide schema"))
		return vr
	}
	if astDoc == nil {
		vr.Errors = append(vr.Errors, gqlerrors.NewFormattedError("Must provide document"))
		return vr
	}

	typeInfo := NewTypeInfo(&TypeInfoConfig{
		Schema: schema,
	})
	vr.Errors = VisitUsingRules(schema, typeInfo, astDoc, rules)
	if len(vr.Errors) == 0 {
		vr.IsValid = true
	}
	return vr
}

// VisitUsingRules This uses a specialized visitor which runs multiple visitors in parallel,
// while maintaining the visitor skip and break API.
//
// @internal
// Had to expose it to unit test experimental customizable validation feature,
// but not meant for public consumption
func VisitUsingRules(schema *Schema, typeInfo *TypeInfo, astDoc *ast.Document, rules []ValidationRuleFn) []gqlerrors.FormattedError {

	context := NewValidationContext(schema, astDoc, typeInfo)
	visitors := []*visitor.VisitorOptions{}
	ancestors := &ancestorsCopy{}

	for _, rule := range rules {
		instance := rule(context)
		opts := instance.VisitorOpts
		// The library's rules read the ancestors only during their visit
		// functions; any other rule, including one an application put in
		// SpecifiedRules, gets its own copy, at the nodes it visits only.
		if opts != nil && !onlyLibraryRules([]ValidationRuleFn{rule}) {
			opts = copyingAncestors(opts, ancestors)
		}
		visitors = append(visitors, opts)
	}

	// Visit the whole document with each instance of all provided rules. The
	// visitor's stack of ancestors is shared, so that a copy of it, which
	// costs the depth of the node, is made only for the rules above.
	opts := visitor.VisitWithTypeInfo(typeInfo, visitor.VisitInParallel(visitors...))
	visitshare.Share(opts)
	defer visitshare.Unshare(opts)
	enter, leave := opts.Enter, opts.Leave
	opts.Enter = func(p visitor.VisitFuncParams) (string, interface{}) {
		ancestors.reset()
		return enter(p)
	}
	opts.Leave = func(p visitor.VisitFuncParams) (string, interface{}) {
		ancestors.reset()
		return leave(p)
	}
	visitor.Visit(astDoc, opts, nil)
	return context.Errors()
}

// libraryRules holds the code pointers of the rules SpecifiedRules starts
// with, so that onlyLibraryRules can tell them from rules an application
// added to or replaced in the exported slice.
var libraryRules = rulePointers(SpecifiedRules)

func rulePointers(rules []ValidationRuleFn) map[uintptr]bool {
	pointers := make(map[uintptr]bool, len(rules))
	for _, rule := range rules {
		pointers[reflect.ValueOf(rule).Pointer()] = true
	}
	return pointers
}

// onlyLibraryRules reports whether every rule is one this package defines.
func onlyLibraryRules(rules []ValidationRuleFn) bool {
	for _, rule := range rules {
		if rule == nil || !libraryRules[reflect.ValueOf(rule).Pointer()] {
			return false
		}
	}
	return true
}

type HasSelectionSet interface {
	GetKind() string
	GetLoc() *ast.Location
	GetSelectionSet() *ast.SelectionSet
}

var _ HasSelectionSet = (*ast.OperationDefinition)(nil)
var _ HasSelectionSet = (*ast.FragmentDefinition)(nil)

type VariableUsage struct {
	Node *ast.Variable
	Type Input
}

// maxFragmentVisits is the largest amount of work that the rules on variables
// may do again on the same fragments for the operations of a document: for each
// operation, the fragments it reaches that lead to a variable, with the
// fragments they spread and the variables they use. A document that needs more
// is rejected. It is far beyond what real documents use.
const maxFragmentVisits = 1000000

func fragmentVisitsMessage() string {
	return fmt.Sprintf("Validating the operations of the document visits its fragments more than %d times; it is too costly to validate.", maxFragmentVisits)
}

type ValidationContext struct {
	schema                         *Schema
	astDoc                         *ast.Document
	typeInfo                       *TypeInfo
	errors                         []gqlerrors.FormattedError
	fragments                      map[string]*ast.FragmentDefinition
	variableUsages                 map[HasSelectionSet][]*VariableUsage
	recursiveVariableUsages        map[*ast.OperationDefinition][]*VariableUsage
	recursivelyReferencedFragments map[*ast.OperationDefinition][]*ast.FragmentDefinition
	fragmentSpreads                map[*ast.SelectionSet][]*ast.FragmentSpread

	// operations is the number of operations of the document, once counted,
	// fragmentVisits the work counted by visitFragments, tooManyVisits whether
	// it went past the limit, and toVariables the result of
	// fragmentsToVariables.
	operations        int
	operationsCounted bool
	fragmentVisits    int
	tooManyVisits     bool
	toVariables       map[*ast.FragmentDefinition]variableFragment

	// untypedFragments has the fragments whose type condition is not a type of
	// the schema.
	untypedFragments map[*ast.FragmentDefinition]bool

	// usageErrors counts the errors that maxUsageErrors limits.
	usageErrors int

	// valueIDs and printedIDs number the argument values that the rule on
	// overlapping fields compares, each printed once.
	valueIDs   map[ast.Value]int
	printedIDs map[interface{}]int
}

func NewValidationContext(schema *Schema, astDoc *ast.Document, typeInfo *TypeInfo) *ValidationContext {
	return &ValidationContext{
		schema:                         schema,
		astDoc:                         astDoc,
		typeInfo:                       typeInfo,
		variableUsages:                 map[HasSelectionSet][]*VariableUsage{},
		recursiveVariableUsages:        map[*ast.OperationDefinition][]*VariableUsage{},
		recursivelyReferencedFragments: map[*ast.OperationDefinition][]*ast.FragmentDefinition{},
		fragmentSpreads:                map[*ast.SelectionSet][]*ast.FragmentSpread{},
	}
}

func (ctx *ValidationContext) ReportError(err error) {
	formattedErr := gqlerrors.FormatError(err)
	ctx.errors = append(ctx.errors, formattedErr)
}
func (ctx *ValidationContext) Errors() []gqlerrors.FormattedError {
	return ctx.errors
}

func (ctx *ValidationContext) Schema() *Schema {
	return ctx.schema
}
func (ctx *ValidationContext) Document() *ast.Document {
	return ctx.astDoc
}
func (ctx *ValidationContext) Fragment(name string) *ast.FragmentDefinition {
	if ctx.fragments == nil {
		if ctx.Document() == nil {
			return nil
		}
		defs := ctx.Document().Definitions
		fragments := map[string]*ast.FragmentDefinition{}
		for _, def := range defs {
			if def, ok := def.(*ast.FragmentDefinition); ok && def != nil {
				defName := ""
				if def.Name != nil {
					defName = def.Name.Value
				}
				fragments[defName] = def
			}
		}
		ctx.fragments = fragments
	}
	f, _ := ctx.fragments[name]
	return f
}
func (ctx *ValidationContext) FragmentSpreads(node *ast.SelectionSet) []*ast.FragmentSpread {
	if spreads, ok := ctx.fragmentSpreads[node]; ok && spreads != nil {
		return spreads
	}

	spreads := []*ast.FragmentSpread{}
	setsToVisit := []*ast.SelectionSet{node}

	for {
		if len(setsToVisit) == 0 {
			break
		}
		var set *ast.SelectionSet
		// pop
		set, setsToVisit = setsToVisit[len(setsToVisit)-1], setsToVisit[:len(setsToVisit)-1]
		if set != nil && set.Selections != nil {
			for _, selection := range set.Selections {
				switch selection := selection.(type) {
				case *ast.FragmentSpread:
					spreads = append(spreads, selection)
				case *ast.Field:
					if selection != nil && selection.SelectionSet != nil {
						setsToVisit = append(setsToVisit, selection.SelectionSet)
					}
				case *ast.InlineFragment:
					if selection != nil && selection.SelectionSet != nil {
						setsToVisit = append(setsToVisit, selection.SelectionSet)
					}
				}
			}
		}
		ctx.fragmentSpreads[node] = spreads
	}
	return spreads
}

// RecursivelyReferencedFragments returns the fragments that operation spreads,
// directly or through other fragments. In a document of several operations it
// counts toward a fixed limit of 1,000,000 visits: past the limit it reports
// an error, which makes the document invalid, and returns the fragments found
// until then.
func (ctx *ValidationContext) RecursivelyReferencedFragments(operation *ast.OperationDefinition) []*ast.FragmentDefinition {
	if fragments, ok := ctx.recursivelyReferencedFragments[operation]; ok && fragments != nil {
		return fragments
	}

	fragments := []*ast.FragmentDefinition{}
	collected := map[string]bool{}
	pending := []*ast.SelectionSet{operation.SelectionSet}
	for first := true; len(pending) > 0; first = false {
		set := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		spreads := ctx.FragmentSpreads(set)
		if !first && (ctx.tooManyVisits || !ctx.visitFragments(operation, spreadsWork(spreads))) {
			// Kept too, so that a rule that asks again does not walk again.
			break
		}
		for _, spread := range spreads {
			if spread == nil {
				continue
			}
			name := ""
			if spread.Name != nil {
				name = spread.Name.Value
			}
			if collected[name] {
				continue
			}
			collected[name] = true
			if fragment := ctx.Fragment(name); fragment != nil {
				fragments = append(fragments, fragment)
				pending = append(pending, fragment.SelectionSet)
			}
		}
	}

	ctx.recursivelyReferencedFragments[operation] = fragments
	return fragments
}

// spreadsWork is what visiting a fragment with spreads counts toward the limit
// of visits: the fragment and its spreads, with their names, which are looked
// up.
func spreadsWork(spreads []*ast.FragmentSpread) int {
	letters := 0
	for _, spread := range spreads {
		if spread != nil && spread.Name != nil {
			letters += len(spread.Name.Value)
		}
	}
	return 1 + len(spreads) + letters/100
}

// uncollectedFragments returns the fragments that set spreads and collected,
// to which it adds them, does not have.
func (ctx *ValidationContext) uncollectedFragments(set *ast.SelectionSet, collected map[string]bool) []*ast.FragmentDefinition {
	var fragments []*ast.FragmentDefinition
	for _, spread := range ctx.FragmentSpreads(set) {
		if spread == nil {
			continue
		}
		name := ""
		if spread.Name != nil {
			name = spread.Name.Value
		}
		if collected[name] {
			continue
		}
		collected[name] = true
		if fragment := ctx.Fragment(name); fragment != nil {
			fragments = append(fragments, fragment)
		}
	}
	return fragments
}

// markUsedFragments adds to names, which is empty, the fragments that any of
// operations reaches. It visits each fragment once.
func (ctx *ValidationContext) markUsedFragments(operations []*ast.OperationDefinition, names map[string]bool) {
	if len(operations) == 1 {
		// The list is kept for the rules on variables, which need it too.
		for _, fragment := range ctx.RecursivelyReferencedFragments(operations[0]) {
			name := ""
			if fragment.Name != nil {
				name = fragment.Name.Value
			}
			names[name] = true
		}
		return
	}
	pending := make([]*ast.SelectionSet, 0, len(operations))
	for _, operation := range operations {
		pending = append(pending, operation.SelectionSet)
	}
	for len(pending) > 0 {
		set := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, fragment := range ctx.uncollectedFragments(set, names) {
			pending = append(pending, fragment.SelectionSet)
		}
	}
}

// severalOperations reports whether the document has more than one operation,
// each of which may visit the same fragments again.
func (ctx *ValidationContext) severalOperations() bool {
	if !ctx.operationsCounted && ctx.astDoc != nil {
		ctx.operationsCounted = true
		for _, definition := range ctx.astDoc.Definitions {
			if operation, ok := definition.(*ast.OperationDefinition); ok && operation != nil {
				ctx.operations++
			}
		}
	}
	return ctx.operations > 1
}

// visitFragments counts work that operation does again on fragments that other
// operations may reach too. It returns false past the limit, which it reports
// once.
func (ctx *ValidationContext) visitFragments(operation *ast.OperationDefinition, work int) bool {
	if !ctx.severalOperations() {
		return true
	}
	if ctx.tooManyVisits {
		return false
	}
	ctx.fragmentVisits += work
	if ctx.fragmentVisits <= maxFragmentVisits {
		return true
	}
	ctx.tooManyVisits = true
	err := newValidationError(fragmentVisitsMessage(), []ast.Node{operation})
	ctx.ReportError(err)
	return false
}

// variableFragment is a fragment that uses a variable or leads to one that does.
type variableFragment struct {
	// spreads are the fragments of that kind that it spreads, each once and in
	// order.
	spreads []*ast.FragmentDefinition
	// work is what a visit counts toward the limit: the fragment, its spreads
	// and its uses of variables, with their names, which the rules look up.
	work int
}

// fragmentsToVariables returns the fragments that use a variable or lead to
// one that does.
func (ctx *ValidationContext) fragmentsToVariables() map[*ast.FragmentDefinition]variableFragment {
	if ctx.toVariables != nil {
		return ctx.toVariables
	}
	// The index of the fragments is made by the first lookup.
	ctx.Fragment("")
	spreads := make(map[*ast.FragmentDefinition][]*ast.FragmentDefinition, len(ctx.fragments))
	spreadBy := make(map[*ast.FragmentDefinition][]*ast.FragmentDefinition, len(ctx.fragments))
	leads := map[*ast.FragmentDefinition]bool{}
	var pending []*ast.FragmentDefinition
	for _, fragment := range ctx.fragments {
		if fragment == nil {
			continue
		}
		spreads[fragment] = ctx.uncollectedFragments(fragment.SelectionSet, map[string]bool{})
		for _, spread := range spreads[fragment] {
			spreadBy[spread] = append(spreadBy[spread], fragment)
		}
		if len(ctx.VariableUsages(fragment)) > 0 {
			leads[fragment] = true
			pending = append(pending, fragment)
		}
	}
	for len(pending) > 0 {
		fragment := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, parent := range spreadBy[fragment] {
			if !leads[parent] {
				leads[parent] = true
				pending = append(pending, parent)
			}
		}
	}
	ctx.toVariables = make(map[*ast.FragmentDefinition]variableFragment, len(leads))
	for fragment := range leads {
		children := slices.DeleteFunc(spreads[fragment], func(spread *ast.FragmentDefinition) bool { return !leads[spread] })
		uses, letters := ctx.VariableUsages(fragment), 0
		for _, use := range uses {
			if use != nil && use.Node != nil && use.Node.Name != nil {
				letters += len(use.Node.Name.Value)
			}
		}
		ctx.toVariables[fragment] = variableFragment{children, 1 + len(children) + len(uses) + letters/100}
	}
	return ctx.toVariables
}
func (ctx *ValidationContext) VariableUsages(node HasSelectionSet) []*VariableUsage {
	if usages, ok := ctx.variableUsages[node]; ok && usages != nil {
		return usages
	}
	usages := []*VariableUsage{}
	typeInfo := NewTypeInfo(&TypeInfoConfig{
		Schema: ctx.schema,
	})

	// This visit reads no ancestors, so they are shared rather than copied.
	opts := visitor.VisitWithTypeInfo(typeInfo, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.VariableDefinition: {
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					return visitor.ActionSkip, nil
				},
			},
			kinds.Variable: {
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					if node, ok := p.Node.(*ast.Variable); ok && node != nil {
						usages = append(usages, &VariableUsage{
							Node: node,
							Type: typeInfo.InputType(),
						})
					}
					return visitor.ActionNoChange, nil
				},
			},
		},
	})
	visitshare.Share(opts)
	defer visitshare.Unshare(opts)
	visitor.Visit(node, opts, nil)

	ctx.variableUsages[node] = usages
	return usages
}

// RecursiveVariableUsages returns the variables that operation uses, those of
// the fragments it reaches included. In a document of several operations it
// counts toward a fixed limit of 1,000,000 visits: past the limit it reports
// an error, which makes the document invalid, and returns only what operation
// itself uses.
func (ctx *ValidationContext) RecursiveVariableUsages(operation *ast.OperationDefinition) []*VariableUsage {
	usages, ok := ctx.variableUsagesOf(operation)
	if !ok {
		return ctx.VariableUsages(operation)
	}
	return usages
}

// variableUsagesOf is RecursiveVariableUsages. ok is false past
// maxFragmentVisits.
func (ctx *ValidationContext) variableUsagesOf(operation *ast.OperationDefinition) (usages []*VariableUsage, ok bool) {
	if usages, ok := ctx.recursiveVariableUsages[operation]; ok && usages != nil {
		return usages, true
	}
	if ctx.tooManyVisits {
		return nil, false
	}
	usages = ctx.VariableUsages(operation)
	if !ctx.severalOperations() {
		for _, fragment := range ctx.RecursivelyReferencedFragments(operation) {
			usages = append(usages, ctx.VariableUsages(fragment)...)
		}
		ctx.recursiveVariableUsages[operation] = usages
		return usages, true
	}

	// Fragments that lead to no variable are left out, which does not change
	// the order of the others.
	toVariables := ctx.fragmentsToVariables()
	collected := map[*ast.FragmentDefinition]bool{}
	pending := [][]*ast.FragmentDefinition{ctx.uncollectedFragments(operation.SelectionSet, map[string]bool{})}
	for len(pending) > 0 {
		fragments := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, fragment := range fragments {
			visit, leads := toVariables[fragment]
			if !leads || collected[fragment] {
				continue
			}
			collected[fragment] = true
			if !ctx.visitFragments(operation, visit.work) {
				return nil, false
			}
			usages = append(usages, ctx.VariableUsages(fragment)...)
			pending = append(pending, visit.spreads)
		}
	}
	ctx.recursiveVariableUsages[operation] = usages
	return usages, true
}
func (ctx *ValidationContext) Type() Output {
	return ctx.typeInfo.Type()
}
func (ctx *ValidationContext) ParentType() Composite {
	return ctx.typeInfo.ParentType()
}
func (ctx *ValidationContext) InputType() Input {
	return ctx.typeInfo.InputType()
}
func (ctx *ValidationContext) FieldDef() *FieldDefinition {
	return ctx.typeInfo.FieldDef()
}
func (ctx *ValidationContext) Directive() *Directive {
	return ctx.typeInfo.Directive()
}
func (ctx *ValidationContext) Argument() *Argument {
	return ctx.typeInfo.Argument()
}

// ancestorsCopy holds one copy of the ancestors of the node being visited,
// made when a rule that copies them first needs it and shared by the others,
// as the visitor shares one copy among the rules it runs in parallel.
type ancestorsCopy struct {
	nodes []ast.Node
	made  bool
}

func (a *ancestorsCopy) reset() {
	a.nodes, a.made = nil, false
}

func (a *ancestorsCopy) of(stack []ast.Node) []ast.Node {
	if !a.made {
		a.nodes, a.made = append([]ast.Node{}, stack...), true
	}
	return a.nodes
}

// copyingAncestors returns visitor options that call the visit functions of
// opts, looked up at each node as the visitor does, so that a rule may change
// its options during the walk, with a copy of VisitFuncParams.Ancestors
// instead of the visitor's stack.
func copyingAncestors(opts *visitor.VisitorOptions, ancestors *ancestorsCopy) *visitor.VisitorOptions {
	visit := func(isLeaving bool) visitor.VisitFunc {
		return func(p visitor.VisitFuncParams) (string, interface{}) {
			var kind string
			switch node := p.Node.(type) {
			case map[string]interface{}:
				kind, _ = node["Kind"].(string)
			case ast.Node:
				kind = node.GetKind()
			}
			fn := visitor.GetVisitFn(opts, kind, isLeaving)
			if fn == nil {
				return visitor.ActionNoChange, nil
			}
			p.Ancestors = ancestors.of(p.Ancestors)
			return fn(p)
		}
	}
	return &visitor.VisitorOptions{Enter: visit(false), Leave: visit(true)}
}
