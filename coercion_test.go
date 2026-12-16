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

	if v, given, _ := specValueFromAST(nil, String, nil); v != nil || given {
		t.Errorf("nil value = %v, %v", v, given)
	}
	if v, given, _ := specValueFromAST(nameless, String, nil); v != nil || given {
		t.Errorf("nameless variable = %v, %v", v, given)
	}
	if v, given, _ := specValueFromAST(&ast.StringValue{Value: "x"}, input, nil); v != nil || !given {
		t.Errorf("non-object for an input object = %v, %v", v, given)
	}
	if v, given, _ := specValueFromAST(&ast.StringValue{Value: "x"}, nil, nil); v != nil || !given {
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
	if got := stateOfAST(nameless, nil, noOperation, nil); got != ArgumentOmitted {
		t.Errorf("stateOfAST of a nameless variable = %v", got)
	}
	undeclared := givenVariables{exec: &executionContext{Operation: &ast.OperationDefinition{}}}
	if _, isSent, def := undeclared.lookup("v"); isSent || def != nil {
		t.Errorf("lookup of an undeclared variable = %v, %v", isSent, def)
	}
}

func TestCoercion_InvalidNullAST(t *testing.T) {
	required := NewInputObject(InputObjectConfig{
		Name:   "RequiredInput",
		Fields: InputObjectConfigFieldMap{"n": &InputObjectFieldConfig{Type: NewNonNull(String)}},
	})
	variables := map[string]interface{}{"v": nil}
	nullVariable := &ast.Variable{Name: &ast.Name{Value: "v"}}
	cases := []struct {
		name  string
		value ast.Value
		typ   Input
	}{
		{"single invalid value for a list", &ast.ObjectValue{}, NewList(required)},
		{"list item not sent", &ast.ListValue{Values: []ast.Value{&ast.Variable{Name: &ast.Name{Value: "missing"}}}}, NewList(NewNonNull(String))},
		{"required input field omitted", &ast.ObjectValue{}, required},
		{"null literal in a non-null position", &ast.NullValue{}, NewNonNull(String)},
		{"null variable in a non-null position", nullVariable, NewNonNull(String)},
	}
	for _, c := range cases {
		if _, _, valid := specValueFromAST(c.value, c.typ, variables); valid {
			t.Errorf("%s: valid = true, want false", c.name)
		}
	}
}

func TestValueOmitsDefault(t *testing.T) {
	inner := NewInputObject(InputObjectConfig{
		Name:   "OmitsInner",
		Fields: InputObjectConfigFieldMap{"d": &InputObjectFieldConfig{Type: String, DefaultValue: "x"}},
	})
	outer := NewInputObject(InputObjectConfig{
		Name:   "OmitsOuter",
		Fields: InputObjectConfigFieldMap{"inner": &InputObjectFieldConfig{Type: inner}},
	})
	full := &ast.ObjectValue{Fields: []*ast.ObjectField{{Name: &ast.Name{Value: "d"}, Value: &ast.StringValue{Value: "y"}}}}
	empty := &ast.ObjectValue{}
	nested := func(v ast.Value) ast.Value {
		return &ast.ObjectValue{Fields: []*ast.ObjectField{{Name: &ast.Name{Value: "inner"}, Value: v}}}
	}
	cases := []struct {
		name  string
		value ast.Value
		typ   Input
		want  bool
	}{
		{"all fields", full, inner, false},
		{"omitted field", empty, NewNonNull(inner), true},
		{"list items", &ast.ListValue{Values: []ast.Value{full, empty}}, NewList(inner), true},
		{"complete list items", &ast.ListValue{Values: []ast.Value{full}}, NewList(inner), false},
		{"single value for a list", empty, NewList(inner), true},
		{"nested", nested(empty), outer, true},
		{"complete nested", nested(full), outer, false},
		{"not an object", &ast.StringValue{Value: "s"}, inner, false},
		{"scalar", &ast.StringValue{Value: "s"}, String, false},
	}
	for _, c := range cases {
		if got := valueOmitsDefault(c.value, c.typ); got != c.want {
			t.Errorf("%s: valueOmitsDefault = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestArgumentStatePathWithoutDeclaredType(t *testing.T) {
	none := givenVariables{}
	if got := stateOfAST(&ast.ObjectValue{}, []interface{}{0}, none, nil); got != ArgumentOmitted {
		t.Errorf("index into an object = %v", got)
	}
	if got := stateOfAST(&ast.StringValue{Value: "x"}, []interface{}{"a"}, none, nil); got != ArgumentOmitted {
		t.Errorf("field of a scalar = %v", got)
	}
	if pathReaches(String, 1.5) {
		t.Error("pathReaches accepts a key that is neither an index nor a name")
	}
}
