package graphql_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
)

// A resolver may keep its Info.Path: it stays as it was when the resolver
// ran, for fields of objects and for items of lists, after later
// executions too.
func TestResolveInfo_PathKept(t *testing.T) {
	var mu sync.Mutex
	var kept map[string]*graphql.ResponsePath
	keep := func(p graphql.ResolveParams) (interface{}, error) {
		mu.Lock()
		defer mu.Unlock()
		kept[fmt.Sprint(p.Info.Path.AsArray())] = p.Info.Path
		return p.Info.FieldName, nil
	}
	// A list longer than a block of paths.
	items := make([]interface{}, 150)
	for i := range items {
		items[i] = i
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"a": {Type: graphql.String, Resolve: keep},
		"b": {Type: graphql.String, Resolve: keep},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return items, nil
		}},
		"other": {Type: graphql.String, Resolve: keep},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	var runs []map[string]*graphql.ResponsePath
	for range 2 {
		kept = map[string]*graphql.ResponsePath{}
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { a b } other }`}); len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		runs = append(runs, kept)
	}
	for run, kept := range runs {
		if len(kept) != 2*len(items)+1 {
			t.Fatalf("run %d kept %d paths", run, len(kept))
		}
		for want, path := range kept {
			if got := fmt.Sprint(path.AsArray()); got != want {
				t.Errorf("run %d: path %s became %s", run, want, got)
			}
		}
	}
}

// An item that grows the list it is in, through a pointer, has the new
// items completed too, each with its own path.
func TestCompleteList_Growing(t *testing.T) {
	items := &[]interface{}{0}
	var paths []string
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"n": {Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			if len(*items) < 100 {
				*items = append(*items, len(*items))
			}
			paths = append(paths, fmt.Sprint(p.Info.Path.AsArray()))
			return p.Source, nil
		}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return items, nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { n } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if got := result.Data.(map[string]interface{})["items"].([]interface{}); len(got) != 100 {
		t.Fatalf("%d items", len(got))
	}
	if len(paths) != 100 {
		t.Fatalf("%d paths", len(paths))
	}
	for i, path := range paths {
		if want := fmt.Sprintf("[items %d n]", i); path != want {
			t.Errorf("item %d: path %s", i, path)
		}
	}
}
