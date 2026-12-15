package graphql_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
)

// NewSchema rejects two directives with one name, a built-in one included,
// and accepts distinct names.
func TestNewSchema_DuplicateDirectiveNames(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	directive := func(name string) *graphql.Directive {
		return graphql.NewDirective(graphql.DirectiveConfig{Name: name, Locations: []string{graphql.DirectiveLocationField}})
	}
	for _, tc := range []struct {
		directives []*graphql.Directive
		want       string
	}{
		{append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), directive("specifiedBy")), `There can be only one directive named "@specifiedBy".`},
		{[]*graphql.Directive{directive("tag"), directive("other"), directive("tag")}, `There can be only one directive named "@tag".`},
		{append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), graphql.SkipDirective), `There can be only one directive named "@skip".`},
		{append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), directive("tag")), ""},
	} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Directives: tc.directives})
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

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
	user := graphql.NewObject(graphql.ObjectConfig{
		Name:       "User",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	schema.TypeMap()["User"] = user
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
	if schema.IsPossibleType(node, broken) || slices.Contains(schema.PossibleTypes(node), broken) {
		t.Error("the rejected type is a possible type of the interface")
	}
	if !schema.IsPossibleType(node, user) || !slices.Contains(schema.PossibleTypes(node), user) {
		t.Error("the failed call dropped an implementation it had accepted before")
	}
}

// A rejected type is taken out by the name it was added under, also when a
// definition changes the name afterwards.
func TestAppendType_RejectedTypeThatChangesItsName(t *testing.T) {
	schema, _ := appendTypeSchema(t)
	before := typeNames(schema)
	var pending *graphql.Object
	pending = graphql.NewObject(graphql.ObjectConfig{
		Name: "Pending",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			pending.PrivateName = "Renamed"
			return graphql.Fields{"1bad": &graphql.Field{Type: graphql.String}}
		}),
	})
	if err := schema.AppendType(pending); err == nil {
		t.Fatal("AppendType accepted a type with an invalid field name")
	}
	if after := typeNames(schema); after != before {
		t.Errorf("types are %q, were %q", after, before)
	}
}

// uncomparableType is a Type implemented outside the package whose Go value
// cannot be compared.
type uncomparableType struct {
	*graphql.Scalar
	tags []string
}

func TestAppendType_RejectedWithAnUncomparableType(t *testing.T) {
	schema, node := appendTypeSchema(t)
	before := typeNames(schema)
	custom := uncomparableType{tags: []string{"a slice makes the value uncomparable"}}
	custom.Scalar = graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Custom",
		Serialize: func(value interface{}) interface{} { return custom.tags },
	})
	// The interface is validated after every type was added.
	added := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Added",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"custom": &graphql.Field{Type: custom}},
	})
	if err := schema.AppendType(added); err == nil {
		t.Fatal("AppendType accepted an object that does not implement its interface")
	}
	if after := typeNames(schema); after != before {
		t.Errorf("types are %q, were %q", after, before)
	}
}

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
	if schema.Type("Other") != nil || copied.Type("Other") != nil {
		t.Error("the AppendType rejected as in progress added its type")
	}

	var zero graphql.Schema
	if err := zero.AppendType(graphql.NewObject(graphql.ObjectConfig{
		Name:   "Book",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})); err != nil {
		t.Errorf("the zero schema: %v", err)
	}
}

// reentrantType is a Type whose Error calls AppendType on the schema.
type reentrantType struct {
	*graphql.Object
	schema *graphql.Schema
	nested *error
}

func (r reentrantType) Error() error {
	*r.nested = r.schema.AppendType(graphql.NewObject(graphql.ObjectConfig{
		Name:   "FromError",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	}))
	return r.Object.Error()
}

// The guard covers the whole call, including the Error method of the type,
// and it is cleared even when a callback replaces the schema value.
func TestAppendType_InProgressCoversTheWholeCall(t *testing.T) {
	schema, _ := reentrantSchema(t)
	var nested error
	typ := reentrantType{
		Object: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Outer",
			Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		}),
		schema: &schema,
		nested: &nested,
	}
	if err := schema.AppendType(typ); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(nested, graphql.ErrAppendTypeInProgress) || schema.Type("FromError") != nil {
		t.Errorf("an AppendType from Error: got %v, types are %q", nested, reentrantTypeNames(schema))
	}

	// The callback replaces the very value AppendType was called on; another
	// copy shares the index that the flag was set on.
	replaced, other := schema, schema
	replacing := graphql.NewObject(graphql.ObjectConfig{
		Name: "Replacing",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			replaced = graphql.Schema{}
			panic("boom")
		}),
	})
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Errorf("recovered %v, want the panic of the callback", r)
			}
		}()
		_ = replaced.AppendType(replacing)
	}()
	if err := other.AppendType(graphql.NewObject(graphql.ObjectConfig{
		Name:   "After",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})); err != nil {
		t.Errorf("after a callback replaced the schema value and panicked: %v", err)
	}
}

// zeroingType is a Type whose Error replaces the schema with a zero value.
type zeroingType struct {
	*graphql.Object
	schema *graphql.Schema
}

func (z zeroingType) Error() error {
	*z.schema = graphql.Schema{}
	return z.Object.Error()
}

func TestAppendType_ErrorThatReplacesTheSchema(t *testing.T) {
	schema, _ := reentrantSchema(t)
	typ := zeroingType{
		Object: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Book",
			Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		}),
		schema: &schema,
	}
	if err := schema.AppendType(typ); err != nil {
		t.Fatal(err)
	}
	if schema.Type("Book") == nil {
		t.Errorf("types are %q", reentrantTypeNames(schema))
	}
}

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

func objectNames(objects []*graphql.Object) []string {
	names := make([]string, 0, len(objects))
	for _, object := range objects {
		names = append(names, object.Name())
	}
	sort.Strings(names)
	return names
}

// Validating an appended implementation can ask whether that same type is a
// possible type, as for a field that narrows Node.next to B.next: B.
func TestAppendType_ImplementationNarrowsFieldToItself(t *testing.T) {
	var node *graphql.Interface
	node = graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Node",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{"next": &graphql.Field{Type: node}}
		}),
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
	var b *graphql.Object
	b = graphql.NewObject(graphql.ObjectConfig{
		Name:       "B",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{"next": &graphql.Field{Type: b}}
		}),
	})
	if err := schema.AppendType(b); err != nil {
		t.Fatalf("AppendType rejected a valid implementation: %v", err)
	}
	if !schema.IsPossibleType(node, b) {
		t.Error("B is not a possible type of Node")
	}
}

// A rejected AppendType that introduces both an interface and an invalid
// implementation leaves neither in the possible types.
func TestAppendType_RejectedWithNewInterface(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.String}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	named := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Named",
		Fields:      graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	broken := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Broken",
		Interfaces: []*graphql.Interface{named},
		Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	if err := schema.AppendType(broken); err == nil {
		t.Fatal("AppendType accepted an object that does not implement its interface")
	}
	if schema.IsPossibleType(named, broken) {
		t.Error("a type rejected by AppendType is a possible type of a new interface")
	}
	if got := schema.PossibleTypes(named); len(got) != 0 {
		t.Errorf("PossibleTypes = %v, want none", objectNames(got))
	}
}

// After a rejected AppendType, PossibleTypes and IsPossibleType agree with the
// state before the call.
func TestAppendType_RejectedRestoresImplementations(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	book := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"node": &graphql.Field{Type: node}},
		}),
		Types: []graphql.Type{book},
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
	if got := objectNames(schema.PossibleTypes(node)); !reflect.DeepEqual(got, []string{"Book"}) {
		t.Errorf("PossibleTypes = %v, want [Book]", got)
	}
	if schema.IsPossibleType(node, broken) || !schema.IsPossibleType(node, book) {
		t.Error("IsPossibleType does not match the state before the rejected append")
	}
}

// Each AppendType used to list the earlier implementations again, also in
// introspection.
func TestAppendType_NoDuplicateImplementations(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	object := func(name string) *graphql.Object {
		return graphql.NewObject(graphql.ObjectConfig{
			Name:       name,
			Interfaces: []*graphql.Interface{node},
			Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		})
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"node": &graphql.Field{Type: node}},
		}),
		Types: []graphql.Type{object("A")},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"B", "C"} {
		if err := schema.AppendType(object(name)); err != nil {
			t.Fatal(err)
		}
	}
	if got := objectNames(schema.PossibleTypes(node)); !reflect.DeepEqual(got, []string{"A", "B", "C"}) {
		t.Errorf("PossibleTypes = %v, want [A B C]", got)
	}
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __type(name: "Node") { possibleTypes { name } } }`})
	if len(r.Errors) > 0 {
		t.Fatal(r.Errors)
	}
	if got := len(r.Data.(map[string]interface{})["__type"].(map[string]interface{})["possibleTypes"].([]interface{})); got != 3 {
		t.Errorf("introspection lists %d possible types, want 3", got)
	}
}

func TestAddImplementation_ZeroSchema(t *testing.T) {
	var schema graphql.Schema
	if err := schema.AddImplementation(); err != nil {
		t.Fatal(err)
	}
	union := graphql.NewUnion(graphql.UnionConfig{
		Name:        "U",
		Types:       []*graphql.Object{graphql.NewObject(graphql.ObjectConfig{Name: "O", Fields: graphql.Fields{"f": &graphql.Field{Type: graphql.String}}})},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	if !schema.IsPossibleType(union, union.Types()[0]) {
		t.Error("a union member is not a possible type on a zero Schema")
	}
}

// A union outside the schema that shares the name of a schema union is
// answered from its own members, not from the schema's.
func TestIsPossibleType_SameNameOutsideSchema(t *testing.T) {
	object := func(name string) *graphql.Object {
		return graphql.NewObject(graphql.ObjectConfig{Name: name, Fields: graphql.Fields{"f": &graphql.Field{Type: graphql.String}}})
	}
	a, b := object("A"), object("B")
	union := func(member *graphql.Object) *graphql.Union {
		return graphql.NewUnion(graphql.UnionConfig{
			Name:        "U",
			Types:       []*graphql.Object{member},
			ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
		})
	}
	inSchema, outside := union(a), union(b)
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"u": &graphql.Field{Type: inSchema}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !schema.IsPossibleType(outside, b) || schema.IsPossibleType(outside, a) {
		t.Error("a union outside the schema is answered from the schema union with its name")
	}
	if !schema.IsPossibleType(inSchema, a) || schema.IsPossibleType(inSchema, b) {
		t.Error("the schema union is not answered from its own members")
	}
}

// AppendType keeps the order of the implementations an interface already
// had, since default type resolution picks the first type whose IsTypeOf
// matches.
func TestAppendType_KeepsImplementationOrder(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	object := func(name string) *graphql.Object {
		return graphql.NewObject(graphql.ObjectConfig{
			Name:       name,
			Interfaces: []*graphql.Interface{node},
			Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		})
	}
	var types []graphql.Type
	for i := 0; i < 8; i++ {
		types = append(types, object(fmt.Sprintf("T%d", i)))
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"node": &graphql.Field{Type: node}},
		}),
		Types: types,
	})
	if err != nil {
		t.Fatal(err)
	}
	order := func() []string {
		var names []string
		for _, object := range schema.PossibleTypes(node) {
			names = append(names, object.Name())
		}
		return names
	}
	want := order()
	for i := 0; i < 5; i++ {
		name := fmt.Sprintf("Added%d", i)
		if err := schema.AppendType(object(name)); err != nil {
			t.Fatal(err)
		}
		want = append(want, name)
		if got := order(); !reflect.DeepEqual(got, want) {
			t.Fatalf("after appending %s: order = %v, want %v", name, got, want)
		}
	}
}

func TestNewSchema_IncludesTheTypesOfDirectiveArguments(t *testing.T) {
	caseEnum := graphql.NewEnum(graphql.EnumConfig{Name: "Case", Values: graphql.EnumValueConfigMap{
		"UPPER": {Value: "upper"}, "LOWER": {Value: "lower"},
	}})
	options := graphql.NewInputObject(graphql.InputObjectConfig{Name: "FormatOptions", Fields: graphql.InputObjectConfigFieldMap{
		"case": {Type: caseEnum},
	}})
	format := graphql.NewDirective(graphql.DirectiveConfig{
		Name:      "format",
		Locations: []string{graphql.DirectiveLocationField},
		Args: graphql.FieldConfigArgument{
			"length":  {Type: graphql.NewNonNull(graphql.Int)},
			"options": {Type: options},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return "Earthsea", nil
			}},
		}}),
		Directives: append(graphql.SpecifiedDirectives, format),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Int", "FormatOptions", "Case"} {
		if schema.Type(name) == nil {
			t.Errorf("Schema.Type(%q) = nil, want the directive argument type", name)
		}
	}

	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query ($n: Int!, $o: FormatOptions) { title @format(length: $n, options: $o) }`,
		VariableValues: map[string]interface{}{"n": 5, "o": map[string]interface{}{"case": "UPPER"}},
	})
	if len(result.Errors) != 0 {
		t.Errorf("variables of directive argument types: errors %v", result.Errors)
	}

	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __schema { types { name } } }`})
	var names []string
	for _, ty := range result.Data.(map[string]interface{})["__schema"].(map[string]interface{})["types"].([]interface{}) {
		names = append(names, ty.(map[string]interface{})["name"].(string))
	}
	listed := strings.Join(names, ",")
	for _, name := range []string{"Int", "FormatOptions", "Case"} {
		if !strings.Contains(","+listed+",", ","+name+",") {
			t.Errorf("introspection types %v do not list %s", names, name)
		}
	}
}

func TestNewSchema_RejectsADirectiveArgumentTypeWithATakenName(t *testing.T) {
	other := graphql.NewEnum(graphql.EnumConfig{Name: "Case", Values: graphql.EnumValueConfigMap{"A": {}}})
	directiveCase := graphql.NewEnum(graphql.EnumConfig{Name: "Case", Values: graphql.EnumValueConfigMap{"B": {}}})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"c": &graphql.Field{Type: other},
		}}),
		Directives: append(graphql.SpecifiedDirectives, graphql.NewDirective(graphql.DirectiveConfig{
			Name:      "d",
			Locations: []string{graphql.DirectiveLocationField},
			Args:      graphql.FieldConfigArgument{"c": {Type: directiveCase}},
		})),
	})
	if err == nil || !strings.Contains(err.Error(), "Case") {
		t.Errorf("NewSchema error = %v, want one about the duplicate type Case", err)
	}
}

// interfaceHierarchy builds a schema where Item implements Node and
// Resource, and Resource implements Node, with Resource.parent of type
// Resource where Node.parent is a Node.
func interfaceHierarchy(itemInterfaces func(node, resource *graphql.Interface) []*graphql.Interface) (graphql.Schema, error) {
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{
		"id": {Type: graphql.NewNonNull(graphql.ID)},
	}})
	node.AddFieldConfig("parent", &graphql.Field{Type: node})
	resource := graphql.NewInterface(graphql.InterfaceConfig{
		Name:       "Resource",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"id": {Type: graphql.NewNonNull(graphql.ID)}, "url": {Type: graphql.String}},
	})
	resource.AddFieldConfig("parent", &graphql.Field{Type: resource})
	item := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Item",
		Interfaces: graphql.InterfacesThunk(func() []*graphql.Interface { return itemInterfaces(node, resource) }),
		Fields: graphql.Fields{
			"id":     {Type: graphql.NewNonNull(graphql.ID)},
			"url":    {Type: graphql.String},
			"parent": {Type: resource},
		},
		IsTypeOf: func(graphql.IsTypeOfParams) bool { return true },
	})
	return graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"node": {Type: node, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return map[string]interface{}{"id": "1", "url": "u"}, nil
			}},
		}}),
		Types: []graphql.Type{item},
	})
}

// An interface may implement another, with fields of narrower types, and a
// query reaches the object through either.
func TestNewSchema_InterfaceImplementsInterface(t *testing.T) {
	schema, err := interfaceHierarchy(func(node, resource *graphql.Interface) []*graphql.Interface {
		return []*graphql.Interface{resource, node}
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ node { id ... on Resource { url } ... on Item { url } } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if got := fmt.Sprint(result.Data); got != "map[node:map[id:1 url:u]]" {
		t.Errorf("got %s", got)
	}
	if names := schema.PossibleTypes(schema.Type("Node").(*graphql.Interface)); len(names) != 1 || names[0].Name() != "Item" {
		t.Errorf("possible types of Node: %v", names)
	}
}

// The specification's rules for implementing interfaces apply to an
// interface as to an object, with graphql-js's messages.
func TestNewSchema_InterfaceImplementationErrors(t *testing.T) {
	// Item implements Resource without Node, which Resource implements.
	_, err := interfaceHierarchy(func(_, resource *graphql.Interface) []*graphql.Interface {
		return []*graphql.Interface{resource}
	})
	if err == nil || err.Error() != `Type Item must implement Node because it is implemented by Resource.` {
		t.Errorf("transitive: %v", err)
	}

	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	newSchema := func(types ...graphql.Type) error {
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Types: types})
		return err
	}
	fields := graphql.Fields{"id": {Type: graphql.ID}}

	var self *graphql.Interface
	self = graphql.NewInterface(graphql.InterfaceConfig{Name: "Self", Fields: fields,
		Interfaces: graphql.InterfacesThunk(func() []*graphql.Interface { return []*graphql.Interface{self} })})
	if err := newSchema(self); err == nil || err.Error() != `Type Self cannot implement itself because it would create a circular reference.` {
		t.Errorf("self: %v", err)
	}

	var a, b *graphql.Interface
	a = graphql.NewInterface(graphql.InterfaceConfig{Name: "A", Fields: fields,
		Interfaces: graphql.InterfacesThunk(func() []*graphql.Interface { return []*graphql.Interface{b} })})
	b = graphql.NewInterface(graphql.InterfaceConfig{Name: "B", Fields: fields,
		Interfaces: graphql.InterfacesThunk(func() []*graphql.Interface { return []*graphql.Interface{a} })})
	if err := newSchema(a); err == nil || err.Error() != `Type A cannot implement B because it would create a circular reference.` {
		t.Errorf("cycle: %v", err)
	}

	twice := graphql.NewInterface(graphql.InterfaceConfig{Name: "Twice", Fields: fields})
	dup := graphql.NewInterface(graphql.InterfaceConfig{Name: "Dup", Fields: fields, Interfaces: []*graphql.Interface{twice, twice}})
	if err := newSchema(dup); err == nil || err.Error() != `Type Dup can only implement Twice once.` {
		t.Errorf("twice: %v", err)
	}

	base := graphql.NewInterface(graphql.InterfaceConfig{Name: "Base", Fields: graphql.Fields{"id": {Type: graphql.ID}, "name": {Type: graphql.String}}})
	partial := graphql.NewInterface(graphql.InterfaceConfig{Name: "Partial", Fields: fields, Interfaces: []*graphql.Interface{base}})
	if err := newSchema(partial); err == nil || err.Error() != `"Base" expects field "name" but "Partial" does not provide it.` {
		t.Errorf("missing field: %v", err)
	}
}

// AppendType checks an interface it adds, and leaves the schema as it was.
func TestAppendType_InterfaceImplementsInterface(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	base := graphql.NewInterface(graphql.InterfaceConfig{Name: "Base", Fields: graphql.Fields{"id": {Type: graphql.ID}}})
	child := graphql.NewInterface(graphql.InterfaceConfig{Name: "Child", Fields: graphql.Fields{"id": {Type: graphql.ID}}, Interfaces: []*graphql.Interface{base}})
	object := graphql.NewObject(graphql.ObjectConfig{Name: "Thing", Interfaces: []*graphql.Interface{child}, Fields: graphql.Fields{"id": {Type: graphql.ID}}})
	if err := schema.AppendType(object); err == nil || err.Error() != `Type Thing must implement Base because it is implemented by Child.` {
		t.Fatalf("got %v", err)
	}
	if schema.Type("Thing") != nil || schema.Type("Child") != nil || schema.Type("Base") != nil {
		t.Error("the rejected types stayed in the schema")
	}
}

// NewSchema reports an error of an interface that another interface
// implements, and a name it shares with another type.
func TestNewSchema_InterfaceOfInterfaceErrors(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	fields := graphql.Fields{"id": {Type: graphql.ID}}
	for _, tc := range []struct {
		name  string
		types []graphql.Type
		want  string
	}{
		{"nil interface", []graphql.Type{graphql.NewInterface(graphql.InterfaceConfig{
			Name: "Child", Fields: fields, Interfaces: []*graphql.Interface{nil},
		})}, `Child may only implement Interface types, it cannot implement: <nil>.`},
		{"invalid interface", []graphql.Type{graphql.NewInterface(graphql.InterfaceConfig{
			Name: "Child", Fields: fields, Interfaces: []*graphql.Interface{graphql.NewInterface(graphql.InterfaceConfig{Name: "bad-name", Fields: fields})},
		})}, `Names must match /^[_a-zA-Z][_a-zA-Z0-9]*$/ but "bad-name" does not.`},
		{"shared name", []graphql.Type{
			graphql.NewObject(graphql.ObjectConfig{Name: "Base", Fields: fields}),
			graphql.NewInterface(graphql.InterfaceConfig{
				Name: "Child", Fields: fields, Interfaces: []*graphql.Interface{graphql.NewInterface(graphql.InterfaceConfig{Name: "Base", Fields: fields})},
			}),
		}, `Schema must contain unique named types but contains multiple types named "Base".`},
	} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Types: tc.types})
		if err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
}
