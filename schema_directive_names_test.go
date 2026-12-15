package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
)

// NewSchema rejects two directives with one name, a built-in one included,
// and accepts distinct names.
func TestNewSchema_DuplicateDirectiveNames(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	directive := func(name string) *graphql.Directive {
		return graphql.NewDirective(graphql.DirectiveConfig{Name: name, Locations: []string{graphql.DirectiveLocationField}})
	}
	for _, tc := range []struct {
		directives []*graphql.Directive
		want       string
	}{
		{append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), directive("specifiedBy")), `There can be only one directive named "@specifiedBy".`},
		{[]*graphql.Directive{directive("tag"), directive("other"), directive("tag")}, `There can be only one directive named "@tag".`},
		{append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), graphql.SkipDirective), `There can be only one directive named "@skip".`},
		{append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), directive("tag")), ""},
	} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Directives: tc.directives})
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
