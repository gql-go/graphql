package unit_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

// NewSchema rejects a type in a position the specification does not allow,
// with graphql-js's message, and accepts input and output types where they
// belong, wrapped in lists and non-null.
func TestNewSchema_TypePositions(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: "Obj", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
		"a": {Type: graphql.String},
	}})
	query := func(fields graphql.Fields) *graphql.Object {
		return graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})
	}
	for _, tc := range []struct {
		name   string
		config graphql.SchemaConfig
		want   string
	}{
		{"field of an input type", graphql.SchemaConfig{Query: query(graphql.Fields{
			"f": {Type: graphql.NewList(input)},
		})}, `The type of Query.f must be Output Type but got: [In].`},
		{"argument of an output type", graphql.SchemaConfig{Query: query(graphql.Fields{
			"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"o": {Type: graphql.NewNonNull(obj)}}},
		})}, `The type of Query.f(o:) must be Input Type but got: Obj!.`},
		{"input field of an output type", graphql.SchemaConfig{Query: query(graphql.Fields{
			"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"in": {Type: graphql.NewInputObject(graphql.InputObjectConfig{
				Name: "Bad", Fields: graphql.InputObjectConfigFieldMap{"o": {Type: obj}},
			})}}},
		})}, `The type of Bad.o must be Input Type but got: Obj.`},
		{"interface field of an input type", graphql.SchemaConfig{Query: query(graphql.Fields{
			"f": {Type: graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"in": {Type: input}}})},
		})}, `The type of Node.in must be Output Type but got: In.`},
		{"directive argument of an output type", graphql.SchemaConfig{Query: query(graphql.Fields{"f": {Type: graphql.String}}),
			Directives: []*graphql.Directive{graphql.NewDirective(graphql.DirectiveConfig{
				Name: "d", Locations: []string{graphql.DirectiveLocationField},
				Args: graphql.FieldConfigArgument{"o": {Type: obj}},
			})},
		}, `The type of @d(o:) must be Input Type but got: Obj.`},
		{"directive argument without a type", graphql.SchemaConfig{Query: query(graphql.Fields{"f": {Type: graphql.String}}),
			Directives: []*graphql.Directive{graphql.NewDirective(graphql.DirectiveConfig{
				Name: "d", Locations: []string{graphql.DirectiveLocationField},
				Args: graphql.FieldConfigArgument{"o": {}},
			})},
		}, `The type of @d(o:) must be Input Type but got: <nil>.`},
		{"enum value named true", graphql.SchemaConfig{Query: query(graphql.Fields{
			"f": {Type: graphql.NewEnum(graphql.EnumConfig{Name: "Truth", Values: graphql.EnumValueConfigMap{"true": {}, "maybe": {}}})},
		})}, `Enum type Truth cannot include value: true.`},
		{"enum value named null", graphql.SchemaConfig{Query: query(graphql.Fields{
			"f": {Type: graphql.NewEnum(graphql.EnumConfig{Name: "Nothing", Values: graphql.EnumValueConfigMap{"null": {}}})},
		})}, `Enum type Nothing cannot include value: null.`},
		{"every type where it belongs", graphql.SchemaConfig{Query: query(graphql.Fields{
			"f": {Type: graphql.NewList(graphql.NewNonNull(obj)), Args: graphql.FieldConfigArgument{
				"in": {Type: graphql.NewNonNull(graphql.NewList(input))},
			}},
		})}, ``},
	} {
		_, err := graphql.NewSchema(tc.config)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// AppendType rejects a type in a wrong position and leaves the schema as it
// was.
func TestAppendType_TypePositions(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}}})
	bad := graphql.NewObject(graphql.ObjectConfig{Name: "Bad", Fields: graphql.Fields{"in": {Type: input}}})
	if err := schema.AppendType(bad); err == nil || err.Error() != `The type of Bad.in must be Output Type but got: In.` {
		t.Fatalf("got %v", err)
	}
	if schema.Type("Bad") != nil || schema.Type("In") != nil {
		t.Error("the rejected types stayed in the schema")
	}
}

// The fields of a OneOf Input Object must be nullable and have no default
// value: NewSchema and AppendType reject the type with graphql-js's message.
func TestNewSchema_OneOfFields(t *testing.T) {
	oneOf := func(name string, field *graphql.InputObjectFieldConfig) *graphql.InputObject {
		return graphql.NewInputObject(graphql.InputObjectConfig{Name: name, IsOneOf: true, Fields: graphql.InputObjectConfigFieldMap{
			"a": {Type: graphql.String},
			"b": field,
		}})
	}
	for _, tc := range []struct {
		field *graphql.InputObjectFieldConfig
		want  string
	}{
		{&graphql.InputObjectFieldConfig{Type: graphql.Int}, ""},
		{&graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.Int))}, ""},
		{&graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.Int)}, "OneOf input field In.b must be nullable."},
		{&graphql.InputObjectFieldConfig{Type: graphql.Int, DefaultValue: 1}, "OneOf input field In.b cannot have a default value."},
	} {
		in := oneOf("In", tc.field)
		query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"in": {Type: in}}},
		}})
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
		if got := fmt.Sprint(err); (tc.want == "" && err != nil) || (tc.want != "" && got != tc.want) {
			t.Errorf("NewSchema %v: got %v, want %q", tc.field.Type, err, tc.want)
		}

		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": {Type: graphql.String},
		}})})
		if err != nil {
			t.Fatal(err)
		}
		err = schema.AppendType(oneOf("In", tc.field))
		if got := fmt.Sprint(err); (tc.want == "" && err != nil) || (tc.want != "" && got != tc.want) {
			t.Errorf("AppendType %v: got %v, want %q", tc.field.Type, err, tc.want)
		}
	}
}

// A required argument or input field, non-null without a default value,
// cannot be deprecated: NewSchema and AppendType reject it with
// graphql-js's message. An optional one, or one with a default, can be.
func TestNewSchema_DeprecatedRequiredInputs(t *testing.T) {
	nonNull := graphql.NewNonNull(graphql.Int)
	for _, tc := range []struct {
		name string
		arg  *graphql.ArgumentConfig
		want string
	}{
		{"nullable", &graphql.ArgumentConfig{Type: graphql.Int, DeprecationReason: "r"}, ""},
		{"non-null with default", &graphql.ArgumentConfig{Type: nonNull, DefaultValue: 1, DeprecationReason: "r"}, ""},
		{"required, not deprecated", &graphql.ArgumentConfig{Type: nonNull}, ""},
		{"required", &graphql.ArgumentConfig{Type: nonNull, DeprecationReason: "r"}, "%v"},
	} {
		field := &graphql.InputObjectFieldConfig{Type: tc.arg.Type, DefaultValue: tc.arg.DefaultValue, DeprecationReason: tc.arg.DeprecationReason}
		input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{"x": field}})
		iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{
			"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": tc.arg}},
		}})
		directive := graphql.NewDirective(graphql.DirectiveConfig{Name: "d", Locations: []string{graphql.DirectiveLocationField}, Args: graphql.FieldConfigArgument{"a": tc.arg}})
		query := func(fields graphql.Fields) *graphql.Object {
			return graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})
		}
		plain := graphql.Fields{"a": {Type: graphql.String}}
		for _, schemaCase := range []struct {
			config graphql.SchemaConfig
			want   string
		}{
			{graphql.SchemaConfig{Query: query(graphql.Fields{"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": tc.arg}}})}, "Required argument Query.f(a:) cannot be deprecated."},
			{graphql.SchemaConfig{Query: query(plain), Types: []graphql.Type{iface}}, "Required argument Node.f(a:) cannot be deprecated."},
			{graphql.SchemaConfig{Query: query(plain), Types: []graphql.Type{input}}, "Required input field In.x cannot be deprecated."},
			{graphql.SchemaConfig{Query: query(plain), Directives: []*graphql.Directive{directive}}, "Required argument @d(a:) cannot be deprecated."},
		} {
			want := ""
			if tc.want != "" {
				want = schemaCase.want
			}
			_, err := graphql.NewSchema(schemaCase.config)
			if (want == "" && err != nil) || (want != "" && fmt.Sprint(err) != want) {
				t.Errorf("%s: got %v, want %q", tc.name, err, want)
			}
		}

		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query(plain)})
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if tc.want != "" {
			want = "Required input field In.x cannot be deprecated."
		}
		if err := schema.AppendType(input); (want == "" && err != nil) || (want != "" && fmt.Sprint(err) != want) {
			t.Errorf("%s: AppendType got %v, want %q", tc.name, err, want)
		}
	}
}

// inputSchema builds the input objects described by defs, each a type name
// with its fields as a map of field name to type, where a type is a name of
// defs, Int, a name followed by ! for non-null, or one in brackets for a
// list. Names starting with O are OneOf Input Objects. The query takes the
// first one as an argument. It returns NewSchema's error.
func inputSchema(defs [][2]interface{}) error {
	inputs := map[string]*graphql.InputObject{}
	var typeOf func(string) graphql.Input
	typeOf = func(ref string) graphql.Input {
		switch {
		case strings.HasSuffix(ref, "!"):
			return graphql.NewNonNull(typeOf(strings.TrimSuffix(ref, "!")))
		case strings.HasPrefix(ref, "["):
			return graphql.NewList(typeOf(ref[1 : len(ref)-1]))
		case ref == "Int":
			return graphql.Int
		}
		return inputs[ref]
	}
	var types []graphql.Type
	for _, def := range defs {
		name, fields := def[0].(string), def[1].(map[string]string)
		inputs[name] = graphql.NewInputObject(graphql.InputObjectConfig{
			Name:    name,
			IsOneOf: strings.HasPrefix(name, "O"),
			Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
				config := graphql.InputObjectConfigFieldMap{}
				for field, ref := range fields {
					config[field] = &graphql.InputObjectFieldConfig{Type: typeOf(ref)}
				}
				return config
			}),
		})
		types = append(types, inputs[name])
	}
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"arg": {Type: types[0].(graphql.Input)}}},
		}}),
		Types: types,
	})
	return err
}

// An input object whose every value would need another value of itself,
// through OneOf Input Objects, is rejected with graphql-js's message, and one
// with a way out, a scalar, a nullable field or a list, is accepted, as in
// the September 2026 edition of the specification. The cycle is reported
// from the first of its input objects by name.
func TestNewSchema_OneOfFiniteValues(t *testing.T) {
	type fields = map[string]string
	const prefix = "Input Object "
	const middle = " cannot be provided a finite value because it references itself through fields: "
	for _, tc := range []struct {
		name string
		defs [][2]interface{}
		want string
	}{
		{"OneOf/OneOf with a scalar escape", [][2]interface{}{{"OA", fields{"b": "OB", "escape": "Int"}}, {"OB", fields{"a": "OA"}}}, ""},
		{"OneOf/non-OneOf with a nullable escape", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"a": "OA"}}}, ""},
		{"OneOf/non-OneOf with a scalar escape", [][2]interface{}{{"OA", fields{"b": "B", "escape": "Int"}}, {"B", fields{"a": "OA!"}}}, ""},
		{"OneOf/non-OneOf with a list escape", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"a": "[OA!]!"}}}, ""},
		{"OneOf with a list of itself", [][2]interface{}{{"OA", fields{"self": "[OA]"}}}, ""},
		{"OneOf to a finite input", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"n": "Int!"}}}, ""},
		{"self-referencing OneOf", [][2]interface{}{{"OA", fields{"self": "OA"}}}, prefix + "OA" + middle + "OA.self."},
		{"OneOf/non-OneOf with no escape", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"a": "OA!"}}}, prefix + "B" + middle + "B.a, OA.b."},
		{"input requiring an unbreakable OneOf", [][2]interface{}{{"A", fields{"t": "OT!"}}, {"OT", fields{"self": "OT"}}}, prefix + "OT" + middle + "OT.self."},
		{"two OneOf branches with no escape", [][2]interface{}{{"OA", fields{"b": "B", "c": "C"}}, {"B", fields{"a": "OA!"}}, {"C", fields{"a": "OA!"}}}, prefix + "B" + middle + "B.a, OA.b."},
		{"larger mixed cycle", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"c": "OC!", "n": "Int!", "l": "[OA]!"}}, {"OC", fields{"a": "OA"}}}, prefix + "B" + middle + "B.c, OC.a, OA.b."},
		// A cycle of non-null fields alone keeps its own message.
		{"non-null cycle", [][2]interface{}{{"A", fields{"b": "B!"}}, {"B", fields{"a": "A!"}}}, `Cannot reference Input Object "A" within itself through a series of non-null fields: "b.a".`},
	} {
		err := inputSchema(tc.defs)
		if got := fmt.Sprint(err); (tc.want == "" && err != nil) || (tc.want != "" && got != tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
}

// The check is linear in the input objects: a chain of OneOf Input Objects
// whose every field leads to the previous one, which would take 2^n steps to
// follow path by path, is checked at once, accepted when the first one has
// a way out and rejected when it has none.
func TestNewSchema_OneOfFiniteValuesSharedChain(t *testing.T) {
	type fields = map[string]string
	const length = 60
	for _, escape := range []bool{true, false} {
		first := fields{"self": "O0"}
		if escape {
			first["escape"] = "Int"
		}
		defs := make([][2]interface{}, length+1)
		defs[length] = [2]interface{}{"O0", first}
		for i := 1; i <= length; i++ {
			previous := fmt.Sprintf("O%d", i-1)
			defs[length-i] = [2]interface{}{fmt.Sprintf("O%d", i), fields{"a": previous, "b": previous}}
		}
		err := inputSchema(defs)
		if escape && err != nil {
			t.Errorf("with an escape: %v", err)
		}
		if !escape && (err == nil || !strings.Contains(err.Error(), "Input Object O0 cannot be provided a finite value because it references itself through fields: O0.self.")) {
			t.Errorf("without an escape: %v", err)
		}
	}
}

// AppendType checks the input objects it adds the same way.
func TestAppendType_OneOfFiniteValues(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	var self *graphql.InputObject
	self = graphql.NewInputObject(graphql.InputObjectConfig{Name: "OSelf", IsOneOf: true, Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{"self": {Type: self}}
	})})
	want := "Input Object OSelf cannot be provided a finite value because it references itself through fields: OSelf.self."
	if err := schema.AppendType(self); err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}
