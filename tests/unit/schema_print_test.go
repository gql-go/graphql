package unit_test

import (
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
