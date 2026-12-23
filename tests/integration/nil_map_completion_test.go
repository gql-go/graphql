package integration_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/gql-go/graphql"
)

// nilMapSchema returns a schema whose fields return a nil map for an
// object, a non-null object, a list of objects, an interface and a union.
func nilMapSchema(t *testing.T, config graphql.CompletionConfig) graphql.Schema {
	t.Helper()
	var resolveTypeCalls int
	nilMap := func(graphql.ResolveParams) (interface{}, error) {
		return map[string]interface{}(nil), nil
	}
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"x": {Type: graphql.NewNonNull(graphql.String)}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object {
			resolveTypeCalls++
			return nil
		},
	})
	o := graphql.NewObject(graphql.ObjectConfig{
		Name:       "O",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.Fields{
			"x": {Type: graphql.NewNonNull(graphql.String)},
			"y": {Type: graphql.String},
			"z": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return "computed", nil
			}},
		},
	})
	u := graphql.NewUnion(graphql.UnionConfig{
		Name:  "U",
		Types: []*graphql.Object{o},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object {
			resolveTypeCalls++
			return nil
		},
	})
	t.Cleanup(func() {
		if resolveTypeCalls != 0 && config.NilMapAsNull {
			t.Errorf("ResolveType called %d times for a nil map", resolveTypeCalls)
		}
	})
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"o":        {Type: o, Resolve: nilMap},
			"computed": {Type: o, Resolve: nilMap},
			"empty": {Type: o, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return map[string]interface{}{}, nil
			}},
			"strings": {Type: o, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return map[string]string(nil), nil
			}},
			"required": {Type: graphql.NewObject(graphql.ObjectConfig{
				Name:   "Parent",
				Fields: graphql.Fields{"o": {Type: graphql.NewNonNull(o), Resolve: nilMap}},
			}), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return map[string]interface{}{}, nil
			}},
			"list": {Type: graphql.NewList(o), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []interface{}{map[string]interface{}(nil), map[string]interface{}{"x": "a"}}, nil
			}},
			"node":  {Type: node, Resolve: nilMap},
			"union": {Type: u, Resolve: nilMap},
			"thunk": {Type: o, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return map[string]interface{}(nil), nil }, nil
			}},
			"scalar": {Type: graphql.NewScalar(graphql.ScalarConfig{
				Name: "Raw",
				Serialize: func(value interface{}) interface{} {
					return fmt.Sprintf("%T", value)
				},
			}), Resolve: nilMap},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Completion: config})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestCompletionConfig_NilMapAsNull(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  string
	}{
		{
			name:  "nullable object",
			query: `{ o { y } computed { y z } }`,
			want:  `{"data":{"computed":null,"o":null}}`,
		},
		{
			name:  "non-null fields below are not completed",
			query: `{ o { x } }`,
			want:  `{"data":{"o":null}}`,
		},
		{
			name:  "nil map of another type",
			query: `{ strings { y } }`,
			want:  `{"data":{"strings":null}}`,
		},
		{
			name:  "empty map is still an object",
			query: `{ empty { y } }`,
			want:  `{"data":{"empty":{"y":null}}}`,
		},
		{
			name:  "non-null object",
			query: `{ required { o { y } } }`,
			want:  `{"data":{"required":null},"errors":[{"message":"Cannot return null for non-nullable field Parent.o.","locations":[{"line":1,"column":14}],"path":["required","o"]}]}`,
		},
		{
			name:  "list item",
			query: `{ list { x } }`,
			want:  `{"data":{"list":[null,{"x":"a"}]}}`,
		},
		{
			name:  "thunk",
			query: `{ thunk { x } }`,
			want:  `{"data":{"thunk":null}}`,
		},
		{
			name:  "scalar is serialized",
			query: `{ scalar }`,
			want:  `{"data":{"scalar":"map[string]interface {}"}}`,
		},
		{
			name:  "interface",
			query: `{ node { x } }`,
			want:  `{"data":{"node":null}}`,
		},
		{
			name:  "union",
			query: `{ union { ... on O { x } } }`,
			want:  `{"data":{"union":null}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema := nilMapSchema(t, graphql.CompletionConfig{NilMapAsNull: true})
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tt.query})
			got, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestCompletionConfig_NilMapAsObjectByDefault(t *testing.T) {
	schema := nilMapSchema(t, graphql.CompletionConfig{})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ computed { y z } o { x } }`})
	got, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"data":{"computed":{"y":null,"z":"computed"},"o":null},"errors":[{"message":"Cannot return null for non-nullable field O.x.","locations":[{"line":1,"column":24}],"path":["o","x"]}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
