package graphql_test

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

// TestErrorLocationCostIsLinear makes documents with many errors, from
// validation and from execution, and requires four times the errors to
// allocate less than eight times as much, where locating each error by
// scanning the document allocates sixteen times as much.
func TestErrorLocationCostIsLinear(t *testing.T) {
	failing := &graphql.Field{
		Type:    graphql.String,
		Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errors.New("failed") },
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"fail": failing,
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	documents := []struct {
		name     string
		generate func(n int) string
	}{
		{name: "unknown fields", generate: func(n int) string {
			// Distinct names, which the rule on overlapping fields does not
			// compare.
			var b strings.Builder
			b.WriteString("{")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "\n  u%d", i)
			}
			b.WriteString("\n}")
			return b.String()
		}},
		{name: "failing resolvers", generate: func(n int) string {
			var b strings.Builder
			b.WriteString("{")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "\n  a%d: fail", i)
			}
			b.WriteString("\n}")
			return b.String()
		}},
	}
	measure := func(query string, n int) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		// Every error is located, past the limit of validation errors.
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationOptions: graphql.ValidationOptions{MaxErrors: -1}})
		runtime.ReadMemStats(&after)
		if len(result.Errors) != n {
			t.Fatalf("%d errors, want %d", len(result.Errors), n)
		}
		if last := result.Errors[n-1].Locations; len(last) != 1 || last[0].Line != n+1 || last[0].Column != 3 {
			t.Fatalf("the last error is at %v, want line %d, column 3", last, n+1)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	n := 2000
	if raceEnabled {
		n = 500
	}
	for _, d := range documents {
		t.Run(d.name, func(t *testing.T) {
			small := measure(d.generate(n), n)
			large := measure(d.generate(4*n), 4*n)
			if large > 8*small {
				t.Fatalf("%d errors allocated %d bytes, %d allocated %d", n, small, 4*n, large)
			}
			t.Logf("%d errors allocated %d bytes, %d allocated %d (%.2fx)", n, small, 4*n, large, float64(large)/float64(small))
		})
	}
}
