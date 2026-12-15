package printer_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

// repeatable parses into DirectiveDefinition.Repeatable and prints back, with
// and without arguments, and a directive may be named repeatable.
func TestSchemaPrinter_RepeatableDirective(t *testing.T) {
	for _, tc := range []struct {
		sdl        string
		repeatable bool
	}{
		{"directive @tag repeatable on OBJECT | INTERFACE", true},
		{"directive @tag(name: String) repeatable on FIELD", true},
		{"directive @repeatable on FIELD", false},
		{"directive @repeatable repeatable on FIELD", true},
		{"directive @once(name: String) on FIELD", false},
	} {
		doc := parse(t, tc.sdl)
		if def := doc.Definitions[0].(*ast.DirectiveDefinition); def.Repeatable != tc.repeatable {
			t.Errorf("%s: Repeatable %v", tc.sdl, def.Repeatable)
		}
		if printed := printer.Print(doc); printed != tc.sdl+"\n" {
			t.Errorf("printed %q, want %q", printed, tc.sdl)
		}
	}
}
