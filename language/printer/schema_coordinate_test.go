package printer_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
)

// A parsed schema coordinate prints back as it was written, and one built by
// hand prints the same way.
func TestPrinter_SchemaCoordinates(t *testing.T) {
	for _, source := range []string{"Book", "Book.title", "Query.books(author:)", "@deprecated", "@deprecated(reason:)"} {
		c, err := parser.ParseSchemaCoordinate(parser.ParseParams{Source: source})
		if err != nil {
			t.Fatal(err)
		}
		if got := printer.Print(c); got != source {
			t.Errorf("%s: printed %v", source, got)
		}
	}
	name := func(value string) *ast.Name { return ast.NewName(&ast.Name{Value: value}) }
	built := ast.NewArgumentCoordinate(&ast.ArgumentCoordinate{Name: name("Q"), FieldName: name("f"), ArgumentName: name("a")})
	if got := printer.Print(built); got != "Q.f(a:)" {
		t.Errorf("built: printed %v", got)
	}
}

// A coordinate without its names cannot be printed: Print returns nil, as
// for other nodes it cannot print.
func TestPrinter_SchemaCoordinatesWithoutNames(t *testing.T) {
	for _, c := range []ast.SchemaCoordinate{
		ast.NewTypeCoordinate(nil),
		ast.NewMemberCoordinate(nil),
		ast.NewArgumentCoordinate(nil),
		ast.NewDirectiveCoordinate(nil),
		ast.NewDirectiveArgumentCoordinate(nil),
	} {
		if got := printer.Print(c); got != nil {
			t.Errorf("%s: printed %#v", c.GetKind(), got)
		}
	}
}
