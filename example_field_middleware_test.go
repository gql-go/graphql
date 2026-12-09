package graphql_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/gql-go/graphql"
)

type exampleRoleKey struct{}

// Authorization that fails closed: every root field is checked, and must be
// public or name a role in its Metadata, or the schema fails to build.
func ExampleFieldMiddleware() {
	authorize := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if parent.Name() != "Query" {
			return next, nil
		}
		if public, _ := graphql.MetadataValue[bool](field.Metadata, "public"); public {
			return next, nil
		}
		role, ok := graphql.MetadataValue[string](field.Metadata, "role")
		if !ok {
			return nil, errors.New("no role and not public")
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			if p.Context.Value(exampleRoleKey{}) != role {
				return nil, errors.New("forbidden")
			}
			return next(p)
		}, nil
	}
	hello := func(graphql.ResolveParams) (interface{}, error) { return "hello", nil }
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"greeting": {Type: graphql.String, Resolve: hello, Metadata: graphql.NewMetadata(map[string]interface{}{"public": true})},
			"report":   {Type: graphql.String, Resolve: hello, Metadata: graphql.NewMetadata(map[string]interface{}{"role": "admin"})},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{authorize},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, role := range []string{"admin", "guest"} {
		result := graphql.Do(graphql.Params{
			Schema:        schema,
			RequestString: `{ greeting report }`,
			Context:       context.WithValue(context.Background(), exampleRoleKey{}, role),
		})
		fmt.Println(role, result.Data, len(result.Errors))
	}
	// Output:
	// admin map[greeting:hello report:hello] 0
	// guest map[greeting:hello report:<nil>] 1
}
