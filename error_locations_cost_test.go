package graphql_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
)

// TestErrorLocationCostIsLinear makes documents with many errors, from
// validation and from execution, and requires four times the errors to cost
// less than eight times as much, where locating each error by scanning the
// document costs sixteen times as much.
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
	measure := func(query string, n int) time.Duration {
		best := time.Duration(0)
		for i := 0; i < 3; i++ {
			start := time.Now()
			// Every error is located, past the limit of validation errors.
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationOptions: graphql.ValidationOptions{MaxErrors: -1}})
			elapsed := time.Since(start)
			if len(result.Errors) != n {
				t.Fatalf("%d errors, want %d", len(result.Errors), n)
			}
			if last := result.Errors[n-1].Locations; len(last) != 1 || last[0].Line != n+1 || last[0].Column != 3 {
				t.Fatalf("the last error is at %v, want line %d, column 3", last, n+1)
			}
			if i == 0 || elapsed < best {
				best = elapsed
			}
		}
		return best
	}
	n := 2000
	if raceEnabled {
		n = 500
	}
	for _, d := range documents {
		t.Run(d.name, func(t *testing.T) {
			small := measure(d.generate(n), n)
			large := measure(d.generate(4*n), 4*n)
			if large > 8*small && large > 50*time.Millisecond {
				// A busy machine, such as one running the tests of other
				// packages, can slow down every run of one size; a
				// quadratic stage grows again.
				t.Logf("%d errors took %v, %d took %v; measuring again", n, small, 4*n, large)
				small = measure(d.generate(n), n)
				large = measure(d.generate(4*n), 4*n)
			}
			if large > 8*small && large > 50*time.Millisecond {
				t.Fatalf("%d errors took %v, %d took %v", n, small, 4*n, large)
			}
			t.Logf("%d errors took %v, %d took %v", n, small, 4*n, large)
		})
	}
}
