package integration_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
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
	// do runs query with a list nested depth deep in place of LIST, and
	// returns the bytes it allocates. The parser's depth limit is lifted, so
	// that validation gets the value.
	do := func(query string, depth int) uint64 {
		nested := strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth)
		query = strings.Replace(query, "LIST", nested, 1)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ParseOptions: parser.ParseOptions{MaxDepth: -1}})
		runtime.ReadMemStats(&after)
		// The error must come from validation, not from the parser.
		if len(r.Errors) != 1 || !strings.HasPrefix(r.Errors[0].Message, "Argument ") {
			t.Errorf("%s...: errors %.200v, want one about the argument", query[:10], r.Errors)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	// Four times the depth allocates about four times as much in linear time,
	// and sixteen times as much in quadratic time.
	for _, query := range []string{`{ g(v: LIST) }`, `{ h(v: LIST) }`, `{ g @skip(if: LIST) }`} {
		small, large := do(query, 5000), do(query, 20000)
		if large > 8*small {
			t.Errorf("%s: allocated %d bytes at depth 5000 and %d at depth 20000, want linear growth", query, small, large)
			continue
		}
		t.Logf("%s: allocated %d bytes at depth 5000 and %d at depth 20000 (%.2fx)", query, small, large, float64(large)/float64(small))
	}
}
