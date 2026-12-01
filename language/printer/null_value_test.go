package printer_test

import (
	"testing"

	"github.com/gql-go/graphql/language/printer"
)

func TestPrinter_PrintsNullValue(t *testing.T) {
	doc := parse(t, `{ field(arg: null, input: {a: null, list: [1, null]}) }`)
	got := printer.Print(doc)
	want := "{\n  field(arg: null, input: {a: null, list: [1, null]})\n}\n"
	if got != want {
		t.Fatalf("Print = %q, want %q", got, want)
	}
}
