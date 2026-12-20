package unit_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

func TestUniqueDirectiveNamesRule(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"id": {Type: graphql.ID}}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `directive @skip on FIELD
directive @tag on FIELD
directive @tag on OBJECT`})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateSDL(&schema, doc, []graphql.ValidationRuleFn{graphql.UniqueDirectiveNamesRule})
	want := []gqlerrors.FormattedError{
		testutil.RuleError(`Directive "@skip" already exists in the schema. It cannot be redefined.`, 1, 12),
		testutil.RuleError(`There can be only one directive named "@tag".`, 2, 12, 3, 12),
	}
	if result.IsValid || len(result.Errors) != len(want) {
		t.Fatalf("unexpected validation result: %+v", result)
	}
	for i, got := range result.Errors {
		if got.Message != want[i].Message || !reflect.DeepEqual(got.Locations, want[i].Locations) {
			t.Errorf("error %d: got %q at %v, want %q at %v", i, got.Message, got.Locations, want[i].Message, want[i].Locations)
		}
	}
}
