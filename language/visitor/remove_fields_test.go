package visitor_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/visitor"
)

// TestVisit_RemoveFromField checks that an ActionUpdate with nil, or with a
// nil pointer, removes a node held in a field that is not a slice, leaving
// the field empty, and that the result is still the document.
func TestVisit_RemoveFromField(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		kind    string
		remove  func(p visitor.VisitFuncParams) bool
		removal interface{}
		want    string
	}{
		{
			name:    "default value",
			source:  `query ($a: Int = 1) { hello }`,
			kind:    kinds.IntValue,
			remove:  func(visitor.VisitFuncParams) bool { return true },
			removal: nil,
			want: `query ($a: Int) {
  hello
}
`,
		},
		{
			name:   "operation name",
			source: `query Q { hello }`,
			kind:   kinds.Name,
			remove: func(p visitor.VisitFuncParams) bool {
				_, ok := p.Parent.(*ast.OperationDefinition)
				return ok
			},
			removal: (*ast.Name)(nil),
			want: `{
  hello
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
				original := printer.Print(doc)
				edited := visitor.Visit(doc, &visitor.VisitorOptions{
					CopyOnEdit: copyOnEdit,
					KindFuncMap: map[string]visitor.NamedVisitFuncs{
						tt.kind: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
							if tt.remove(p) {
								return visitor.ActionUpdate, tt.removal
							}
							return visitor.ActionNoChange, nil
						}},
					},
				}, nil)
				node, ok := edited.(ast.Node)
				if !ok {
					t.Fatalf("Visit returned %T, want an ast.Node", edited)
				}
				if got := printer.Print(node); got != tt.want {
					t.Errorf("got\n%v\nwant\n%v", got, tt.want)
				}
				if copyOnEdit {
					if got := printer.Print(doc); got != original {
						t.Errorf("CopyOnEdit changed the given document to\n%v", got)
					}
				}
			})
		}
	}
}

// TestVisit_RemoveArgumentValue checks that removing the value of an
// argument, a field of an interface type, leaves it nil in the result.
func TestVisit_RemoveArgumentValue(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ hello(name: "a") }`})
	if err != nil {
		t.Fatal(err)
	}
	edited := visitor.Visit(doc, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.StringValue: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
				return visitor.ActionUpdate, nil
			}},
		},
	}, nil)
	result, ok := edited.(*ast.Document)
	if !ok {
		t.Fatalf("Visit returned %T, want *ast.Document", edited)
	}
	field := result.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	if value := field.Arguments[0].Value; value != nil {
		t.Errorf("argument value = %#v, want nil", value)
	}
}
