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
	if _, err := parser.Parse(parser.ParseParams{Source: nestedList(1000 - 1)}); err != nil {
		t.Fatalf("at the default limit: %v", err)
	}
	for _, depth := range []int{1000, 1 << 20} {
		_, err := parser.Parse(parser.ParseParams{Source: nestedList(depth)})
		if err == nil || !strings.Contains(err.Error(), "Document contains more than 1000 levels of nesting. Parsing aborted.") {
			t.Fatalf("depth %d: expected the default depth error, got %v", depth, err)
		}
	}
}

func TestParseValueDefaultMaxDepth(t *testing.T) {
	// A value on its own has no enclosing selection set, so it can nest 1000
	// levels.
	value := func(depth int) string { return strings.Repeat("[", depth) + strings.Repeat("]", depth) }
	if _, err := parser.ParseValue(parser.ParseParams{Source: value(1000)}); err != nil {
		t.Fatalf("at the default limit: %v", err)
	}
	for _, depth := range []int{1001, 1 << 20} {
		_, err := parser.ParseValue(parser.ParseParams{Source: value(depth)})
		if err == nil || !strings.Contains(err.Error(), "Document contains more than 1000 levels of nesting. Parsing aborted.") {
			t.Fatalf("depth %d: expected the default depth error, got %v", depth, err)
		}
	}
}
