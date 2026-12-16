package integration_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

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

// withinTime fails the test when f does not return in time, as when defining
// fields waits for itself.
func withinTime(t *testing.T, name string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not return", name)
	}
}

type reentrantFilter struct {
	Term string `gql:"name:term"`
}

type reentrantArgs struct {
	Filter *reentrantFilter `gql:"name:filter"`
}

// Defining a type's fields runs application code, such as the thunk of an
// input object that a typed field checks, which may add a field to the type
// being defined; the field is there the next time the fields are read.
func TestAddFieldConfig_WhileDefining(t *testing.T) {
	var query *graphql.Object
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "ReentrantFilter", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		query.AddFieldConfig("registered", &graphql.Field{Type: graphql.String})
		return graphql.InputObjectConfigFieldMap{"term": {Type: graphql.String}}
	})})
	query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"search": graphql.TypedField(graphql.TypedFieldConfig[map[string]interface{}, reentrantArgs, string]{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{"filter": {Type: filter}},
			Resolve: func(p graphql.TypedParams[map[string]interface{}, reentrantArgs]) (string, error) {
				return p.Args.Filter.Term, nil
			},
		}),
	}})
	withinTime(t, "NewSchema", func() {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
		if err != nil {
			t.Error(err)
			return
		}
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ search(filter: { term: "x" }) registered }`})
		if len(result.Errors) > 0 || result.Data.(map[string]interface{})["search"] != "x" {
			t.Errorf("%v %v", result.Data, result.Errors)
		}
	})
}

// Building schemas that share an input object while fields are added to it
// does not race.
func TestAddFieldConfig_WhileBuildingSchemas(t *testing.T) {
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Shared",
		Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}},
	})
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"in": {Type: input}}},
	}})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			input.AddFieldConfig(fmt.Sprintf("f%d", i), &graphql.InputObjectFieldConfig{Type: graphql.String})
		}()
		go func() {
			defer wg.Done()
			if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: query}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

// NewSchema reports the error of a root type, of a union member and of an
// implemented interface, read through Error.
func TestNewSchema_ReportsTypeErrors(t *testing.T) {
	valid := graphql.NewObject(graphql.ObjectConfig{Name: "Valid", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	unnamed := graphql.NewObject(graphql.ObjectConfig{})

	member := graphql.NewObject(graphql.ObjectConfig{Name: "Member", Fields: graphql.Fields{"broken": {}}})
	member.Fields()
	union := graphql.NewUnion(graphql.UnionConfig{
		Name:        "Either",
		Types:       []*graphql.Object{member},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return member },
	})

	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "Broken", Fields: graphql.Fields{"broken": {}}})
	iface.Fields()
	implementer := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Implementer",
		Interfaces: []*graphql.Interface{iface},
		Fields:     graphql.Fields{"broken": {Type: graphql.String}},
	})

	for name, config := range map[string]graphql.SchemaConfig{
		"query":     {Query: unnamed},
		"mutation":  {Query: valid, Mutation: unnamed},
		"member":    {Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"u": {Type: union}}})},
		"interface": {Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"i": {Type: implementer}}})},
	} {
		_, err := graphql.NewSchema(config)
		if err == nil || name == "member" && !strings.Contains(err.Error(), "Member.broken") {
			t.Errorf("%s: error %v", name, err)
		}
	}
}
