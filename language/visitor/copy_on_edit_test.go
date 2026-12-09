package visitor_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/visitor"
)

func parseDoc(t *testing.T, query string) *ast.Document {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func printed(t *testing.T, node interface{}) string {
	t.Helper()
	n, ok := node.(ast.Node)
	if !ok {
		t.Fatalf("result %T is not an ast.Node", node)
	}
	s, _ := printer.Print(n).(string)
	return s
}

// fieldEdit returns options whose visit function, on a field named name,
// returns ActionUpdate with replacement, on entering or on leaving.
func fieldEdit(name string, replacement func() interface{}, leave bool) *visitor.VisitorOptions {
	fn := func(p visitor.VisitFuncParams) (string, interface{}) {
		if f, ok := p.Node.(*ast.Field); ok && f.Name != nil && f.Name.Value == name {
			return visitor.ActionUpdate, replacement()
		}
		return visitor.ActionNoChange, nil
	}
	named := visitor.NamedVisitFuncs{Enter: fn}
	if leave {
		named = visitor.NamedVisitFuncs{Leave: fn}
	}
	return &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{kinds.Field: named}, CopyOnEdit: true}
}

func renamedField() interface{} {
	return ast.NewField(&ast.Field{Name: ast.NewName(&ast.Name{Value: "renamed"})})
}

func TestVisit_CopyOnEditLeavesTheGivenASTUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name  string
		query string
		opts  *visitor.VisitorOptions
		want  string
	}{
		{"replace on enter", `{ a b c }`, fieldEdit("b", renamedField, false), "{\n  a\n  renamed\n  c\n}\n"},
		{"replace on leave", `{ a b c }`, fieldEdit("b", renamedField, true), "{\n  a\n  renamed\n  c\n}\n"},
		{"remove on enter", `{ a b c }`, fieldEdit("b", func() interface{} { return nil }, false), "{\n  a\n  c\n}\n"},
		{"remove on leave", `{ a b c }`, fieldEdit("b", func() interface{} { return nil }, true), "{\n  a\n  c\n}\n"},
		{"nested", `{ a { b { c } d } e }`, fieldEdit("c", renamedField, true), "{\n  a {\n    b {\n      renamed\n    }\n    d\n  }\n  e\n}\n"},
	} {
		doc := parseDoc(t, tc.query)
		before := printed(t, doc)
		result := visitor.Visit(doc, tc.opts, nil)
		if got := printed(t, result); got != tc.want {
			t.Errorf("%s: result = %q, want %q", tc.name, got, tc.want)
		}
		if after := printed(t, doc); after != before {
			t.Errorf("%s: the given document changed to %q, want %q", tc.name, after, before)
		}
		if result == doc {
			t.Errorf("%s: the result is the given document, want a copy", tc.name)
		}
	}
}

func TestVisit_CopyOnEditReturnsTheRootWithoutEdits(t *testing.T) {
	doc := parseDoc(t, `{ a b }`)
	result := visitor.Visit(doc, &visitor.VisitorOptions{CopyOnEdit: true}, nil)
	if result != doc {
		t.Errorf("result = %v, want the given document", result)
	}
}

// Without CopyOnEdit, Visit keeps its behaviour: edits apply to the given
// nodes, and it returns nil when there are none.
func TestVisit_DefaultEditsInPlace(t *testing.T) {
	doc := parseDoc(t, `{ a b c }`)
	if result := visitor.Visit(doc, &visitor.VisitorOptions{}, nil); result != nil {
		t.Errorf("result without edits = %v, want nil", result)
	}
	opts := fieldEdit("b", renamedField, false)
	opts.CopyOnEdit = false
	visitor.Visit(doc, opts, nil)
	if got, want := printed(t, doc), "{\n  a\n  renamed\n  c\n}\n"; got != want {
		t.Errorf("the given document = %q, want the edit applied, %q", got, want)
	}
}
