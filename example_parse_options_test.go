package graphql_test

import (
	"fmt"
	"strings"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

func ExampleParams_parseOptions() {
	schema, _ := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"hello": &graphql.Field{Type: graphql.String}},
		}),
	})
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ hello(a: [[[1]]]) }`,
		ParseOptions:  parser.ParseOptions{MaxTokens: 100, MaxDepth: 3},
	})
	// The message goes on with the line of the document and a caret.
	fmt.Println(strings.SplitN(result.Errors[0].Message, "\n", 2)[0])
	// Output:
	// Syntax Error GraphQL request (1:14) Document contains more than 3 levels of nesting. Parsing aborted.
}
