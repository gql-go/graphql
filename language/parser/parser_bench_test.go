package parser_test

import (
	"fmt"
	"testing"

	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

var benchmarkDocuments = []struct{ name, query string }{
	{"Hello", `{ hello }`},
	{"Typical", `query Orders($first: Int = 10, $after: String, $status: [OrderStatus!]) {
  viewer { id name email }
  orders(first: $first, after: $after, filter: {status: $status, minTotal: 10.5, tag: "new"}) {
    pageInfo { hasNextPage endCursor }
    edges {
      cursor
      node {
        ...OrderFields
        customer { id name address { street city country } }
        items(first: 20) { id quantity product { id title price @include(if: true) } }
      }
    }
  }
}
fragment OrderFields on Order { id createdAt total status }
`},
	{"Introspection", testutil.IntrospectionQuery},
	{"Wide1K", "{\n" + repeatParts(1000, func(i int) string { return fmt.Sprintf("  field%d\n", i) }) + "}"},
	{"Args1K", "{\n" + repeatParts(1000, func(i int) string {
		return fmt.Sprintf("  f%d: field(id: %d, name: \"n%d\", on: true, in: {a: [1, 2], b: RED})\n", i, i, i)
	}) + "}"},
}

func BenchmarkParse(b *testing.B) {
	for _, document := range benchmarkDocuments {
		b.Run(document.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(document.query)))
			for i := 0; i < b.N; i++ {
				if _, err := parser.Parse(parser.ParseParams{Source: document.query}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// A name and the locations of it and of its node cost one allocation, and a
// list one, made with its size, besides those of its items.
func TestParse_Allocations(t *testing.T) {
	allocations := func(fields int) float64 {
		query := "{" + repeatParts(fields, func(int) string { return "ff(aa: 11, bb: 22, cc: 33)" }) + "}"
		return testing.AllocsPerRun(20, func() {
			if _, err := parser.Parse(parser.ParseParams{Source: query}); err != nil {
				t.Fatal(err)
			}
		})
	}
	// Two sizes, so that what each parse costs cancels out. A field costs 3
	// allocations: itself, its name with their locations, and the text of the
	// name. So does an argument, and its value 3 more.
	const want = 3 + 3*6 + 1
	if got := (allocations(2000) - allocations(1000)) / 1000; got > want+0.1 {
		t.Errorf("a field with 3 arguments costs %.2f allocations, want %d", got, want)
	}
}
