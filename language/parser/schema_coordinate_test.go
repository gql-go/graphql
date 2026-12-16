package parser

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/source"
)

// describeCoordinate prints the kind and the names of a coordinate.
func describeCoordinate(c ast.SchemaCoordinate) string {
	name := func(n *ast.Name) string { return n.Value }
	switch c := c.(type) {
	case *ast.TypeCoordinate:
		return fmt.Sprintf("%s %s", c.Kind, name(c.Name))
	case *ast.MemberCoordinate:
		return fmt.Sprintf("%s %s %s", c.Kind, name(c.Name), name(c.MemberName))
	case *ast.ArgumentCoordinate:
		return fmt.Sprintf("%s %s %s %s", c.Kind, name(c.Name), name(c.FieldName), name(c.ArgumentName))
	case *ast.DirectiveCoordinate:
		return fmt.Sprintf("%s %s", c.Kind, name(c.Name))
	case *ast.DirectiveArgumentCoordinate:
		return fmt.Sprintf("%s %s %s", c.Kind, name(c.Name), name(c.ArgumentName))
	}
	return fmt.Sprintf("%T", c)
}

// Each form of schema coordinate parses into its node, with its names.
func TestParseSchemaCoordinate(t *testing.T) {
	for source, want := range map[string]string{
		"Book":                              "TypeCoordinate Book",
		"Book.title":                        "MemberCoordinate Book title",
		"Query.books(author:)":              "ArgumentCoordinate Query books author",
		"@deprecated":                       "DirectiveCoordinate deprecated",
		"@deprecated(reason:)":              "DirectiveArgumentCoordinate deprecated reason",
		"__Type.fields(includeDeprecated:)": "ArgumentCoordinate __Type fields includeDeprecated",
		"_a1.b_2":                           "MemberCoordinate _a1 b_2",
	} {
		c, err := ParseSchemaCoordinate(ParseParams{Source: source})
		if err != nil {
			t.Errorf("%s: %v", source, err)
			continue
		}
		if got := describeCoordinate(c); got != want {
			t.Errorf("%s: got %s, want %s", source, got, want)
		}
		if loc := c.GetLoc(); loc == nil || loc.Start != 0 || loc.End != len(source) || loc.Source == nil {
			t.Errorf("%s: location %+v", source, loc)
		}
	}
}

// A coordinate has no ignored tokens, and every part of the grammar is
// checked, with the error at the first wrong character.
func TestParseSchemaCoordinate_Errors(t *testing.T) {
	for source, want := range map[string]string{
		"":         "(1:1) Expected Name, found EOF",
		"Book .a":  "(1:5) Invalid character: \" \".",
		" Book":    "(1:1) Invalid character: \" \".",
		"Book,":    "(1:5) Invalid character: \",\".",
		"Book#c":   "(1:5) Invalid character: \"#\".",
		"Book.":    "(1:6) Expected Name, found EOF",
		"Book.1":   "(1:6) Invalid character: \"1\".",
		"@a.b":     "(1:3) Expected EOF, found .",
		"Book(x:)": "(1:5) Expected EOF, found (",
		"Q.f(a)":   "(1:6) Expected :, found )",
		"Q.f(a:":   "(1:7) Expected ), found EOF",
		"Q.f(:)":   "(1:5) Expected Name, found :",
		"Q.f(a:)x": "(1:8) Expected EOF, found Name \"x\"",
		"@":        "(1:2) Expected Name, found EOF",
		"@ a":      "(1:2) Invalid character: \" \".",
		"Q. f":     "(1:3) Invalid character: \" \".",
		"Q.f( a:)": "(1:5) Invalid character: \" \".",
		"\u00e9":   "(1:1) Invalid character: U+00E9.",
		"Q\"":      "(1:2) Invalid character: '\"'.",
		"Q\x01":    "(1:2) Invalid character: U+0001.",
	} {
		_, err := ParseSchemaCoordinate(ParseParams{Source: source})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %s", source, err, want)
		}
	}
}

// The location options apply, and the source may be a *source.Source.
func TestParseSchemaCoordinate_Options(t *testing.T) {
	src := source.NewSource(&source.Source{Body: []byte("Q.f(a:)")})
	c, err := ParseSchemaCoordinate(ParseParams{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	argument := c.(*ast.ArgumentCoordinate).ArgumentName
	if c.GetLoc().Source != src || argument.Loc.Start != 4 || argument.Loc.End != 5 {
		t.Errorf("locations %+v, %+v", c.GetLoc(), argument.Loc)
	}
	if c, err = ParseSchemaCoordinate(ParseParams{Source: "Q.f", Options: ParseOptions{NoSource: true}}); err != nil || c.GetLoc().Source != nil || c.GetLoc().End != 3 {
		t.Errorf("NoSource: %+v, %v", c.GetLoc(), err)
	}
	if c, err = ParseSchemaCoordinate(ParseParams{Source: "Q.f", Options: ParseOptions{NoLocation: true}}); err != nil || c.GetLoc() != nil {
		t.Errorf("NoLocation: %+v, %v", c.GetLoc(), err)
	}
}
