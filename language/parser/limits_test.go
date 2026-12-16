package parser_test

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

func expectLimitError(t *testing.T, err error, message string, line, column int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %q, got no error", message)
	}
	e, ok := err.(*gqlerrors.Error)
	if !ok {
		t.Fatalf("expected *gqlerrors.Error, got %T: %v", err, err)
	}
	if !strings.HasPrefix(e.Message, "Syntax Error GraphQL") || !strings.Contains(e.Message, message) {
		t.Errorf("message = %q, want a syntax error with %q", e.Message, message)
	}
	want := []location.SourceLocation{{Line: line, Column: column}}
	if len(e.Locations) != 1 || e.Locations[0] != want[0] {
		t.Errorf("locations = %v, want %v", e.Locations, want)
	}
}

func TestParseMaxTokens(t *testing.T) {
	const doc = "{ foo # comments are not tokens\n bar }"
	if _, err := parser.Parse(parser.ParseParams{Source: doc, Options: parser.ParseOptions{MaxTokens: 4}}); err != nil {
		t.Fatalf("4 tokens with MaxTokens 4: %v", err)
	}
	_, err := parser.Parse(parser.ParseParams{Source: doc, Options: parser.ParseOptions{MaxTokens: 3}})
	expectLimitError(t, err, "Document contains more than 3 tokens. Parsing aborted.", 2, 6)

	_, err = parser.Parse(parser.ParseParams{Source: "{ foo }", Options: parser.ParseOptions{MaxTokens: 1}})
	expectLimitError(t, err, "Document contains more than 1 tokens. Parsing aborted.", 1, 3)

	_, err = parser.ParseValue(parser.ParseParams{Source: "[1, 2, 3]", Options: parser.ParseOptions{MaxTokens: 3}})
	expectLimitError(t, err, "Document contains more than 3 tokens. Parsing aborted.", 1, 8)
}

func TestParseMaxTokensFirstToken(t *testing.T) {
	_, err := parser.Parse(parser.ParseParams{Source: "{ foo }", Options: parser.ParseOptions{MaxTokens: -1}})
	if err != nil {
		t.Fatalf("a negative MaxTokens is no limit: %v", err)
	}
	_, err = parser.ParseValue(parser.ParseParams{Source: "1", Options: parser.ParseOptions{MaxTokens: 1}})
	if err != nil {
		t.Fatalf("1 token with MaxTokens 1: %v", err)
	}
}

func TestParseMaxDepth(t *testing.T) {
	for _, test := range []struct {
		name   string
		doc    string
		depth  int
		line   int
		column int
	}{
		{"selection sets", "{ a { b { c } } }", 3, 1, 9},
		{"siblings do not add up", "{ a { b } c { d } e { f } }", 2, 0, 0},
		{"list values", "{ f(a: [[[1]]]) }", 4, 1, 10},
		{"object values", "{ f(a: {b: {c: 1}}) }", 3, 1, 12},
		{"list types", "query ($v: [[[Int]]]) { a }", 3, 1, 14},
		{"type definitions", "type Q { f(a: [[Int]]): [Int] }", 2, 1, 16},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parser.Parse(parser.ParseParams{Source: test.doc, Options: parser.ParseOptions{MaxDepth: test.depth}}); err != nil {
				t.Fatalf("depth %d with MaxDepth %d: %v", test.depth, test.depth, err)
			}
			if test.line == 0 {
				return
			}
			_, err := parser.Parse(parser.ParseParams{Source: test.doc, Options: parser.ParseOptions{MaxDepth: test.depth - 1}})
			expectLimitError(t, err, "Document contains more than "+strconv.Itoa(test.depth-1)+" levels of nesting. Parsing aborted.", test.line, test.column)
		})
	}
	_, err := parser.ParseValue(parser.ParseParams{Source: "[[1]]", Options: parser.ParseOptions{MaxDepth: 1}})
	expectLimitError(t, err, "Document contains more than 1 levels of nesting. Parsing aborted.", 1, 2)
}

func TestParseMaxDepthDeepDocument(t *testing.T) {
	const n = 1 << 18
	for _, doc := range []string{
		"{ f(a: " + strings.Repeat("[", n) + strings.Repeat("]", n) + ") }",
		strings.Repeat("{ a ", n) + strings.Repeat("}", n),
	} {
		_, err := parser.Parse(parser.ParseParams{Source: doc, Options: parser.ParseOptions{MaxDepth: 100}})
		if err == nil || !strings.Contains(err.Error(), "more than 100 levels of nesting") {
			t.Fatalf("expected the depth error, got %v", err)
		}
	}
}

func TestParseWithoutLimits(t *testing.T) {
	const n = 500
	doc := strings.Repeat("{ a ", n) + strings.Repeat("}", n)
	if _, err := parser.Parse(parser.ParseParams{Source: doc}); err != nil {
		t.Fatalf("zero ParseOptions must not limit depth: %v", err)
	}
}

// repeatParts joins part(i) for i from 0 to n-1 with spaces.
func repeatParts(n int, part func(i int) string) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(part(i))
		b.WriteByte(' ')
	}
	return b.String()
}

// TestParseCostIsLinear parses documents of the shapes a client controls at
// two sizes, with the default limits and without a token limit, and
// requires the cost to grow linearly with them.
func TestParseCostIsLinear(t *testing.T) {
	tests := []struct {
		name     string
		n        int
		document func(n int) string
	}{
		{"fields", 8000, func(n int) string {
			return "{ " + repeatParts(n, func(int) string { return "name" }) + "}"
		}},
		{"aliases", 8000, func(n int) string {
			return "{ " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: name", i) }) + "}"
		}},
		{"nesting", 200, func(n int) string {
			return strings.Repeat("{ a ", n) + strings.Repeat("}", n)
		}},
		{"arguments", 4000, func(n int) string {
			return "{ f(" + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: %d", i, i) }) + ") }"
		}},
		{"list value", 20000, func(n int) string {
			return "{ f(a: [" + repeatParts(n, func(int) string { return `"x"` }) + "]) }"
		}},
		{"nested list value", 200, func(n int) string {
			return "{ f(a: " + strings.Repeat("[", n) + "1" + strings.Repeat("]", n) + ") }"
		}},
		{"object value", 4000, func(n int) string {
			return "{ f(a: {" + repeatParts(n, func(i int) string { return fmt.Sprintf("f%d: 1", i) }) + "}) }"
		}},
		{"string", 200000, func(n int) string {
			return `{ f(a: "` + strings.Repeat(`x\u0041`, n/7) + `") }`
		}},
		{"block string", 20000, func(n int) string {
			return `{ f(a: """` + strings.Repeat("  line\n", n) + `""") }`
		}},
		{"comments", 20000, func(n int) string {
			return strings.Repeat("# comment\n", n) + "{ a }"
		}},
		{"variables", 4000, func(n int) string {
			return "query Q(" + repeatParts(n, func(i int) string { return fmt.Sprintf("$v%d: [Int!] = [1]", i) }) + ") { a }"
		}},
		{"directives", 4000, func(n int) string {
			return "{ a " + repeatParts(n, func(i int) string { return fmt.Sprintf("@d%d(if: true)", i) }) + "}"
		}},
		{"definitions", 4000, func(n int) string {
			return repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d { a } fragment F%d on T { b }", i, i) })
		}},
		{"type system", 2000, func(n int) string {
			return repeatParts(n, func(i int) string {
				return fmt.Sprintf(`"description" type T%d implements I & J @d { f(a: Int = 1): [T%d!]! } union U%d = A | B`, i, i, i)
			})
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, test.n, func(n int) func() {
				source := test.document(n)
				// The last definition ends where the source does, so that the whole
				// source is parsed.
				end := len(strings.TrimRight(source, " "))
				return func() {
					document, err := parser.Parse(parser.ParseParams{Source: source})
					if err != nil || document == nil || len(document.Definitions) == 0 ||
						document.Definitions[len(document.Definitions)-1].GetLoc().End != end {
						t.Fatalf("size %d: %v, %v", n, document, err)
					}
				}
			})
		})
	}
}

// FuzzParse parses documents, executable and type system: no document may
// make the parser panic, or take more time or memory than its budget.
func FuzzParse(f *testing.F) {
	for _, name := range []string{"../../testdata/kitchen-sink.graphql", "../../testdata/schema-kitchen-sink.graphql"} {
		body, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(body))
	}
	for _, document := range []string{
		`query Q($a: [Int!]! = [1] @d) { f(a: $a, b: {c: [null, true, 1.5e3]}) @include(if: true) { ...F ... on T { g } } }`,
		`"""description""" type T implements I & J @d { f(a: Int = 1 @d): [T!]! } extend schema @d { query: Q }`,
		`{ f(a: """block "string" with \""" quotes""", b: "\u00e9\n") }`,
		`{ a { b { c { d { e { f { g } } } } } } }`,
		`# comment` + "\n" + `{ a, b, , c }`,
		`{ f(a: [[[[[[1]]]]]]) }`,
		`{`,
		`"unterminated`,
	} {
		f.Add(document)
	}
	f.Fuzz(func(t *testing.T, document string) {
		testutil.ExpectWithinBudget(t, len(document), func() {
			parser.Parse(parser.ParseParams{Source: document})
		})
	})
}
