package graphql_test

import (
	"encoding/json"
	"fmt"

	"github.com/gql-go/graphql"
)

type exampleBook struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Subtitle *string `json:"subtitle"`
	Pages    int     `json:"pages"`
}

// exampleUpdateArgs mirrors the arguments of updateBook. The Optional fields
// tell a field the client left out from one it set to null.
type exampleUpdateArgs struct {
	ID    string `graphql:"id"`
	Patch struct {
		Title    graphql.Optional[string] `graphql:"title"`
		Subtitle graphql.Optional[string] `graphql:"subtitle"`
		Pages    graphql.Optional[int]    `graphql:"pages"`
	} `graphql:"patch"`
}

// A partial update changes only the fields the client sent: title is set,
// subtitle is cleared with an explicit null, and pages is left out.
func ExampleDecodeArgs() {
	subtitle := "A Novel"
	books := map[string]*exampleBook{
		"1": {ID: "1", Title: "Dune", Subtitle: &subtitle, Pages: 412},
	}

	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id":       &graphql.Field{Type: graphql.ID},
			"title":    &graphql.Field{Type: graphql.String},
			"subtitle": &graphql.Field{Type: graphql.String},
			"pages":    &graphql.Field{Type: graphql.Int},
		},
	})
	patchType := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "BookPatch",
		Fields: graphql.InputObjectConfigFieldMap{
			"title":    &graphql.InputObjectFieldConfig{Type: graphql.String},
			"subtitle": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"pages":    &graphql.InputObjectFieldConfig{Type: graphql.Int},
		},
	})
	updateBook := &graphql.Field{
		Type: bookType,
		Args: graphql.FieldConfigArgument{
			"id":    &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
			"patch": &graphql.ArgumentConfig{Type: graphql.NewNonNull(patchType)},
		},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			args, err := graphql.DecodeArgs[exampleUpdateArgs](p)
			if err != nil {
				return nil, err
			}
			book, ok := books[args.ID]
			if !ok {
				return nil, nil
			}
			if title, ok := args.Patch.Title.Get(); ok {
				book.Title = title
			}
			switch args.Patch.Subtitle.State() {
			case graphql.ArgumentNull:
				book.Subtitle = nil
			case graphql.ArgumentSet:
				value := args.Patch.Subtitle.Value()
				book.Subtitle = &value
			}
			if pages, ok := args.Patch.Pages.Get(); ok {
				book.Pages = pages
			}
			return book, nil
		},
	}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}},
		}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Mutation",
			Fields: graphql.Fields{"updateBook": updateBook},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	result := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `mutation {
			updateBook(id: "1", patch: {title: "Dune Messiah", subtitle: null}) {
				title
				subtitle
				pages
			}
		}`,
	})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"updateBook":{"pages":412,"subtitle":null,"title":"Dune Messiah"}}}
}

// A resolver of a Book field reads its parent without a type assertion.
func ExampleSourceAs() {
	resolveTitle := func(p graphql.ResolveParams) (interface{}, error) {
		book, err := graphql.SourceAs[*exampleBook](p)
		if err != nil {
			return nil, err
		}
		return book.Title, nil
	}

	title, err := resolveTitle(graphql.ResolveParams{Source: &exampleBook{Title: "Dune"}})
	fmt.Println(title, err)

	_, err = resolveTitle(graphql.ResolveParams{Source: "not a book"})
	fmt.Println(err)
	// Output:
	// Dune <nil>
	// graphql: source is string, want *graphql_test.exampleBook
}
