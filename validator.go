package graphql

import (
	"reflect"
	"slices"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/internal/errkind"
	"github.com/gql-go/graphql/internal/errlimit"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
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
		vr.Errors = append(vr.Errors, formatKind(gqlerrors.NewFormattedError("Must provide schema"), gqlerrors.KindValidation))
		return vr
	}
	if astDoc == nil {
		vr.Errors = append(vr.Errors, formatKind(gqlerrors.NewFormattedError("Must provide document"), gqlerrors.KindValidation))
		return vr
	}

	errs, ok := walkDocument(schema, astDoc, rules, options)
	if !ok {
		typeInfo := NewTypeInfo(&TypeInfoConfig{
			Schema: schema,
		})
		errs = visitUsingRules(schema, typeInfo, astDoc, rules, options)
	}
	vr.Errors = errs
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
// with and of the optional rules, so that onlyLibraryRules can tell them from
// rules an application added to or replaced in the exported slice. The limit
// rules are closures, which share the code pointer of their function literal.
var libraryRules = rulePointers(append(append(append([]ValidationRuleFn{}, SpecifiedRules...), SpecifiedSDLRules...),
	MaxDepthRule(1), MaxAliasesRule(1), NoSchemaIntrospectionRule, NoDeprecatedRule))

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
		reported := len(context.errors)
		instance := rule(context)
		opts := instance.VisitorOpts
		// The library's rules read the ancestors only during their visit
		// functions, and so do rules that set ShareAncestors; any other rule,
		// including one an application put in SpecifiedRules, gets its own
		// copy, at the nodes it visits only.
		library := onlyLibraryRules([]ValidationRuleFn{rule})
		if opts != nil && !library && (!opts.ShareAncestors || instance.Name != "") {
			opts = applicationRule(opts, context, instance.Name, ancestors)
		}
		// The library's rules do not change their options during the visit.
		if opts != nil && library {
			opts.FixedVisitFuncs = true
		}
		if instance.Name != "" {
			nameErrors(context, reported, instance.Name)
		}
		visitors = append(visitors, opts)
	}
	return visitors
}

func visitUsingRules(schema *Schema, typeInfo *TypeInfo, astDoc *ast.Document, rules []ValidationRuleFn, options ValidationOptions) []gqlerrors.FormattedError {
	contextTypeInfo := typeInfo
	if contextTypeInfo == nil {
		contextTypeInfo = NewTypeInfo(&TypeInfoConfig{Schema: schema})
	}
	context := NewValidationContext(schema, astDoc, contextTypeInfo)
	context.options = options
	context.sdl = typeInfo == nil
	ancestors := &ancestorsCopy{}
	visitors := ruleVisitors(rules, context, ancestors)

	// Visit the whole document with each instance of all provided rules. The
	// visitor's stack of ancestors is shared, so that a copy of it, which
	// costs the depth of the node, is made only for the rules above.
	opts := visitor.VisitInParallel(visitors...)
	if typeInfo != nil {
		opts = visitor.VisitWithTypeInfo(typeInfo, opts)
	}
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

	// parentObject is the input object whose field the variable is the
	// value of, or nil.
	parentObject *InputObject
}

type ValidationContext struct {
	sdl                            bool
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

	// rule is the name of the application's rule being visited, if it has one.
	rule string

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
		variableUsages:                 map[HasSelectionSet][]*VariableUsage{},
		recursiveVariableUsages:        map[*ast.OperationDefinition][]*VariableUsage{},
		recursivelyReferencedFragments: map[*ast.OperationDefinition][]*ast.FragmentDefinition{},
		fragmentSpreads:                map[*ast.SelectionSet][]*ast.FragmentSpread{},
	}
}

func (ctx *ValidationContext) ReportError(err error) {
	ctx.report(ctx.rule, err)
}

// report is ReportError for the rule with the given name.
func (ctx *ValidationContext) report(rule string, err error) {
	if ctx.aborted {
		return
	}
	if limit := ctx.options.maxErrors(); limit >= 0 && len(ctx.errors) >= limit {
		ctx.aborted = true
		ctx.errors = append(ctx.errors, formatKind(tooManyErrorsError{}, gqlerrors.KindValidation))
		return
	}
	formattedErr := gqlerrors.FormatError(err)
	errkind.Set(&formattedErr, int(gqlerrors.KindValidation), rule)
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
// counts toward ValidationOptions.MaxFragmentVisits: past the limit it reports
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
		if !first && (ctx.tooManyVisits || !ctx.visitFragments(ctx.rule, operation, spreadsWork(spreads))) {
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
// once, for rule.
func (ctx *ValidationContext) visitFragments(rule string, operation *ast.OperationDefinition, work int) bool {
	limit := ctx.options.maxFragmentVisits()
	if limit < 0 || !ctx.severalOperations() {
		return true
	}
	if ctx.tooManyVisits {
		return false
	}
	ctx.fragmentVisits += work
	if ctx.fragmentVisits <= limit {
		return true
	}
	ctx.tooManyVisits = true
	err := newValidationError(fragmentVisitsMessage(limit), []ast.Node{operation})
	errlimit.Tag(err, ErrMaxFragmentVisits)
	ctx.report(rule, err)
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
	usages, ok := collectVariableUsages(ctx.schema, node)
	if !ok {
		usages = visitVariableUsages(ctx.schema, node)
	}
	ctx.variableUsages[node] = usages
	return usages
}

// visitVariableUsages returns the variables used in node, each with the type
// and the default of the place where it is used, by visiting node.
func visitVariableUsages(schema *Schema, node HasSelectionSet) []*VariableUsage {
	usages := []*VariableUsage{}
	typeInfo := NewTypeInfo(&TypeInfoConfig{
		Schema: schema,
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
							parentObject:       typeInfo.parentInputObject(),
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
	return usages
}

// variableUsageCollector walks an operation or a fragment as the visitor
// does, without its generality: it enters and leaves in a TypeInfo the nodes
// that change it and records the variables it meets. unknown is set when it
// meets a node it cannot walk the way the visitor would, or a tree nested
// deeper than parser.DefaultMaxDepth, which its recursion does not follow so
// that it cannot exhaust the stack.
type variableUsageCollector struct {
	typeInfo *TypeInfo
	usages   []*VariableUsage
	unknown  bool
	depth    int
}

// enter counts one more level of nesting and reports whether the collector
// may go on. Every call is paired with a decrement of depth.
func (c *variableUsageCollector) enter() bool {
	c.depth++
	if c.depth > parser.DefaultMaxDepth {
		c.unknown = true
	}
	return !c.unknown
}

// collectVariableUsages returns what visitVariableUsages returns, found with
// a variableUsageCollector. ok is false when node, or a node inside it, is
// not one of the nodes of package ast with the kind of its type, for which
// only the visitor gives the answer.
func collectVariableUsages(schema *Schema, node HasSelectionSet) (usages []*VariableUsage, ok bool) {
	c := &variableUsageCollector{
		typeInfo: NewTypeInfo(&TypeInfoConfig{Schema: schema}),
		usages:   []*VariableUsage{},
	}
	switch node := node.(type) {
	case *ast.OperationDefinition:
		if node == nil || node.Kind != kinds.OperationDefinition {
			return nil, false
		}
		c.typeInfo.Enter(node)
		c.name(node.Name)
		c.variableDefinitions(node.VariableDefinitions)
		c.directives(node.Directives)
		c.selectionSet(node.SelectionSet)
	case *ast.FragmentDefinition:
		if node == nil || node.Kind != kinds.FragmentDefinition {
			return nil, false
		}
		c.typeInfo.Enter(node)
		c.name(node.Name)
		c.typeCondition(node.TypeCondition)
		c.directives(node.Directives)
		c.selectionSet(node.SelectionSet)
	default:
		return nil, false
	}
	return c.usages, !c.unknown
}

// name sets unknown for a name whose kind would make the visit treat it as
// another node, which TypeInfo would then leave.
func (c *variableUsageCollector) name(name *ast.Name) {
	if name != nil && name.Kind != kinds.Name && name.Kind != "" {
		c.unknown = true
	}
}

// typeCondition does for a type condition what name does for a name.
func (c *variableUsageCollector) typeCondition(named *ast.Named) {
	if named == nil || named.Kind == "" {
		return
	}
	if named.Kind != kinds.Named {
		c.unknown = true
		return
	}
	c.name(named.Name)
}

// variableDefinitions enters each definition and does not leave it, as the
// visit does, which skips the definitions.
func (c *variableUsageCollector) variableDefinitions(definitions []*ast.VariableDefinition) {
	for _, definition := range definitions {
		if definition == nil {
			continue
		}
		if definition.Kind != kinds.VariableDefinition {
			c.unknown = true
			return
		}
		c.typeInfo.Enter(definition)
	}
}

func (c *variableUsageCollector) directives(directives []*ast.Directive) {
	for _, directive := range directives {
		if directive == nil {
			continue
		}
		if directive.Kind != kinds.Directive {
			c.unknown = true
			return
		}
		c.typeInfo.Enter(directive)
		c.name(directive.Name)
		c.arguments(directive.Arguments)
		c.typeInfo.Leave(directive)
	}
}

func (c *variableUsageCollector) arguments(arguments []*ast.Argument) {
	for _, argument := range arguments {
		if argument == nil {
			continue
		}
		if argument.Kind != kinds.Argument {
			c.unknown = true
			return
		}
		c.typeInfo.Enter(argument)
		c.name(argument.Name)
		c.value(argument.Value)
		c.typeInfo.Leave(argument)
	}
}

func (c *variableUsageCollector) value(value ast.Value) {
	switch value := value.(type) {
	case nil:
	case *ast.Variable:
		if value == nil {
			return
		}
		if value.Kind != kinds.Variable {
			c.unknown = true
			return
		}
		c.name(value.Name)
		c.usages = append(c.usages, &VariableUsage{
			Node:               value,
			Type:               c.typeInfo.InputType(),
			hasLocationDefault: c.typeInfo.hasDefaultValue(),
			parentObject:       c.typeInfo.parentInputObject(),
		})
	case *ast.ListValue:
		if value == nil {
			return
		}
		if value.Kind != kinds.ListValue {
			c.unknown = true
			return
		}
		if c.enter() {
			c.typeInfo.Enter(value)
			for _, item := range value.Values {
				c.value(item)
			}
			c.typeInfo.Leave(value)
		}
		c.depth--
	case *ast.ObjectValue:
		if value == nil {
			return
		}
		if value.Kind != kinds.ObjectValue {
			c.unknown = true
			return
		}
		if c.enter() {
			c.objectFields(value.Fields)
		}
		c.depth--
	// A value without children: only a kind that is not its own could make
	// the visit treat it as another node.
	case *ast.IntValue:
		c.unknown = c.unknown || (value != nil && value.Kind != kinds.IntValue)
	case *ast.FloatValue:
		c.unknown = c.unknown || (value != nil && value.Kind != kinds.FloatValue)
	case *ast.StringValue:
		c.unknown = c.unknown || (value != nil && value.Kind != kinds.StringValue)
	case *ast.BooleanValue:
		c.unknown = c.unknown || (value != nil && value.Kind != kinds.BooleanValue)
	case *ast.EnumValue:
		c.unknown = c.unknown || (value != nil && value.Kind != kinds.EnumValue)
	case *ast.NullValue:
		c.unknown = c.unknown || (value != nil && value.Kind != kinds.NullValue)
	default:
		c.unknown = true
	}
}

func (c *variableUsageCollector) objectFields(fields []*ast.ObjectField) {
	for _, field := range fields {
		if field == nil {
			continue
		}
		if field.Kind != kinds.ObjectField {
			c.unknown = true
			return
		}
		c.typeInfo.Enter(field)
		c.name(field.Name)
		c.value(field.Value)
		c.typeInfo.Leave(field)
	}
}

func (c *variableUsageCollector) selectionSet(set *ast.SelectionSet) {
	if set == nil {
		return
	}
	if set.Kind != kinds.SelectionSet {
		c.unknown = true
		return
	}
	defer func() { c.depth-- }()
	if !c.enter() {
		return
	}
	c.typeInfo.Enter(set)
	for _, selection := range set.Selections {
		switch selection := selection.(type) {
		case nil:
		case *ast.Field:
			if selection == nil {
				continue
			}
			if selection.Kind != kinds.Field {
				c.unknown = true
				return
			}
			c.typeInfo.Enter(selection)
			c.name(selection.Alias)
			c.name(selection.Name)
			c.arguments(selection.Arguments)
			c.directives(selection.Directives)
			c.selectionSet(selection.SelectionSet)
			c.typeInfo.Leave(selection)
		case *ast.FragmentSpread:
			if selection == nil {
				continue
			}
			if selection.Kind != kinds.FragmentSpread {
				c.unknown = true
				return
			}
			c.name(selection.Name)
			c.directives(selection.Directives)
		case *ast.InlineFragment:
			if selection == nil {
				continue
			}
			if selection.Kind != kinds.InlineFragment {
				c.unknown = true
				return
			}
			c.typeInfo.Enter(selection)
			c.typeCondition(selection.TypeCondition)
			c.directives(selection.Directives)
			c.selectionSet(selection.SelectionSet)
			c.typeInfo.Leave(selection)
		default:
			c.unknown = true
			return
		}
	}
	c.typeInfo.Leave(set)
}

// RecursiveVariableUsages returns the variables that operation uses, those of
// the fragments it reaches included. In a document of several operations it
// counts toward ValidationOptions.MaxFragmentVisits: past the limit it reports
// an error, which makes the document invalid, and returns only what operation
// itself uses.
func (ctx *ValidationContext) RecursiveVariableUsages(operation *ast.OperationDefinition) []*VariableUsage {
	usages, ok := ctx.variableUsagesOf(ctx.rule, operation)
	if !ok {
		return ctx.VariableUsages(operation)
	}
	return usages
}

// variableUsagesOf is RecursiveVariableUsages for rule. ok is false past
// ValidationOptions.MaxFragmentVisits.
func (ctx *ValidationContext) variableUsagesOf(rule string, operation *ast.OperationDefinition) (usages []*VariableUsage, ok bool) {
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
			if !ctx.visitFragments(rule, operation, visit.work) {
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

// applicationRule returns visitor options that call the visit functions of
// opts, looked up at each node as the visitor does, so that a rule may change
// its options during the walk. The functions get a copy of
// VisitFuncParams.Ancestors instead of the visitor's stack, unless opts shares
// it, and context has the name of the rule while they run.
func applicationRule(opts *visitor.VisitorOptions, context *ValidationContext, name string, ancestors *ancestorsCopy) *visitor.VisitorOptions {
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
			if !opts.ShareAncestors {
				p.Ancestors = ancestors.of(p.Ancestors)
			}
			context.rule = name
			action, result := fn(p)
			context.rule = ""
			return action, result
		}
	}
	return &visitor.VisitorOptions{Enter: visit(false), Leave: visit(true)}
}

// nameErrors gives name to the errors of context after the first reported ones,
// which a rule of the application reported when it was created. The last one of
// a validation that has ended is its limit, of no rule.
func nameErrors(context *ValidationContext, reported int, name string) {
	errs := context.errors[reported:]
	if context.aborted && len(errs) > 0 {
		errs = errs[:len(errs)-1]
	}
	for i := range errs {
		errkind.Set(&errs[i], int(gqlerrors.KindValidation), name)
	}
}
