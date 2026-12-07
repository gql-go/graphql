package graphql_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
)

// Validating deeply nested values used to take time quadratic in their depth,
// in the visitor and in printing the value for an error message.
func TestDo_DeeplyNestedValues(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"g": &graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"v": &graphql.ArgumentConfig{Type: graphql.Int}}},
				"h": &graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"v": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.Int)}}},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	nested := strings.Repeat("[", 20000) + "1" + strings.Repeat("]", 20000)
	// Each query takes about 0.1s, and the quadratic version took minutes;
	// the race detector makes it many times slower.
	limit := 3 * time.Second
	if raceEnabled {
		limit = 30 * time.Second
	}
	for _, query := range []string{`{ g(v: ` + nested + `) }`, `{ h(v: ` + nested + `) }`, `{ g @skip(if: ` + nested + `) }`} {
		start := time.Now()
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		if elapsed := time.Since(start); elapsed > limit {
			t.Errorf("%s...: took %v", query[:10], elapsed)
		}
		if len(r.Errors) != 1 {
			t.Errorf("%s...: %d errors, want 1", query[:10], len(r.Errors))
		}
	}
}
