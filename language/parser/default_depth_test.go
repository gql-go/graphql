package parser_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/parser"
)

func nestedList(depth int) string {
	return "{ a(x: " + strings.Repeat("[", depth) + strings.Repeat("]", depth) + ") }"
}

func TestParseDefaultMaxDepth(t *testing.T) {
	// The selection set of the operation is one level, so the list can
	// nest 999 levels.
	if _, err := parser.Parse(parser.ParseParams{Source: nestedList(parser.DefaultMaxDepth - 1)}); err != nil {
		t.Fatalf("at the default limit: %v", err)
	}
	for _, depth := range []int{parser.DefaultMaxDepth, 1 << 20} {
		_, err := parser.Parse(parser.ParseParams{Source: nestedList(depth)})
		if err == nil || !strings.Contains(err.Error(), "Document contains more than 1000 levels of nesting. Parsing aborted.") {
			t.Fatalf("depth %d: expected the default depth error, got %v", depth, err)
		}
	}
}

func TestParseDefaultMaxDepthOfEachNesting(t *testing.T) {
	const message = "Document contains more than 1000 levels of nesting. Parsing aborted."
	for name, doc := range map[string]string{
		"selection sets": strings.Repeat("{ a ", 1001) + strings.Repeat("}", 1001),
		"object values":  "{ a(x: " + strings.Repeat("{a: ", 1000) + "1" + strings.Repeat("}", 1000) + ") }",
		"list types":     "query ($v: " + strings.Repeat("[", 1001) + "Int" + strings.Repeat("]", 1001) + ") { a }",
	} {
		_, err := parser.Parse(parser.ParseParams{Source: doc})
		if err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: expected the depth error, got %v", name, err)
		}
	}
}

func TestParseValueDefaultMaxDepth(t *testing.T) {
	// A value on its own has no enclosing selection set, so it can nest
	// DefaultMaxDepth levels.
	value := func(depth int) string { return strings.Repeat("[", depth) + strings.Repeat("]", depth) }
	if _, err := parser.ParseValue(parser.ParseParams{Source: value(parser.DefaultMaxDepth)}); err != nil {
		t.Fatalf("at the default limit: %v", err)
	}
	for _, depth := range []int{parser.DefaultMaxDepth + 1, 1 << 20} {
		_, err := parser.ParseValue(parser.ParseParams{Source: value(depth)})
		if err == nil || !strings.Contains(err.Error(), "Document contains more than 1000 levels of nesting. Parsing aborted.") {
			t.Fatalf("depth %d: expected the default depth error, got %v", depth, err)
		}
	}
}

func TestParseNegativeMaxDepthHasNoLimit(t *testing.T) {
	if _, err := parser.Parse(parser.ParseParams{Source: nestedList(5000), Options: parser.ParseOptions{MaxDepth: -1}}); err != nil {
		t.Fatalf("MaxDepth -1: %v", err)
	}
	if _, err := parser.Parse(parser.ParseParams{Source: nestedList(5000), Options: parser.ParseOptions{MaxDepth: 6000}}); err != nil {
		t.Fatalf("MaxDepth above the default: %v", err)
	}
}
