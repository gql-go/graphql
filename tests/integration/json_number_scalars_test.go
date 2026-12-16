package integration_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gql-go/graphql"
)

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

func TestJSONNumberIntStrictSerialization(t *testing.T) {
	for _, test := range []struct {
		in      json.Number
		want    interface{}
		message string
	}{
		{"1.0", 1, ""},
		{"1e2", 100, ""},
		{"1.0000000000000001", nil, `Int cannot represent non-integer value: "1.0000000000000001"`},
		{"2147483648.0", nil, `Int cannot represent non 32-bit signed integer value: "2147483648.0"`},
	} {
		value := test.in
		query := graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"n": &graphql.Field{
					Type:    graphql.Int,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return value, nil },
				},
			},
		})
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query:         query,
			Serialization: graphql.SerializationConfig{Mode: graphql.SerializationStrict},
		})
		if err != nil {
			t.Fatal(err)
		}
		got := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ n }`})
		data, _ := got.Data.(map[string]interface{})
		if data["n"] != test.want {
			t.Errorf("%q: n = %v, want %v", test.in, data["n"], test.want)
		}
		var message string
		if len(got.Errors) > 0 {
			message = got.Errors[0].Message
		}
		if message != test.message {
			t.Errorf("%q: error = %q, want %q", test.in, message, test.message)
		}
	}
}
