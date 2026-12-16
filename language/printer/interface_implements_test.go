package printer_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

// An interface may implement others, which parse into
// InterfaceDefinition.Interfaces and print back.
func TestSchemaPrinter_InterfaceImplementsInterfaces(t *testing.T) {
	for _, tc := range []struct {
		sdl        string
		interfaces int
	}{
		{"interface Resource implements Node {\n  id: ID!\n}", 1},
		{"interface Image implements Resource & Node @a {\n  id: ID!\n}", 2},
		{"interface Node {\n  id: ID!\n}", 0},
	} {
		doc := parse(t, tc.sdl)
		def := doc.Definitions[0].(*ast.InterfaceDefinition)
		if len(def.Interfaces) != tc.interfaces || (tc.interfaces == 0) != (def.Interfaces == nil) {
			t.Errorf("%s: interfaces %v", tc.sdl, def.Interfaces)
		}
		if printed := printer.Print(doc); printed != tc.sdl+"\n" {
			t.Errorf("printed %q, want %q", printed, tc.sdl)
		}
	}
	// A leading ampersand is accepted, as for objects.
	doc := parse(t, "interface Resource implements & Node { id: ID! }")
	if printed := printer.Print(doc); printed != "interface Resource implements Node {\n  id: ID!\n}\n" {
		t.Errorf("printed %q", printed)
	}
}
