package integration_test

import (
	"fmt"
	"testing"

	"github.com/gql-go/graphql"
)

// Descriptions on operations, fragments and variable definitions are
// ignored when the document is validated and executed.
func TestExecutableDescriptions_Ignored(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"n": {Type: graphql.Int}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Args["n"], nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `
			"""Echoes n."""
			query Echo("The number." $n: Int) { ...F }
			"Reads echo." fragment F on Query { echo(n: $n) }`,
		VariableValues: map[string]interface{}{"n": 3},
	})
	if len(result.Errors) > 0 || fmt.Sprint(result.Data) != "map[echo:3]" {
		t.Errorf("data %v, errors %v", result.Data, result.Errors)
	}
}
