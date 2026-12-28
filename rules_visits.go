package graphql

import (
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/visitor"
)

// ruleState is what the visit functions of a rule work with while they
// validate one document. Each field but context belongs to one rule, so that
// one ruleState serves a set of rules in which none appears twice.
type ruleState struct {
	context *ValidationContext

	// LoneAnonymousOperationRule.
	operationCount int

	// NoFragmentCyclesRule: the fragments visited, so that each is visited
	// once and a cycle is reported once, the spreads that lead to the
	// current one, to name them in the error, and the index there of the
	// spreads of each fragment in that path.
	visitedFragments map[string]bool
	spreadPath       []*ast.FragmentSpread
	spreadIndexes    map[string]int
	cycleSpreads     int

	// NoUndefinedVariablesRule, for the current operation.
	definedVariables map[string]bool

	// NoUnusedFragmentsRule.
	fragmentDefinitions  []*ast.FragmentDefinition
	operationDefinitions []*ast.OperationDefinition

	// NoUnusedVariablesRule, for the current operation.
	variableDefinitions []*ast.VariableDefinition

	// UniqueArgumentNamesRule, for the current field or directive.
	argumentNames map[string]*ast.Name

	// UniqueFragmentNamesRule.
	fragmentNames map[string]*ast.Name

	// UniqueInputFieldNamesRule, for the current input object and for those
	// around it.
	inputFieldNames      map[string]*ast.Name
	outerInputFieldNames []map[string]*ast.Name

	// UniqueOperationNamesRule.
	operationNames map[string]ast.Node

	// UniqueVariableNamesRule, for the current operation.
	variableNames map[string]*ast.Name

	// VariablesInAllowedPositionRule, for the current operation.
	variableDefinitionsByName map[string]*definedVariable

	// OverlappingFieldsCanBeMergedRule.
	overlappingFields overlappingFields

	// SingleFieldSubscriptionsRule: the summaries of the fragments are kept
	// for the whole document, so that operations spreading the same fragments
	// do not walk them again.
	rootFields *rootFieldSummaries

	// UniqueDirectivesPerLocationRule.
	directiveLocations directiveLocations

	// MaxIntrospectionDepthRule.
	introspection *fragmentMeasure
}

// setName sets names[name] and makes the map if there is none: most documents
// have nothing for most rules to remember.
func setName[V any](names *map[string]V, name string, value V) {
	if *names == nil {
		*names = map[string]V{}
	}
	(*names)[name] = value
}

// ruleVisitFunc is a visitor.VisitFunc that receives the state of its rule
// instead of closing over it, so that one function serves every document.
type ruleVisitFunc func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{})

// ruleVisit holds the functions of a rule for a kind of node, as
// visitor.NamedVisitFuncs does.
type ruleVisit struct {
	Kind, Leave, Enter ruleVisitFunc
}

// ruleVisits holds the functions of a rule by kind of node.
type ruleVisits map[string]ruleVisit

// instance returns the rule for one document, as a ValidationRuleFn does.
func (v ruleVisits) instance(context *ValidationContext) *ValidationRuleInstance {
	rule := &ruleState{context: context}
	bind := func(fn ruleVisitFunc) visitor.VisitFunc {
		if fn == nil {
			return nil
		}
		return func(p visitor.VisitFuncParams) (string, interface{}) { return fn(rule, p) }
	}
	kindFuncs := make(map[string]visitor.NamedVisitFuncs, len(v))
	for kind, visit := range v {
		kindFuncs[kind] = visitor.NamedVisitFuncs{Kind: bind(visit.Kind), Leave: bind(visit.Leave), Enter: bind(visit.Enter)}
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{KindFuncMap: kindFuncs}}
}
