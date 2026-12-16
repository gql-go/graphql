package graphql

import (
	"reflect"

	"github.com/gql-go/graphql/gqlerrors"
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

// withSpecifiedRules returns SpecifiedRules followed by rules, or nil, which
// stands for SpecifiedRules, when there are none.
func withSpecifiedRules(rules []ValidationRuleFn) []ValidationRuleFn {
	if len(rules) == 0 {
		return nil
	}
	return append(append(make([]ValidationRuleFn, 0, len(SpecifiedRules)+len(rules)), SpecifiedRules...), rules...)
}

func ValidateDocument(schema *Schema, astDoc *ast.Document, rules []ValidationRuleFn) (vr ValidationResult) {
	return validateDocument(schema, astDoc, rules, ValidationOptions{})
}

func validateDocument(schema *Schema, astDoc *ast.Document, rules []ValidationRuleFn, options ValidationOptions) (vr ValidationResult) {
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
	vr.Errors = visitUsingRules(schema, typeInfo, astDoc, rules, options)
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
	return visitUsingRules(schema, typeInfo, astDoc, rules, ValidationOptions{})
}

// libraryRules holds the code pointers of the rules SpecifiedRules starts
// with and of the limit rules, so that onlyLibraryRules can tell them from
// rules an application added to or replaced in the exported slice. The limit
// rules are closures, which share the code pointer of their function literal.
var libraryRules = rulePointers(append(append([]ValidationRuleFn{}, SpecifiedRules...),
	MaxDepthRule(1), MaxAliasesRule(1), NoSchemaIntrospectionRule))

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

// ruleVisitors returns the options of an instance of each rule, as the visit
// of the document uses them.
func ruleVisitors(rules []ValidationRuleFn, context *ValidationContext, ancestors *ancestorsCopy) []*visitor.VisitorOptions {
	visitors := []*visitor.VisitorOptions{}
	for _, rule := range rules {
		instance := rule(context)
		opts := instance.VisitorOpts
		// The library's rules read the ancestors only during their visit
		// functions, and so do rules that set ShareAncestors; any other rule,
		// including one an application put in SpecifiedRules, gets its own
		// copy, at the nodes it visits only.
		library := onlyLibraryRules([]ValidationRuleFn{rule})
		if opts != nil && !opts.ShareAncestors && !library {
			opts = copyingAncestors(opts, ancestors)
		}
		// The library's rules do not change their options during the visit.
		if opts != nil && library {
			opts.FixedVisitFuncs = true
		}
		visitors = append(visitors, opts)
	}
	return visitors
}

func visitUsingRules(schema *Schema, typeInfo *TypeInfo, astDoc *ast.Document, rules []ValidationRuleFn, options ValidationOptions) []gqlerrors.FormattedError {
	context := NewValidationContext(schema, astDoc, typeInfo)
	context.options = options
	ancestors := &ancestorsCopy{}
	visitors := ruleVisitors(rules, context, ancestors)

	// Visit the whole document with each instance of all provided rules. The
	// visitor's stack of ancestors is shared, so that a copy of it, which
	// costs the depth of the node, is made only for the rules above.
	opts := visitor.VisitWithTypeInfo(typeInfo, visitor.VisitInParallel(visitors...))
	opts.ShareAncestors = true
	// Past ValidationOptions.MaxErrors the visit stops.
	enter, leave := opts.Enter, opts.Leave
	opts.Enter = func(p visitor.VisitFuncParams) (string, interface{}) {
		if context.aborted {
			return visitor.ActionBreak, nil
		}
		ancestors.reset()
		return enter(p)
	}
	opts.Leave = func(p visitor.VisitFuncParams) (string, interface{}) {
		if context.aborted {
			return visitor.ActionBreak, nil
		}
		ancestors.reset()
		return leave(p)
	}
	visitor.Visit(astDoc, opts, nil)
	return context.Errors()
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

	// hasLocationDefault is whether the argument or input field where the
	// variable is used has a default value.
	hasLocationDefault bool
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
	options                        ValidationOptions
	aborted                        bool

	// valueIDs and printedIDs number the argument values that the rule on
	// overlapping fields compares, each printed once.
	valueIDs   map[ast.Value]int
	printedIDs map[interface{}]int

	// argumentsCompared counts the argument names sameArguments examines,
	// for the test that its cost grows linearly.
	argumentsCompared int
}

func NewValidationContext(schema *Schema, astDoc *ast.Document, typeInfo *TypeInfo) *ValidationContext {
	return &ValidationContext{
		schema:                         schema,
		astDoc:                         astDoc,
		typeInfo:                       typeInfo,
		fragments:                      map[string]*ast.FragmentDefinition{},
		variableUsages:                 map[HasSelectionSet][]*VariableUsage{},
		recursiveVariableUsages:        map[*ast.OperationDefinition][]*VariableUsage{},
		recursivelyReferencedFragments: map[*ast.OperationDefinition][]*ast.FragmentDefinition{},
		fragmentSpreads:                map[*ast.SelectionSet][]*ast.FragmentSpread{},
	}
}

func (ctx *ValidationContext) ReportError(err error) {
	if ctx.aborted {
		return
	}
	if limit := ctx.options.maxErrors(); limit >= 0 && len(ctx.errors) >= limit {
		ctx.aborted = true
		ctx.errors = append(ctx.errors, gqlerrors.FormatError(tooManyErrorsError{}))
		return
	}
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
	if len(ctx.fragments) == 0 {
		if ctx.Document() == nil {
			return nil
		}
		defs := ctx.Document().Definitions
		fragments := map[string]*ast.FragmentDefinition{}
		for _, def := range defs {
			if def, ok := def.(*ast.FragmentDefinition); ok {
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
		if set.Selections != nil {
			for _, selection := range set.Selections {
				switch selection := selection.(type) {
				case *ast.FragmentSpread:
					spreads = append(spreads, selection)
				case *ast.Field:
					if selection.SelectionSet != nil {
						setsToVisit = append(setsToVisit, selection.SelectionSet)
					}
				case *ast.InlineFragment:
					if selection.SelectionSet != nil {
						setsToVisit = append(setsToVisit, selection.SelectionSet)
					}
				}
			}
		}
		ctx.fragmentSpreads[node] = spreads
	}
	return spreads
}

func (ctx *ValidationContext) RecursivelyReferencedFragments(operation *ast.OperationDefinition) []*ast.FragmentDefinition {
	if fragments, ok := ctx.recursivelyReferencedFragments[operation]; ok && fragments != nil {
		return fragments
	}

	fragments := []*ast.FragmentDefinition{}
	collectedNames := map[string]bool{}
	nodesToVisit := []*ast.SelectionSet{operation.SelectionSet}

	for {
		if len(nodesToVisit) == 0 {
			break
		}

		var node *ast.SelectionSet

		node, nodesToVisit = nodesToVisit[len(nodesToVisit)-1], nodesToVisit[:len(nodesToVisit)-1]
		spreads := ctx.FragmentSpreads(node)
		for _, spread := range spreads {
			fragName := ""
			if spread.Name != nil {
				fragName = spread.Name.Value
			}
			if res, ok := collectedNames[fragName]; !ok || !res {
				collectedNames[fragName] = true
				fragment := ctx.Fragment(fragName)
				if fragment != nil {
					fragments = append(fragments, fragment)
					nodesToVisit = append(nodesToVisit, fragment.SelectionSet)
				}
			}

		}
	}

	ctx.recursivelyReferencedFragments[operation] = fragments
	return fragments
}
func (ctx *ValidationContext) VariableUsages(node HasSelectionSet) []*VariableUsage {
	if usages, ok := ctx.variableUsages[node]; ok && usages != nil {
		return usages
	}
	usages := []*VariableUsage{}
	typeInfo := NewTypeInfo(&TypeInfoConfig{
		Schema: ctx.schema,
	})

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
							Node:               node,
							Type:               typeInfo.InputType(),
							hasLocationDefault: typeInfo.hasDefaultValue(),
						})
					}
					return visitor.ActionNoChange, nil
				},
			},
		},
	})
	// These visit functions do not read the ancestors.
	opts.ShareAncestors = true
	visitor.Visit(node, opts, nil)

	ctx.variableUsages[node] = usages
	return usages
}
func (ctx *ValidationContext) RecursiveVariableUsages(operation *ast.OperationDefinition) []*VariableUsage {
	if usages, ok := ctx.recursiveVariableUsages[operation]; ok && usages != nil {
		return usages
	}
	usages := ctx.VariableUsages(operation)

	fragments := ctx.RecursivelyReferencedFragments(operation)
	for _, fragment := range fragments {
		fragmentUsages := ctx.VariableUsages(fragment)
		usages = append(usages, fragmentUsages...)
	}

	ctx.recursiveVariableUsages[operation] = usages
	return usages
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
