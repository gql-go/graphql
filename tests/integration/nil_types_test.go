package integration_test

import (
	"testing"

	"github.com/gql-go/graphql"
)

// nilTypePositions builds a schema with a type in each place that takes one,
// and returns its error. A nil there is the error want.
var nilTypePositions = []struct {
	name  string
	want  string
	build func(output graphql.Output, input graphql.Input) error
}{
	{"field", "Query.a field type must be Output Type but got: <nil>.", func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInField(&graphql.Field{Type: output})
	}},
	{"list", "Can only create List of a Type but got: <nil>.", func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInField(&graphql.Field{Type: graphql.NewList(output)})
	}},
	{"non-null", "Can only create NonNull of a Nullable Type but got: <nil>.", func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInField(&graphql.Field{Type: graphql.NewNonNull(output)})
	}},
	{"field of an interface", "I.f field type must be Output Type but got: <nil>.", func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInConfig(graphql.SchemaConfig{Types: []graphql.Type{graphql.NewInterface(graphql.InterfaceConfig{
			Name: "I", Fields: graphql.Fields{"f": {Type: output}},
		})}})
	}},
	{"argument", "Query.a(x:) argument type must be Input Type but got: <nil>.", func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInArgument(input)
	}},
	{"list in an argument", "The type of Query.a(x:) must be Input Type but got: .", func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInArgument(graphql.NewList(input))
	}},
	{"input field", "In.f field type must be Input Type but got: <nil>.", func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInArgument(graphql.NewInputObject(graphql.InputObjectConfig{
			Name: "In", Fields: graphql.InputObjectConfigFieldMap{"f": {Type: input}},
		}))
	}},
	{"argument of a directive", "The type of @d(x:) must be Input Type but got: <nil>.", func(_ graphql.Output, input graphql.Input) error {
		return nilTypeInConfig(graphql.SchemaConfig{Directives: []*graphql.Directive{graphql.NewDirective(graphql.DirectiveConfig{
			Name: "d", Locations: []string{graphql.DirectiveLocationField}, Args: graphql.FieldConfigArgument{"x": {Type: input}},
		})}})
	}},
	{"SchemaConfig.Types", "Schema types must be Types but got: <nil>.", func(output graphql.Output, _ graphql.Input) error {
		return nilTypeInConfig(graphql.SchemaConfig{Types: []graphql.Type{output}})
	}},
	{"AppendType", "Schema types must be Types but got: <nil>.", func(output graphql.Output, _ graphql.Input) error {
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
			t.Run(position.name+"/"+kind, func(t *testing.T) {
				if err := position.build(output, input); err == nil || err.Error() != position.want {
					t.Errorf("err = %v, want %s", err, position.want)
				}
			})
		}
		// Each position takes one of the two and ignores the other.
		for kind, output := range outputs {
			check("output "+kind, output, nil)
		}
		for kind, input := range inputs {
			check("input "+kind, nil, input)
		}
	}
}
