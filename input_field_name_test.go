package graphql_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

// An input object field with an invalid name makes the type invalid, as it
// does for an object field, so the schema is rejected instead of being built
// without the field.
func TestInputObject_InvalidFieldNameRejectsTheSchema(t *testing.T) {
	newInput := func(fields graphql.InputObjectConfigFieldMap) *graphql.InputObject {
		return graphql.NewInputObject(graphql.InputObjectConfig{Name: "Patch", Fields: fields})
	}
	newSchema := func(input *graphql.InputObject) error {
		_, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{
				Name: "Query",
				Fields: graphql.Fields{
					"update": &graphql.Field{
						Type: graphql.Boolean,
						Args: graphql.FieldConfigArgument{"patch": &graphql.ArgumentConfig{Type: input}},
					},
				},
			}),
		})
		return err
	}

	tests := []struct {
		name   string
		fields graphql.InputObjectConfigFieldMap
		want   string
	}{
		{"leading digit", graphql.InputObjectConfigFieldMap{
			"1bad":  &graphql.InputObjectFieldConfig{Type: graphql.String},
			"title": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"1bad" does not`},
		{"dash", graphql.InputObjectConfigFieldMap{
			"first-name": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"first-name" does not`},
		{"empty", graphql.InputObjectConfigFieldMap{
			"":      &graphql.InputObjectFieldConfig{Type: graphql.String},
			"title": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"" does not`},
		{"empty before other invalid names", graphql.InputObjectConfigFieldMap{
			"a-a": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"":    &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"" does not`},
		{"the first of several in name order", graphql.InputObjectConfigFieldMap{
			"b-b": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"a-a": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"a-a" does not`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := newInput(tt.fields)
			input.Fields()
			if err := input.Error(); err == nil || !strings.Contains(err.Error(), "Names must match") || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Error() = %v, want one with %q", err, tt.want)
			}
			if err := newSchema(newInput(tt.fields)); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("NewSchema: got %v, want an error with %q", err, tt.want)
			}
		})
	}

	thunk := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Patch",
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{"1bad": &graphql.InputObjectFieldConfig{Type: graphql.String}}
		}),
	})
	if err := newSchema(thunk); err == nil || !strings.Contains(err.Error(), `"1bad" does not`) {
		t.Errorf("fields from a thunk: got %v", err)
	}

	valid := newInput(graphql.InputObjectConfigFieldMap{
		"title":  &graphql.InputObjectFieldConfig{Type: graphql.String},
		"_draft": &graphql.InputObjectFieldConfig{Type: graphql.Boolean},
	})
	if err := newSchema(valid); err != nil {
		t.Errorf("valid names: %v", err)
	}
}

func TestInputObject_InvalidFieldNameRejectsAppendType(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Patch",
		Fields: graphql.InputObjectConfigFieldMap{"1bad": &graphql.InputObjectFieldConfig{Type: graphql.String}},
	})
	if err := schema.AppendType(input); err == nil || !strings.Contains(err.Error(), `"1bad" does not`) {
		t.Errorf("got %v", err)
	}
	if schema.Type("Patch") != nil {
		t.Error("the rejected input object is in the schema")
	}
}
