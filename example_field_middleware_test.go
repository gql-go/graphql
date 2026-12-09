package graphql_test

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gql-go/graphql"
)

type exampleRoleKey struct{}

// exampleAuthorize returns a middleware that checks every field of roots,
// known by identity, which must be public or name a role in its Metadata.
func exampleAuthorize(roots ...*graphql.Object) graphql.FieldMiddleware {
	return func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if !slices.Contains(roots, parent) {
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
}

// Authorization that fails closed: every root field is checked, and a field
// neither public nor given a role makes the schema fail to build.
func ExampleFieldMiddleware() {
	hello := func(graphql.ResolveParams) (interface{}, error) { return "hello", nil }
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"greeting": {Type: graphql.String, Resolve: hello, Metadata: graphql.NewMetadata(map[string]interface{}{"public": true})},
		"report":   {Type: graphql.String, Resolve: hello, Metadata: graphql.NewMetadata(map[string]interface{}{"role": "admin"})},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:           query,
		FieldMiddleware: []graphql.FieldMiddleware{exampleAuthorize(query)},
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
