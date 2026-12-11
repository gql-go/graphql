package visitor_test

import (
	"reflect"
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

// By default each visit function gets its own copy of the ancestors, which it
// may keep and change without affecting later calls.
func TestVisit_AncestorsAreCopiesByDefault(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ a(x: [[1], [2]]) }`})
	if err != nil {
		t.Fatal(err)
	}
	var kept []ast.Node
	var keptKinds []string
	var second []string
	visitor.Visit(doc, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.IntValue: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				if kept == nil {
					kept = p.Ancestors
					keptKinds = ancestorKinds(kept)
					kept[len(kept)-1] = nil
					return visitor.ActionNoChange, nil
				}
				second = ancestorKinds(p.Ancestors)
				return visitor.ActionNoChange, nil
			}},
		},
	}, nil)
	keptKinds[len(keptKinds)-1] = "nil"
	if !reflect.DeepEqual(ancestorKinds(kept), keptKinds) {
		t.Errorf("kept ancestors changed during the visit: %v, want %v", ancestorKinds(kept), keptKinds)
	}
	if len(second) == 0 || second[len(second)-1] == "nil" {
		t.Errorf("a write to one call's ancestors reached a later call: %v", second)
	}
}

// Visiting a deeply nested value used to copy the whole ancestor stack at
// every node, which is quadratic in the depth; ShareAncestors avoids it.
func TestVisit_DeeplyNested(t *testing.T) {
	// Linear visiting takes milliseconds at this depth, even under the race
	// detector; the quadratic version took about 30 seconds without it.
	// The parser stops at 1000 levels, so the value is built by hand, as a
	// program building a document may do.
	depth := 20000
	doc, err := parser.Parse(parser.ParseParams{Source: `{ a(x: 1) }`})
	if err != nil {
		t.Fatal(err)
	}
	arg := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field).Arguments[0]
	for i := 0; i < depth; i++ {
		arg.Value = ast.NewListValue(&ast.ListValue{Values: []ast.Value{arg.Value}})
	}
	deepest := 0
	start := time.Now()
	visitor.Visit(doc, &visitor.VisitorOptions{
		ShareAncestors: true,
		Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
			if len(p.Ancestors) > deepest {
				deepest = len(p.Ancestors)
			}
			return visitor.ActionNoChange, nil
		},
	}, nil)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("visiting took %v", elapsed)
	}
	if deepest < depth {
		t.Errorf("deepest ancestor stack = %d, want at least %d", deepest, depth)
	}
}
