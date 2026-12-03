package graphql_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

func TestExecute_FragmentOnUnknownTypeIsSkipped(t *testing.T) {
	pet := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Pet",
		Fields: graphql.Fields{"name": {Type: graphql.String}},
	})
	dog := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Dog",
		Interfaces: []*graphql.Interface{pet},
		Fields:     graphql.Fields{"name": {Type: graphql.String}},
	})
	pet.ResolveType = func(graphql.ResolveTypeParams) *graphql.Object { return dog }
	rex := func(graphql.ResolveParams) (interface{}, error) {
		return map[string]interface{}{"name": "rex"}, nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Types: []graphql.Type{dog},
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"g": {
					Type:    graphql.String,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return "g", nil },
				},
				"dog": {Type: dog, Resolve: rex},
				"pet": {Type: pet, Resolve: rex},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		query string
		want  map[string]interface{}
	}{
		{`{ ... on Unknown { skipped: g } g }`, map[string]interface{}{"g": "g"}},
		{`{ ...F g } fragment F on Unknown { skipped: g }`, map[string]interface{}{"g": "g"}},
		{`{ dog { ... on Unknown { skipped: name } name } }`, map[string]interface{}{"dog": map[string]interface{}{"name": "rex"}}},
		{`{ dog { ...F name } } fragment F on Unknown { skipped: name }`, map[string]interface{}{"dog": map[string]interface{}{"name": "rex"}}},
		// Abstract fields plan their concrete selections at execution time.
		{`{ pet { ... on Unknown { skipped: name } name } }`, map[string]interface{}{"pet": map[string]interface{}{"name": "rex"}}},
		{`{ pet { ...F name } } fragment F on Unknown { skipped: name }`, map[string]interface{}{"pet": map[string]interface{}{"name": "rex"}}},
	}
	for _, tc := range tests {
		doc, err := parser.Parse(parser.ParseParams{Source: tc.query})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
		if len(result.Errors) != 0 {
			t.Errorf("%s: unexpected errors %v", tc.query, result.Errors)
		}
		if !reflect.DeepEqual(result.Data, tc.want) {
			t.Errorf("%s: data = %v, want %v", tc.query, result.Data, tc.want)
		}
	}
}
