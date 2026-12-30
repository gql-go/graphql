package graphql

import (
	"runtime"
	"testing"
	"weak"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// otherInput is an input type that variableValue does not know.
type otherInput struct{}

func (otherInput) Name() string        { return "Other" }
func (otherInput) Description() string { return "" }
func (otherInput) String() string      { return "Other" }
func (otherInput) Error() error        { return nil }

// A literal of an input type that variableValue does not know is not
// extracted.
func TestVariableValue_OtherInput(t *testing.T) {
	if _, ok := variableValue(ast.NewStringValue(&ast.StringValue{Value: "x"}), otherInput{}); ok {
		t.Error("extracted a value of an unknown input type")
	}
}

func fingerprintOf(t *testing.T, query string) string {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	for _, def := range doc.Definitions {
		if op, ok := def.(*ast.OperationDefinition); ok {
			return fingerprintDocument(doc, op, "")
		}
	}
	t.Fatalf("%s: no operation", query)
	return ""
}

func TestFingerprintDocument_Distinguishes(t *testing.T) {
	pairs := [][2]string{
		{`{ f @skip(if: true) }`, `{ f @skip(if: false) }`},
		{`{ f }`, `{ f @include(if: true) }`},
		{`{ f @a }`, `{ f @b }`},
		{`{ f @a(x: 1) }`, `{ f @a(x: 2) }`},
		{`{ ... on Q @skip(if: true) { f } }`, `{ ... on Q @skip(if: false) { f } }`},
		{`{ ...F @skip(if: true) } fragment F on Q { f }`, `{ ...F @skip(if: false) } fragment F on Q { f }`},
		{`{ ...F } fragment F on Q @a { f }`, `{ ...F } fragment F on Q @b { f }`},
		{`query @a { f }`, `query @b { f }`},
		{`query($v: Int = 5) { f(v: $v) }`, `query($v: Int = 7) { f(v: $v) }`},
		{`query($v: Int) { f(v: $v) }`, `query($v: Int = 7) { f(v: $v) }`},
		{`query($v: Int = null) { f(v: $v) }`, `query($v: Int = 0) { f(v: $v) }`},
		{`{ f(a: "1,b=s2") }`, `{ f(a: "1", b: "2") }`},
		{`{ f(a: "x") }`, `{ f(a: "x,") }`},
		{`{ f(a: ["1,", "2"]) }`, `{ f(a: ["1", ",2"]) }`},
		{`{ f }`, `{ f } fragment Unused on Q { f }`},
		{`{ f } fragment A on Q { f }`, `{ f } fragment B on Q { f }`},
		{`{ f } fragment A on Q { f }`, `{ f } fragment A on Q { g }`},
		{`{ f } fragment A on Q { f }`, `{ f } fragment A on Q { f } fragment A on Q { f }`},
		{`query A { f }`, `query A { f } query B { f }`},
		{`query A { f } query B { f }`, `query A { f } query B { g }`},
		{`query A { f } query B { f }`, `query A { f } query C { f }`},
		{`{ f }`, `{ f } type Extra { a: Int }`},
		{`{ f } type Extra { a: Int }`, `{ f } type Extra { b: Int }`},
	}
	for _, p := range pairs {
		if fingerprintOf(t, p[0]) == fingerprintOf(t, p[1]) {
			t.Errorf("same fingerprint for\n  %s\n  %s", p[0], p[1])
		}
	}
}

func TestFingerprintDocument_Equal(t *testing.T) {
	pairs := [][2]string{
		{`{ f @skip(if: true) }`, `{f   @skip( if :true )}`},
		{`query($v: Int = 5) { f(v: $v) }`, `query ($v:Int=5){f(v:$v)}`},
		{`{ f(a: "x") }`, `{ f(a:"x") }`},
	}
	for _, p := range pairs {
		if fingerprintOf(t, p[0]) != fingerprintOf(t, p[1]) {
			t.Errorf("different fingerprints for\n  %s\n  %s", p[0], p[1])
		}
	}
}

// A hand-built document can hold nil arguments and directives.
func TestFingerprintDocument_NilEntries(t *testing.T) {
	field := &ast.Field{
		Name:       &ast.Name{Value: "f"},
		Arguments:  []*ast.Argument{nil, {Name: &ast.Name{Value: "a"}, Value: &ast.IntValue{Value: "1"}}},
		Directives: []*ast.Directive{nil, {Name: &ast.Name{Value: "d"}}},
	}
	op := &ast.OperationDefinition{
		Operation:    ast.OperationTypeQuery,
		SelectionSet: &ast.SelectionSet{Selections: []ast.Selection{field}},
	}
	doc := &ast.Document{Definitions: []ast.Node{op}}
	if got, want := fingerprintDocument(doc, op, ""), fingerprintOf(t, `{ f(a: 1) @d }`); got != want {
		t.Errorf("fingerprint with nil entries = %s, want %s", got, want)
	}
}

// A type definition built in code has no source; each document then gets a key
// of its own instead of sharing one.
func TestFingerprintDocument_DefinitionWithoutSource(t *testing.T) {
	op := &ast.OperationDefinition{
		Operation:    ast.OperationTypeQuery,
		SelectionSet: &ast.SelectionSet{Selections: []ast.Selection{&ast.Field{Name: &ast.Name{Value: "f"}}}},
	}
	document := func() *ast.Document {
		return &ast.Document{Definitions: []ast.Node{op, &ast.ObjectDefinition{Name: &ast.Name{Value: "Extra"}}}}
	}
	first, second := document(), document()
	if fingerprintDocument(first, op, "") == fingerprintDocument(second, op, "") {
		t.Error("two documents with definitions built in code share a key")
	}
}

// A plan is kept with the normalized document, which must not keep the
// literals that variables replaced.
func TestNormalizeDocument_ReleasesTheLiterals(t *testing.T) {
	arguments := FieldConfigArgument{"x": {Type: String}}
	child := NewObject(ObjectConfig{Name: "Child", Fields: Fields{"b": {Type: String, Args: arguments}}})
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
		"a": {Type: child, Args: arguments},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	normalize := func() (*ast.Document, []weak.Pointer[ast.StringValue]) {
		const query = `{ c: a(x: "outer") { b(x: "inner") } }`
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		outer := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
		inner := outer.SelectionSet.Selections[0].(*ast.Field)
		literals := []weak.Pointer[ast.StringValue]{
			weak.Make(outer.Arguments[0].Value.(*ast.StringValue)),
			weak.Make(inner.Arguments[0].Value.(*ast.StringValue)),
		}
		normalized, values, _, err := normalizeDocument(&schema, doc, query, "")
		if err != nil || len(values) != 2 {
			t.Fatalf("got %d values, %v, want 2", len(values), err)
		}
		return normalized, literals
	}
	normalized, literals := normalize()
	runtime.GC()
	for _, literal := range literals {
		if value := literal.Value(); value != nil {
			t.Errorf("the normalized document keeps %q", value.Value)
		}
	}
	runtime.KeepAlive(normalized)
}
