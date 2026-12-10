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

func TestJSONNumberIntExactValue(t *testing.T) {
	for _, test := range []struct {
		in   json.Number
		want interface{}
	}{
		{"1.0", 1},
		{"1e2", 100},
		{"1E+2", 100},
		{"-2.50e1", -25},
		{"-2.55e1", nil},
		{"-25.0e0", -25},
		{"0.0", 0},
		{"-0.0e-99999999999999999999", 0},
		{"0.00123e5", 123},
		{"2147483647.0", 2147483647},
		{"-2147483648e0", -2147483648},
		{"2147483648.0", nil},
		{"1.0000000000000001", nil},
		{"2147483647.00000001", nil},
		{"1e9999999", nil},
		{"1e-9999999", nil},
		{"1e99999999999999999999", nil},
		{"1e10", nil},
		{"0.5", nil},
		{"abc", nil},
		{"", nil},
	} {
		if got := graphql.Int.Serialize(test.in); got != test.want {
			t.Errorf("Int.Serialize(%q) = %v, want %v", test.in, got, test.want)
		}
		if got := graphql.Int.ParseValue(test.in); got != test.want {
			t.Errorf("Int.ParseValue(%q) = %v, want %v", test.in, got, test.want)
		}
	}
}

func TestJSONNumberPointers(t *testing.T) {
	n := json.Number("12")
	f := json.Number("2.5")
	var nilNumber *json.Number
	for _, test := range []struct {
		name string
		got  interface{}
		want interface{}
	}{
		{"Int.Serialize", graphql.Int.Serialize(&n), 12},
		{"Int.ParseValue", graphql.Int.ParseValue(&n), 12},
		{"Int.Serialize nil", graphql.Int.Serialize(nilNumber), nil},
		{"Int.ParseValue nil", graphql.Int.ParseValue(nilNumber), nil},
		{"Float.Serialize", graphql.Float.Serialize(&f), 2.5},
		{"Float.ParseValue", graphql.Float.ParseValue(&f), 2.5},
		{"Float.Serialize nil", graphql.Float.Serialize(nilNumber), nil},
		{"Float.ParseValue nil", graphql.Float.ParseValue(nilNumber), nil},
	} {
		if test.got != test.want {
			t.Errorf("%s = %v, want %v", test.name, test.got, test.want)
		}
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
