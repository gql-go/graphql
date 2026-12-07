package graphql_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
)

func TestConcurrentResolver_FunctionReturningFunction(t *testing.T) {
	nested := func(depth int, value interface{}) func() (interface{}, error) {
		fn := func() (interface{}, error) { return value, nil }
		for i := 1; i < depth; i++ {
			inner := fn
			fn = func() (interface{}, error) { return inner, nil }
		}
		return fn
	}
	item := graphql.NewObject(graphql.ObjectConfig{
		Name: "Item",
		Fields: graphql.Fields{
			"name": &graphql.Field{
				Type: graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, "child"), nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"two": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, "inner"), nil
				}},
				"three": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(3, 3), nil
				}},
				"item": &graphql.Field{Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, struct{}{}), nil
				}},
				"list": &graphql.Field{Type: graphql.NewList(graphql.String), Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, []interface{}{"a", "b"}), nil
				}},
				"failing": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) {
						return func() (interface{}, error) { return nil, errors.New("inner failed") }, nil
					}, nil
				}},
				"wrongInner": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) {
						return func() string { return "x" }, nil
					}, nil
				}},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, mutation := range []bool{false, true} {
		query := `{ two three item { name } list failing wrongInner }`
		s := schema
		if mutation {
			// Mutations complete thunks depth-first; the same schema as the
			// mutation root covers that path.
			s, err = graphql.NewSchema(graphql.SchemaConfig{Query: schema.QueryType(), Mutation: schema.QueryType()})
			if err != nil {
				t.Fatal(err)
			}
			query = "mutation " + query
		}
		result := graphql.Do(graphql.Params{Schema: s, RequestString: query})
		want := map[string]interface{}{
			"two":        "inner",
			"three":      3,
			"item":       map[string]interface{}{"name": "child"},
			"list":       []interface{}{"a", "b"},
			"failing":    nil,
			"wrongInner": nil,
		}
		if !reflect.DeepEqual(result.Data, want) {
			t.Errorf("mutation=%v: data = %#v, want %#v", mutation, result.Data, want)
		}
		if _, err := json.Marshal(result); err != nil {
			t.Errorf("mutation=%v: result does not encode: %v", mutation, err)
		}
		messages := map[string]bool{}
		for _, e := range result.Errors {
			messages[e.Message] = true
		}
		if len(result.Errors) != 2 || !messages["inner failed"] ||
			!messages["Error resolving func. Expected `func() (interface{}, error)` signature"] {
			t.Errorf("mutation=%v: errors = %v, want inner failed and the signature error", mutation, result.Errors)
		}
	}
}
