package printer_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

// A description on the schema definition is printed before it and parses
// back, as a block string or as a string.
func TestSchemaPrinter_SchemaDescription(t *testing.T) {
	for _, sdl := range []string{
		"\"\"\"The API\"\"\"\nschema {\n  query: Query\n}",
		"\"\"\"\nThe API,\nin two lines\n\"\"\"\nschema @a {\n  query: Query\n}",
		"schema {\n  query: Query\n}",
	} {
		printed, ok := printer.Print(parse(t, sdl)).(string)
		if !ok || printed != sdl+"\n" {
			t.Errorf("printed %q, want %q", printed, sdl)
		}
	}
	doc := parse(t, "\"one line\" schema { query: Query }")
	def := doc.Definitions[0].(*ast.SchemaDefinition)
	if def.Description == nil || def.Description.Value != "one line" || def.GetDescription() != def.Description {
		t.Fatalf("description %+v", def.Description)
	}
	if printed := printer.Print(doc); printed != "\"\"\"one line\"\"\"\nschema {\n  query: Query\n}\n" {
		t.Errorf("printed %q", printed)
	}
	// A node built by hand, printed on its own.
	node := ast.NewSchemaDefinition(&ast.SchemaDefinition{Description: ast.NewStringValue(&ast.StringValue{Value: "d"})})
	if printed := printer.Print(node); printed != "\"\"\"d\"\"\"\nschema {}" {
		t.Errorf("printed %q", printed)
	}
}
