package unit_test

import (
	"math"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

func TestPrintSchemaPreservesExplicitDirectiveAndCompoundDefaults(t *testing.T) {
	schema, err := graphql.BuildSchema(`
		directive @deprecated(reason: String = "legacy") on FIELD_DEFINITION
		scalar JSONValue
		type Query { x(value: JSONValue = { b: [1.0, null], a: { key: true } }): String }
	`, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sdl := graphql.PrintSchema(schema)
	if !strings.Contains(sdl, `directive @deprecated(reason: String = "legacy") on FIELD_DEFINITION`) ||
		!strings.Contains(sdl, `JSONValue = {a: {key: true}, b: [1.0, null]}`) {
		t.Fatalf("unexpected SDL:\n%s", sdl)
	}
	reparsed, err := graphql.BuildSchema(sdl, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	arg := reparsed.QueryType().Fields()["x"].Args[0]
	if _, ok := arg.DefaultValue.(map[string]interface{})["b"].([]interface{})[0].(float64); !ok {
		t.Fatalf("floating-point default was changed: %#v", arg.DefaultValue)
	}
	if graphql.PrintSchema(reparsed) != sdl {
		t.Fatal("compound defaults did not round trip")
	}
}

func TestPrintSchema(t *testing.T) {
	schema, err := graphql.BuildSchema(`
		directive @tag(a: String = "book") repeatable on OBJECT | FIELD_DEFINITION
		schema { query: Read }
		type Read { pages: Int @deprecated, book(key: Key, format: Format = PAPER): Book }
		type Book implements Node { id: ID!, date: Date }
		interface Node { id: ID! }
		scalar Date @specifiedBy(url: "https://example.com/date")
		enum Format { PAPER DIGITAL @deprecated(reason: "New format") }
		input Key @oneOf { id: ID, name: String }
		union Result = Book
	`, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	const want = `schema {
  query: Read
}

directive @tag(a: String = "book") repeatable on OBJECT | FIELD_DEFINITION

type Book implements Node {
  date: Date
  id: ID!
}

scalar Date @specifiedBy(url: "https://example.com/date")

enum Format {
  DIGITAL @deprecated(reason: "New format")
  PAPER
}

input Key @oneOf {
  id: ID
  name: String
}

interface Node {
  id: ID!
}

type Read {
  book(format: Format = PAPER, key: Key): Book
  pages: Int @deprecated
}

union Result = Book`
	if got := graphql.PrintSchema(schema); got != want {
		t.Fatalf("printed schema:\n%s\n\nwant:\n%s", got, want)
	}
	reparsed, err := graphql.BuildSchema(want, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := graphql.PrintSchema(reparsed); got != want {
		t.Fatalf("printed schema changed on round trip:\n%s", got)
	}
}

func TestPrintSchemaPreservesNonRootConventionalTypeAndNull(t *testing.T) {
	schema, err := graphql.BuildSchema(`
		"Schema description"
		schema { query: Query }
		type Query { check(a: String = null): Boolean @deprecated(reason: null) }
		type Mutation { thisIsAnOrdinaryField: Int }
	`, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	const want = `"""Schema description"""
schema {
  query: Query
}

type Mutation {
  thisIsAnOrdinaryField: Int
}

type Query {
  check(a: String = null): Boolean @deprecated(reason: null)
}`
	if got := graphql.PrintSchema(schema); got != want {
		t.Fatalf("printed schema:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestPrintSchemaEdgeCasesAndRoundTrip(t *testing.T) {
	customScalar := graphql.NewScalar(graphql.ScalarConfig{
		Name: "JSON",
		Serialize: func(v interface{}) interface{} {
			if v == "nan" {
				return math.NaN()
			}
			return v
		},
	})
	floatVal := 2.0
	ptrMap := map[string]interface{}{"k": "v"}
	cyclic := map[string]interface{}{}
	cyclic["self"] = cyclic
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"items": {
					Type:              graphql.NewList(graphql.String),
					DeprecationReason: "bad\vreason\x00",
					Args: graphql.FieldConfigArgument{
						"id":     {Type: graphql.ID, DefaultValue: float64(1.0)},
						"text":   {Type: graphql.String, DefaultValue: "bell\a\x01"},
						"top":    {Type: customScalar, DefaultValue: float64(1.0)},
						"ptrF":   {Type: customScalar, DefaultValue: &floatVal},
						"ptrNaN": {Type: customScalar, DefaultValue: "nan"},
						"inf":    {Type: customScalar, DefaultValue: math.Inf(1)},
						"ptrMap": {Type: customScalar, DefaultValue: &ptrMap},
						"cycle":  {Type: customScalar, DefaultValue: cyclic},
						"intMap": {Type: customScalar, DefaultValue: map[int]string{1: "a"}},
						"badKey": {Type: customScalar, DefaultValue: map[string]int{"bad-key": 1}},
					},
				},
			},
		}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Mutation",
			Fields: graphql.Fields{"ok": {Type: graphql.Boolean}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Subscription",
			Fields: graphql.Fields{"tick": {Type: graphql.Int}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	sdl := graphql.PrintSchema(schema)
	for _, want := range []string{
		`items(`,
		`id: ID = 1`,
		`text: String = "bell\u0007\u0001"`,
		`top: JSON = 1.0`,
		`ptrF: JSON = 2.0`,
		`ptrNaN: JSON = null`,
		`inf: JSON = null`,
		`ptrMap: JSON = {k: "v"}`,
		`cycle: JSON = {self: null}`,
		`): [String] @deprecated(reason: "bad\u000Breason\u0000")`,
	} {
		if !strings.Contains(sdl, want) {
			t.Fatalf("expected SDL to contain %q, got:\n%s", want, sdl)
		}
	}
	if _, err := graphql.BuildSchema(sdl, graphql.BuildSchemaOptions{}); err != nil {
		t.Fatalf("printed SDL failed to reparse: %v\n%s", err, sdl)
	}
}
