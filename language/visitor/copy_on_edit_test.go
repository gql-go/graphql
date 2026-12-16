package visitor_test

import (
	"strings"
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

func TestVisit_NilOptions(t *testing.T) {
	if result := visitor.Visit(parseDoc(t, `{ a }`), nil, nil); result != nil {
		t.Errorf("result = %v, want nil", result)
	}
}

// A break drops the pending edits; with CopyOnEdit the given tree, which
// they did not reach, is the result.
func TestVisit_CopyOnEditBreakReturnsTheRoot(t *testing.T) {
	for _, remove := range []bool{false, true} {
		doc := parseDoc(t, `{ a b c }`)
		opts := &visitor.VisitorOptions{CopyOnEdit: true, KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {
				Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
					if p.Node.(*ast.Field).Name.Value == "b" {
						return visitor.ActionBreak, nil
					}
					return visitor.ActionNoChange, nil
				},
				Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					if p.Node.(*ast.Field).Name.Value == "a" {
						if remove {
							return visitor.ActionUpdate, nil
						}
						return visitor.ActionUpdate, renamedField()
					}
					return visitor.ActionNoChange, nil
				},
			},
		}}
		result := visitor.Visit(doc, opts, nil)
		if result != doc {
			t.Errorf("remove=%v: result = %v, want the given document", remove, result)
		}
		if got := printed(t, doc); got != "{\n  a\n  b\n  c\n}\n" {
			t.Errorf("remove=%v: the given document changed to %q", remove, got)
		}
	}
}

// A visitor that skips a node in VisitInParallel resumes after it, also when
// another visitor edits inside it and CopyOnEdit copies the node.
func TestVisitInParallel_SkipWithCopyOnEdit(t *testing.T) {
	for _, copyOnEdit := range []bool{false, true} {
		var entered []string
		skipper := &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				name := p.Node.(*ast.Field).Name.Value
				entered = append(entered, name)
				if name == "a" {
					return visitor.ActionSkip, nil
				}
				return visitor.ActionNoChange, nil
			}},
		}}
		renamer := &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Name: {Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
				if p.Node.(*ast.Name).Value == "x" {
					return visitor.ActionUpdate, ast.NewName(&ast.Name{Value: "y"})
				}
				return visitor.ActionNoChange, nil
			}},
		}}
		opts := visitor.VisitInParallel(skipper, renamer)
		opts.CopyOnEdit = copyOnEdit
		doc := parseDoc(t, `{ a { x } b c }`)
		result := visitor.Visit(doc, opts, nil)
		if want := []string{"a", "b", "c"}; strings.Join(entered, ",") != strings.Join(want, ",") {
			t.Errorf("copyOnEdit=%v: the skipping visitor entered %v, want %v", copyOnEdit, entered, want)
		}
		if got, want := printed(t, result), "{\n  a {\n    y\n  }\n  b\n  c\n}\n"; got != want {
			t.Errorf("copyOnEdit=%v: result = %q, want %q", copyOnEdit, got, want)
		}
	}
}

// recordingSkipper records the names of the fields it enters and leaves, and
// skips the field named skip.
func recordingSkipper(skip string, entered, left *[]string) *visitor.VisitorOptions {
	return &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
		kinds.Field: {
			Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				name := p.Node.(*ast.Field).Name.Value
				*entered = append(*entered, name)
				if name == skip {
					return visitor.ActionSkip, nil
				}
				return visitor.ActionNoChange, nil
			},
			Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
				*left = append(*left, p.Node.(*ast.Field).Name.Value)
				return visitor.ActionNoChange, nil
			},
		},
	}}
}

// A skip lasts until the skipped node itself is left, also when it is the
// root of the visit and its children have empty paths too.
func TestVisitInParallel_SkipOnTheRootLastsUntilItIsLeft(t *testing.T) {
	doc := parseDoc(t, `{ a { b } }`)
	root := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	var entered, left []string
	visitor.Visit(root, visitor.VisitInParallel(recordingSkipper("a", &entered, &left)), nil)
	if strings.Join(entered, ",") != "a" || len(left) != 0 {
		t.Errorf("entered %v and left %v, want only a entered", entered, left)
	}
}

// When another visitor replaces or removes the skipped node on enter, the
// skipping visitor resumes at the next sibling.
func TestVisitInParallel_SkippedNodeReplacedOrRemovedOnEnter(t *testing.T) {
	for _, tc := range []struct {
		name        string
		replacement func() interface{}
	}{
		{"replaced", renamedField},
		{"removed", func() interface{} { return nil }},
	} {
		for _, copyOnEdit := range []bool{false, true} {
			var entered, left []string
			editor := &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
					if p.Node.(*ast.Field).Name.Value == "a" {
						return visitor.ActionUpdate, tc.replacement()
					}
					return visitor.ActionNoChange, nil
				}},
			}}
			opts := visitor.VisitInParallel(recordingSkipper("a", &entered, &left), editor)
			opts.CopyOnEdit = copyOnEdit
			visitor.Visit(parseDoc(t, `{ a b c }`), opts, nil)
			if strings.Join(entered, ",") != "a,b,c" || strings.Join(left, ",") != "b,c" {
				t.Errorf("%s, copyOnEdit=%v: entered %v and left %v, want a,b,c entered and b,c left", tc.name, copyOnEdit, entered, left)
			}
		}
	}
}

// A nested node removed on enter with a typed nil is never left, so it does
// not keep a visitor that skipped its ancestor from resuming.
func TestVisitInParallel_TypedNilRemovalInsideASkippedNode(t *testing.T) {
	for _, copyOnEdit := range []bool{false, true} {
		var entered, left []string
		editor := &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				if p.Node.(*ast.Field).Name.Value == "x" {
					return visitor.ActionUpdate, (*ast.Field)(nil)
				}
				return visitor.ActionNoChange, nil
			}},
		}}
		opts := visitor.VisitInParallel(recordingSkipper("a", &entered, &left), editor)
		opts.CopyOnEdit = copyOnEdit
		visitor.Visit(parseDoc(t, `{ a { x y } b c }`), opts, nil)
		if strings.Join(entered, ",") != "a,b,c" || strings.Join(left, ",") != "b,c" {
			t.Errorf("copyOnEdit=%v: entered %v and left %v, want a,b,c entered and b,c left", copyOnEdit, entered, left)
		}
	}
}
