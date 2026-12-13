package visitor_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

// TestVisitGivesEachCallItsAncestors keeps the ancestors of a field after
// its visit, while the walk goes on to other fields at the same depth, and
// expects them unchanged, since each call gets a copy of its own.
func TestVisitGivesEachCallItsAncestors(t *testing.T) {
	// A deep branch first, so that the visitor's stack has grown and is not
	// reallocated later.
	doc, err := parser.Parse(parser.ParseParams{Source: "{ x { x { x { x } } } a { b } c { d } }"})
	if err != nil {
		t.Fatal(err)
	}
	var kept []ast.Node
	visitor.Visit(doc, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				if p.Node.(*ast.Field).Name.Value == "b" {
					kept = p.Ancestors
				}
				return visitor.ActionNoChange, nil
			}},
		},
	}, nil)
	var fields []string
	for _, node := range kept {
		if field, ok := node.(*ast.Field); ok {
			fields = append(fields, field.Name.Value)
		}
	}
	if len(fields) != 1 || fields[0] != "a" {
		t.Fatalf("the ancestors of b changed after its visit: %v", fields)
	}
}
