package integration_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/testutil"
)

// nonNullDefaultSchema has non-null arguments and an input field with and
// without default values.
func nonNullDefaultSchema(t *testing.T, mode graphql.CoercionMode) *graphql.Schema {
	t.Helper()
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "In",
		Fields: graphql.InputObjectConfigFieldMap{
			"a": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String), DefaultValue: "y"},
		},
	})
	echo := func(name string) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			value, ok := p.Args[name]
			if !ok {
				return "omitted", nil
			}
			if in, isMap := value.(map[string]interface{}); isMap {
				return in["a"], nil
			}
			return value, nil
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"withDefault": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"arg": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String), DefaultValue: "x"},
					},
					Resolve: echo("arg"),
				},
				"required": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"arg": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					},
					Resolve: echo("arg"),
				},
				"input": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"in": &graphql.ArgumentConfig{Type: input},
					},
					Resolve: echo("in"),
				},
			},
		}),
		Directives: append([]*graphql.Directive{
			graphql.NewDirective(graphql.DirectiveConfig{
				Name:      "withDefault",
				Locations: []string{graphql.DirectiveLocationField},
				Args: graphql.FieldConfigArgument{
					"arg": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String), DefaultValue: "x"},
				},
			}),
			graphql.NewDirective(graphql.DirectiveConfig{
				Name:      "required",
				Locations: []string{graphql.DirectiveLocationField},
				Args: graphql.FieldConfigArgument{
					"arg": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
				},
			}),
		}, graphql.SpecifiedDirectives...),
		Coercion: graphql.CoercionConfig{Mode: mode},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

func doJSON(t *testing.T, schema *graphql.Schema, query string, variables map[string]interface{}) string {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: *schema, RequestString: query, VariableValues: variables})
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestNonNullArgumentWithDefault_Execution(t *testing.T) {
	cases := []struct {
		name      string
		query     string
		variables map[string]interface{}
		want      string
	}{
		{
			name:  "omitted field argument",
			query: `{ withDefault }`,
			want:  `{"data":{"withDefault":"x"}}`,
		},
		{
			name:  "omitted directive argument",
			query: `{ withDefault @withDefault }`,
			want:  `{"data":{"withDefault":"x"}}`,
		},
		{
			name:  "nullable variable not sent",
			query: `query ($v: String) { withDefault(arg: $v) }`,
			want:  `{"data":{"withDefault":"x"}}`,
		},
		{
			name:      "nullable variable sent",
			query:     `query ($v: String) { withDefault(arg: $v) }`,
			variables: map[string]interface{}{"v": "z"},
			want:      `{"data":{"withDefault":"z"}}`,
		},
		{
			name:  "nullable variable not sent to an input field",
			query: `query ($v: String) { input(in: {a: $v}) }`,
			want:  `{"data":{"input":"y"}}`,
		},
		{
			name:  "omitted input field",
			query: `{ input(in: {}) }`,
			want:  `{"data":{"input":"y"}}`,
		},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema := nonNullDefaultSchema(t, mode)
		for _, c := range cases {
			if got := doJSON(t, schema, c.query, c.variables); got != c.want {
				t.Errorf("mode %v, %s:\n got: %s\nwant: %s", mode, c.name, got, c.want)
			}
		}
	}
}

func TestNonNullArgumentWithDefault_NullVariable(t *testing.T) {
	null := map[string]interface{}{"v": nil}
	cases := []struct {
		mode  graphql.CoercionMode
		query string
		want  string
	}{
		// Legacy mode replaces null with the default value, as it does for
		// nullable arguments.
		{
			mode:  graphql.CoercionLegacy,
			query: `query ($v: String) { withDefault(arg: $v) }`,
			want:  `{"data":{"withDefault":"x"}}`,
		},
		{
			mode:  graphql.CoercionLegacy,
			query: `query ($v: String) { input(in: {a: $v}) }`,
			want:  `{"data":{"input":"y"}}`,
		},
		{
			mode:  graphql.CoercionLegacy,
			query: `query ($v: String = null) { input(in: {a: $v}) }`,
			want:  `{"data":{"input":"y"}}`,
		},
		{
			mode:  graphql.CoercionLegacy,
			query: `query ($v: String = "w") { input(in: {a: $v}) }`,
			want:  `{"data":{"input":"w"}}`,
		},
		{
			mode:  graphql.CoercionSpec,
			query: `query ($v: String) { withDefault(arg: $v) }`,
			want:  `{"data":{"withDefault":null},"errors":[{"message":"Argument \"arg\" of non-null type \"String!\" must not be null.","locations":[{"line":1,"column":22}],"path":["withDefault"]}]}`,
		},
		{
			mode:  graphql.CoercionSpec,
			query: `query ($v: String) { input(in: {a: $v}) }`,
			want:  `{"data":{"input":null},"errors":[{"message":"Argument \"in\" has invalid value at .a: Expected variable \"$v\" provided to non-null type \"String!\" not to be null.","locations":[{"line":1,"column":22}],"path":["input"]}]}`,
		},
	}
	for _, c := range cases {
		if got := doJSON(t, nonNullDefaultSchema(t, c.mode), c.query, null); got != c.want {
			t.Errorf("mode %v, %s:\n got: %s\nwant: %s", c.mode, c.query, got, c.want)
		}
	}
}

func TestNonNullArgumentWithDefault_Introspection(t *testing.T) {
	schema := nonNullDefaultSchema(t, graphql.CoercionLegacy)
	got := doJSON(t, schema, `{
		__type(name: "Query") { fields { name args { name defaultValue type { kind ofType { name } } } } }
	}`, nil)
	want := `{"args":[{"defaultValue":"\"x\"","name":"arg","type":{"kind":"NON_NULL","ofType":{"name":"String"}}}],"name":"withDefault"}`
	if !strings.Contains(got, want) {
		t.Errorf("\n got: %s\nwant it to contain: %s", got, want)
	}
}

func TestValidate_ProvidedNonNullArguments_NonNullWithDefault(t *testing.T) {
	schema := nonNullDefaultSchema(t, graphql.CoercionLegacy)
	testutil.ExpectPassesRuleWithSchema(t, schema, graphql.ProvidedNonNullArgumentsRule, `
		{ withDefault @withDefault }
	`)
	testutil.ExpectFailsRuleWithSchema(t, schema, graphql.ProvidedNonNullArgumentsRule, `
		{ required @required }
	`, []gqlerrors.FormattedError{
		testutil.RuleError(`Directive "@required" argument "arg" of type "String!" is required but not provided.`, 2, 14),
		testutil.RuleError(`Field "required" argument "arg" of type "String!" is required but not provided.`, 2, 5),
	})
}

func TestValidate_VariablesInAllowedPosition_NullableToNonNullWithDefault(t *testing.T) {
	schema := nonNullDefaultSchema(t, graphql.CoercionLegacy)
	testutil.ExpectPassesRuleWithSchema(t, schema, graphql.VariablesInAllowedPositionRule, `
		query ($v: String) {
			withDefault(arg: $v) @withDefault(arg: $v)
			input(in: {a: $v})
		}
	`)
	testutil.ExpectFailsRuleWithSchema(t, schema, graphql.VariablesInAllowedPositionRule, `
		query ($v: String) {
			required(arg: $v)
		}
	`, []gqlerrors.FormattedError{
		testutil.RuleError(`Variable "$v" of type "String" used in position expecting type "String!".`, 2, 10, 3, 18),
	})
}

func TestValidate_NonNullArgumentWithDefault_ExplicitNull(t *testing.T) {
	schema := nonNullDefaultSchema(t, graphql.CoercionLegacy)
	got := doJSON(t, schema, `{ withDefault(arg: null) }`, nil)
	want := `{"data":null,"errors":[{"message":"Argument \"arg\" has invalid value null.\nExpected \"String!\", found null.","locations":[{"line":1,"column":20}]}]}`
	if got != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
}

func TestNonNullInputFieldWithDefault_OmittedInVariable(t *testing.T) {
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema := nonNullDefaultSchema(t, mode)
		got := doJSON(t, schema, `query ($i: In) { input(in: $i) }`, map[string]interface{}{"i": map[string]interface{}{}})
		if want := `{"data":{"input":"y"}}`; got != want {
			t.Errorf("mode %v:\n got: %s\nwant: %s", mode, got, want)
		}
	}
}

func TestValidate_VariablesInAllowedPosition_NullDefaultToNonNullWithoutDefault(t *testing.T) {
	schema := nonNullDefaultSchema(t, graphql.CoercionLegacy)
	// A null variable default does not satisfy a non-null position, but a
	// default value of the position does.
	testutil.ExpectPassesRuleWithSchema(t, schema, graphql.VariablesInAllowedPositionRule, `
		query ($v: String = null) {
			withDefault(arg: $v)
		}
	`)
	testutil.ExpectFailsRuleWithSchema(t, schema, graphql.VariablesInAllowedPositionRule, `
		query ($v: String = null) {
			required(arg: $v)
		}
	`, []gqlerrors.FormattedError{
		testutil.RuleError(`Variable "$v" of type "String" used in position expecting type "String!".`, 2, 10, 3, 18),
	})
}

func TestNonNullInputFieldWithDefault_NullInVariable(t *testing.T) {
	schema := nonNullDefaultSchema(t, graphql.CoercionLegacy)
	got := doJSON(t, schema, `query ($i: In) { input(in: $i) }`, map[string]interface{}{"i": map[string]interface{}{"a": nil}})
	want := `{"data":null,"errors":[{"message":"Variable \"$i\" got invalid value {\"a\":null}.\nIn field \"a\": Expected \"String!\", found null.","locations":[{"line":1,"column":8}]}]}`
	if got != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
}
