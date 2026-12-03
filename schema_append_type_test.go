package graphql_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

func appendTypeSchema(t *testing.T) (graphql.Schema, *graphql.Interface) {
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

func typeNames(schema graphql.Schema) string {
	names := []string{}
	for name := range schema.TypeMap() {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, " ")
}

func introspectedTypeNames(t *testing.T, schema graphql.Schema) string {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __schema { types { name } } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	names := []string{}
	for _, item := range result.Data.(map[string]interface{})["__schema"].(map[string]interface{})["types"].([]interface{}) {
		names = append(names, item.(map[string]interface{})["name"].(string))
	}
	sort.Strings(names)
	return strings.Join(names, " ")
}

// A rejected AppendType leaves the schema as it was, whatever makes it fail.
func TestAppendType_RejectedTypeIsNotAdded(t *testing.T) {
	badFieldName := func(*graphql.Interface) graphql.Type {
		return graphql.NewObject(graphql.ObjectConfig{
			Name: "Added",
			Fields: graphql.Fields{
				"good": &graphql.Field{Type: graphql.String},
				"1bad": &graphql.Field{Type: graphql.String},
			},
		})
	}
	tests := []struct {
		name  string
		added func(node *graphql.Interface) graphql.Type
		want  string
	}{
		{"invalid field name", badFieldName, `Names must match`},
		{"invalid field of a type it refers to", func(node *graphql.Interface) graphql.Type {
			return graphql.NewObject(graphql.ObjectConfig{
				Name: "Parent",
				Fields: graphql.Fields{
					"other": &graphql.Field{Type: graphql.NewObject(graphql.ObjectConfig{
						Name:   "Other",
						Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
					})},
					"child": &graphql.Field{Type: graphql.NewList(badFieldName(node))},
				},
			})
		}, `Names must match`},
		{"input field without a type in an argument", func(*graphql.Interface) graphql.Type {
			return graphql.NewObject(graphql.ObjectConfig{
				Name: "Added",
				Fields: graphql.Fields{
					"field": &graphql.Field{
						Type: graphql.String,
						Args: graphql.FieldConfigArgument{"input": &graphql.ArgumentConfig{
							Type: graphql.NewInputObject(graphql.InputObjectConfig{
								Name:   "AddedInput",
								Fields: graphql.InputObjectConfigFieldMap{"untyped": &graphql.InputObjectFieldConfig{}},
							}),
						}},
					},
				},
			})
		}, `AddedInput.untyped field type must be Input Type`},
		{"interface that is not implemented", func(node *graphql.Interface) graphql.Type {
			return graphql.NewObject(graphql.ObjectConfig{
				Name:       "Added",
				Interfaces: []*graphql.Interface{node},
				Fields:     graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
			})
		}, `"Node" expects field "id" but "Added" does not provide it`},
		{"name of a type in the schema", func(*graphql.Interface) graphql.Type {
			return graphql.NewObject(graphql.ObjectConfig{
				Name: "Added",
				Fields: graphql.Fields{
					"node": &graphql.Field{Type: graphql.NewObject(graphql.ObjectConfig{
						Name:   "Node",
						Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
					})},
				},
			})
		}, `Schema must contain unique named types but contains multiple types named "Node"`},
		{"typed field whose arguments struct does not match", func(*graphql.Interface) graphql.Type {
			return graphql.NewObject(graphql.ObjectConfig{
				Name: "Added",
				Fields: graphql.Fields{
					"field": graphql.TypedField(graphql.TypedFieldConfig[any, struct {
						ID int `graphql:"id"`
					}, string]{
						Type: graphql.String,
						Args: graphql.FieldConfigArgument{"id": &graphql.ArgumentConfig{Type: graphql.ID}},
					}),
				},
			})
		}, `Added.field: field ID of`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema, node := appendTypeSchema(t)
			copied := schema
			before, introspected := typeNames(schema), introspectedTypeNames(t, schema)
			added := tt.added(node)

			for attempt := 1; attempt <= 2; attempt++ {
				err := schema.AppendType(added)
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("attempt %d: got %v, want an error with %q", attempt, err, tt.want)
				}
				if after := typeNames(schema); after != before {
					t.Errorf("attempt %d: types are %q, were %q", attempt, after, before)
				}
			}
			if after := typeNames(copied); after != before {
				t.Errorf("a copy of the schema: types are %q, were %q", after, before)
			}
			if after := introspectedTypeNames(t, schema); after != introspected {
				t.Errorf("introspection lists %q, listed %q", after, introspected)
			}
			if object, ok := added.(*graphql.Object); ok && schema.IsPossibleType(node, object) {
				t.Error("the rejected type is a possible type of the interface")
			}

			// A corrected type with the same name is accepted.
			fixed := graphql.NewObject(graphql.ObjectConfig{
				Name:       added.Name(),
				Interfaces: []*graphql.Interface{node},
				Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
			})
			if err := schema.AppendType(fixed); err != nil {
				t.Fatalf("the corrected type: %v", err)
			}
			if schema.Type(added.Name()) != fixed || copied.Type(added.Name()) != fixed {
				t.Error("the corrected type is not in the schema and its copy")
			}
			if !schema.IsPossibleType(node, fixed) {
				t.Error("the corrected type is not a possible type of the interface")
			}
		})
	}
}

func TestAppendType_AddsTheTypesItRefersTo(t *testing.T) {
	schema, node := appendTypeSchema(t)
	tag := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Tag",
		Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	book := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.Fields{
			"id":   &graphql.Field{Type: graphql.ID},
			"tags": &graphql.Field{Type: graphql.NewList(tag)},
		},
	})
	if err := schema.AppendType(book); err != nil {
		t.Fatal(err)
	}
	if schema.Type("Book") != book || schema.Type("Tag") != tag {
		t.Errorf("types are %q", typeNames(schema))
	}
	if err := schema.AppendType(book); err != nil {
		t.Errorf("appending the same type again: %v", err)
	}
}

func TestAppendType_OnTheZeroSchema(t *testing.T) {
	var schema graphql.Schema
	book := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Book",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	if err := schema.AppendType(book); err != nil {
		t.Fatal(err)
	}
	if schema.Type("Book") != book {
		t.Errorf("types are %q", typeNames(schema))
	}
}

// AddImplementation validates whatever the type map holds, and changes
// nothing when it fails.
func TestAddImplementation_RejectsAnInvalidTypeMap(t *testing.T) {
	schema, node := appendTypeSchema(t)
	if err := schema.AddImplementation(); err != nil {
		t.Fatal(err)
	}
	broken := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Broken",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	schema.TypeMap()["Broken"] = broken
	if err := schema.AddImplementation(); err == nil {
		t.Fatal("AddImplementation accepted an object that does not implement its interface")
	}
	if schema.IsPossibleType(node, broken) {
		t.Error("the rejected type is a possible type of the interface")
	}
}

// A fields thunk may append another type to the same schema while its own
// type is being appended, also one that refers back to it. Both end up in
// the schema and its indexes, and another type with the name of the one in
// progress is rejected.
func TestAppendType_NestedAppendFromADefinition(t *testing.T) {
	schema, node := appendTypeSchema(t)
	var outer *graphql.Object
	inner := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Inner",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id":    &graphql.Field{Type: graphql.ID},
				"outer": &graphql.Field{Type: outer},
			}
		}),
	})
	var nested, duplicate error
	outer = graphql.NewObject(graphql.ObjectConfig{
		Name: "Outer",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			nested = schema.AppendType(inner)
			duplicate = schema.AppendType(graphql.NewObject(graphql.ObjectConfig{
				Name:   "Outer",
				Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
			}))
			return graphql.Fields{"inner": &graphql.Field{Type: inner}}
		}),
	})
	if err := schema.AppendType(outer); err != nil || nested != nil {
		t.Fatalf("outer: %v, nested: %v", err, nested)
	}
	if duplicate == nil || !strings.Contains(duplicate.Error(), `multiple types named "Outer"`) {
		t.Errorf("another type named Outer: got %v, want a duplicate name error", duplicate)
	}
	if schema.Type("Inner") != inner || schema.Type("Outer") != outer {
		t.Errorf("types are %q", typeNames(schema))
	}
	if got := strings.Join(objectNames(schema.PossibleTypes(node)), " "); got != "Inner" {
		t.Errorf("possible types of Node are %q, want Inner", got)
	}
}

// A type that a definition callback appends belongs to the append in
// progress: when the outer type is rejected, it goes too, with the types that
// only the outer call had brought in. Appending it by itself works afterwards.
func TestAppendType_NestedAppendIsRejectedWithTheOuter(t *testing.T) {
	schema, node := appendTypeSchema(t)
	before := typeNames(schema)
	extra := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Extra",
		Fields:      graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	inner := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Inner",
		Interfaces: []*graphql.Interface{node, extra},
		Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	var nested error
	child := graphql.NewObject(graphql.ObjectConfig{
		Name: "Child",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			nested = schema.AppendType(inner)
			return graphql.Fields{"1bad": &graphql.Field{Type: graphql.String}}
		}),
	})
	outer := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Outer",
		Interfaces: []*graphql.Interface{node, extra},
		Fields: graphql.Fields{
			"id":    &graphql.Field{Type: graphql.ID},
			"child": &graphql.Field{Type: child},
		},
	})
	if err := schema.AppendType(outer); err == nil || nested != nil {
		t.Fatalf("outer: %v, want an error; nested: %v, want none", err, nested)
	}
	copied := schema
	for name, s := range map[string]graphql.Schema{"schema": schema, "copy": copied} {
		if after := typeNames(s); after != before {
			t.Errorf("%s: types are %q, were %q", name, after, before)
		}
		if s.IsPossibleType(node, outer) || s.IsPossibleType(node, inner) || s.IsPossibleType(extra, inner) {
			t.Errorf("%s: a rejected type is a possible type of its interfaces", name)
		}
		if got := s.PossibleTypes(node); len(got) != 0 {
			t.Errorf("%s: possible types of Node are %v, want none", name, objectNames(got))
		}
		if got := s.PossibleTypes(extra); len(got) != 0 {
			t.Errorf("%s: possible types of Extra are %v, want none", name, objectNames(got))
		}
	}

	if err := schema.AppendType(inner); err != nil {
		t.Fatalf("appending the nested type by itself: %v", err)
	}
	if schema.Type("Inner") != inner || schema.Type("Extra") != extra || !schema.IsPossibleType(extra, inner) {
		t.Errorf("types are %q", typeNames(schema))
	}
}

// A nested append that is rejected takes out only what it added, and the
// outer append goes on.
func TestAppendType_RejectedNestedAppend(t *testing.T) {
	schema, node := appendTypeSchema(t)
	var nested error
	outer := graphql.NewObject(graphql.ObjectConfig{
		Name: "Outer",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			nested = schema.AppendType(graphql.NewObject(graphql.ObjectConfig{
				Name:       "Inner",
				Interfaces: []*graphql.Interface{node},
				Fields:     graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
			}))
			return graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}
		}),
	})
	if err := schema.AppendType(outer); err != nil {
		t.Fatal(err)
	}
	if nested == nil {
		t.Error("the nested append accepted an object that does not implement its interface")
	}
	if schema.Type("Outer") != outer || schema.Type("Inner") != nil {
		t.Errorf("types are %q", typeNames(schema))
	}
	if got := schema.PossibleTypes(node); len(got) != 0 {
		t.Errorf("possible types of Node are %v, want none", objectNames(got))
	}
}

// A panic in a definition callback leaves the schema as it was, and the next
// AppendType is not taken for a nested one.
func TestAppendType_PanicInADefinition(t *testing.T) {
	schema, node := appendTypeSchema(t)
	before := typeNames(schema)
	outer := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Outer",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			panic("boom")
		}),
	})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic of the callback did not reach the caller")
			}
		}()
		_ = schema.AppendType(outer)
	}()
	if after := typeNames(schema); after != before {
		t.Errorf("types are %q, were %q", after, before)
	}

	bad := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Bad",
		Fields: graphql.Fields{"1bad": &graphql.Field{Type: graphql.String}},
	})
	if err := schema.AppendType(bad); err == nil || schema.Type("Bad") != nil {
		t.Errorf("after a panic: got %v, types are %q", err, typeNames(schema))
	}
}
