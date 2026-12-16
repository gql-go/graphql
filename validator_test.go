package graphql

import (
	"testing"

	"github.com/gql-go/graphql/language/visitor"
)

func TestRuleVisitors_FixesTheFunctionsOfTheLibrarysRulesOnly(t *testing.T) {
	sharing := &visitor.VisitorOptions{ShareAncestors: true}
	copying := &visitor.VisitorOptions{}
	instance := func(opts *visitor.VisitorOptions) ValidationRuleFn {
		return func(*ValidationContext) *ValidationRuleInstance {
			return &ValidationRuleInstance{VisitorOpts: opts}
		}
	}
	rules := append(append([]ValidationRuleFn{}, SpecifiedRules...), instance(sharing), instance(copying), instance(nil))

	context := NewValidationContext(nil, nil, nil)
	visitors := ruleVisitors(rules, context, &ancestorsCopy{})

	if len(visitors) != len(rules) {
		t.Fatalf("%d visitors for %d rules", len(visitors), len(rules))
	}
	for i := range SpecifiedRules {
		if visitors[i] == nil || !visitors[i].FixedVisitFuncs {
			t.Errorf("specified rule %d: its functions are looked up at every node", i)
		}
	}
	rest := visitors[len(SpecifiedRules):]
	if rest[0] != sharing || sharing.FixedVisitFuncs {
		t.Errorf("a rule that shares the ancestors: options replaced or changed")
	}
	// A rule that gets a copy of the ancestors is visited through other
	// options, and its own are left as they are.
	if rest[1] == copying || rest[1].FixedVisitFuncs || copying.FixedVisitFuncs {
		t.Errorf("a rule that copies the ancestors: options kept or changed")
	}
	if rest[2] != nil {
		t.Errorf("a rule without options: got %v", rest[2])
	}
}
