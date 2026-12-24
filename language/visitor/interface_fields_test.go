package visitor_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/visitor"
)

// TestVisit_UpdateInInterfaceField checks that an ActionUpdate replaces a
// node held in a field of an interface type, such as Argument.Value or
// NonNull.Type, and in a slice of one, such as SelectionSet.Selections.
func TestVisit_UpdateInInterfaceField(t *testing.T) {
	tests := []struct {
		name   string
		source string
		kind   string
		update func(p visitor.VisitFuncParams) interface{}
		want   string
	}{
		{
			name:   "value",
			source: `{ hello(name: "a") }`,
			kind:   kinds.StringValue,
			update: func(visitor.VisitFuncParams) interface{} {
				return ast.NewStringValue(&ast.StringValue{Value: "b"})
			},
			want: `{
  hello(name: "b")
}
`,
		},
		{
			name:   "value of another kind",
			source: `{ hello(name: "a") }`,
			kind:   kinds.StringValue,
			update: func(visitor.VisitFuncParams) interface{} {
				return ast.NewIntValue(&ast.IntValue{Value: "1"})
			},
			want: `{
  hello(name: 1)
}
`,
		},
		{
			name:   "type",
			source: `query ($a: [String!]) { hello }`,
			kind:   kinds.NonNull,
			update: func(visitor.VisitFuncParams) interface{} {
				return ast.NewNamed(&ast.Named{Name: ast.NewName(&ast.Name{Value: "Int"})})
			},
			want: `query ($a: [Int]) {
  hello
}
`,
		},
		{
			name:   "type inside non-null",
			source: `query ($a: String!) { hello }`,
			kind:   kinds.Named,
			update: func(visitor.VisitFuncParams) interface{} {
				return ast.NewNamed(&ast.Named{Name: ast.NewName(&ast.Name{Value: "Int"})})
			},
			want: `query ($a: Int!) {
  hello
}
`,
		},
		{
			name:   "selection",
			source: `{ hello }`,
			kind:   kinds.Field,
			update: func(visitor.VisitFuncParams) interface{} {
				return ast.NewInlineFragment(&ast.InlineFragment{
					SelectionSet: ast.NewSelectionSet(&ast.SelectionSet{Selections: []ast.Selection{
						ast.NewField(&ast.Field{Name: ast.NewName(&ast.Name{Value: "world"})}),
					}}),
				})
			},
			want: `{
  ... {
    world
  }
}
`,
		},
	}
	for _, tt := range tests {
		for _, copyOnEdit := range []bool{false, true} {
			name := tt.name
			if copyOnEdit {
				name += " with CopyOnEdit"
			}
			t.Run(name, func(t *testing.T) {
				doc, err := parser.Parse(parser.ParseParams{Source: tt.source})
				if err != nil {
					t.Fatal(err)
				}
				done := false
				edited := visitor.Visit(doc, &visitor.VisitorOptions{
					CopyOnEdit: copyOnEdit,
					KindFuncMap: map[string]visitor.NamedVisitFuncs{
						tt.kind: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
							if done {
								return visitor.ActionNoChange, nil
							}
							done = true
							return visitor.ActionUpdate, tt.update(p)
						}},
					},
				}, nil)
				if got := printer.Print(edited.(ast.Node)); got != tt.want {
					t.Errorf("got\n%v\nwant\n%v", got, tt.want)
				}
			})
		}
	}
}

// TestVisit_UpdateInInterfaceFieldNotAssignable checks that an ActionUpdate
// whose node does not implement the field's interface leaves the field as
// it is.
func TestVisit_UpdateInInterfaceFieldNotAssignable(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ hello(name: "a") }`})
	if err != nil {
		t.Fatal(err)
	}
	edited := visitor.Visit(doc, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.StringValue: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
				return visitor.ActionUpdate, ast.NewName(&ast.Name{Value: "b"})
			}},
		},
	}, nil)
	want := `{
  hello(name: "a")
}
`
	if got := printer.Print(edited.(ast.Node)); got != want {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
}

// TestVisit_CopyOnEditBelowInterfaceField checks that, with CopyOnEdit, an
// edit of a node nested under a field of an interface type, such as the
// name of a variable used as an argument value, reaches the result.
func TestVisit_CopyOnEditBelowInterfaceField(t *testing.T) {
	source := `query ($v: [Int]) { a(x: $v) }`
	doc, err := parser.Parse(parser.ParseParams{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	original := printer.Print(doc)
	edited := visitor.Visit(doc, &visitor.VisitorOptions{
		CopyOnEdit: true,
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Name: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				switch name := p.Node.(*ast.Name); name.Value {
				case "v":
					return visitor.ActionUpdate, ast.NewName(&ast.Name{Value: "w"})
				case "Int":
					return visitor.ActionUpdate, ast.NewName(&ast.Name{Value: "Float"})
				}
				return visitor.ActionNoChange, nil
			}},
		},
	}, nil)
	want := `query ($w: [Float]) {
  a(x: $w)
}
`
	if got := printer.Print(edited.(ast.Node)); got != want {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
	if got := printer.Print(doc); got != original {
		t.Errorf("CopyOnEdit changed the given document to\n%v", got)
	}
}
