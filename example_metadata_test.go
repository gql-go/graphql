package graphql_test

import (
	"encoding/json"
	"fmt"

	"github.com/gql-go/graphql"
)

// A generic resolver reads the metadata of the type it returns to find where
// the data comes from, so the type's description stays free for documentation.
func ExampleNewMetadata() {
	tables := map[string][]map[string]interface{}{
		"books":   {{"title": "Dune"}, {"title": "Emma"}},
		"authors": {{"name": "Frank Herbert"}},
	}
	listResolver := func(p graphql.ResolveParams) (interface{}, error) {
		object := graphql.GetNamed(p.Info.ReturnType).(*graphql.Object)
		table, ok := object.Metadata().Get("table")
		if !ok {
			return nil, fmt.Errorf("%s has no table", object.Name())
		}
		return tables[table.(string)], nil
	}

	book := graphql.NewObject(graphql.ObjectConfig{
		Name:        "Book",
		Description: "A book in the catalogue.",
		Metadata:    graphql.NewMetadata(map[string]interface{}{"table": "books"}),
		Fields:      graphql.Fields{"title": &graphql.Field{Type: graphql.String}},
	})
	author := graphql.NewObject(graphql.ObjectConfig{
		Name:        "Author",
		Description: "A person who wrote books in the catalogue.",
		Metadata:    graphql.NewMetadata(map[string]interface{}{"table": "authors"}),
		Fields:      graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	schema, _ := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"books":   &graphql.Field{Type: graphql.NewList(book), Resolve: listResolver},
				"authors": &graphql.Field{Type: graphql.NewList(author), Resolve: listResolver},
			},
		}),
	})

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { title } authors { name } }`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"authors":[{"name":"Frank Herbert"}],"books":[{"title":"Dune"},{"title":"Emma"}]}}
}
