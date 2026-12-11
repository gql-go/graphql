package parser_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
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
	for _, test := range []struct {
		doc   string
		types []string
	}{
		{
			"query ($v: Int, $w: Int!, $x: [Int], $y: [Int!]!, $z: [[Int]!]) { a }",
			[]string{"$v: Int,", "$w: Int!,", "$x: [Int],", "$y: [Int!]!,", "$z: [[Int]!])"},
		},
		{"type T { f(a: [[Int!]]!): [T] }", []string{"f(a: [[Int!]]!): [T]\n"}},
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: test.doc})
		if err != nil || doc == nil {
			t.Errorf("%q: document %v, error %v", test.doc, doc, err)
			continue
		}
		// Printing the document shows the types as they were parsed.
		printed, _ := printer.Print(doc).(string)
		for _, want := range test.types {
			if !strings.Contains(printed, want) {
				t.Errorf("%q: printed %q, want it to contain %q", test.doc, printed, want)
			}
		}
	}
}
