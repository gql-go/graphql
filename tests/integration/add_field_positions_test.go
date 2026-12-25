package integration_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

// positionInput is an input object, which is not an output type.
var positionInput = graphql.NewInputObject(graphql.InputObjectConfig{
	Name:   "PositionInput",
	Fields: graphql.InputObjectConfigFieldMap{"v": {Type: graphql.String}},
})

// positionOutput is an object, which is not an input type.
var positionOutput = graphql.NewObject(graphql.ObjectConfig{
	Name:   "PositionOutput",
	Fields: graphql.Fields{"v": {Type: graphql.String}},
})

func positionQuery() *graphql.Object {
	return graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{"a": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return "a", nil
		}}},
	})
}

func TestAddFieldConfig_PositionBeforeNewSchema(t *testing.T) {
	tests := []struct {
		name  string
		field *graphql.Field
		want  string
	}{
		{
			name:  "input type for a field",
			field: &graphql.Field{Type: positionInput},
			want:  "The type of Query.s must be Output Type but got: PositionInput.",
		},
		{
			name: "output type for an argument",
			field: &graphql.Field{Type: graphql.String, Args: graphql.FieldConfigArgument{
				"ok": {Type: graphql.Int},
				"x":  {Type: positionOutput},
			}},
			want: "The type of Query.s(x:) must be Input Type but got: PositionOutput.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := positionQuery()
			query.AddFieldConfig("s", tt.field)
			if err := query.Error(); err == nil || err.Error() != tt.want {
				t.Errorf("Error() = %v, want %q", err, tt.want)
			}
			if query.Fields()["s"] != nil {
				t.Error("the rejected field was added")
			}
			_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
			if err == nil || err.Error() != tt.want {
				t.Errorf("NewSchema error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestAddFieldConfig_PositionAfterNewSchema(t *testing.T) {
	query := positionQuery()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	query.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	query.AddFieldConfig("t", &graphql.Field{Type: positionInput})
	want := "The type of Query.s must be Output Type but got: PositionInput."
	if err := query.Error(); err == nil || err.Error() != want {
		t.Errorf("Error() = %v, want the first rejection %q", err, want)
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ s }`})
	if len(result.Errors) != 1 || result.Errors[0].Message != `Cannot query field "s" on type "Query". Did you mean "a"?` {
		t.Errorf("errors for { s } = %v", result.Errors)
	}
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`})
	if len(result.Errors) > 0 || result.Data.(map[string]interface{})["a"] != "a" {
		t.Errorf("result for { a } = %v", result)
	}

	// A valid field added later is still added.
	query.AddFieldConfig("b", &graphql.Field{Type: graphql.Int})
	if query.Fields()["b"] == nil {
		t.Error("a valid field after a rejected one was not added")
	}
	if err := query.Error(); err == nil || err.Error() != want {
		t.Errorf("Error() after a valid addition = %v, want %q", err, want)
	}
}

func TestAddFieldConfig_PositionOnThunkFields(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:                     "Lazy",
		AllowThunkFieldAdditions: true,
		Fields:                   graphql.FieldsThunk(func() graphql.Fields { return graphql.Fields{"v": {Type: graphql.String}} }),
	})
	obj.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	if err := obj.Error(); err == nil || err.Error() != "The type of Lazy.s must be Output Type but got: PositionInput." {
		t.Errorf("object Error() = %v", err)
	}
	if obj.Fields()["s"] != nil {
		t.Error("the rejected field was added to the thunk's fields")
	}

	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:                     "LazyInput",
		AllowThunkFieldAdditions: true,
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{"v": {Type: graphql.String}}
		}),
	})
	input.AddFieldConfig("o", &graphql.InputObjectFieldConfig{Type: positionOutput})
	if err := input.Error(); err == nil || err.Error() != "The type of LazyInput.o must be Input Type but got: PositionOutput." {
		t.Errorf("input object Error() = %v", err)
	}
	if input.Fields()["o"] != nil {
		t.Error("the rejected field was added to the input thunk's fields")
	}
}

func TestAddFieldConfig_PositionOnInterfaceAndInputObject(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "PositionNode",
		Fields: graphql.Fields{"id": {Type: graphql.ID}},
	})
	node.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	if err := node.Error(); err == nil || err.Error() != "The type of PositionNode.s must be Output Type but got: PositionInput." {
		t.Errorf("interface Error() = %v", err)
	}
	if node.Fields()["s"] != nil {
		t.Error("the rejected field was added to the interface")
	}

	filter := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "PositionFilter",
		Fields: graphql.InputObjectConfigFieldMap{"v": {Type: graphql.String}},
	})
	filter.AddFieldConfig("o", &graphql.InputObjectFieldConfig{Type: positionOutput})
	if err := filter.Error(); err == nil || err.Error() != "The type of PositionFilter.o must be Input Type but got: PositionOutput." {
		t.Errorf("input object Error() = %v", err)
	}
	if filter.Fields()["o"] != nil {
		t.Error("the rejected field was added to the input object")
	}
	filter.AddFieldConfig("w", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if filter.Fields()["w"] == nil {
		t.Error("a valid input field after a rejected one was not added")
	}
}

// TestAddFieldConfig_TypeWithItsOwnError checks that a field whose type has
// an error of its own, such as a list of nil, makes NewSchema report the
// same error whether the field is in the config or added with
// AddFieldConfig, rather than a position error.
func TestAddFieldConfig_TypeWithItsOwnError(t *testing.T) {
	tests := []struct {
		name string
		// schema builds a schema with the field given in the config when
		// added is false, and with AddFieldConfig when it is true.
		schema func(added bool) error
		// positionInConfig is set when NewSchema reports a position error
		// for the field in the config too, as for an input field.
		positionInConfig bool
	}{
		{
			name: "field type",
			schema: func(added bool) error {
				return objectFieldSchema(added, &graphql.Field{Type: graphql.NewList(nil)})
			},
		},
		{
			name: "field type with an output argument",
			schema: func(added bool) error {
				return objectFieldSchema(added, &graphql.Field{
					Type: graphql.NewList(nil),
					Args: graphql.FieldConfigArgument{"x": {Type: positionOutput}},
				})
			},
		},
		{
			name: "input field type",
			schema: func(added bool) error {
				fields := graphql.InputObjectConfigFieldMap{"v": {Type: graphql.String}}
				if !added {
					fields["l"] = &graphql.InputObjectFieldConfig{Type: graphql.NewList(nil)}
				}
				filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "OwnErrorFilter", Fields: fields})
				if added {
					filter.AddFieldConfig("l", &graphql.InputObjectFieldConfig{Type: graphql.NewList(nil)})
				}
				query := positionQuery()
				query.AddFieldConfig("f", &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{"filter": {Type: filter}},
				})
				_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
				return err
			},
			positionInConfig: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inConfig, added := tt.schema(false), tt.schema(true)
			if fmt.Sprint(inConfig) != fmt.Sprint(added) {
				t.Errorf("NewSchema error with the field added = %v, want %v, as with the field in the config", added, inConfig)
			}
			if !tt.positionInConfig && added != nil && strings.Contains(added.Error(), "must be") {
				t.Errorf("NewSchema error with the field added = %v, want the type's own error", added)
			}
		})
	}
}

// objectFieldSchema builds a schema whose query type has the field s, given
// in the config when added is false and with AddFieldConfig when it is true,
// and returns the error of NewSchema.
func objectFieldSchema(added bool, field *graphql.Field) error {
	fields := graphql.Fields{"a": {Type: graphql.String}}
	if !added {
		fields["s"] = field
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})
	if added {
		query.AddFieldConfig("s", field)
	}
	_, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	return err
}

func TestAddFieldConfig_ValidReplacementClearsRejection(t *testing.T) {
	query := positionQuery()
	query.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	query.AddFieldConfig("t", &graphql.Field{Type: positionInput})
	query.AddFieldConfig("s", &graphql.Field{Type: graphql.String})
	want := "The type of Query.t must be Output Type but got: PositionInput."
	if err := query.Error(); err == nil || err.Error() != want {
		t.Fatalf("Error() after replacing s = %v, want %q", err, want)
	}
	query.AddFieldConfig("t", &graphql.Field{Type: graphql.Int})
	if err := query.Error(); err != nil {
		t.Fatalf("Error() after replacing both = %v, want nil", err)
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		t.Fatalf("NewSchema error = %v", err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a s t }`})
	if len(result.Errors) > 0 {
		t.Errorf("errors = %v", result.Errors)
	}
}

func TestAddFieldConfig_ReplacementKeepsOtherErrors(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{"a": {Type: graphql.String}, "bad": {}},
	})
	want := "Query.bad field type must be Output Type but got: <nil>."
	query.Fields()
	if err := query.Error(); err == nil || err.Error() != want {
		t.Fatalf("Error() of the invalid config = %v, want %q", err, want)
	}
	query.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	query.AddFieldConfig("s", &graphql.Field{Type: graphql.String})
	if err := query.Error(); err == nil || err.Error() != want {
		t.Errorf("Error() after replacing s = %v, want %q", err, want)
	}
}

func TestAddFieldConfig_ReplacementOnInterfaceAndInputObject(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "ReplacedNode",
		Fields: graphql.Fields{"id": {Type: graphql.ID}},
	})
	node.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	node.AddFieldConfig("s", &graphql.Field{Type: graphql.String})
	if err := node.Error(); err != nil || node.Fields()["s"] == nil {
		t.Errorf("interface after replacing s: Error() = %v, s = %v", err, node.Fields()["s"])
	}

	filter := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "ReplacedFilter",
		Fields: graphql.InputObjectConfigFieldMap{"v": {Type: graphql.String}},
	})
	filter.AddFieldConfig("o", &graphql.InputObjectFieldConfig{Type: positionOutput})
	filter.AddFieldConfig("o", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if err := filter.Error(); err != nil || filter.Fields()["o"] == nil {
		t.Errorf("input object after replacing o: Error() = %v, o = %v", err, filter.Fields()["o"])
	}
}

func TestAddFieldConfig_NamedTypeWithAnErrorIsStillChecked(t *testing.T) {
	broken := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "BrokenInput",
		Fields: graphql.InputObjectConfigFieldMap{"v": {Type: graphql.String}},
	})
	broken.AddFieldConfig("o", &graphql.InputObjectFieldConfig{Type: positionOutput})
	if broken.Error() == nil {
		t.Fatal("the input object has no error after a rejected addition")
	}
	query := positionQuery()
	query.AddFieldConfig("s", &graphql.Field{Type: broken})
	want := "The type of Query.s must be Output Type but got: BrokenInput."
	if err := query.Error(); err == nil || err.Error() != want {
		t.Errorf("Error() = %v, want %q", err, want)
	}
	if query.Fields()["s"] != nil {
		t.Error("an input object with an error was added as the type of a field")
	}
}

func TestAddFieldConfig_ReplacementOnThunkKeepsOtherErrors(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:                     "LazyBad",
		AllowThunkFieldAdditions: true,
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{"a": {Type: graphql.String}, "bad": {}}
		}),
	})
	obj.Fields()
	want := "LazyBad.bad field type must be Output Type but got: <nil>."
	if err := obj.Error(); err == nil || err.Error() != want {
		t.Fatalf("Error() of the invalid thunk = %v, want %q", err, want)
	}
	obj.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	obj.AddFieldConfig("s", &graphql.Field{Type: graphql.String})
	if err := obj.Error(); err == nil || err.Error() != want {
		t.Errorf("Error() after replacing s = %v, want %q", err, want)
	}
}

func TestAddFieldConfig_ReplacementKeepsInterfacesError(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Query",
		Interfaces: 42,
		Fields:     graphql.Fields{"a": {Type: graphql.String}},
	})
	want := "Unknown Object.Interfaces type: int"
	if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: query}); err == nil || err.Error() != want {
		t.Fatalf("NewSchema error = %v, want %q", err, want)
	}
	query.AddFieldConfig("s", &graphql.Field{Type: positionInput})
	query.AddFieldConfig("s", &graphql.Field{Type: graphql.String})
	if err := query.Error(); err == nil || err.Error() != want {
		t.Errorf("Error() after replacing s = %v, want %q", err, want)
	}
	if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: query}); err == nil || err.Error() != want {
		t.Errorf("NewSchema error after replacing s = %v, want %q", err, want)
	}
}
