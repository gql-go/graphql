package parser_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// selectedNames returns the names of the fields selected by the first
// operation, with the names of their arguments.
func selectedNames(t *testing.T, doc *ast.Document) []string {
	t.Helper()
	op, ok := doc.Definitions[0].(*ast.OperationDefinition)
	if !ok {
		t.Fatalf("first definition is %T, want an operation", doc.Definitions[0])
	}
	var names []string
	for _, sel := range op.SelectionSet.Selections {
		field := sel.(*ast.Field)
		names = append(names, field.Name.Value)
		for _, arg := range field.Arguments {
			names = append(names, field.Name.Value+"."+arg.Name.Value)
		}
	}
	return names
}

func TestParse_MultibyteCharactersBeforeNames(t *testing.T) {
	tests := []struct {
		query string
		want  []string
	}{
		{"# ação\n{ foo }", []string{"foo"}},
		{"{ # é\n foo }", []string{"foo"}},
		{"{ #éé\n foo bar }", []string{"foo", "bar"}},
		{"{ # ação\n foo(x: 1) bar }", []string{"foo", "foo.x", "bar"}},
		{"{ a(x: \"é\") foo }", []string{"a", "a.x", "foo"}},
		{"{ a(x: \"\"\"ação\"\"\") foo }", []string{"a", "a.x", "foo"}},
		{"\ufeff{ foo }", []string{"foo"}},
		{"\ufeffquery { a b }", []string{"a", "b"}},
		{"{ \ufeff foo bar }", []string{"foo", "bar"}},
	}
	for _, tc := range tests {
		doc, err := parser.Parse(parser.ParseParams{Source: tc.query})
		if err != nil {
			t.Errorf("%q: %v", tc.query, err)
			continue
		}
		if got := selectedNames(t, doc); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: selected %v, want %v", tc.query, got, tc.want)
		}
	}
}
