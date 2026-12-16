package printer_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/visitor"
)

// collectDescriptions returns, in document order, the kind and name of each
// node of doc that has a description, with the description's value.
func collectDescriptions(doc *ast.Document) []string {
	var found []string
	visitor.Visit(doc, &visitor.VisitorOptions{
		Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
			node, ok := p.Node.(ast.DescribableNode)
			if !ok || node.GetDescription() == nil {
				return visitor.ActionNoChange, nil
			}
			name := ""
			if field := reflect.ValueOf(node).Elem().FieldByName("Name"); field.IsValid() && !field.IsNil() {
				name = field.Interface().(*ast.Name).Value
			}
			found = append(found, fmt.Sprintf("%v %v %q", p.Node.(ast.Node).GetKind(), name, node.GetDescription().Value))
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
	want := collectDescriptions(doc)
	if len(want) != 14 {
		t.Fatalf("parsed %d descriptions: %v", len(want), want)
	}
	printed, ok := printer.Print(doc).(string)
	if !ok {
		t.Fatal("expected printed SDL")
	}
	// Each node keeps its own description.
	if got := collectDescriptions(parse(t, printed)); !reflect.DeepEqual(got, want) {
		t.Fatalf("after printing:\n got %v\nwant %v\n%s", got, want, printed)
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
