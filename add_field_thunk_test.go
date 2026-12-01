package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
)

func TestObjectAddFieldConfigThunk(t *testing.T) {
	calls := 0
	original := graphql.Fields{"value": &graphql.Field{Type: graphql.String}}
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:                     "DeferredOutput",
		AllowThunkFieldAdditions: true,
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			calls++
			return original
		}),
	})
	obj.AddFieldConfig("before", &graphql.Field{Type: graphql.Int})
	if calls != 0 {
		t.Fatalf("AddFieldConfig evaluated the thunk eagerly (%d calls)", calls)
	}
	if fields := obj.Fields(); fields["before"] == nil || fields["value"] == nil {
		t.Errorf("fields after lazy initialization: %v", fields)
	}
	obj.AddFieldConfig("after", &graphql.Field{Type: graphql.Boolean})
	if fields := obj.Fields(); fields["after"] == nil || fields["before"] == nil {
		t.Errorf("fields after a second addition: %v", fields)
	}
	if calls != 1 || len(original) != 1 {
		t.Fatalf("thunk calls = %d; original fields = %v", calls, original)
	}
}

func TestInputObjectAddFieldConfigThunk(t *testing.T) {
	calls := 0
	original := graphql.InputObjectConfigFieldMap{"value": &graphql.InputObjectFieldConfig{Type: graphql.String}}
	obj := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:                     "DeferredInput",
		AllowThunkFieldAdditions: true,
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			calls++
			return original
		}),
	})
	obj.AddFieldConfig("before", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if calls != 0 || obj.Error() != nil {
		t.Errorf("before Fields: thunk calls = %d; error = %v", calls, obj.Error())
	}
	if fields := obj.Fields(); fields["before"] == nil || fields["value"] == nil {
		t.Errorf("fields after lazy initialization: %v", fields)
	}
	obj.AddFieldConfig("after", &graphql.InputObjectFieldConfig{Type: graphql.Boolean})
	if fields := obj.Fields(); fields["after"] == nil || fields["before"] == nil {
		t.Errorf("fields after a second addition: %v", fields)
	}
	if calls != 1 || len(original) != 1 {
		t.Fatalf("thunk calls = %d; original fields = %v", calls, original)
	}
}

var initAddFieldObject = graphql.NewObject(graphql.ObjectConfig{
	Name:   "InitAddedField",
	Fields: graphql.Fields{"before": &graphql.Field{Type: graphql.String}},
})

func init() {
	initAddFieldObject.AddFieldConfig("after", &graphql.Field{Type: graphql.Boolean})
}

func TestObjectAddFieldConfigFromInit(t *testing.T) {
	fields := initAddFieldObject.Fields()
	if fields["before"] == nil || fields["after"] == nil {
		t.Fatalf("fields after init addition: %v", fields)
	}
}
