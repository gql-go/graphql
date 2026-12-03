package graphql_test

import (
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

func reentrantSchema(t *testing.T) (graphql.Schema, *graphql.Interface) {
	t.Helper()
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
	return schema, node
}

func reentrantTypeNames(schema graphql.Schema) string {
	names := []string{}
	for name := range schema.TypeMap() {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, " ")
}

// An AppendType made from the fields thunk of a type being appended returns
// an error, and the outer AppendType goes on. It used to recurse without end
// when the outer type implemented an interface.
func TestAppendType_FromAFieldsThunk(t *testing.T) {
	for _, implementsNode := range []bool{false, true} {
		schema, node := reentrantSchema(t)
		inner := graphql.NewObject(graphql.ObjectConfig{
			Name:       "Inner",
			Interfaces: []*graphql.Interface{node},
			Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		})
		var interfaces []*graphql.Interface
		if implementsNode {
			interfaces = []*graphql.Interface{node}
		}
		calls := 0
		var nested, invalid error
		outer := graphql.NewObject(graphql.ObjectConfig{
			Name:       "Outer",
			Interfaces: interfaces,
			Fields: graphql.FieldsThunk(func() graphql.Fields {
				calls++
				if calls > 1 {
					t.Fatal("the fields thunk ran more than once")
				}
				nested = schema.AppendType(inner)
				invalid = schema.AppendType(graphql.NewObject(graphql.ObjectConfig{Name: "1bad"}))
				return graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}
			}),
		})

		if err := schema.AppendType(outer); err != nil {
			t.Fatalf("implements Node %v: outer: %v", implementsNode, err)
		}
		if !errors.Is(nested, graphql.ErrAppendTypeInProgress) {
			t.Errorf("implements Node %v: nested: got %v, want ErrAppendTypeInProgress", implementsNode, nested)
		}
		// The same error, also for a type that is itself invalid.
		if !errors.Is(invalid, graphql.ErrAppendTypeInProgress) {
			t.Errorf("implements Node %v: nested invalid type: got %v, want ErrAppendTypeInProgress", implementsNode, invalid)
		}
		if schema.Type("Outer") != outer || schema.Type("Inner") != nil {
			t.Errorf("implements Node %v: types are %q", implementsNode, reentrantTypeNames(schema))
		}
		if schema.IsPossibleType(node, outer) != implementsNode || schema.IsPossibleType(node, inner) {
			t.Errorf("implements Node %v: possible types of Node are wrong", implementsNode)
		}

		// From outside type definitions, the same type is appended.
		if err := schema.AppendType(inner); err != nil {
			t.Fatalf("implements Node %v: appending Inner afterwards: %v", implementsNode, err)
		}
		if schema.Type("Inner") != inner || !schema.IsPossibleType(node, inner) {
			t.Errorf("implements Node %v: Inner was not appended", implementsNode)
		}
	}
}

// The schema is free for the next AppendType after one that fails or panics,
// and a copy of the schema sees an AppendType in progress on the original.
func TestAppendType_InProgressIsCleared(t *testing.T) {
	schema, _ := reentrantSchema(t)
	bad := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Bad",
		Fields: graphql.Fields{"1bad": &graphql.Field{Type: graphql.String}},
	})
	if err := schema.AppendType(bad); err == nil || errors.Is(err, graphql.ErrAppendTypeInProgress) {
		t.Fatalf("got %v, want the field name error", err)
	}

	panics := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Panics",
		Fields: graphql.FieldsThunk(func() graphql.Fields { panic("boom") }),
	})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic of the thunk did not reach the caller")
			}
		}()
		_ = schema.AppendType(panics)
	}()

	copied := schema
	var fromCopy error
	outer := graphql.NewObject(graphql.ObjectConfig{
		Name: "Outer",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			fromCopy = copied.AppendType(graphql.NewObject(graphql.ObjectConfig{
				Name:   "Other",
				Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
			}))
			return graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}
		}),
	})
	if err := schema.AppendType(outer); err != nil {
		t.Fatalf("after a failure and a panic: %v", err)
	}
	if !errors.Is(fromCopy, graphql.ErrAppendTypeInProgress) {
		t.Errorf("from a copy: got %v, want ErrAppendTypeInProgress", fromCopy)
	}

	var zero graphql.Schema
	if err := zero.AppendType(graphql.NewObject(graphql.ObjectConfig{
		Name:   "Book",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})); err != nil {
		t.Errorf("the zero schema: %v", err)
	}
}
