package graphql_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
)

// A resolver may keep its Info.Path: it stays as it was when the resolver
// ran, for fields of objects and for items of lists, after the execution
// is over.
func TestResolveInfo_PathKept(t *testing.T) {
	var mu sync.Mutex
	kept := map[string]*graphql.ResponsePath{}
	keep := func(p graphql.ResolveParams) (interface{}, error) {
		mu.Lock()
		defer mu.Unlock()
		kept[fmt.Sprint(p.Info.Path.AsArray())] = p.Info.Path
		return p.Info.FieldName, nil
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"a": {Type: graphql.String, Resolve: keep},
		"b": {Type: graphql.String, Resolve: keep},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return []interface{}{1, 2, 3}, nil
		}},
		"other": {Type: graphql.String, Resolve: keep},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { a b } other }`}); len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
	}
	if len(kept) != 7 {
		t.Fatalf("kept %d paths: %v", len(kept), kept)
	}
	for want, path := range kept {
		if got := fmt.Sprint(path.AsArray()); got != want {
			t.Errorf("path %s became %s", want, got)
		}
	}
}
