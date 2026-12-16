package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/gql-go/graphql"
)

// SchemaConfig.Description is reported in __Schema.description, which is
// null for a schema without one.
func TestSchema_Description(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	for description, want := range map[string]string{
		"The API": `{"data":{"__schema":{"description":"The API"}}}`,
		"":        `{"data":{"__schema":{"description":null}}}`,
	} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Description: description})
		if err != nil {
			t.Fatal(err)
		}
		if schema.Description() != description {
			t.Errorf("Description() = %q", schema.Description())
		}
		got, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __schema { description } }`}))
		if string(got) != want {
			t.Errorf("%q: got %s", description, got)
		}
	}
	// A schema built without NewSchema has none.
	var zero graphql.Schema
	if zero.Description() != "" {
		t.Error("zero schema has a description")
	}
}
