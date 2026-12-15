package graphql_test

import (
	"encoding/json"
	"testing"

	"github.com/gql-go/graphql"
)

// ScalarConfig.SpecifiedByURL is reported in __Type.specifiedByURL, which is
// null for a scalar without one and for every other kind of type.
func TestScalar_SpecifiedByURL(t *testing.T) {
	uuid := graphql.NewScalar(graphql.ScalarConfig{
		Name:           "UUID",
		SpecifiedByURL: "https://www.rfc-editor.org/rfc/rfc9562",
		Serialize:      func(v interface{}) interface{} { return v },
	})
	if uuid.SpecifiedByURL() != "https://www.rfc-editor.org/rfc/rfc9562" {
		t.Errorf("SpecifiedByURL() = %q", uuid.SpecifiedByURL())
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"id": {Type: uuid},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	for request, want := range map[string]string{
		`{ __type(name: "UUID") { specifiedByURL } }`:   `{"data":{"__type":{"specifiedByURL":"https://www.rfc-editor.org/rfc/rfc9562"}}}`,
		`{ __type(name: "String") { specifiedByURL } }`: `{"data":{"__type":{"specifiedByURL":null}}}`,
		`{ __type(name: "Query") { specifiedByURL } }`:  `{"data":{"__type":{"specifiedByURL":null}}}`,
	} {
		got, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: request}))
		if string(got) != want {
			t.Errorf("%s:\n got %s\nwant %s", request, got, want)
		}
	}
}

// A schema without its own directives has @specifiedBy(url: String!) on
// scalars, as graphql-js's specified directives do.
func TestSpecifiedDirectives_SpecifiedBy(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __schema { directives {
		name locations args { name type { kind ofType { name } } }
	} } }`})
	got, _ := json.Marshal(result.Data.(map[string]interface{})["__schema"].(map[string]interface{})["directives"].([]interface{})[3])
	if want := `{"args":[{"name":"url","type":{"kind":"NON_NULL","ofType":{"name":"String"}}}],"locations":["SCALAR"],"name":"specifiedBy"}`; string(got) != want {
		t.Errorf("got %s", got)
	}
}
