package integration_test

import (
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

// TestAddFieldConfig_TypeWithItsOwnError checks that a field type with an
// error of its own, such as a list of nil, keeps the error NewSchema
// reports for it rather than a position error.
func TestAddFieldConfig_TypeWithItsOwnError(t *testing.T) {
	want := "Can only create List of a Type but got: <nil>."
	direct := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{"a": {Type: graphql.String}, "s": {Type: graphql.NewList(nil)}},
	})
	if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: direct}); err == nil || err.Error() != want {
		t.Fatalf("NewSchema error with the field in the config = %v, want %q", err, want)
	}
	query := positionQuery()
	query.AddFieldConfig("s", &graphql.Field{Type: graphql.NewList(nil)})
	if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: query}); err == nil || err.Error() != want {
		t.Errorf("NewSchema error with the field added = %v, want %q", err, want)
	}

	filter := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "OwnErrorFilter",
		Fields: graphql.InputObjectConfigFieldMap{"v": {Type: graphql.String}},
	})
	filter.AddFieldConfig("l", &graphql.InputObjectFieldConfig{Type: graphql.NewList(nil)})
	if err := filter.Error(); err != nil && strings.Contains(err.Error(), "must be Input Type") {
		t.Errorf("input object Error() = %v, want no position error", err)
	}
}
