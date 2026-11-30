package printer_test

import (
	"strconv"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

func TestSchemaPrinterBlockDescriptionRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name        string
		description string
	}{
		{"trailing quote", `Representation of a "Foo"`},
		{"trailing two quotes", `Ends with ""`},
		{"embedded delimiter", `Contains """ in the middle`},
		{"trailing delimiter", `Ends with """`},
		{"trailing backslash", `Ends with \`},
		{"leading spaces", `  Ends with "`},
		{"multiline", "Multiple lines\ncontain \"\"\" in the middle\nand end in a quote\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := parse(t, strconv.Quote(tc.description)+"\nscalar Example")
			printed, ok := printer.Print(doc).(string)
			if !ok {
				t.Fatal("expected printed SDL")
			}
			roundTrip := parse(t, printed)
			scalar := roundTrip.Definitions[0].(*ast.ScalarDefinition)
			if scalar.Description == nil || scalar.Description.Value != tc.description {
				t.Fatalf("description did not round-trip through %q", printed)
			}
		})
	}
}

func TestSchemaPrinterNestedBlockDescriptionRoundTrip(t *testing.T) {
	positions := []struct {
		name  string
		sdl   func(desc string) string
		value func(doc *ast.Document) *ast.StringValue
	}{
		{
			"field",
			func(desc string) string { return "type T {\n" + desc + "\nf: String\n}" },
			func(doc *ast.Document) *ast.StringValue {
				return doc.Definitions[0].(*ast.ObjectDefinition).Fields[0].Description
			},
		},
		{
			"field argument",
			func(desc string) string { return "type T {\nf(\n" + desc + "\na: String\n): String\n}" },
			func(doc *ast.Document) *ast.StringValue {
				return doc.Definitions[0].(*ast.ObjectDefinition).Fields[0].Arguments[0].Description
			},
		},
		{
			"directive argument",
			func(desc string) string { return "directive @d(\n" + desc + "\na: String\n) on FIELD" },
			func(doc *ast.Document) *ast.StringValue {
				return doc.Definitions[0].(*ast.DirectiveDefinition).Arguments[0].Description
			},
		},
		{
			"enum value",
			func(desc string) string { return "enum E {\n" + desc + "\nA\n}" },
			func(doc *ast.Document) *ast.StringValue {
				return doc.Definitions[0].(*ast.EnumDefinition).Values[0].Description
			},
		},
		{
			"input field",
			func(desc string) string { return "input I {\n" + desc + "\na: String\n}" },
			func(doc *ast.Document) *ast.StringValue {
				return doc.Definitions[0].(*ast.InputObjectDefinition).Fields[0].Description
			},
		},
	}
	descriptions := []struct {
		name  string
		value string
	}{
		{"trailing quote", `Representation of a "Foo"`},
		{"embedded delimiter", `Contains """ in the middle`},
		{"trailing backslash", `Ends with \`},
		{"multiline", "Multiple lines\ncontain \"\"\" in the middle\nand end in a quote\""},
	}
	for _, pos := range positions {
		for _, desc := range descriptions {
			t.Run(pos.name+"/"+desc.name, func(t *testing.T) {
				doc := parse(t, pos.sdl(strconv.Quote(desc.value)))
				printed, ok := printer.Print(doc).(string)
				if !ok {
					t.Fatal("expected printed SDL")
				}
				got := pos.value(parse(t, printed))
				if got == nil || got.Value != desc.value {
					t.Fatalf("description did not round-trip through %q", printed)
				}
			})
		}
	}
}
