package graphql_test

import (
	"fmt"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

func ExampleMaxDepthRule() {
	var person *graphql.Object
	person = graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"name":    &graphql.Field{Type: graphql.String},
				"friends": &graphql.Field{Type: graphql.NewList(person)},
			}
		}),
	})
	schema, _ := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"me": &graphql.Field{Type: person}},
		}),
	})

	// The specified rules, copied so that appending does not change them,
	// plus the limits.
	rules := append(append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...),
		graphql.MaxDepthRule(3),
		graphql.MaxAliasesRule(5),
		graphql.NoSchemaIntrospectionRule,
	)
	for _, query := range []string{
		`{ me { friends { name } } }`,
		`{ me { friends { friends { name } } } }`,
		`{ __schema { types { name } } }`,
	} {
		doc, _ := parser.Parse(parser.ParseParams{Source: query})
		result := graphql.ValidateDocument(&schema, doc, rules)
		fmt.Println(result.IsValid)
		for _, err := range result.Errors {
			fmt.Println(" ", err.Message)
		}
	}
	// Output:
	// true
	// false
	//   Operation is nested more than 3 levels deep.
	// false
	//   GraphQL introspection has been disabled, but the requested query contained the field "__schema".
	//   GraphQL introspection has been disabled, but the requested query contained the field "types".
}
