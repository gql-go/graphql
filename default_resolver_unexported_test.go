package graphql_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
)

type unexportedOnly struct {
	isbn string
}

type unexportedThenTagged struct {
	isbn   string
	ISBN13 string `json:"isbn"`
}

type unexportedThenGraphQLTag struct {
	title string
	Name  string `graphql:"title"`
}

func TestDefaultResolveFn_SkipsUnexportedFields(t *testing.T) {
	book := func(name string, source interface{}) *graphql.Field {
		return &graphql.Field{
			Type: graphql.NewObject(graphql.ObjectConfig{Name: name, Fields: graphql.Fields{
				"isbn":  &graphql.Field{Type: graphql.String},
				"title": &graphql.Field{Type: graphql.String},
			}}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return source, nil },
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"only":    book("Only", unexportedOnly{isbn: "hidden"}),
			"tagged":  book("Tagged", &unexportedThenTagged{isbn: "hidden", ISBN13: "978-0"}),
			"graphql": book("GraphQLTag", unexportedThenGraphQLTag{title: "hidden", Name: "Earthsea"}),
		},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		only { isbn }
		tagged { isbn }
		graphql { title }
	}`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	want := map[string]interface{}{
		"only":    map[string]interface{}{"isbn": nil},
		"tagged":  map[string]interface{}{"isbn": "978-0"},
		"graphql": map[string]interface{}{"title": "Earthsea"},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data = %v, want %v", result.Data, want)
	}
}
