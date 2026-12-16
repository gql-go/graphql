package printer_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
)

// sdlString writes value as a GraphQL string for the test documents.
func sdlString(value string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`, "\a", `\u0007`)
	return `"` + r.Replace(value) + `"`
}

// descriptions collects the descriptions of a type, a field, an argument, an
// enum value and an input field, in that order.
func descriptions(t *testing.T, doc *ast.Document) []string {
	t.Helper()
	var out []string
	add := func(s *ast.StringValue) {
		if s == nil {
			out = append(out, "<nil>")
			return
		}
		out = append(out, s.Value)
	}
	for _, def := range doc.Definitions {
		switch def := def.(type) {
		case *ast.ObjectDefinition:
			add(def.Description)
			add(def.Fields[0].Description)
			add(def.Fields[0].Arguments[0].Description)
		case *ast.EnumDefinition:
			add(def.Values[0].Description)
		case *ast.InputObjectDefinition:
			add(def.Fields[0].Description)
		}
	}
	return out
}

func TestPrint_DescriptionsRoundTrip(t *testing.T) {
	for _, value := range []string{
		"plain",
		"multi\nline",
		"ends with a quote\"",
		"has \"\"\" inside",
		"  a\n  b",
		"\nleading newline",
		"trailing newline\n",
		"a\n   ",
		"line\r\nwindows",
		"   ",
		"bell \a",
		"  indented single line",
		"  a\nb",
	} {
		d := sdlString(value)
		source := fmt.Sprintf("%s type T { %s f(%s a: String): String }\nenum E { %s V }\ninput I { %s x: String }", d, d, d, d, d)
		doc, err := parser.Parse(parser.ParseParams{Source: source})
		if err != nil {
			t.Fatalf("%q: parse: %v", value, err)
		}
		want := []string{value, value, value, value, value}
		if got := descriptions(t, doc); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("%q: source descriptions = %q", value, got)
		}
		printed, _ := printer.Print(doc).(string)
		again, err := parser.Parse(parser.ParseParams{Source: printed})
		if err != nil {
			t.Errorf("%q: the printed document does not parse: %v\n%s", value, err, printed)
			continue
		}
		if got := descriptions(t, again); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q: after print and parse, descriptions = %q\n%s", value, got, printed)
		}
	}
}

// Descriptions that survive a block string keep being printed as one.
func TestPrint_DescriptionsStayBlockStringsWhenTheySurvive(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: "\"\"\"\nmulti\nline\n\"\"\"\nscalar S"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := printer.Print(doc), "\"\"\"\nmulti\nline\n\"\"\"\nscalar S\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}
