package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
)

// A variable sent as a nil pointer is coerced to null, and ArgumentState
// reports it as null too.
func TestResolveParams_ArgumentStateTypedNilVariable(t *testing.T) {
	empty := ""
	cases := []struct {
		query     string
		variables map[string]interface{}
		path      []interface{}
		want      graphql.ArgumentState
		arg       interface{}
	}{
		{`query($v: String) { echo(arg: $v) }`, map[string]interface{}{"v": (*string)(nil)}, []interface{}{"arg"}, graphql.ArgumentNull, nil},
		{`query($v: String) { echo(arg: $v) }`, map[string]interface{}{"v": &empty}, []interface{}{"arg"}, graphql.ArgumentSet, ""},
		{`query($v: String) { echo(arg: $v) }`, map[string]interface{}{"v": ""}, []interface{}{"arg"}, graphql.ArgumentSet, ""},
		{`query($v: String) { echo(arg: $v) }`, map[string]interface{}{}, []interface{}{"arg"}, graphql.ArgumentOmitted, "def"},
		{`query($v: CoercionInput) { echo(input: $v) }`, map[string]interface{}{"v": map[string]interface{}{"a": (*string)(nil)}}, []interface{}{"input", "a"}, graphql.ArgumentNull, nil},
		{`query($v: [String]) { echo(list: $v) }`, map[string]interface{}{"v": []interface{}{"x", (*string)(nil)}}, []interface{}{"list", 1}, graphql.ArgumentNull, nil},
	}
	for _, c := range cases {
		r := &coercionRecorder{}
		schema := coercionSchema(t, graphql.CoercionSpec, r)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables})
		if len(result.Errors) > 0 {
			t.Fatalf("%s: unexpected errors: %v", c.query, result.Errors)
		}
		if got := r.params.ArgumentState(c.path...); got != c.want {
			t.Errorf("%s %v, ArgumentState(%v) = %v, want %v", c.query, c.variables, c.path, got, c.want)
		}
		if c.path[0] == "arg" && r.params.Args["arg"] != c.arg {
			t.Errorf("%s %v, Args[arg] = %#v, want %#v", c.query, c.variables, r.params.Args["arg"], c.arg)
		}
	}
}
