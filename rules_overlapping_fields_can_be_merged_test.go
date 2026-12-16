package graphql_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

// The overlapping-fields rule must terminate on a document with a
// cyclic fragment spread. The cycle itself is reported separately by
// NoFragmentCyclesRule.
func TestValidate_OverlappingFieldsCanBeMerged_CyclicFragmentTerminates(t *testing.T) {
	// Parse on the main goroutine so any parse error fails cleanly.
	astDoc := testutil.TestParse(t, `
      fragment A on Dog { ...B }
      fragment B on Dog { ...A }
      { ...A }
    `)

	// Run only ValidateDocument in the worker goroutine; assertions happen
	// on the main goroutine after the result arrives, since t.Fatal is
	// unsafe to call from a non-test goroutine.
	done := make(chan graphql.ValidationResult, 1)
	go func() {
		done <- graphql.ValidateDocument(testutil.TestSchema, astDoc, []graphql.ValidationRuleFn{
			graphql.OverlappingFieldsCanBeMergedRule,
		})
	}()

	select {
	case res := <-done:
		if len(res.Errors) > 0 {
			t.Fatalf("Should validate, got %v", res.Errors)
		}
		if !res.IsValid {
			t.Fatalf("IsValid should be true, got %v", res.IsValid)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("OverlappingFieldsCanBeMergedRule did not terminate on cyclic fragment")
	}
}

const operationTooDeep = "Operation is nested deeper than 1000 levels, counting fragment spreads."

// twoChains spreads two chains of n fragments side by side, each link
// written by link with the next fragment's name, ending with a field.
func twoChains(n int, link string) string {
	var b strings.Builder
	b.WriteString("{ a { ...F1 ...G1 } }\n")
	for _, prefix := range []string{"F", "G"} {
		for i := 1; i < n; i++ {
			fmt.Fprintf(&b, "fragment %s%d on A { "+link+" }\n", prefix, i, fmt.Sprintf("%s%d", prefix, i+1))
		}
		fmt.Fprintf(&b, "fragment %s%d on A { n }\n", prefix, n)
	}
	return b.String()
}

func TestValidationStopsComparingDeepFragments(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	// The overlapping fields rule compares the two chains link by link and
	// stops at the limit; where it stopped tells which comparison reached it
	// first: a fragment against the fields of its parent selection, or the
	// selections of a field selected on both sides, when the comparison
	// starts from such a pair.
	for name, test := range map[string]struct {
		root, link   string
		line, column int
	}{
		"fragments":              {"{ a { ...F1 ...G1 } }", "...%s", 1002, 1},
		"selections":             {"{ a { ...F1 ...G1 } }", "a { ...%s }", 1602, 1},
		"selections from fields": {"{ a { x: a { ...F1 } x: a { ...G1 } } }", "a { ...%s }", 1601, 24},
	} {
		query := strings.Replace(twoChains(1100, test.link), "{ a { ...F1 ...G1 } }", test.root, 1)
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.ValidateDocument(&schema, doc, nil)
		want := location.SourceLocation{Line: test.line, Column: test.column}
		if len(result.Errors) != 1 || result.Errors[0].Message != operationTooDeep ||
			len(result.Errors[0].Locations) != 1 || result.Errors[0].Locations[0] != want {
			t.Errorf("%s: expected the depth error at %v, got %v", name, want, result.Errors)
		}
	}
}
