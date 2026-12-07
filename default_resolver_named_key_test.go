package graphql_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
)

type translationKey string

func TestDefaultResolveFn_MapWithNamedStringKey(t *testing.T) {
	translations := graphql.NewObject(graphql.ObjectConfig{Name: "Translations", Fields: graphql.Fields{
		"hello":   &graphql.Field{Type: graphql.String},
		"missing": &graphql.Field{Type: graphql.String},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"named": &graphql.Field{Type: translations, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return map[translationKey]string{"hello": "olá"}, nil
			}},
			"plain": &graphql.Field{Type: translations, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return map[string]string{"hello": "hi"}, nil
			}},
		},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		named { hello missing }
		plain { hello missing }
	}`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	want := map[string]interface{}{
		"named": map[string]interface{}{"hello": "olá", "missing": nil},
		"plain": map[string]interface{}{"hello": "hi", "missing": nil},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data = %v, want %v", result.Data, want)
	}
}
