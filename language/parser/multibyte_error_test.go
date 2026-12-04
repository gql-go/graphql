package parser_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
)

func TestParse_SyntaxErrorLocationAfterMultibyteComment(t *testing.T) {
	tests := []struct {
		query string
		want  location.SourceLocation
	}{
		{"{ # é\n \u0001 }", location.SourceLocation{Line: 2, Column: 2}},
		{"{ # éé\n ? }", location.SourceLocation{Line: 2, Column: 2}},
		{"{ # ação\n foo ? }", location.SourceLocation{Line: 2, Column: 6}},
		{"# ação\n{ ? }", location.SourceLocation{Line: 2, Column: 3}},
	}
	for _, tc := range tests {
		_, err := parser.Parse(parser.ParseParams{Source: tc.query})
		gErr, ok := err.(*gqlerrors.Error)
		if !ok {
			t.Errorf("%q: error = %v (%T), want a syntax error", tc.query, err, err)
			continue
		}
		if want := []location.SourceLocation{tc.want}; !reflect.DeepEqual(gErr.Locations, want) {
			t.Errorf("%q: locations = %v, want %v", tc.query, gErr.Locations, want)
		}
	}
}
