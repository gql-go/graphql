package graphql

import "github.com/gql-go/graphql/language/visitor"

// ruleState is what the visit functions of a rule work with while they
// validate one document.
type ruleState struct {
	context *ValidationContext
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
