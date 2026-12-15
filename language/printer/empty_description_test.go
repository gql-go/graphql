package printer_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/visitor"
)

// collectDescriptions returns the descriptions of doc's definitions, fields,
// arguments, enum values and input fields, in document order.
func collectDescriptions(doc *ast.Document) []*ast.StringValue {
	var found []*ast.StringValue
	visitor.Visit(doc, &visitor.VisitorOptions{
		Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(ast.DescribableNode); ok {
				if description := node.GetDescription(); description != nil {
					found = append(found, description)
				}
			}
			return visitor.ActionNoChange, nil
		},
	}, nil)
	return found
}

// An empty description is printed as "" in every position that takes one,
// so that the printed document parses back with the same descriptions.
func TestSchemaPrinter_EmptyDescriptions(t *testing.T) {
	sdl := strings.Join([]string{
		`"" schema { query: T }`,
		`"" scalar S`,
		`"" type T { "" f("" a: Int): Int }`,
		`"" interface N { "" f: Int }`,
		`"" union U = T`,
		`"" enum E { "" A }`,
		`"" input I { "" f: Int }`,
		`"" directive @d("" a: Int) on FIELD`,
	}, "\n")
	doc := parse(t, sdl)
	want := len(collectDescriptions(doc))
	if want != 14 {
		t.Fatalf("parsed %d descriptions", want)
	}
	printed, ok := printer.Print(doc).(string)
	if !ok {
		t.Fatal("expected printed SDL")
	}
	again := collectDescriptions(parse(t, printed))
	if len(again) != want {
		t.Fatalf("%d descriptions after printing:\n%s", len(again), printed)
	}
	for i, description := range again {
		if description.Value != "" {
			t.Errorf("description %d: %q", i, description.Value)
		}
	}
	// An argument with an empty description puts the arguments on separate
	// lines, as one with any other description does.
	if got := printer.Print(parse(t, `type T { f("" a: Int, b: Int): Int }`)); got != "type T {\n  f(\n    \n    \"\"\n    a: Int\n    b: Int\n  ): Int\n}\n" {
		t.Errorf("arguments: %q", got)
	}
	// Nodes without a description print none.
	if got := printer.Print(parse(t, "scalar S\ntype T { f(a: Int): Int }")); got != "scalar S\n\ntype T {\n  f(a: Int): Int\n}\n" {
		t.Errorf("without descriptions: %q", got)
	}
}
