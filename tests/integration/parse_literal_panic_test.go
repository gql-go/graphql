package integration_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// panickingLiteralSchema has a scalar whose ParseLiteral panics with the given
// value, used by argument b, by field b of input i, by the items of list l and
// by variable defaults.
func panickingLiteralSchema(t *testing.T, panicValue interface{}) graphql.Schema {
	t.Helper()
	boom := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Boom",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { panic(panicValue) },
	})
	in := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "In",
		Fields: graphql.InputObjectConfigFieldMap{"b": {Type: boom}},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": {
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"b": {Type: boom},
						"i": {Type: in},
						"l": {Type: graphql.NewList(boom)},
					},
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return "resolved", nil },
				},
				"ok": {
					Type:    graphql.String,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return "ok", nil },
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

var panickingLiteralQueries = []struct {
	query   string
	message string
}{
	{`{ f(b: "x") }`, "Argument \"b\" has invalid value \"x\".\nExpected type \"Boom\", found \"x\"; boom"},
	{`{ f(i: {b: "x"}) }`, "Argument \"i\" has invalid value {b: \"x\"}.\nIn field \"b\": Expected type \"Boom\", found \"x\"; boom"},
	{`{ f(l: ["x"]) }`, "Argument \"l\" has invalid value [\"x\"].\nIn element #0: Expected type \"Boom\", found \"x\"; boom"},
	{`query ($v: Boom = "x") { f(b: $v) }`, "Variable \"$v\" has invalid default value: \"x\".\nExpected type \"Boom\", found \"x\"; boom"},
}

func TestParseLiteralPanic_Validation(t *testing.T) {
	for _, panicValue := range []interface{}{"boom", errors.New("boom")} {
		schema := panickingLiteralSchema(t, panicValue)
		for _, tc := range panickingLiteralQueries {
			doc, err := parser.Parse(parser.ParseParams{Source: tc.query})
			if err != nil {
				t.Fatal(err)
			}
			checkSingleError(t, "ValidateDocument "+tc.query, graphql.ValidateDocument(&schema, doc, nil).Errors, tc.message)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tc.query})
			checkSingleError(t, "Do "+tc.query, result.Errors, tc.message)
		}
	}
}

func TestParseLiteralPanic_PlanCache(t *testing.T) {
	schema := panickingLiteralSchema(t, "boom")
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		for _, tc := range panickingLiteralQueries {
			// Twice: the second call reads the cached result.
			for i := 0; i < 2; i++ {
				pr := cache.Get(&schema, tc.query, "")
				if pr.Plan != nil {
					t.Errorf("normalize=%v %s: got a plan, want validation errors", normalize, tc.query)
				}
				checkSingleError(t, tc.query, pr.Errors, tc.message)
			}
		}
	}
}

func TestParseLiteralPanic_ExecuteUnvalidated(t *testing.T) {
	schema := panickingLiteralSchema(t, "boom")
	for _, query := range []string{`{ f(b: "x") ok }`, `{ f(i: {b: "x"}) ok }`, `{ f(l: ["x"]) ok }`} {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
		checkSingleError(t, query, result.Errors, "boom")
		if path := result.Errors[0].Path; !reflect.DeepEqual(path, []interface{}{"f"}) {
			t.Errorf("%s: error path = %v, want [f]", query, path)
		}
		want := map[string]interface{}{"f": nil, "ok": "ok"}
		if !reflect.DeepEqual(result.Data, want) {
			t.Errorf("%s: data = %v, want %v", query, result.Data, want)
		}
	}
}

func TestParseLiteralPanic_ExecuteUnvalidatedVariableDefault(t *testing.T) {
	schema := panickingLiteralSchema(t, "boom")
	query := `query ($v: Boom = "x") { f(b: $v) ok }`
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	checkSingleError(t, query, result.Errors, "boom")
	if path := result.Errors[0].Path; path != nil {
		t.Errorf("error path = %v, want none", path)
	}
	if result.Data != nil {
		t.Errorf("data = %v, want nil", result.Data)
	}
}

func checkSingleError(t *testing.T, name string, errs []gqlerrors.FormattedError, want string) {
	t.Helper()
	if len(errs) != 1 {
		t.Errorf("%s: got %d errors %v, want 1", name, len(errs), errs)
		return
	}
	if errs[0].Message != want {
		t.Errorf("%s: message = %q, want %q", name, errs[0].Message, want)
	}
}
