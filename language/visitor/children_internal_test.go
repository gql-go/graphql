package visitor

import (
	"os"
	"reflect"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
)

// childrenByReflection is what Visit descends into when children does not
// know the parent.
func childrenByReflection(parent interface{}, key interface{}) (child interface{}, list []interface{}) {
	value := getFieldValue(parent, key)
	switch {
	case isNode(value):
		child = value
	case isSlice(value):
		list = toSliceInterfaces(value)
	}
	return child, list
}

func collectNodes(t *testing.T, document string) []ast.Node {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: document})
	if err != nil {
		t.Fatal(err)
	}
	var nodes []ast.Node
	Visit(doc, &VisitorOptions{Enter: func(p VisitFuncParams) (string, interface{}) {
		if node, ok := p.Node.(ast.Node); ok {
			nodes = append(nodes, node)
		}
		return ActionNoChange, nil
	}}, nil)
	return nodes
}

func TestChildren_MatchesReflection(t *testing.T) {
	kitchenSink, err := os.ReadFile("../../testdata/kitchen-sink.graphql")
	if err != nil {
		t.Fatal(err)
	}
	documents := []string{
		string(kitchenSink),
		// Fields left unset: no name, alias, arguments, directives,
		// selection set or type condition.
		`{ a ... { b } } query ($v: [Int!] = [1, [2]], $o: In = {k: {l: null}}) { a(x: $v, y: $o) }`,
	}
	executable := map[string]bool{
		kinds.Document: true, kinds.OperationDefinition: true, kinds.VariableDefinition: true,
		kinds.Variable: true, kinds.SelectionSet: true, kinds.Field: true, kinds.Argument: true,
		kinds.FragmentSpread: true, kinds.InlineFragment: true, kinds.FragmentDefinition: true,
		kinds.Directive: true, kinds.Named: true, kinds.List: true, kinds.NonNull: true,
		kinds.ListValue: true, kinds.ObjectValue: true, kinds.ObjectField: true,
	}
	// Fields that hold a nil pointer, alone or inside an interface or a list,
	// which no parsed document has.
	nodes := []ast.Node{
		&ast.Argument{Kind: kinds.Argument, Value: (*ast.Variable)(nil)},
		&ast.List{Kind: kinds.List, Type: (*ast.Named)(nil)},
		&ast.VariableDefinition{Kind: kinds.VariableDefinition, Type: (*ast.NonNull)(nil), DefaultValue: (*ast.IntValue)(nil)},
		&ast.SelectionSet{Kind: kinds.SelectionSet, Selections: []ast.Selection{(*ast.Field)(nil), nil}},
		&ast.Field{Kind: kinds.Field, Arguments: []*ast.Argument{nil}},
		&ast.Document{Kind: kinds.Document, Definitions: []ast.Node{nil, (*ast.OperationDefinition)(nil)}},
	}
	for _, document := range documents {
		nodes = append(nodes, collectNodes(t, document)...)
	}
	seen := map[string]bool{}
	for _, node := range nodes {
		kind := node.GetKind()
		seen[kind] = true
		keys := append([]string{"Kind", "Loc", "Missing"}, QueryDocumentKeys[kind]...)
		for _, key := range keys {
			child, list, ok := children(node, key)
			inKeyMap := key != "Kind" && key != "Loc" && key != "Missing"
			// A pointer to a slice is left to reflection.
			pointerToSlice := kind == kinds.VariableDefinition && key == "Directives"
			known := executable[kind] && inKeyMap && !pointerToSlice
			if ok != known {
				t.Errorf("children(%s, %q): ok is %v, want %v", kind, key, ok, known)
			}
			if !ok {
				continue
			}
			wantChild, wantList := childrenByReflection(node, key)
			if isNilNode(child) != isNilNode(wantChild) || (!isNilNode(child) && interface{}(child) != wantChild) {
				t.Errorf("children(%s, %q): node %v, want %v", kind, key, child, wantChild)
			}
			if !reflect.DeepEqual(list, wantList) {
				t.Errorf("children(%s, %q): list %v, want %v", kind, key, list, wantList)
			}
		}
	}
	for kind := range executable {
		if !seen[kind] {
			t.Errorf("no %s node in the documents", kind)
		}
	}
}

func TestChildren_OfAList(t *testing.T) {
	name := &ast.Name{Kind: kinds.Name, Value: "a"}
	list := []interface{}{name, "not a node", (*ast.Name)(nil)}

	if child, _, ok := children(list, 0); !ok || child != ast.Node(name) {
		t.Errorf("element 0: %v, %v; want the node", child, ok)
	}
	// A nil pointer is a node that Visit then finds to be nil.
	if child, _, ok := children(list, 2); !ok || !isNilNode(child) {
		t.Errorf("element 2: %v, %v; want a nil node", child, ok)
	}
	for _, key := range []interface{}{1, 3, -1, "Name"} {
		if _, _, ok := children(list, key); ok {
			t.Errorf("key %v: known, want it left to reflection", key)
		}
	}
}

func TestChildren_UnknownParent(t *testing.T) {
	cases := []struct {
		parent interface{}
		key    interface{}
	}{
		{nil, "Name"},
		// What an edit with a value that is not a node leaves in the tree.
		{map[string]interface{}{"Kind": kinds.Field}, "Name"},
		// A type system definition.
		{&ast.ObjectDefinition{Kind: kinds.ObjectDefinition}, "Name"},
		// A key that is not a field name.
		{&ast.Field{Kind: kinds.Field}, 0},
	}
	for _, c := range cases {
		if _, _, ok := children(c.parent, c.key); ok {
			t.Errorf("children(%T, %v): known, want it left to reflection", c.parent, c.key)
		}
	}
}

func TestChildren_UnsetVariable(t *testing.T) {
	child, list, ok := children(&ast.VariableDefinition{Kind: kinds.VariableDefinition}, "Variable")
	if !ok || child != nil || list != nil {
		t.Errorf("children: %v, %v, %v; want nothing, known", child, list, ok)
	}
}

// A type system definition is not a node children knows, so its fields are
// read through reflection.
func TestVisit_TypeSystemDefinition(t *testing.T) {
	var visited []string
	for _, node := range collectNodes(t, `type A implements B { f(x: Int = 1): [A!] }`) {
		visited = append(visited, node.GetKind())
	}
	want := []string{
		kinds.Document, kinds.ObjectDefinition, kinds.Name, kinds.Named, kinds.Name,
		kinds.FieldDefinition, kinds.Name, kinds.InputValueDefinition, kinds.Name,
		kinds.Named, kinds.Name, kinds.IntValue, kinds.List, kinds.NonNull, kinds.Named, kinds.Name,
	}
	if !reflect.DeepEqual(visited, want) {
		t.Errorf("visited %v, want %v", visited, want)
	}
}
