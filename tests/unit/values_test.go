package unit_test

import (
	"fmt"
	"testing"

	"github.com/gql-go/graphql"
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
