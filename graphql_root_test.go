package graphql_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
)

func TestDoRootValue(t *testing.T) {
	type root struct{ Name string }
	var nilRoot *root
	for _, tc := range []struct {
		name   string
		root   interface{}
		object map[string]interface{}
		want   interface{}
	}{
		{name: "default", want: map[string]interface{}(nil)},
		{name: "legacy map", object: map[string]interface{}{"name": "legacy"}, want: map[string]interface{}{"name": "legacy"}},
		{name: "struct", root: root{"struct"}, want: root{"struct"}},
		{name: "pointer", root: &root{"pointer"}, want: &root{"pointer"}},
		{name: "precedence", root: "root", object: map[string]interface{}{"name": "legacy"}, want: "root"},
		{name: "zero", root: 0, want: 0},
		{name: "false", root: false, want: false},
		{name: "typed nil", root: nilRoot, object: map[string]interface{}{"name": "legacy"}, want: nilRoot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var source, infoRoot interface{}
			schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
				Name: "Query", Fields: graphql.Fields{"value": &graphql.Field{Type: graphql.Boolean, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					source = p.Source
					infoRoot = p.Info.RootValue
					return true, nil
				}}},
			})})
			if err != nil {
				t.Fatal(err)
			}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ value }", Root: tc.root, RootObject: tc.object})
			if len(result.Errors) != 0 {
				t.Fatalf("errors: %v", result.Errors)
			}
			if !reflect.DeepEqual(source, tc.want) || !reflect.DeepEqual(infoRoot, tc.want) {
				t.Fatalf("Source=%#v RootValue=%#v; want %#v", source, infoRoot, tc.want)
			}
		})
	}
}

func ExampleDo_root() {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query", Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: "{ name }",
		Root: struct {
			Name string `json:"name"`
		}{Name: "Synthetic library"},
	})
	fmt.Println(result.Data.(map[string]interface{})["name"])
	// Output: Synthetic library
}
