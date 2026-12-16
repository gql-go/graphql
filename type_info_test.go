package graphql

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
)

// parentInputObject is the input object of the field being entered, nil
// outside an input field, and follows the fields as they are left.
func TestTypeInfo_ParentInputObject(t *testing.T) {
	inner := NewInputObject(InputObjectConfig{Name: "Inner", Fields: InputObjectConfigFieldMap{"x": {Type: Int}}})
	outer := NewInputObject(InputObjectConfig{Name: "Outer", Fields: InputObjectConfigFieldMap{"in": {Type: NewNonNull(inner)}}})
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
		"f": {Type: Int, Args: FieldConfigArgument{"arg": {Type: outer}}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	name := func(value string) *ast.Name { return &ast.Name{Kind: kinds.Name, Value: value} }
	field := &ast.Field{Kind: kinds.Field, Name: name("f")}
	argument := &ast.Argument{Kind: kinds.Argument, Name: name("arg")}
	inField := &ast.ObjectField{Kind: kinds.ObjectField, Name: name("in")}
	xField := &ast.ObjectField{Kind: kinds.ObjectField, Name: name("x")}

	ti := NewTypeInfo(&TypeInfoConfig{Schema: &schema})
	expect := func(step string, want *InputObject) {
		t.Helper()
		if got := ti.parentInputObject(); got != want {
			t.Errorf("%s: got %v, want %v", step, got, want)
		}
	}
	expect("before any input", nil)
	ti.Enter(&ast.OperationDefinition{Kind: kinds.OperationDefinition, Operation: ast.OperationTypeQuery})
	ti.Enter(&ast.SelectionSet{Kind: kinds.SelectionSet})
	ti.Enter(field)
	ti.Enter(argument)
	expect("argument", nil)
	ti.Enter(inField)
	expect("Outer.in", outer)
	ti.Enter(xField)
	expect("Inner.x, through a non-null field", inner)
	ti.Leave(xField)
	expect("back in Outer.in", outer)
	ti.Leave(inField)
	ti.Leave(argument)
	expect("after the argument", nil)
}
