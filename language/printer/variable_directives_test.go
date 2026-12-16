package printer_test

import (
	"testing"

	"github.com/gql-go/graphql/language/printer"
)

// Directives on variable definitions print after the default value.
func TestPrinter_VariableDirectives(t *testing.T) {
	for _, src := range []string{
		"query Q($a: Int = 1 @d(x: 2) @e, $b: String) {\n  f\n}\n",
		"query Q($a: Int @d) {\n  f\n}\n",
	} {
		if got := printer.Print(parse(t, src)); got != src {
			t.Errorf("got %q, want %q", got, src)
		}
	}
}
