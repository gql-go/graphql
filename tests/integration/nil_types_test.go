package integration_test

import (
	"errors"
	"testing"

	"github.com/gql-go/graphql"
)

// nilTypePositions builds a schema with a type in each place that takes one,
// and returns its error: want for a nil there and wantPointer, when it is not
// the same, for a nil pointer.
var nilTypePositions = []struct {
	name        string
	want        string
	wantPointer string
	// input tells that the place takes an input type.
	input bool
	build func(output graphql.Output, input graphql.Input) error
}{
	{"field", "Query.a field type must be Output Type but got: <nil>.", "", false, func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInField(&graphql.Field{Type: output})
	}},
	{"list", "Can only create List of a Type but got: <nil>.", "Query.a field type must be Output Type but got: [<nil>].", false, func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInField(&graphql.Field{Type: graphql.NewList(output)})
	}},
	{"non-null", "Can only create NonNull of a Nullable Type but got: <nil>.", "Query.a field type must be Output Type but got: <nil>!.", false, func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInField(&graphql.Field{Type: graphql.NewNonNull(output)})
	}},
	{"field of an interface", "I.f field type must be Output Type but got: <nil>.", "", false, func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInConfig(graphql.SchemaConfig{Types: []graphql.Type{graphql.NewInterface(graphql.InterfaceConfig{
			Name: "I", Fields: graphql.Fields{"f": {Type: output}},
		})}})
	}},
	{"argument", "Query.a(x:) argument type must be Input Type but got: <nil>.", "", true, func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInArgument(input)
	}},
	{"list in an argument", "The type of Query.a(x:) must be Input Type but got: .", "Query.a(x:) argument type must be Input Type but got: [<nil>].", true, func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInArgument(graphql.NewList(input))
	}},
	{"input field", "In.f field type must be Input Type but got: <nil>.", "", true, func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInArgument(graphql.NewInputObject(graphql.InputObjectConfig{
			Name: "In", Fields: graphql.InputObjectConfigFieldMap{"f": {Type: input}},
		}))
	}},
	{"argument of a directive", "The type of @d(x:) must be Input Type but got: <nil>.", "", true, func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInConfig(graphql.SchemaConfig{Directives: []*graphql.Directive{graphql.NewDirective(graphql.DirectiveConfig{
			Name: "d", Locations: []string{graphql.DirectiveLocationField}, Args: graphql.FieldConfigArgument{"x": {Type: input}},
		})}})
	}},
	{"list in a list", "The type of Query.a must be Output Type but got: [].", "Query.a field type must be Output Type but got: [[<nil>]].", false, func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInField(&graphql.Field{Type: graphql.NewList(graphql.NewList(output))})
	}},
	{"list in a list in SchemaConfig.Types", "Schema types must be Types but got: [].", "Schema types must be Types but got: [[<nil>]].", false, func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInConfig(graphql.SchemaConfig{Types: []graphql.Type{graphql.NewList(graphql.NewList(output))}})
	}},
	{"SchemaConfig.Types", "Schema types must be Types but got: <nil>.", "", false, func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInConfig(graphql.SchemaConfig{Types: []graphql.Type{output}})
	}},
	{"AppendType", "Schema types must be Types but got: <nil>.", "", false, func(output graphql.Output, _ graphql.Input) error {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: nilTypeQuery(&graphql.Field{Type: graphql.Int})})
		if err != nil {
			return err
		}
		return schema.AppendType(output)
	}},
}

func nilTypeQuery(field *graphql.Field) *graphql.Object {
	return graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": field}})
}

func nilTypeInConfig(config graphql.SchemaConfig) error {
	if config.Query == nil {
		config.Query = nilTypeQuery(&graphql.Field{Type: graphql.Int})
	}
	_, err := graphql.NewSchema(config)
	return err
}

func nilTypeInField(field *graphql.Field) error {
	return nilTypeInConfig(graphql.SchemaConfig{Query: nilTypeQuery(field)})
}

func nilTypeInArgument(input graphql.Input) error {
	return nilTypeInField(&graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": {Type: input}}})
}

// A nil pointer of any type of the library, such as a package variable read
// before it is set, is the error of a nil in every place that takes a type.
func TestNewSchema_NilPointersAsTypes(t *testing.T) {
	outputs := map[string]graphql.Output{
		"nil":       nil,
		"Scalar":    (*graphql.Scalar)(nil),
		"Object":    (*graphql.Object)(nil),
		"Interface": (*graphql.Interface)(nil),
		"Union":     (*graphql.Union)(nil),
		"Enum":      (*graphql.Enum)(nil),
		"List":      (*graphql.List)(nil),
		"NonNull":   (*graphql.NonNull)(nil),
	}
	inputs := map[string]graphql.Input{
		"nil":         nil,
		"Scalar":      (*graphql.Scalar)(nil),
		"Enum":        (*graphql.Enum)(nil),
		"InputObject": (*graphql.InputObject)(nil),
		"List":        (*graphql.List)(nil),
		"NonNull":     (*graphql.NonNull)(nil),
	}
	for _, position := range nilTypePositions {
		check := func(kind string, output graphql.Output, input graphql.Input) {
			want := position.want
			// NewNonNull rejects a NonNull, a nil one too.
			if position.wantPointer != "" && (output != nil || input != nil) && (position.name != "non-null" || kind != "output NonNull") {
				want = position.wantPointer
			}
			t.Run(position.name+"/"+kind, func(t *testing.T) {
				if err := position.build(output, input); err == nil || err.Error() != want {
					t.Errorf("err = %v, want %s", err, want)
				}
			})
		}
		for kind, output := range outputs {
			if !position.input {
				check("output "+kind, output, nil)
			}
		}
		for kind, input := range inputs {
			if position.input {
				check("input "+kind, nil, input)
			}
		}
	}
}

// A list or a non-null written as a literal is checked as one of NewList and
// NewNonNull is.
func TestNewSchema_NilPointersInWrapperLiterals(t *testing.T) {
	var object *graphql.Object
	var input *graphql.InputObject
	var enum *graphql.Enum
	var list *graphql.List
	typed := graphql.TypedField(graphql.TypedFieldConfig[any, struct{ X []string }, int]{
		Type: graphql.Int,
		Args: graphql.FieldConfigArgument{"x": {Type: &graphql.List{OfType: enum}}},
	})
	for _, c := range []struct {
		name, want string
		err        error
	}{
		{"list in a field", "Query.a field type must be Output Type but got: [<nil>].", nilTypeInField(&graphql.Field{Type: &graphql.List{OfType: object}})},
		{"non-null in a field", "Query.a field type must be Output Type but got: <nil>!.", nilTypeInField(&graphql.Field{Type: &graphql.NonNull{OfType: object}})},
		{"list of a nil list", "Query.a field type must be Output Type but got: [<nil>].", nilTypeInField(&graphql.Field{Type: &graphql.List{OfType: list}})},
		{"list in an argument", "Query.a(x:) argument type must be Input Type but got: [<nil>].", nilTypeInArgument(&graphql.List{OfType: input})},
		{"list in a non-null", "Query.a(x:) argument type must be Input Type but got: [<nil>]!.", nilTypeInArgument(&graphql.NonNull{OfType: &graphql.List{OfType: input}})},
		{"list in an argument of a TypedField", "Query.a(x:) argument type must be Input Type but got: [<nil>].", nilTypeInField(typed)},
		{"list in an input field", "In.f field type must be Input Type but got: [<nil>].", nilTypeInArgument(graphql.NewInputObject(graphql.InputObjectConfig{
			Name: "In", Fields: graphql.InputObjectConfigFieldMap{"f": {Type: &graphql.List{OfType: input}}},
		}))},
		{"list in a field of an interface", "I.f field type must be Output Type but got: [<nil>].", nilTypeInConfig(graphql.SchemaConfig{
			Types: []graphql.Type{graphql.NewInterface(graphql.InterfaceConfig{Name: "I", Fields: graphql.Fields{"f": {Type: &graphql.List{OfType: object}}}})},
		})},
		{"list in an argument of a directive", "The type of @d(x:) must be Input Type but got: [<nil>].", nilTypeInConfig(graphql.SchemaConfig{
			Directives: []*graphql.Directive{graphql.NewDirective(graphql.DirectiveConfig{
				Name: "d", Locations: []string{graphql.DirectiveLocationField},
				Args: graphql.FieldConfigArgument{"x": {Type: &graphql.List{OfType: input}}},
			})},
		})},
		{"SchemaConfig.Types", "Schema types must be Types but got: [<nil>].", nilTypeInConfig(graphql.SchemaConfig{Types: []graphql.Type{&graphql.List{OfType: object}}})},
	} {
		if c.err == nil || c.err.Error() != c.want {
			t.Errorf("%s: err = %v, want %s", c.name, c.err, c.want)
		}
	}
}

// AppendType tells that it is called while another one is in progress before it
// looks at the type.
func TestAppendType_NilWhileAppending(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: nilTypeQuery(&graphql.Field{Type: graphql.Int})})
	if err != nil {
		t.Fatal(err)
	}
	var nested error
	err = schema.AppendType(graphql.NewObject(graphql.ObjectConfig{Name: "Late", Fields: graphql.FieldsThunk(func() graphql.Fields {
		nested = schema.AppendType(nil)
		return graphql.Fields{"a": {Type: graphql.Int}}
	})}))
	if err != nil || !errors.Is(nested, graphql.ErrAppendTypeInProgress) {
		t.Errorf("errors = %v and %v, want none and ErrAppendTypeInProgress", err, nested)
	}
}

// A field added after its type was created gives the same errors.
func TestAddFieldConfig_NilPointersAsTypes(t *testing.T) {
	var object *graphql.Object
	var input *graphql.InputObject
	var list *graphql.List
	var nonNull *graphql.NonNull
	for _, c := range []struct {
		output graphql.Output
		input  graphql.Input
		got    string
	}{
		{nil, nil, "<nil>"},
		{object, input, "<nil>"},
		{list, list, "<nil>"},
		{nonNull, nonNull, "<nil>"},
		{&graphql.List{OfType: object}, &graphql.List{OfType: input}, "[<nil>]"},
		{graphql.NewList(list), graphql.NewList(list), "[<nil>]"},
		{graphql.NewNonNull(list), graphql.NewNonNull(list), "<nil>!"},
	} {
		ok := &graphql.Field{Type: graphql.Int}
		query := nilTypeQuery(ok)
		query.AddFieldConfig("late", &graphql.Field{Type: c.output})
		withArgument := nilTypeQuery(ok)
		withArgument.AddFieldConfig("late", &graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": {Type: c.input}}})
		in := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{"ok": {Type: graphql.Int}}})
		in.AddFieldConfig("late", &graphql.InputObjectFieldConfig{Type: c.input})
		for want, err := range map[string]error{
			"Query.late field type must be Output Type but got: " + c.got + ".":       nilTypeInConfig(graphql.SchemaConfig{Query: query}),
			"Query.late(x:) argument type must be Input Type but got: " + c.got + ".": nilTypeInConfig(graphql.SchemaConfig{Query: withArgument}),
			"In.late field type must be Input Type but got: " + c.got + ".":           nilTypeInArgument(in),
		} {
			if err == nil || err.Error() != want {
				t.Errorf("err = %v, want %s", err, want)
			}
		}
	}
}

// AddFieldConfig rejects at once a type whose position is known to be wrong,
// and keeps the field that was there.
func TestAddFieldConfig_NilInputInAnOutputPosition(t *testing.T) {
	var input *graphql.InputObject
	for _, c := range []struct {
		output graphql.Output
		got    string
	}{
		{&graphql.List{OfType: input}, "[<nil>]"},
		{graphql.NewList(input), "[<nil>]"},
		{graphql.NewNonNull(input), "<nil>!"},
	} {
		query := nilTypeQuery(&graphql.Field{Type: graphql.Int})
		if err := nilTypeInConfig(graphql.SchemaConfig{Query: query}); err != nil {
			t.Fatal(err)
		}
		query.AddFieldConfig("a", &graphql.Field{Type: c.output})
		want := "The type of Query.a must be Output Type but got: " + c.got + "."
		if err := query.Error(); err == nil || err.Error() != want {
			t.Errorf("err = %v, want %s", err, want)
		}
		if field := query.Fields()["a"]; field == nil || field.Type != graphql.Int {
			t.Errorf("field = %v, want the Int that was there", field)
		}
	}
}

// A nil pointer is an error only when the schema is built, so that a type may
// be set after the lists, non-nulls and directives that have it are created.
func TestNewSchema_NilPointersSetBeforeTheSchema(t *testing.T) {
	var object *graphql.Object
	var enum *graphql.Enum
	list, nonNull := graphql.NewList(object), graphql.NewNonNull(object)
	directive := graphql.NewDirective(graphql.DirectiveConfig{
		Name: "d", Locations: []string{graphql.DirectiveLocationField}, Args: graphql.FieldConfigArgument{"x": {Type: enum}},
	})
	if got, ok := directive.Args[0].Type.(*graphql.Enum); !ok || got != nil {
		t.Errorf("type of the argument = %#v, want the nil *Enum it was given", directive.Args[0].Type)
	}
	object = nilTypeQuery(&graphql.Field{Type: graphql.Int})
	object.PrivateName = "Item"
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"list": {Type: list}, "nonNull": {Type: nonNull}}})
	if fields := query.Fields(); len(fields) != 2 || query.Error() != nil {
		t.Errorf("fields = %v, err = %v; want both before the type is set", fields, query.Error())
	}
	list.OfType, nonNull.OfType = object, object
	directive.Args[0].Type = graphql.Int
	if err := nilTypeInConfig(graphql.SchemaConfig{Query: query, Directives: []*graphql.Directive{directive}}); err != nil {
		t.Error(err)
	}
}

// The types are looked at when the schema is built, also those of fields that
// were read before.
func TestNewSchema_NilPointersSetAfterTheFieldsAreRead(t *testing.T) {
	output, input, inner := graphql.NewList(graphql.Int), graphql.NewList(graphql.Int), graphql.NewList(graphql.Int)
	in := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{"f": {Type: inner}}})
	for _, c := range []struct {
		list  *graphql.List
		field *graphql.Field
		want  string
	}{
		{output, &graphql.Field{Type: output}, "Query.a field type must be Output Type but got: [<nil>]."},
		{input, &graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": {Type: input}}}, "Query.a(x:) argument type must be Input Type but got: [<nil>]."},
		{inner, &graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": {Type: in}}}, "In.f field type must be Input Type but got: [<nil>]."},
	} {
		query := nilTypeQuery(c.field)
		query.Fields()
		in.Fields()
		c.list.OfType = (*graphql.Enum)(nil)
		if err := nilTypeInConfig(graphql.SchemaConfig{Query: query}); err == nil || err.Error() != c.want {
			t.Errorf("err = %v, want %s", err, c.want)
		}
	}
}

// The Go type of an argument is checked against what is known of its type
// while it has a nil pointer.
func TestTypedField_NilPointerInAnArgument(t *testing.T) {
	var enum *graphql.Enum
	list := graphql.NewList(enum)
	args := graphql.FieldConfigArgument{"x": {Type: list}}
	mismatched := nilTypeQuery(graphql.TypedField(graphql.TypedFieldConfig[any, struct{ X int }, int]{Type: graphql.Int, Args: args}))
	matching := nilTypeQuery(graphql.TypedField(graphql.TypedFieldConfig[any, struct{ X []string }, int]{Type: graphql.Int, Args: args}))
	nonNull := nilTypeQuery(graphql.TypedField(graphql.TypedFieldConfig[any, struct{ X string }, int]{
		Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": {Type: graphql.NewNonNull(enum)}},
	}))
	mismatched.Fields()
	matching.Fields()
	if err, want := nilTypeInConfig(graphql.SchemaConfig{Query: nonNull}), "Query.a(x:) argument type must be Input Type but got: <nil>!."; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %s", err, want)
	}
	var input *graphql.InputObject
	objects := graphql.NewList(input)
	notObjects := nilTypeQuery(graphql.TypedField(graphql.TypedFieldConfig[any, struct{ X []int }, int]{
		Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": {Type: objects}},
	}))
	notObjects.Fields()
	if mismatched.Error() == nil || notObjects.Error() == nil || matching.Error() != nil {
		t.Errorf("errors before the types are set = %v, %v and %v; want the first two only", mismatched.Error(), notObjects.Error(), matching.Error())
	}
	list.OfType = graphql.String
	objects.OfType = graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{"f": {Type: graphql.Int}}})
	if err := nilTypeInConfig(graphql.SchemaConfig{Query: mismatched}); err == nil {
		t.Error("an int took a list")
	}
	if err := nilTypeInConfig(graphql.SchemaConfig{Query: notObjects}); err == nil {
		t.Error("an int took an input object")
	}
	if err := nilTypeInConfig(graphql.SchemaConfig{Query: matching}); err != nil {
		t.Error(err)
	}
}

// An argument or input field with a nil pointer can be read and set before the
// schema is built.
func TestNewSchema_NilPointerOfAnArgumentSetAfterTheFieldsAreRead(t *testing.T) {
	var enum *graphql.Enum
	in := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{"f": {Type: enum}}})
	query := nilTypeQuery(&graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": {Type: enum}, "in": {Type: in}}})
	in.Fields()["f"].Type = graphql.Int
	for _, arg := range query.Fields()["a"].Args {
		if arg.Name() == "x" {
			arg.Type = graphql.Int
		}
	}
	if err := nilTypeInConfig(graphql.SchemaConfig{Query: query}); err != nil {
		t.Error(err)
	}
}

// Of several nil pointers, the error is that of the first one in the order of
// the names of the fields, in every build.
func TestNewSchema_NilPointersAreReportedInOrder(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e", "f"}
	inputs := func(name string, input graphql.Input) *graphql.InputObject {
		fields := graphql.InputObjectConfigFieldMap{}
		for _, field := range names {
			fields[field] = &graphql.InputObjectFieldConfig{Type: input}
		}
		return graphql.NewInputObject(graphql.InputObjectConfig{Name: name, Fields: fields})
	}
	outputs := func(output func(name string) graphql.Output) *graphql.Object {
		fields := graphql.Fields{}
		for _, name := range names {
			fields[name] = &graphql.Field{Type: output(name)}
		}
		return graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})
	}
	var object *graphql.Object
	for want, build := range map[string]func() error{
		"Query.a field type must be Output Type but got: <nil>.": func() error {
			return nilTypeInConfig(graphql.SchemaConfig{Query: outputs(func(string) graphql.Output { return object })})
		},
		"Query.a field type must be Output Type but got: [<nil>].": func() error {
			return nilTypeInConfig(graphql.SchemaConfig{Query: outputs(func(string) graphql.Output { return graphql.NewList(object) })})
		},
		"Type_a.f field type must be Output Type but got: [<nil>].": func() error {
			return nilTypeInConfig(graphql.SchemaConfig{Query: outputs(func(name string) graphql.Output {
				return graphql.NewObject(graphql.ObjectConfig{Name: "Type_" + name, Fields: graphql.Fields{"f": {Type: graphql.NewList(object)}}})
			})})
		},
		"In.a field type must be Input Type but got: <nil>.": func() error {
			return nilTypeInArgument(inputs("In", (*graphql.InputObject)(nil)))
		},
	} {
		for range 20 {
			if err := build(); err == nil || err.Error() != want {
				t.Errorf("err = %v, want %s", err, want)
				break
			}
		}
	}
}

// A list added with a nil list inside may have it set before the schema is
// built too.
func TestAddFieldConfig_NilListSetBeforeTheSchema(t *testing.T) {
	var inner *graphql.List
	list := graphql.NewList(inner)
	query := nilTypeQuery(&graphql.Field{Type: graphql.Int})
	query.AddFieldConfig("late", &graphql.Field{Type: list, Args: graphql.FieldConfigArgument{"x": {Type: list}}})
	list.OfType = graphql.Int
	if err := nilTypeInConfig(graphql.SchemaConfig{Query: query}); err != nil {
		t.Error(err)
	}
}
