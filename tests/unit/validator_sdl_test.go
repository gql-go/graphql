package unit_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

func TestValidateSDLCustomRule(t *testing.T) {
	document, err := parser.ParseSDL(parser.ParseParams{Source: `type Query { x: Int @deprecated }`})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	rule := func(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Directive: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
					called = true
					if context.Directive() != nil || context.InputType() != nil {
						t.Error("SDL rule received executable type information")
					}
					return visitor.ActionNoChange, nil
				}},
			},
		}}
	}
	if result := graphql.ValidateSDL(nil, document, []graphql.ValidationRuleFn{rule}); !result.IsValid || !called {
		t.Fatalf("custom rule was not applied: %+v", result)
	}
}
