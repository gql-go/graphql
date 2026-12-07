package graphql_test

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/testutil"
)

// orderSchema builds a schema whose maps have enough entries for Go's map
// iteration to vary between instances.
func orderSchema(t *testing.T) graphql.Schema {
	t.Helper()
	letters := []string{"e", "b", "h", "a", "f", "c", "g", "d"}
	enumValues := graphql.EnumValueConfigMap{}
	inputFields := graphql.InputObjectConfigFieldMap{}
	args := graphql.FieldConfigArgument{}
	ifaceFields := graphql.Fields{}
	directiveArgs := graphql.FieldConfigArgument{}
	for _, l := range letters {
		enumValues[strings.ToUpper(l)] = &graphql.EnumValueConfig{}
		inputFields[l] = &graphql.InputObjectFieldConfig{Type: graphql.String}
		args[l] = &graphql.ArgumentConfig{Type: graphql.String}
		ifaceFields[l] = &graphql.Field{Type: graphql.String}
		directiveArgs[l] = &graphql.ArgumentConfig{Type: graphql.String}
	}
	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: ifaceFields})
	var impls []graphql.Type
	for _, l := range letters {
		impls = append(impls, graphql.NewObject(graphql.ObjectConfig{
			Name:       "Impl" + strings.ToUpper(l),
			Interfaces: []*graphql.Interface{iface},
			Fields:     ifaceFields,
			IsTypeOf:   func(graphql.IsTypeOfParams) bool { return false },
		}))
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Types: impls,
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.NewEnum(graphql.EnumConfig{Name: "Letter", Values: enumValues}),
					Args: graphql.FieldConfigArgument{
						"in": &graphql.ArgumentConfig{Type: graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: inputFields})},
					},
				},
				"g":    &graphql.Field{Type: graphql.String, Args: args},
				"node": &graphql.Field{Type: iface},
			},
		}),
		Directives: append(graphql.SpecifiedDirectives, graphql.NewDirective(graphql.DirectiveConfig{
			Name:      "d",
			Locations: []string{graphql.DirectiveLocationField},
			Args:      directiveArgs,
		})),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestIntrospection_IsDeterministic(t *testing.T) {
	var first *graphql.Result
	for i := 0; i < 20; i++ {
		result := graphql.Do(graphql.Params{Schema: orderSchema(t), RequestString: testutil.IntrospectionQuery})
		if len(result.Errors) != 0 {
			t.Fatalf("introspection errors: %v", result.Errors)
		}
		if first == nil {
			first = result
		} else if !reflect.DeepEqual(result, first) {
			t.Fatalf("introspection result %d differs from the first", i)
		}
	}
}

func TestIntrospection_ListsAreSortedByName(t *testing.T) {
	result := graphql.Do(graphql.Params{Schema: orderSchema(t), RequestString: `{
		__schema {
			types { name }
			directives { name args { name } }
		}
		letter: __type(name: "Letter") { enumValues { name } }
		in: __type(name: "In") { inputFields { name } }
		node: __type(name: "Node") { fields { name } possibleTypes { name } }
		query: __type(name: "Query") { fields { name args { name } } }
	}`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	data := result.Data.(map[string]interface{})
	names := func(list interface{}) []string {
		var out []string
		for _, item := range list.([]interface{}) {
			out = append(out, item.(map[string]interface{})["name"].(string))
		}
		return out
	}
	field := func(typ, name string) interface{} {
		return data[typ].(map[string]interface{})[name]
	}
	lists := map[string][]string{
		"__schema.types":      names(field("__schema", "types")),
		"Letter.enumValues":   names(field("letter", "enumValues")),
		"In.inputFields":      names(field("in", "inputFields")),
		"Node.fields":         names(field("node", "fields")),
		"Node.possibleTypes":  names(field("node", "possibleTypes")),
		"Query.fields.g.args": names(field("query", "fields").([]interface{})[1].(map[string]interface{})["args"]),
	}
	for _, d := range field("__schema", "directives").([]interface{}) {
		if d.(map[string]interface{})["name"] == "d" {
			lists["@d.args"] = names(d.(map[string]interface{})["args"])
		}
	}
	for name, list := range lists {
		if len(list) < 2 {
			t.Errorf("%s: got %v, want several entries", name, list)
		}
		if !sort.StringsAreSorted(list) {
			t.Errorf("%s = %v, want sorted by name", name, list)
		}
	}
}

func TestDefinitions_AreSortedByName(t *testing.T) {
	schema := orderSchema(t)
	var values []string
	for _, v := range schema.Type("Letter").(*graphql.Enum).Values() {
		values = append(values, v.Name)
	}
	var args []string
	for _, a := range schema.QueryType().Fields()["g"].Args {
		args = append(args, a.Name())
	}
	var directiveArgs []string
	for _, a := range schema.Directive("d").Args {
		directiveArgs = append(directiveArgs, a.Name())
	}
	var possible []string
	for _, o := range schema.PossibleTypes(schema.Type("Node").(*graphql.Interface)) {
		possible = append(possible, o.Name())
	}
	for name, list := range map[string][]string{
		"Enum.Values":          values,
		"FieldDefinition.Args": args,
		"Directive.Args":       directiveArgs,
		"Schema.PossibleTypes": possible,
	} {
		if len(list) != 8 || !sort.StringsAreSorted(list) {
			t.Errorf("%s = %v, want 8 entries sorted by name", name, list)
		}
	}
}

// Types appended later follow the earlier implementations in PossibleTypes,
// which decides default type resolution, and introspection lists them in the
// same order.
func TestPossibleTypes_AppendTypeKeepsEarlierOrder(t *testing.T) {
	schema := orderSchema(t)
	iface := schema.Type("Node").(*graphql.Interface)
	fields := graphql.Fields{}
	for name := range iface.Fields() {
		fields[name] = &graphql.Field{Type: graphql.String}
	}
	appended := graphql.NewObject(graphql.ObjectConfig{
		Name:       "AAA",
		Interfaces: []*graphql.Interface{iface},
		Fields:     fields,
		IsTypeOf:   func(graphql.IsTypeOfParams) bool { return false },
	})
	if err := schema.AppendType(appended); err != nil {
		t.Fatal(err)
	}
	possible := schema.PossibleTypes(iface)
	if last := possible[len(possible)-1]; last != appended {
		t.Errorf("last possible type = %v, want the appended AAA", last)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __type(name: "Node") { possibleTypes { name } } }`})
	var names []string
	for _, item := range result.Data.(map[string]interface{})["__type"].(map[string]interface{})["possibleTypes"].([]interface{}) {
		names = append(names, item.(map[string]interface{})["name"].(string))
	}
	if len(names) != 9 || names[8] != "AAA" || !sort.StringsAreSorted(names[:8]) {
		t.Errorf("introspected possibleTypes = %v, want the 8 earlier ones sorted, then AAA", names)
	}
}

func TestDefinitions_ReportTheFirstInvalidNameSorted(t *testing.T) {
	for i := 0; i < 20; i++ {
		e := graphql.NewEnum(graphql.EnumConfig{Name: "E", Values: graphql.EnumValueConfigMap{
			"ok": {}, "z-bad": {}, "a-bad": {}, "m-bad": {},
		}})
		if err := e.Error(); err == nil || !strings.Contains(err.Error(), `"a-bad"`) {
			t.Fatalf("enum error = %v, want it about a-bad", err)
		}
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Q",
			Fields: graphql.Fields{"f": &graphql.Field{Type: graphql.String, Args: graphql.FieldConfigArgument{
				"ok": {Type: graphql.String}, "z-bad": {Type: graphql.String}, "a-bad": {Type: graphql.String},
			}}},
		})})
		if err == nil || !strings.Contains(err.Error(), `"a-bad"`) {
			t.Fatalf("argument error = %v, want it about a-bad", err)
		}
	}
}

func TestEnum_SharedValueSerializesAsTheLastName(t *testing.T) {
	for i := 0; i < 20; i++ {
		e := graphql.NewEnum(graphql.EnumConfig{Name: "E", Values: graphql.EnumValueConfigMap{
			"C": {Value: 1}, "A": {Value: 1}, "B": {Value: 1}, "D": {Value: 2},
		}})
		if got := e.Serialize(1); got != "C" {
			t.Fatalf("Serialize(1) = %v, want C", got)
		}
		for _, name := range []string{"A", "B", "C"} {
			if got := e.ParseValue(name); got != 1 {
				t.Fatalf("ParseValue(%s) = %v, want 1", name, got)
			}
		}
	}
}
