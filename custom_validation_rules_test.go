package graphql_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// rejectEverything is a custom rule from outside the package: it reports an
// error on every operation, so a test can tell whether Do ran it.
func rejectEverything(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
	return &graphql.ValidationRuleInstance{
		VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.OperationDefinition: {
					Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
						context.ReportError(gqlerrors.NewFormattedError("the custom rule said no"))
						return visitor.ActionSkip, nil
					},
				},
			},
		},
	}
}

func customRuleSchema(t *testing.T) graphql.Schema {
	t.Helper()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"hello": &graphql.Field{
					Type: graphql.String,
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return "world", nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	return schema
}

func TestDoRunsCustomValidationRules(t *testing.T) {
	schema := customRuleSchema(t)
	params := graphql.Params{
		Schema:          schema,
		RequestString:   "{ hello }",
		ValidationRules: []graphql.ValidationRuleFn{rejectEverything},
	}
	result := graphql.Do(params)
	if len(result.Errors) != 1 {
		t.Fatalf("Do ran %d custom rules errors, want 1: %v", len(result.Errors), result.Errors)
	}
	if !strings.Contains(result.Errors[0].Message, "the custom rule said no") {
		t.Fatalf("error = %q, want the custom rule's message", result.Errors[0].Message)
	}
}

func TestDoWithoutCustomRulesValidatesAsBefore(t *testing.T) {
	schema := customRuleSchema(t)
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ hello }"})
	if len(result.Errors) != 0 {
		t.Fatalf("errors = %v, want none", result.Errors)
	}
	if data, ok := result.Data.(map[string]interface{}); !ok || data["hello"] != "world" {
		t.Fatalf("data = %v, want hello=world", result.Data)
	}
}
