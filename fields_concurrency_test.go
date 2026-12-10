package graphql_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
)

// Fields added after NewSchema are defined once, by one of the requests that
// run at the same time, and every request sees them.
func TestAddFieldConfig_ConcurrentRequests(t *testing.T) {
	resolve := func(p graphql.ResolveParams) (interface{}, error) { return p.Info.FieldName, nil }
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": {Type: graphql.String}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object {
			return nil
		},
	})
	filter := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Filter",
		Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}},
	})
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String, Resolve: resolve},
		"filtered": {
			Type:    graphql.String,
			Args:    graphql.FieldConfigArgument{"filter": {Type: filter}},
			Resolve: resolve,
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Types: []graphql.Type{node}})
	if err != nil {
		t.Fatal(err)
	}
	query.AddFieldConfig("late", &graphql.Field{Type: graphql.String, Resolve: resolve})
	node.AddFieldConfig("name", &graphql.Field{Type: graphql.String})
	filter.AddFieldConfig("b", &graphql.InputObjectFieldConfig{Type: graphql.String})

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
				late
				filtered(filter: { b: "x" })
				__type(name: "Node") { fields { name } }
			}`})
			if len(result.Errors) > 0 {
				t.Error(result.Errors)
				return
			}
			data := result.Data.(map[string]interface{})
			fields := data["__type"].(map[string]interface{})["fields"].([]interface{})
			if data["late"] != "late" || data["filtered"] != "filtered" || len(fields) != 2 {
				t.Errorf("data %v", data)
			}
		}()
	}
	wg.Wait()
}

// AddFieldConfig may run while requests read the type's fields.
func TestAddFieldConfig_WhileServing(t *testing.T) {
	resolve := func(p graphql.ResolveParams) (interface{}, error) { return p.Info.FieldName, nil }
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String, Resolve: resolve},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			query.AddFieldConfig(fmt.Sprintf("late%d", i), &graphql.Field{Type: graphql.String, Resolve: resolve})
		}()
		go func() {
			defer wg.Done()
			if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`}); len(result.Errors) > 0 {
				t.Error(result.Errors)
			}
		}()
	}
	wg.Wait()
	if got := len(query.Fields()); got != 9 {
		t.Errorf("%d fields, want 9", got)
	}
}
