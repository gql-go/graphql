package graphql_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gql-go/graphql"
)

func TestJSONNumberScalarValues(t *testing.T) {
	if got := graphql.Int.Serialize(json.Number("42")); got != 42 {
		t.Errorf("Int.Serialize(json.Number) = %v, want 42", got)
	}
	if got := graphql.Float.Serialize(json.Number("1.5")); got != 1.5 {
		t.Errorf("Float.Serialize(json.Number) = %v, want 1.5", got)
	}
	for _, n := range []json.Number{"2147483648", "-2147483649", "1.5", "NaN"} {
		if got := graphql.Int.Serialize(n); got != nil {
			t.Errorf("Int.Serialize(%q) = %v, want nil", n, got)
		}
	}
	for _, n := range []json.Number{"NaN", "1e999", "0x1p2"} {
		if got := graphql.Float.Serialize(n); got != nil {
			t.Errorf("Float.Serialize(%q) = %v, want nil", n, got)
		}
	}
}

func TestJSONNumberVariablesAndResolverResults(t *testing.T) {
	for _, test := range []struct {
		name string
		mode graphql.SerializationMode
	}{
		{"lenient", graphql.SerializationLenient},
		{"report", graphql.SerializationReport},
		{"strict", graphql.SerializationStrict},
	} {
		t.Run(test.name, func(t *testing.T) {
			var notifications atomic.Int64
			query := graphql.NewObject(graphql.ObjectConfig{
				Name: "Numbers",
				Fields: graphql.Fields{
					"echo": &graphql.Field{
						Type:    graphql.Int,
						Args:    graphql.FieldConfigArgument{"n": &graphql.ArgumentConfig{Type: graphql.Int}},
						Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["n"], nil },
					},
					"rawInt": &graphql.Field{
						Type:    graphql.Int,
						Resolve: func(graphql.ResolveParams) (interface{}, error) { return json.Number("8"), nil },
					},
					"rawFloat": &graphql.Field{
						Type:    graphql.Float,
						Resolve: func(graphql.ResolveParams) (interface{}, error) { return json.Number("1.5"), nil },
					},
				},
			})
			schema, err := graphql.NewSchema(graphql.SchemaConfig{
				Query: query,
				Serialization: graphql.SerializationConfig{
					Mode:           test.mode,
					OnInvalidValue: func(context.Context, graphql.SerializationError) { notifications.Add(1) },
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			values := map[string]interface{}{}
			decoder := json.NewDecoder(strings.NewReader(`{"n":7}`))
			decoder.UseNumber()
			if err := decoder.Decode(&values); err != nil {
				t.Fatal(err)
			}
			got := graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  `query ($n: Int) { echo(n: $n) rawInt rawFloat }`,
				VariableValues: values,
			})
			want := map[string]interface{}{"echo": 7, "rawInt": 8, "rawFloat": 1.5}
			if len(got.Errors) != 0 || !reflect.DeepEqual(got.Data, want) || notifications.Load() != 0 {
				t.Fatalf("result = %+v; notifications = %d; want %v with no errors", got, notifications.Load(), want)
			}
		})
	}
}
