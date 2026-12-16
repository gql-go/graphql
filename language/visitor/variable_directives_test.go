package visitor_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

// The visitor reaches the directives of a variable definition, with the
// definition as their parent, and an edit replaces them, in place and with
// CopyOnEdit.
func TestVisit_VariableDirectives(t *testing.T) {
	for _, copyOnEdit := range []bool{false, true} {
		doc, err := parser.Parse(parser.ParseParams{Source: `query ($a: Int @d @e) { f }`})
		if err != nil {
			t.Fatal(err)
		}
		var seen []string
		edited := visitor.Visit(doc, &visitor.VisitorOptions{
			CopyOnEdit: copyOnEdit,
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Directive: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					directive := p.Node.(*ast.Directive)
					if _, ok := p.Ancestors[len(p.Ancestors)-1].(*ast.VariableDefinition); !ok {
						t.Errorf("ancestor %T", p.Ancestors[len(p.Ancestors)-1])
					}
					seen = append(seen, directive.Name.Value)
					if directive.Name.Value == "e" {
						return visitor.ActionUpdate, ast.NewDirective(&ast.Directive{Name: ast.NewName(&ast.Name{Value: "renamed"})})
					}
					return visitor.ActionNoChange, nil
				}},
			},
		}, nil).(*ast.Document)
		if len(seen) != 2 || seen[0] != "d" || seen[1] != "e" {
			t.Errorf("copyOnEdit %v: visited %v", copyOnEdit, seen)
		}
		directives := *edited.Definitions[0].(*ast.OperationDefinition).VariableDefinitions[0].Directives
		if len(directives) != 2 || directives[1].Name.Value != "renamed" {
			t.Errorf("copyOnEdit %v: edited %v", copyOnEdit, directives)
		}
		original := *doc.Definitions[0].(*ast.OperationDefinition).VariableDefinitions[0].Directives
		if want := map[bool]string{false: "renamed", true: "e"}[copyOnEdit]; original[1].Name.Value != want {
			t.Errorf("copyOnEdit %v: original %v", copyOnEdit, original[1].Name.Value)
		}
	}
}

// Removing every directive of a variable definition leaves Directives nil, as
// for one parsed without directives.
func TestVisit_VariableDirectivesRemoved(t *testing.T) {
	for _, copyOnEdit := range []bool{false, true} {
		doc, err := parser.Parse(parser.ParseParams{Source: `query ($a: Int @d) { f }`})
		if err != nil {
			t.Fatal(err)
		}
		edited := visitor.Visit(doc, &visitor.VisitorOptions{
			CopyOnEdit: copyOnEdit,
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Directive: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
					return visitor.ActionUpdate, nil
				}},
			},
		}, nil).(*ast.Document)
		if directives := edited.Definitions[0].(*ast.OperationDefinition).VariableDefinitions[0].Directives; directives != nil {
			t.Errorf("copyOnEdit %v: %v", copyOnEdit, *directives)
		}
	}
}
