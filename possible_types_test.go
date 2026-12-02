package graphql_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
)

// abstractSchema returns a schema with n interfaces, each implemented by one
// object type, and a union of all the object types.
func abstractSchema(t testing.TB, n int) (graphql.Schema, []*graphql.Interface, []*graphql.Object, *graphql.Union) {
	t.Helper()
	ifaces := make([]*graphql.Interface, n)
	objects := make([]*graphql.Object, n)
	types := make([]graphql.Type, n)
	for i := 0; i < n; i++ {
		ifaces[i] = graphql.NewInterface(graphql.InterfaceConfig{
			Name:        fmt.Sprintf("Node%d", i),
			Fields:      graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
			ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
		})
		objects[i] = graphql.NewObject(graphql.ObjectConfig{
			Name:       fmt.Sprintf("Thing%d", i),
			Interfaces: []*graphql.Interface{ifaces[i]},
			Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		})
		types[i] = objects[i]
	}
	union := graphql.NewUnion(graphql.UnionConfig{
		Name:        "AnyThing",
		Types:       objects,
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	types = append(types, union)
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"node": &graphql.Field{Type: ifaces[0]}},
		}),
		Types: types,
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema, ifaces, objects, union
}

// Concurrent first use of many abstract types used to write to a shared map
// and crash with "concurrent map writes", which recover cannot catch.
func TestIsPossibleType_Concurrent(t *testing.T) {
	schema, ifaces, objects, union := abstractSchema(t, 200)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			<-start
			for i := range ifaces {
				k := (i + g*7) % len(ifaces)
				if !schema.IsPossibleType(ifaces[k], objects[k]) {
					t.Errorf("%s is not a possible type of %s", objects[k], ifaces[k])
				}
				if !schema.IsPossibleType(union, objects[k]) {
					t.Errorf("%s is not a possible type of %s", objects[k], union)
				}
			}
		}(g)
	}
	close(start)
	wg.Wait()
}

func TestIsPossibleType_ConcurrentExecution(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	var types []graphql.Type
	var objects []*graphql.Object
	for i := 0; i < 50; i++ {
		name := fmt.Sprintf("Kind%d", i)
		obj := graphql.NewObject(graphql.ObjectConfig{
			Name:       name,
			Interfaces: []*graphql.Interface{node},
			Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
			IsTypeOf: func(p graphql.IsTypeOfParams) bool {
				return p.Value.(map[string]interface{})["kind"] == name
			},
		})
		objects = append(objects, obj)
		types = append(types, obj)
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"node": &graphql.Field{
					Type: node,
					Args: graphql.FieldConfigArgument{"kind": &graphql.ArgumentConfig{Type: graphql.String}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return map[string]interface{}{"kind": p.Args["kind"], "id": "1"}, nil
					},
				},
			},
		}),
		Types: types,
	})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			<-start
			for i := range objects {
				kind := objects[(i+g*3)%len(objects)].Name()
				r := graphql.Do(graphql.Params{
					Schema:         schema,
					RequestString:  `query($k: String) { node(kind: $k) { __typename ... on ` + kind + ` { id } } }`,
					VariableValues: map[string]interface{}{"k": kind},
				})
				if len(r.Errors) > 0 {
					t.Errorf("%s: %v", kind, r.Errors)
					return
				}
				if got := r.Data.(map[string]interface{})["node"].(map[string]interface{})["__typename"]; got != kind {
					t.Errorf("__typename = %v, want %s", got, kind)
				}
			}
		}(g)
	}
	close(start)
	wg.Wait()
}

func TestIsPossibleType(t *testing.T) {
	schema, ifaces, objects, union := abstractSchema(t, 3)
	outside := graphql.NewUnion(graphql.UnionConfig{
		Name:        "Outside",
		Types:       []*graphql.Object{objects[1]},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})

	cases := []struct {
		name     string
		schema   graphql.Schema
		abstract graphql.Abstract
		object   *graphql.Object
		want     bool
	}{
		{"interface implementation", schema, ifaces[0], objects[0], true},
		{"other interface", schema, ifaces[0], objects[1], false},
		{"union member", schema, union, objects[2], true},
		{"union outside the schema", schema, outside, objects[1], true},
		{"not a member of a union outside the schema", schema, outside, objects[0], false},
		{"zero Schema, union", graphql.Schema{}, union, objects[0], true},
		{"zero Schema, interface", graphql.Schema{}, ifaces[0], objects[0], false},
	}
	for _, c := range cases {
		if got := c.schema.IsPossibleType(c.abstract, c.object); got != c.want {
			t.Errorf("%s: IsPossibleType(%s, %s) = %v, want %v", c.name, c.abstract, c.object, got, c.want)
		}
	}
}

// A type appended after NewSchema, even after the interface was checked,
// is a possible type of the interfaces it implements.
func TestIsPossibleType_AfterAppendType(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	book := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		IsTypeOf:   func(p graphql.IsTypeOfParams) bool { return p.Value == "book" },
	})
	author := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Author",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return "a1", nil
		}}},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool { return p.Value == "author" },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"node": &graphql.Field{
				Type:    node,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return "author", nil },
			}},
		}),
		Types: []graphql.Type{book},
	})
	if err != nil {
		t.Fatal(err)
	}
	if schema.IsPossibleType(node, author) {
		t.Fatal("Author is a possible type before it was appended")
	}
	if err := schema.AppendType(author); err != nil {
		t.Fatal(err)
	}
	if !schema.IsPossibleType(node, author) {
		t.Error("Author is not a possible type after AppendType")
	}
	if !schema.IsPossibleType(node, book) {
		t.Error("Book is no longer a possible type after AppendType")
	}
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ node { __typename ... on Author { id } } }`})
	if len(r.Errors) > 0 {
		t.Fatal(r.Errors)
	}
	if got := fmt.Sprint(r.Data); got != "map[node:map[__typename:Author id:a1]]" {
		t.Errorf("data = %s", got)
	}
}

func BenchmarkIsPossibleType(b *testing.B) {
	schema, ifaces, objects, union := abstractSchema(b, 100)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		k := i % len(objects)
		schema.IsPossibleType(ifaces[k], objects[k])
		schema.IsPossibleType(union, objects[k])
	}
}

// A Schema is passed by value, for example in Params. A copy made before
// AppendType sees the appended type, as it sees the new type map entry.
func TestIsPossibleType_CopyBeforeAppendType(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	author := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Author",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return "a1", nil
		}}},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool { return p.Value == "author" },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"node": &graphql.Field{
				Type:    node,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return "author", nil },
			}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	params := graphql.Params{Schema: schema, RequestString: `{ node { ... on Author { id } } }`}
	if err := schema.AppendType(author); err != nil {
		t.Fatal(err)
	}
	if !params.Schema.IsPossibleType(node, author) {
		t.Error("a copy made before AppendType does not see the appended type")
	}
	r := graphql.Do(params)
	if len(r.Errors) > 0 {
		t.Fatal(r.Errors)
	}
	if got := fmt.Sprint(r.Data); got != "map[node:map[id:a1]]" {
		t.Errorf("data through the copy = %s", got)
	}
}

// An AppendType rejected by interface validation does not make the rejected
// type a possible type.
func TestIsPossibleType_FailedAppendType(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"node": &graphql.Field{Type: node}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	broken := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Broken",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	if err := schema.AppendType(broken); err == nil {
		t.Fatal("AppendType accepted an object that does not implement its interface")
	}
	if schema.IsPossibleType(node, broken) {
		t.Error("a type rejected by AppendType is a possible type")
	}
}
