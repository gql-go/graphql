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

// TestVisit_RemoveAfterConversionToMap checks that a removal still applies
// to a node that an earlier edit of a non-node value, such as a string
// returned for its name, turned into a map.
func TestVisit_RemoveAfterConversionToMap(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ hello(name: "a") }`})
	if err != nil {
		t.Fatal(err)
	}
	edited := visitor.Visit(doc, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Name: {Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
				if _, ok := p.Parent.(*ast.Argument); ok {
					return visitor.ActionUpdate, "renamed"
				}
				return visitor.ActionNoChange, nil
			}},
			kinds.StringValue: {Leave: func(visitor.VisitFuncParams) (string, interface{}) {
				return visitor.ActionUpdate, nil
			}},
		},
	}, nil)
	// The string edit turns the argument, and the nodes above it, into maps,
	// as it always has.
	argument := findMap(edited, func(m map[string]interface{}) bool { return m["Name"] == "renamed" })
	if argument == nil {
		t.Fatalf("no argument named renamed in %v", edited)
	}
	if value, ok := argument["Value"]; !ok || value != nil {
		t.Errorf("argument = %v, want Value nil", argument)
	}
}

// findMap returns the first map in v, searched depth first through maps and
// slices, that match accepts, or nil.
func findMap(v interface{}, match func(map[string]interface{}) bool) map[string]interface{} {
	switch v := v.(type) {
	case map[string]interface{}:
		if match(v) {
			return v
		}
		for _, child := range v {
			if found := findMap(child, match); found != nil {
				return found
			}
		}
	case []interface{}:
		for _, child := range v {
			if found := findMap(child, match); found != nil {
				return found
			}
		}
	}
	return nil
}

// TestVisit_NilPointerOfOtherTypeIsAValue checks that a nil pointer of a type
// that is not a node, returned with ActionUpdate, is a value, as any other
// value that is not a node, and not a removal.
func TestVisit_NilPointerOfOtherTypeIsAValue(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ hello(name: "a") }`})
	if err != nil {
		t.Fatal(err)
	}
	edited := visitor.Visit(doc, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.StringValue: {Leave: func(visitor.VisitFuncParams) (string, interface{}) {
				return visitor.ActionUpdate, (*string)(nil)
			}},
		},
	}, nil)
	argument := findMap(edited, func(m map[string]interface{}) bool {
		_, ok := m["Value"].(*string)
		return ok
	})
	if argument == nil {
		t.Errorf("no argument holding the *string in %v", edited)
	}
}

// valueNode is a node defined outside the ast package, with value receivers,
// as code that visits its own trees with a KeyMap can define.
type valueNode struct {
	Kind  string
	Inner *ast.Name
}

func (n valueNode) GetKind() string       { return n.Kind }
func (n valueNode) GetLoc() *ast.Location { return nil }

// TestVisit_RemoveInValueNode checks that a removal in a node that is a
// struct value turns it into a map with nil under the key, as values that
// are not nodes do, instead of panicking.
func TestVisit_RemoveInValueNode(t *testing.T) {
	root := valueNode{Kind: "Wrapper", Inner: ast.NewName(&ast.Name{Value: "x"})}
	edited := visitor.Visit(root, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Name: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
				return visitor.ActionUpdate, nil
			}},
		},
	}, visitor.KeyMap{"Wrapper": {"Inner"}, kinds.Name: {}})
	m, ok := edited.(map[string]interface{})
	if !ok {
		t.Fatalf("Visit returned %T, want a map", edited)
	}
	if inner, ok := m["Inner"]; !ok || inner != nil || m["Kind"] != "Wrapper" {
		t.Errorf("result = %v, want Kind Wrapper and Inner nil", m)
	}
}

// mapNode is a node of a named map type, which convertMap does not take.
type mapNode map[string]interface{}

func (n mapNode) GetKind() string       { return "MapNode" }
func (n mapNode) GetLoc() *ast.Location { return nil }

// TestVisit_RemoveInMapNodePanics checks that a removal in a node that is
// neither a struct nor a map[string]interface{} panics with the error of the
// conversion to a map, as for other values that are not nodes.
func TestVisit_RemoveInMapNodePanics(t *testing.T) {
	defer func() {
		r := recover()
		err, ok := r.(error)
		if !ok || err.Error() != "input is not a struct or pointer to struct" {
			t.Errorf("recovered %v, want the conversion error", r)
		}
	}()
	visitor.Visit(mapNode{"Inner": ast.NewName(&ast.Name{Value: "x"})}, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Name: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
				return visitor.ActionUpdate, nil
			}},
		},
	}, visitor.KeyMap{"MapNode": {"Inner"}, kinds.Name: {}})
}
