package visitor_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

func ancestorKinds(ancestors []ast.Node) []string {
	out := []string{}
	for _, a := range ancestors {
		if a == nil {
			out = append(out, "nil")
			continue
		}
		out = append(out, a.GetKind())
	}
	return out
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func TestVisit_Ancestors(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ a(x: [1, 2]) }`})
	if err != nil {
		t.Fatal(err)
	}
	var listEnter, listLeave []string
	var items [][]string
	visitor.Visit(doc, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.IntValue: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				items = append(items, ancestorKinds(p.Ancestors))
				// An append in the visit function must not change the stack.
				_ = append(p.Ancestors, nil, nil)
				return visitor.ActionNoChange, nil
			}},
			kinds.ListValue: {
				Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
					listEnter = ancestorKinds(p.Ancestors)
					return visitor.ActionNoChange, nil
				},
				Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					listLeave = ancestorKinds(p.Ancestors)
					return visitor.ActionNoChange, nil
				},
			},
		},
	}, nil)
	if len(listEnter) == 0 || !reflect.DeepEqual(listEnter, listLeave) {
		t.Errorf("ListValue ancestors: enter %v, leave %v", listEnter, listLeave)
	}
	if len(items) != 2 || !reflect.DeepEqual(items[0], items[1]) {
		t.Fatalf("IntValue ancestors = %v, want the same for both items", items)
	}
	got := items[0]
	if len(got) <= len(listEnter) || !reflect.DeepEqual(got[:len(listEnter)], listEnter) || !contains(got[len(listEnter):], kinds.ListValue) {
		t.Errorf("IntValue ancestors = %v, want the list's ancestors followed by the list", got)
	}
}

// Visiting a deeply nested value used to copy the whole ancestor stack at
// every node, which is quadratic in the depth.
func TestVisit_DeeplyNested(t *testing.T) {
	depth := 100000
	doc, err := parser.Parse(parser.ParseParams{Source: `{ a(x: ` + strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth) + `) }`})
	if err != nil {
		t.Fatal(err)
	}
	deepest := 0
	start := time.Now()
	visitor.Visit(doc, &visitor.VisitorOptions{
		Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
			if len(p.Ancestors) > deepest {
				deepest = len(p.Ancestors)
			}
			return visitor.ActionNoChange, nil
		},
	}, nil)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("visiting took %v", elapsed)
	}
	if deepest < depth {
		t.Errorf("deepest ancestor stack = %d, want at least %d", deepest, depth)
	}
}
