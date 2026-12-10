package graphql_test

import (
	"encoding/json"
	"fmt"

	"github.com/gql-go/graphql"
)

type exampleAuthor struct {
	Name  string
	Books []string
}

type exampleBooksArgs struct {
	First int `gql:"name:first"`
}

// The resolver receives the parent as an *exampleAuthor and the arguments as
// an exampleBooksArgs, and returns a []string.
func ExampleTypedField() {
	authorType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Author",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
			"books": graphql.TypedField(graphql.TypedFieldConfig[*exampleAuthor, exampleBooksArgs, []string]{
				Type: graphql.NewList(graphql.String),
				Args: graphql.FieldConfigArgument{
					"first": &graphql.ArgumentConfig{Type: graphql.Int, DefaultValue: 10},
				},
				Resolve: func(p graphql.TypedParams[*exampleAuthor, exampleBooksArgs]) ([]string, error) {
					return p.Source.Books[:min(p.Args.First, len(p.Source.Books))], nil
				},
			}),
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"author": graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, *exampleAuthor]{
					Type: authorType,
					Resolve: func(graphql.TypedParams[any, graphql.NoArgs]) (*exampleAuthor, error) {
						return &exampleAuthor{Name: "Ursula K. Le Guin", Books: []string{"A Wizard of Earthsea", "The Dispossessed"}}, nil
					},
				}),
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ author { name books(first: 1) } }`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"author":{"books":["A Wizard of Earthsea"],"name":"Ursula K. Le Guin"}}}
}

// A struct that does not match the arguments is reported when the schema is
// built, not by the first request.
func ExampleTypedField_check() {
	type args struct {
		First string `gql:"name:first"`
	}
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"books": graphql.TypedField(graphql.TypedFieldConfig[any, args, []string]{
					Type: graphql.NewList(graphql.String),
					Args: graphql.FieldConfigArgument{"first": &graphql.ArgumentConfig{Type: graphql.Int}},
				}),
			},
		}),
	})
	fmt.Println(err)
	// Output:
	// Query.books: field First of graphql_test.args has type string, which cannot hold argument "first" of type Int
}
