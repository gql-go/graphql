package graphql_test

import (
	"encoding/json"
	"testing"

	"github.com/gql-go/graphql"
)

// Results are the same whether resolvers return values or functions, at any
// depth, in queries and in mutations, and with no function at all.
func TestExecute_ThunksAtAnyDepth(t *testing.T) {
	maybeThunk := func(thunk bool, v interface{}) interface{} {
		if thunk {
			return func() (interface{}, error) { return v, nil }
		}
		return v
	}
	for _, thunk := range []bool{false, true} {
		item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
			"name": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return maybeThunk(thunk, p.Source.(string)), nil
			}},
		}})
		fields := graphql.Fields{
			"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []interface{}{"a", "b"}, nil
			}},
			"one": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return "x", nil
			}},
		}
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
			Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, request := range []string{`{ one items { name } }`, `mutation { one items { name } }`} {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: request})
			got, _ := json.Marshal(result)
			if want := `{"data":{"items":[{"name":"a"},{"name":"b"}],"one":"x"}}`; string(got) != want {
				t.Errorf("thunk %v, %s: %s", thunk, request, got)
			}
		}
	}
}

// A scalar whose values hold functions has them called, as before, whether
// or not a resolver of the operation returned one.
func TestExecute_ScalarWithFuncs(t *testing.T) {
	anything := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Anything",
		Serialize: func(v interface{}) interface{} { return v },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"j": {Type: anything, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return map[string]interface{}{"a": func() interface{} { return 1 }}, nil
		}},
		"list": {Type: anything, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return []interface{}{func() interface{} { return 2 }}, nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ j list }`})
	got, _ := json.Marshal(result)
	if want := `{"data":{"j":{"a":1},"list":[2]}}`; string(got) != want {
		t.Errorf("got %s", got)
	}
}

// A scalar that serializes to maps and lists gives its value whether or not
// they hold functions, at any depth.
func TestExecute_ScalarWithoutFuncs(t *testing.T) {
	anything := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Anything",
		Serialize: func(v interface{}) interface{} { return v },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"j": {Type: anything, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return map[string]interface{}{"a": []interface{}{1, map[string]interface{}{"b": "c"}}}, nil
		}},
		"deep": {Type: anything, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			var v interface{} = func() interface{} { return "end" }
			for range 3 {
				v = map[string]interface{}{"x": []interface{}{1, v}}
			}
			return v, nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ j }`})
	got, _ := json.Marshal(result)
	if want := `{"data":{"j":{"a":[1,{"b":"c"}]}}}`; string(got) != want {
		t.Errorf("got %s", got)
	}
	// A function deep in a value is found and called.
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ deep }`})
	got, _ = json.Marshal(result)
	if want := `{"data":{"deep":{"x":[1,{"x":[1,{"x":[1,"end"]}]}]}}}`; string(got) != want {
		t.Errorf("got %s", got)
	}
}
