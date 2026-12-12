package graphql_test

import (
	"fmt"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// noIntrospection rejects the __schema and __type fields, so a client cannot
// list the schema. It is a rule an application adds to every request.
func noIntrospection(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
	return &graphql.ValidationRuleInstance{
		VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {
					Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
						if field, ok := p.Node.(*ast.Field); ok && len(field.Name.Value) > 1 && field.Name.Value[:2] == "__" {
							context.ReportError(gqlerrors.NewFormattedError("introspection is turned off"))
						}
						return visitor.ActionNoChange, nil
					},
				},
			},
		},
	}
}

func ExampleDo_customValidationRules() {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"hello": &graphql.Field{Type: graphql.String},
			},
		}),
	})
	if err != nil {
		panic(err)
	}

	result := graphql.Do(graphql.Params{
		Schema:          schema,
		RequestString:   "{ __schema { queryType { name } } }",
		ValidationRules: []graphql.ValidationRuleFn{noIntrospection},
	})
	fmt.Println(result.Errors[0].Message)
	// Output: introspection is turned off
}
