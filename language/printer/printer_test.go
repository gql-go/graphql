package printer_test

import (
	"os"
	"reflect"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/testutil"
)

func TestPrintTypeSystemExtensions(t *testing.T) {
	const input = `extend schema @tag
extend type Query @tag
extend scalar Date @specifiedBy(url: "https://example.com/date")
extend interface Node { name: String }
extend union Media = | Book | Film
extend enum Color { BLUE }
extend input Filter { limit: Int }`
	parseSDL := func(sdl string) *ast.Document {
		t.Helper()
		doc, err := parser.ParseSDL(parser.ParseParams{Source: sdl, Options: parser.ParseOptions{NoLocation: true}})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	doc := parseSDL(input)
	printed, ok := printer.Print(doc).(string)
	if !ok {
		t.Fatalf("expected SDL string")
	}
	roundTrip := parseSDL(printed)
	if !reflect.DeepEqual(doc, roundTrip) {
		t.Fatalf("type system extensions did not round trip:\n%s", printed)
	}
}

func parse(t *testing.T, query string) *ast.Document {
	astDoc, err := parser.Parse(parser.ParseParams{
		Source: query,
		Options: parser.ParseOptions{
			NoLocation: true,
		},
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	return astDoc
}

func TestPrinter_DoesNotAlterAST(t *testing.T) {
	b, err := os.ReadFile("../testdata/kitchen-sink.graphql")
	if err != nil {
		t.Fatalf("unable to load kitchen-sink.graphql")
	}

	query := string(b)
	astDoc := parse(t, query)

	astDocBefore := testutil.ASTToJSON(t, astDoc)

	_ = printer.Print(astDoc)

	astDocAfter := testutil.ASTToJSON(t, astDoc)

	_ = testutil.ASTToJSON(t, astDoc)

	if !reflect.DeepEqual(astDocAfter, astDocBefore) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(astDocBefore, astDocAfter))
	}
}

func TestPrinter_PrintsMinimalAST(t *testing.T) {
	astDoc := ast.NewField(&ast.Field{
		Name: ast.NewName(&ast.Name{
			Value: "foo",
		}),
	})
	results := printer.Print(astDoc)
	expected := "foo"
	if !reflect.DeepEqual(results, expected) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, results))
	}
}

func TestPrinter_UnprintableNodeReturnsNil(t *testing.T) {
	for _, tc := range []struct {
		name string
		node ast.Node
	}{
		{"field without a name", &ast.Field{}},
		{"nil node", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := printer.Print(tc.node); got != nil {
				t.Fatalf("Print = %#v, want nil", got)
			}
			if _, ok := printer.Print(tc.node).(string); ok {
				t.Fatal("the two-value type assertion reports a string")
			}
		})
	}
}

// TestPrinter_ProducesHelpfulErrorMessages
// Skipped, can't figure out how to pass in an invalid astDoc, which is already strongly-typed

func TestPrinter_CorrectlyPrintsNonQueryOperationsWithoutName(t *testing.T) {

	// Test #1
	queryAstShorthanded := `query { id, name }`
	expected := `{
  id
  name
}
`
	astDoc := parse(t, queryAstShorthanded)
	results := printer.Print(astDoc)

	if !reflect.DeepEqual(expected, results) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, results))
	}

	// Test #2
	mutationAst := `mutation { id, name }`
	expected = `mutation {
  id
  name
}
`
	astDoc = parse(t, mutationAst)
	results = printer.Print(astDoc)

	if !reflect.DeepEqual(expected, results) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, results))
	}

	// Test #3
	queryAstWithArtifacts := `query ($foo: TestType) @testDirective { id, name }`
	expected = `query ($foo: TestType) @testDirective {
  id
  name
}
`
	astDoc = parse(t, queryAstWithArtifacts)
	results = printer.Print(astDoc)

	if !reflect.DeepEqual(expected, results) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, results))
	}

	// Test #4
	mutationAstWithArtifacts := `mutation ($foo: TestType) @testDirective { id, name }`
	expected = `mutation ($foo: TestType) @testDirective {
  id
  name
}
`
	astDoc = parse(t, mutationAstWithArtifacts)
	results = printer.Print(astDoc)

	if !reflect.DeepEqual(expected, results) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, results))
	}
}

func TestPrinter_PrintsKitchenSink(t *testing.T) {
	b, err := os.ReadFile("../testdata/kitchen-sink.graphql")
	if err != nil {
		t.Fatalf("unable to load kitchen-sink.graphql")
	}

	query := string(b)
	astDoc := parse(t, query)
	expected := `query namedQuery($foo: ComplexFooType, $bar: Bar = DefaultBarValue) {
  customUser: user(id: [987, 654]) {
    id
    ... on User @defer {
      field2 {
        id
        alias: field1(first: 10, after: $foo) @include(if: $foo) {
          id
          ...frag
        }
      }
    }
    ... @skip(unless: $foo) {
      id
    }
    ... {
      id
    }
  }
}

mutation favPost {
  fav(post: 123) @defer {
    post {
      id
    }
  }
}

subscription PostFavSubscription($input: StoryLikeSubscribeInput) {
  postFavSubscribe(input: $input) {
    post {
      favers {
        count
      }
      favSentence {
        text
      }
    }
  }
}

fragment frag on Follower {
  foo(size: $size, bar: $b, obj: {key: "value"})
}

{
  unnamed(truthyVal: true, falseyVal: false)
  query
}
`
	results := printer.Print(astDoc)

	if !reflect.DeepEqual(expected, results) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, results))
	}
}

func TestPrinter_CorrectlyPrintsStringArgumentsWithProperQuoting(t *testing.T) {
	queryAst := `query { foo(jsonStr: "{\"foo\": \"bar\"}") }`
	expected := `{
  foo(jsonStr: "{\"foo\": \"bar\"}")
}
`
	astDoc := parse(t, queryAst)
	results := printer.Print(astDoc)

	if !reflect.DeepEqual(expected, results) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, results))
	}
}

func TestPrinter_TypeSystemExtensionNilDefinition(t *testing.T) {
	node := ast.NewTypeSystemExtension(nil, nil)
	if got := printer.Print(node); got != nil {
		t.Fatalf("expected nil result, got %#v", got)
	}
}

func TestPrinter_StringValueEscapes(t *testing.T) {
	raw := "a\ab\vc\bd\x00"
	want := `"a\u0007b\u000Bc\bd\u0000"`
	val := ast.NewStringValue(&ast.StringValue{Value: raw})
	if got := printer.Print(val); got != want {
		t.Fatalf("standalone StringValue: got %v, want %v", got, want)
	}
	doc := ast.NewDocument(&ast.Document{
		Definitions: []ast.Node{
			ast.NewScalarDefinition(&ast.ScalarDefinition{
				Name: ast.NewName(&ast.Name{Value: "S"}),
				Directives: []*ast.Directive{
					ast.NewDirective(&ast.Directive{
						Name: ast.NewName(&ast.Name{Value: "d"}),
						Arguments: []*ast.Argument{
							ast.NewArgument(&ast.Argument{Name: ast.NewName(&ast.Name{Value: "x"}), Value: val}),
						},
					}),
				},
			}),
		},
	})
	wantDoc := "scalar S @d(x: " + want + ")\n"
	if got := printer.Print(doc); got != wantDoc {
		t.Fatalf("document StringValue: got %q, want %q", got, wantDoc)
	}
}

func BenchmarkPrint(b *testing.B) {
	q, err := os.ReadFile("../testdata/kitchen-sink.graphql")
	if err != nil {
		b.Fatalf("unable to load kitchen-sink.graphql")
	}

	query := string(q)

	astDoc, err := parser.Parse(parser.ParseParams{
		Source: query,
		Options: parser.ParseOptions{
			NoLocation: true,
		},
	})
	if err != nil {
		b.Fatalf("Parse failed: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = printer.Print(astDoc)
	}
}

// A definition prints with the block it was parsed with, or without one, so
// that the text parses to the same definition again.
func TestPrinter_DefinitionsWithoutABlock(t *testing.T) {
	type parse = func(parser.ParseParams) (*ast.Document, error)
	for _, source := range []string{
		"type Foo", "type Foo implements I @d", "interface I", "input In @d", "enum E", "union U",
		"extend type Foo @d", "extend type Foo implements I",
		"\"\"\"Described\"\"\"\ntype Foo",
	} {
		for name, parse := range map[string]parse{"Parse": parser.Parse, "ParseSDL": parser.ParseSDL} {
			document, err := parse(parser.ParseParams{Source: source})
			if err != nil {
				t.Fatalf("%s(%q): %v", name, source, err)
			}
			if got := printer.Print(document); got != source+"\n" {
				t.Errorf("%s(%q) prints as %q", name, source, got)
			}
		}
	}
	for _, source := range []string{"type Foo {}", "interface I {}", "input In {}", "enum E {}", "extend type Foo {}"} {
		document, err := parser.Parse(parser.ParseParams{Source: source})
		if err != nil {
			t.Fatalf("Parse(%q): %v", source, err)
		}
		if got := printer.Print(document); got != source+"\n" {
			t.Errorf("Parse(%q) prints as %q", source, got)
		}
	}
	// Only ParseSDL accepts these extensions.
	for _, source := range []string{
		"extend interface I @d", "extend interface I implements J", "extend enum E @d", "extend input In @d",
		"extend union U @d", "extend schema @d",
	} {
		document, err := parser.ParseSDL(parser.ParseParams{Source: source})
		if err != nil {
			t.Fatalf("ParseSDL(%q): %v", source, err)
		}
		if got := printer.Print(document); got != source+"\n" {
			t.Errorf("ParseSDL(%q) prints as %q", source, got)
		}
	}
	name := ast.NewName(&ast.Name{Value: "Foo"})
	omitted := ast.NewObjectDefinition(&ast.ObjectDefinition{Name: name})
	empty := ast.NewObjectDefinition(&ast.ObjectDefinition{Name: name, Fields: []*ast.FieldDefinition{}})
	for want, node := range map[string]ast.Node{
		"type Foo":           omitted,
		"type Foo {}":        empty,
		"extend type Foo {}": ast.NewTypeExtensionDefinition(&ast.TypeExtensionDefinition{Definition: empty}),
		// The extensions of ParseSDL have no empty block.
		"extend type Foo": ast.NewTypeSystemExtension(empty, nil),
	} {
		if got := printer.Print(node); got != want {
			t.Errorf("a definition built by hand prints as %q, want %q", got, want)
		}
	}
}
