package parser_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
)

func TestParseRejectsMalformedTypeReferences(t *testing.T) {
	for _, test := range []struct {
		doc     string
		message string
		column  int
	}{
		{"query ($v: ]) { a }", "Expected Name, found ]", 12},
		{"query ($v: ) { a }", "Expected Name, found )", 12},
		{"query ($v: !) { a }", "Expected Name, found !", 12},
		{"query ($v: []) { a }", "Expected Name, found ]", 13},
		{"query ($v: [Int)) { a }", "Expected ], found )", 16},
		{"query ($v: [[Int]!) { a }", "Expected ], found )", 19},
		{"type T { f: ] }", "Expected Name, found ]", 13},
		{"type T { f(a: [Int}): Int }", "Expected ], found }", 19},
		{"input I { f: }", "Expected Name, found }", 14},
	} {
		_, err := parser.Parse(parser.ParseParams{Source: test.doc})
		e, ok := err.(*gqlerrors.Error)
		if !ok {
			t.Errorf("%q: expected a syntax error, got %v", test.doc, err)
			continue
		}
		if !strings.Contains(e.Message, test.message) {
			t.Errorf("%q: message = %q, want %q", test.doc, e.Message, test.message)
		}
		want := location.SourceLocation{Line: 1, Column: test.column}
		if len(e.Locations) != 1 || e.Locations[0] != want {
			t.Errorf("%q: locations = %v, want %v", test.doc, e.Locations, want)
		}
	}
}

func TestParseAcceptsTypeReferences(t *testing.T) {
	for _, doc := range []string{
		"query ($v: Int, $w: Int!, $x: [Int], $y: [Int!]!, $z: [[Int]!]) { a }",
		"type T { f(a: [[Int!]]!): [T] }",
	} {
		if _, err := parser.Parse(parser.ParseParams{Source: doc}); err != nil {
			t.Errorf("%q: %v", doc, err)
		}
	}
}
