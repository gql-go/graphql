package unit_test

import (
	"fmt"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// A variable of a OneOf Input Object gives exactly one known field, not null,
// with graphql-js's messages, in both coercion modes.
func TestVariables_OneOfInputObject(t *testing.T) {
	const prefix = `Variable "$by" got invalid value `
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema := oneOfSchema(t, mode)
		for _, tc := range []struct {
			by   map[string]interface{}
			want string
		}{
			{map[string]interface{}{"id": "1"}, ``},
			{map[string]interface{}{"name": "n"}, ``},
			{map[string]interface{}{"id": "1", "name": "n"}, prefix + `{"id":"1","name":"n"}.` + "\n" + `Exactly one key must be specified for OneOf type "By".`},
			{map[string]interface{}{}, prefix + `{}.` + "\n" + `Exactly one key must be specified for OneOf type "By".`},
			{map[string]interface{}{"id": nil}, prefix + `{"id":null}.` + "\n" + `Field "id" must be non-null.`},
			{map[string]interface{}{"id": "1", "zz": 1}, prefix + `{"id":"1","zz":1}.` + "\n" + `In field "zz": Unknown field.`},
		} {
			result := graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  `query ($by: By!) { f(by: $by) }`,
				VariableValues: map[string]interface{}{"by": tc.by},
			})
			got := ""
			if len(result.Errors) > 0 {
				got = result.Errors[0].Message
			}
			if got != tc.want || len(result.Errors) > 1 {
				t.Errorf("mode %v, %v: got %v, want %q", mode, tc.by, result.Errors, tc.want)
			}
			if tc.want == "" && fmt.Sprint(result.Data) != fmt.Sprintf("map[f:%v]", tc.by) {
				t.Errorf("mode %v, %v: data %v", mode, tc.by, result.Data)
			}
		}
	}
}

// Executed without validation, a literal of a OneOf Input Object that is not
// exactly one non-null field gives the argument no value, as graphql-js's
// valueFromAST does.
func TestExecute_InvalidOneOfLiteral(t *testing.T) {
	expectInvalidOneOfLiteral(t, graphql.CoercionLegacy)
}

// expectInvalidOneOfLiteral runs TestExecute_InvalidOneOfLiteral's cases in
// the given coercion mode.
func expectInvalidOneOfLiteral(t *testing.T, mode graphql.CoercionMode) {
	t.Helper()
	schema := oneOfSchema(t, mode)
	for request, want := range map[string]string{
		`{ f(by: {id: "1"}) }`:             `map[f:map[id:1]]`,
		`{ f(by: {id: "1", name: "n"}) }`:  `map[f:<nil>]`,
		`{ f(by: {}) }`:                    `map[f:<nil>]`,
		`{ f(by: {id: null}) }`:            `map[f:<nil>]`,
		`{ f(by: {id: "1", name: null}) }`: `map[f:<nil>]`,
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: request})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
		if got := fmt.Sprint(result.Data); got != want {
			t.Errorf("mode %v, %s: got %s (errors %v), want %s", mode, request, got, result.Errors, want)
		}
	}
}

// The error of a number that may be rounded names the variable, its location
// and the part of the value, for each of them, in every coercion mode.
func TestInt64_RoundedVariableNamesItsPlace(t *testing.T) {
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"id":  {Type: graphql.Int64},
		"ids": {Type: graphql.NewList(graphql.Uint64)},
	}})
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport, graphql.CoercionSpec} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int64}, "in": {Type: input}}},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Do(graphql.Params{
			Schema:        schema,
			RequestString: `query($a: Int64, $in: Filter) { f(a: $a, in: $in) }`,
			VariableValues: map[string]interface{}{
				"a":  "9007199254740992",
				"in": map[string]interface{}{"id": float64(1 << 53), "ids": []interface{}{1.0, float64(1 << 54)}},
			},
		})
		want := `Variable "$in" got invalid value {"id":9007199254740992,"ids":[1,18014398509481984]}.
In field "id": Int64 cannot represent 9007199254740992 exactly as a number; send it as a string
In field "ids": In element #1: Uint64 cannot represent 18014398509481984 exactly as a number; send it as a string`
		if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != want {
			t.Errorf("mode %v: result = %v, %v; want the error %s", mode, result.Data, result.Errors, want)
			continue
		}
		if locations := result.Errors[0].Locations; len(locations) != 1 || locations[0].Line != 1 || locations[0].Column != 18 {
			t.Errorf("mode %v: locations = %v, want 1:18", mode, locations)
		}
		if result.Errors[0].Kind() != gqlerrors.KindVariables {
			t.Errorf("mode %v: the error is not of KindVariables", mode)
		}
	}
}

// panickingFloat panics when it is written in an error.
type panickingFloat float64

func (panickingFloat) MarshalJSON() ([]byte, error) { panic("no JSON") }

// A panic of the application's code below ParseValue is not an error of the
// variable.
func TestInt64_VariableThatPanics(t *testing.T) {
	schema := typedSchema(t, graphql.Fields{"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"v": {Type: graphql.Int64}}}})
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: `query($v: Int64) { f(v: $v) }`,
		VariableValues: map[string]interface{}{"v": panickingFloat(1 << 53)},
	})
	if len(result.Errors) != 1 || result.Errors[0].Message != "no JSON" || result.Errors[0].Kind() != gqlerrors.KindPanic {
		t.Errorf("errors = %v, want the panic alone", result.Errors)
	}
}

// A value that a scalar of the application changes after it was checked is an
// error, not a missing field.
func TestInt64_VariableChangedWhileItIsChecked(t *testing.T) {
	number := 1.0
	changing := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Changing",
		Serialize: func(value interface{}) interface{} { return value },
		ParseValue: func(value interface{}) interface{} {
			number = 1 << 53
			return value
		},
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
		"a": {Type: graphql.NewNonNull(graphql.Int64)},
		"z": {Type: changing},
	}})
	schema := typedSchema(t, graphql.Fields{"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"in": {Type: input}}}})
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: `query($in: In) { f(in: $in) }`,
		VariableValues: map[string]interface{}{"in": map[string]interface{}{"a": &number, "z": 1}},
	})
	// The check itself would name the variable and its location.
	const want = "Int64 cannot represent 9007199254740992 exactly as a number; send it as a string"
	if len(result.Errors) != 1 || result.Errors[0].Message != want || len(result.Errors[0].Locations) != 0 || result.Errors[0].Kind() != gqlerrors.KindVariables {
		t.Errorf("result = %v, %v; want only the error %q, without a location", result.Data, result.Errors, want)
	}
}
