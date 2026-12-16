package unit_test

import (
	"fmt"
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
