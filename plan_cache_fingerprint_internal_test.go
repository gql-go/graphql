package graphql

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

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

// The operation name of a request, chosen by the caller, cannot reach into the
// rest of the key: a name built from the start of another document's key, with
// the rest of that key as its query, does not share the entry.
func TestPlanCache_OperationNameCannotReachIntoTheKey(t *testing.T) {
	deleted := 0
	schema, err := NewSchema(SchemaConfig{
		Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
			"hello": &Field{Type: String, Resolve: func(ResolveParams) (interface{}, error) { return "world", nil }},
		}}),
		Mutation: NewObject(ObjectConfig{Name: "Mutation", Fields: Fields{
			"deleteAccount": &Field{
				Type: Boolean,
				Args: FieldConfigArgument{"reasons": &ArgumentConfig{Type: NewList(String)}},
				Resolve: func(ResolveParams) (interface{}, error) {
					deleted++
					return true, nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	// A list holding a variable is not extracted, so the string stays in the key.
	mutation := `mutation ($v: String) { deleteAccount(reasons: ["\u0000raw:{ hello } #", $v]) }`
	doc, err := parser.Parse(parser.ParseParams{Source: mutation})
	if err != nil {
		t.Fatal(err)
	}
	normDoc, _, key, err := normalizeDocument(&schema, doc, "")
	if err != nil || normDoc == nil {
		t.Fatal(err)
	}
	at := strings.Index(key, "\x00raw:")
	if at < 0 {
		t.Fatalf("key %q does not hold the string", key)
	}
	operationName, query := "\x00"+key[:at], key[at+len("\x00raw:"):]

	cache := NewPlanCache(PlanCacheOptions{Normalize: true})
	if pr := cache.Get(&schema, mutation, ""); pr.Plan == nil {
		t.Fatalf("mutation: %v", pr.Errors)
	}
	pr := cache.Get(&schema, query, operationName)
	if pr.Plan != nil {
		ExecutePlan(pr.Plan, ExecuteParams{Schema: schema, Args: pr.SynthArgs})
	}
	if hits, _ := cache.HitsMisses(); hits != 0 || deleted != 0 {
		t.Errorf("query %q with operation name %q: hits = %d, mutation ran %d times; want 0 and 0", query, operationName, hits, deleted)
	}
}
