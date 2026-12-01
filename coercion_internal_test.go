package graphql

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql/language/ast"
)

// These cases cover ASTs that validation rejects; Execute accepts an AST
// without validating it, so coercion must not panic on them.
func TestCoercion_MalformedAST(t *testing.T) {
	nameless := &ast.Variable{}
	input := NewInputObject(InputObjectConfig{
		Name:   "MalformedInput",
		Fields: InputObjectConfigFieldMap{"a": &InputObjectFieldConfig{Type: String}},
	})

	if v, given := specValueFromAST(nil, String, nil); v != nil || given {
		t.Errorf("nil value = %v, %v", v, given)
	}
	if v, given := specValueFromAST(nameless, String, nil); v != nil || given {
		t.Errorf("nameless variable = %v, %v", v, given)
	}
	if v, given := specValueFromAST(&ast.StringValue{Value: "x"}, input, nil); v != nil || !given {
		t.Errorf("non-object for an input object = %v, %v", v, given)
	}
	if v, given := specValueFromAST(&ast.StringValue{Value: "x"}, nil, nil); v != nil || !given {
		t.Errorf("unknown type = %v, %v", v, given)
	}
	if got := specCoerceValue(nil, "x"); got != nil {
		t.Errorf("specCoerceValue with unknown type = %v", got)
	}

	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
		"f": &Field{Type: String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	defs := []*ast.VariableDefinition{
		nil,
		{Variable: nameless},
		{Variable: &ast.Variable{Name: &ast.Name{Value: "unknown"}}, Type: &ast.Named{Name: &ast.Name{Value: "Missing"}}},
		{Variable: &ast.Variable{Name: &ast.Name{Value: "output"}}, Type: &ast.Named{Name: &ast.Name{Value: "Query"}}},
		{Variable: &ast.Variable{Name: &ast.Name{Value: "ok"}}, Type: &ast.Named{Name: &ast.Name{Value: "String"}}},
	}
	got := specVariableValues(schema, defs, map[string]interface{}{"unknown": 1, "output": 2, "ok": "x"})
	if want := map[string]interface{}{"ok": "x"}; !reflect.DeepEqual(got, want) {
		t.Errorf("specVariableValues = %#v, want %#v", got, want)
	}

	noOperation := givenVariables{exec: &executionContext{}}
	if _, isSent, def := noOperation.lookup("v"); isSent || def != nil {
		t.Errorf("lookup without an operation = %v, %v", isSent, def)
	}
	if got := stateOfAST(nameless, nil, noOperation); got != ArgumentOmitted {
		t.Errorf("stateOfAST of a nameless variable = %v", got)
	}
	undeclared := givenVariables{exec: &executionContext{Operation: &ast.OperationDefinition{}}}
	if _, isSent, def := undeclared.lookup("v"); isSent || def != nil {
		t.Errorf("lookup of an undeclared variable = %v, %v", isSent, def)
	}
}
