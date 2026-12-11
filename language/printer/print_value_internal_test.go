package printer

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

// reducerPrint is Print as it was before the value path, copied verbatim. The
// value its deferred function returns is discarded, so a panic yields nil.
func reducerPrint(astNode ast.Node) (printed interface{}) {
	defer func() interface{} {
		if r := recover(); r != nil {
			return fmt.Sprintf("%v", astNode)
		}
		return printed
	}()
	printed = visitor.Visit(astNode, &visitor.VisitorOptions{
		LeaveKindMap: printDocASTReducer,
	}, nil)
	return printed
}

func TestPrint_ValueMatchesReducer(t *testing.T) {
	sources := []string{
		`1`, `-2.5e3`, `"plain"`, `""`, `"quote \" backslash \\ tab \t newline \n"`, `"unicode café 世界 \u0007"`,
		`true`, `false`, `null`, `RED`, `$var`,
		`[]`, `{}`, `[1, 2, 3]`, `[[1], [], [[2, 3]]]`, `["a", null, RED, $v]`,
		`{a: 1, b: "x", c: [1, {d: null}], e: {f: {g: $h}}}`,
		`[{a: [{b: [1]}]}, {}]`,
		`"""block
  string"""`,
		strings.Repeat("[", 50) + `{x: "deep"}` + strings.Repeat("]", 50),
	}
	for _, src := range sources {
		value, err := parser.ParseValue(parser.ParseParams{Source: src})
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got, want := Print(value), reducerPrint(value); got != want {
			t.Errorf("%s:\n got  %#v\n want %#v", src, got, want)
		}
	}

	name := func(v string) *ast.Name { return ast.NewName(&ast.Name{Value: v}) }
	intValue := func(v string) *ast.IntValue { return ast.NewIntValue(&ast.IntValue{Value: v}) }
	field := func(n *ast.Name, v ast.Value) *ast.ObjectField {
		return ast.NewObjectField(&ast.ObjectField{Name: n, Value: v})
	}
	handBuilt := []ast.Value{
		ast.NewListValue(&ast.ListValue{Values: []ast.Value{intValue(""), intValue("1"), ast.NewEnumValue(&ast.EnumValue{Value: ""}), ast.NewFloatValue(&ast.FloatValue{Value: ""})}}),
		ast.NewListValue(&ast.ListValue{Values: []ast.Value{intValue("")}}),
		ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{field(name("a"), intValue(""))}}),
		ast.NewVariable(&ast.Variable{}),
		ast.NewListValue(&ast.ListValue{Values: []ast.Value{ast.NewVariable(&ast.Variable{})}}),
		ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{field(name("a"), nil)}}),
		ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{field(nil, intValue("1"))}}),
		ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{nil}}),
		// Without Kind, the reducer cannot dispatch; the result must not change.
		&ast.IntValue{Value: "1"},
		&ast.ListValue{Values: []ast.Value{intValue("1")}},
		ast.NewListValue(&ast.ListValue{Values: []ast.Value{&ast.IntValue{Value: "1"}}}),
		ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{{Name: name("a"), Value: intValue("1")}}}),
		ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{field(&ast.Name{Value: "a"}, intValue("1"))}}),
		ast.NewVariable(&ast.Variable{Name: &ast.Name{Value: "v"}}),
		(*ast.IntValue)(nil),
		ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{field(name("a"), &ast.IntValue{Value: "1"})}}),
		otherValue{},
		ast.NewListValue(&ast.ListValue{Values: []ast.Value{otherValue{}}}),
		// An empty value whose Kind is another node's prints by that Kind.
		ast.NewListValue(&ast.ListValue{Values: []ast.Value{&ast.IntValue{Kind: kinds.NullValue}, &ast.FloatValue{Kind: kinds.NullValue}, &ast.EnumValue{Kind: kinds.NullValue}}}),
	}
	for i, value := range handBuilt {
		if got, want := Print(value), reducerPrint(value); got != want {
			t.Errorf("hand-built value %d:\n got  %#v\n want %#v", i, got, want)
		}
	}
}

// The fixed keys the value path expects are the visitor's defaults.
func TestPrint_ValueKeysMatchVisitor(t *testing.T) {
	for kind, expected := range valueKeys {
		current, ok := visitor.QueryDocumentKeys[kind]
		if !ok || !reflect.DeepEqual(append([]string{}, current...), append([]string{}, expected...)) {
			t.Errorf("visitor.QueryDocumentKeys[%s] = %v, want %v", kind, current, expected)
		}
	}
}

// An application that changes visitor.QueryDocumentKeys, at any time, changes
// what the reducer prints; the value path then leaves values to the reducer.
func TestPrint_ValueFollowsQueryDocumentKeys(t *testing.T) {
	value, err := parser.ParseValue(parser.ParseParams{Source: `[1, {a: [2]}]`})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{kinds.ListValue, kinds.ObjectValue, kinds.ObjectField} {
		saved, had := visitor.QueryDocumentKeys[kind]
		visitor.QueryDocumentKeys[kind] = []string{}
		got, want := Print(value), reducerPrint(value)
		if had {
			visitor.QueryDocumentKeys[kind] = saved
		} else {
			delete(visitor.QueryDocumentKeys, kind)
		}
		if got != want {
			t.Errorf("with no %s children: got %#v, want %#v", kind, got, want)
		}
	}
	saved := visitor.QueryDocumentKeys[kinds.ListValue]
	visitor.QueryDocumentKeys[kinds.ListValue] = []string{"Fields"}
	got, want := Print(value), reducerPrint(value)
	visitor.QueryDocumentKeys[kinds.ListValue] = saved
	if got != want {
		t.Errorf("with ListValue keys replaced: got %#v, want %#v", got, want)
	}
	delete(visitor.QueryDocumentKeys, kinds.IntValue)
	got, want = Print(value), reducerPrint(value)
	visitor.QueryDocumentKeys[kinds.IntValue] = []string{}
	if got != want {
		t.Errorf("without IntValue keys: got %#v, want %#v", got, want)
	}
}

// Printing a deeply nested value used to be quadratic in its depth.
func TestPrint_DeeplyNestedValue(t *testing.T) {
	// The parser stops at 1000 levels, so the value is built by hand, as a
	// program building a document may do.
	depth := 50000
	var value ast.Value = ast.NewIntValue(&ast.IntValue{Value: "1"})
	for i := 0; i < depth; i++ {
		value = ast.NewListValue(&ast.ListValue{Values: []ast.Value{value}})
	}
	start := time.Now()
	printed, _ := Print(value).(string)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("printing took %v", elapsed)
	}
	if len(printed) != 2*depth+1 {
		t.Errorf("printed %d bytes, want %d", len(printed), 2*depth+1)
	}
}

// otherValue is a Value type the printer does not know.
type otherValue struct{}

func (otherValue) GetValue() interface{} { return nil }
func (otherValue) GetKind() string       { return "" }
func (otherValue) GetLoc() *ast.Location { return nil }
