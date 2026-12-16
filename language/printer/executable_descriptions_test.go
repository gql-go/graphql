package printer_test

import (
	"testing"

	"github.com/gql-go/graphql/language/printer"
)

// Descriptions of operations, fragments and variable definitions print before
// them; variable definitions print one per line when one has a description,
// as graphql-js prints them. The output parses back the same.
func TestPrinter_ExecutableDescriptions(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{
			`"Op" query Q("The id." $id: ID, $n: Int = 1) { f }`,
			"\"\"\"Op\"\"\"\nquery Q(\n\"\"\"The id.\"\"\"\n$id: ID\n$n: Int = 1\n) {\n  f\n}\n",
		},
		{
			`"" { f }`[3:],
			"{\n  f\n}\n",
		},
		{
			`"" query { f }`,
			"\"\"\nquery {\n  f\n}\n",
		},
		{
			"\"\"\"Two\nlines\"\"\" fragment F on T @d { f }",
			"\"\"\"\nTwo\nlines\n\"\"\"\nfragment F on T @d {\n  f\n}\n",
		},
		{
			`query ("x" $a: Int = 1 @d(n: 2) @e, $b: Int) { f }`,
			"query (\n\"\"\"x\"\"\"\n$a: Int = 1 @d(n: 2) @e\n$b: Int\n) {\n  f\n}\n",
		},
		{
			`query Q($a: Int, $b: Int) { f }`,
			"query Q($a: Int, $b: Int) {\n  f\n}\n",
		},
	} {
		got := printer.Print(parse(t, tc.source))
		if got != tc.want {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.source, got, tc.want)
			continue
		}
		if again := printer.Print(parse(t, got.(string))); again != got {
			t.Errorf("%s: printed again as %q", tc.source, again)
		}
	}
}
