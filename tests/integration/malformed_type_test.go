package integration_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

func TestDoRejectsMalformedVariableTypes(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"a": &graphql.Field{Type: graphql.Int}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []string{
		"query ($v: ]) { a }",
		"query ($v: ) { a }",
		"query ($v: !) { a }",
		"query ($v: [Int)) { a }",
	} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: doc})
		if len(result.Errors) != 1 || !strings.HasPrefix(result.Errors[0].Message, "Syntax Error") || result.Data != nil {
			t.Errorf("%q: expected one syntax error and no data, got %+v", doc, result)
		}
	}
}
