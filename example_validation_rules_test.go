package graphql_test

import (
	"fmt"

	"github.com/gql-go/graphql"
)

// limitRules are added to graphql.SpecifiedRules. They are defined once, so that a
// PlanCache can reuse what it validated with them.
var limitRules = []graphql.ValidationRuleFn{graphql.MaxDepthRule(3), graphql.NoSchemaIntrospectionRule}

func ExampleParams_validationRules() {
	var person *graphql.Object
	person = graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"name":   &graphql.Field{Type: graphql.String},
				"friend": &graphql.Field{Type: person},
			}
		}),
	})
	schema, _ := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"me": &graphql.Field{
				Type: person,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "Ged"}, nil
				},
			}},
		}),
	})
	for _, query := range []string{
		`{ me { name } }`,
		`{ me { friend { friend { name } } } }`,
		`{ __schema { queryType { name } } }`,
	} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationRules: limitRules})
		if len(result.Errors) == 0 {
			fmt.Println(result.Data)
		}
		for _, err := range result.Errors {
			fmt.Println(err.Message)
		}
	}
	// Output:
	// map[me:map[name:Ged]]
	// Operation is nested more than 3 levels deep.
	// GraphQL introspection has been disabled, but the requested query contained the field "__schema".
	// GraphQL introspection has been disabled, but the requested query contained the field "queryType".
}
