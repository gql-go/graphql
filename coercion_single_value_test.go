package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// rawScalar is a custom scalar whose Go value can be a slice or a map.
var rawScalar = graphql.NewScalar(graphql.ScalarConfig{
	Name:         "Raw",
	Serialize:    func(value interface{}) interface{} { return value },
	ParseValue:   func(value interface{}) interface{} { return value },
	ParseLiteral: parseRawLiteral,
})

func parseRawLiteral(value ast.Value) interface{} {
	switch v := value.(type) {
	case *ast.StringValue:
		return v.Value
	case *ast.ListValue:
		items := []interface{}{}
		for _, item := range v.Values {
			items = append(items, parseRawLiteral(item))
		}
		return items
	case *ast.ObjectValue:
		fields := map[string]interface{}{}
		for _, field := range v.Fields {
			fields[field.Name.Value] = parseRawLiteral(field.Value)
		}
		return fields
	}
	return nil
}

// A single value given where the schema declares a list is coerced to a list
// of that value, so ArgumentState finds it at index 0.
func TestResolveParams_ArgumentStateSingleValueForList(t *testing.T) {
	item := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Item",
		Fields: graphql.InputObjectConfigFieldMap{
			"title": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"tags":  &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.String)},
			"raw":   &graphql.InputObjectFieldConfig{Type: rawScalar},
		},
	})
	var params graphql.ResolveParams
	newSchema := func(mode graphql.CoercionMode) graphql.Schema {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{
				Name: "Query",
				Fields: graphql.Fields{
					"f": &graphql.Field{
						Type: graphql.Boolean,
						Args: graphql.FieldConfigArgument{
							"items":  &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(item)))},
							"tags":   &graphql.ArgumentConfig{Type: graphql.NewList(graphql.String)},
							"matrix": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewList(graphql.Int))},
							"item":   &graphql.ArgumentConfig{Type: item},
							"tag":    &graphql.ArgumentConfig{Type: graphql.String},
							"raw":    &graphql.ArgumentConfig{Type: rawScalar},
						},
						Resolve: func(p graphql.ResolveParams) (interface{}, error) {
							params = p
							return true, nil
						},
					},
				},
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return schema
	}

	single := map[string]interface{}{"title": "a", "tags": "x"}
	text := "x"
	cases := []struct {
		query     string
		variables map[string]interface{}
		path      []interface{}
		want      graphql.ArgumentState
	}{
		{`{ f(items: {title: "a"}) }`, nil, []interface{}{"items", 0}, graphql.ArgumentSet},
		{`{ f(items: {title: "a"}) }`, nil, []interface{}{"items", 0, "title"}, graphql.ArgumentSet},
		{`{ f(items: {title: null}) }`, nil, []interface{}{"items", 0, "title"}, graphql.ArgumentNull},
		{`{ f(items: {title: "a"}) }`, nil, []interface{}{"items", 0, "tags"}, graphql.ArgumentOmitted},
		{`{ f(items: {title: "a"}) }`, nil, []interface{}{"items", 1}, graphql.ArgumentOmitted},
		{`{ f(items: {title: "a"}) }`, nil, []interface{}{"items", "title"}, graphql.ArgumentOmitted},
		{`{ f(items: {tags: "x"}) }`, nil, []interface{}{"items", 0, "tags", 0}, graphql.ArgumentSet},
		{`{ f(items: {tags: "x"}) }`, nil, []interface{}{"items", 0, "tags", 1}, graphql.ArgumentOmitted},
		{`{ f(items: [{tags: "x"}]) }`, nil, []interface{}{"items", 0, "tags", 0}, graphql.ArgumentSet},
		{`{ f(items: [], tags: "x") }`, nil, []interface{}{"tags", 0}, graphql.ArgumentSet},
		{`{ f(items: [], tags: "x") }`, nil, []interface{}{"tags", 1}, graphql.ArgumentOmitted},
		{`{ f(items: [], tags: "x") }`, nil, []interface{}{"tags", 0, 0}, graphql.ArgumentOmitted},
		{`{ f(items: [], tags: null) }`, nil, []interface{}{"tags", 0}, graphql.ArgumentOmitted},
		{`{ f(items: [], matrix: 1) }`, nil, []interface{}{"matrix", 0, 0}, graphql.ArgumentSet},
		{`{ f(items: [], matrix: 1) }`, nil, []interface{}{"matrix", 0, 1}, graphql.ArgumentOmitted},
		{`{ f(items: [], matrix: [1]) }`, nil, []interface{}{"matrix", 0, 0}, graphql.ArgumentSet},
		{`{ f(items: [], matrix: [[1, null]]) }`, nil, []interface{}{"matrix", 0, 1}, graphql.ArgumentNull},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": single}, []interface{}{"items", 0, "title"}, graphql.ArgumentSet},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": single}, []interface{}{"items", 0, "tags", 0}, graphql.ArgumentSet},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": single}, []interface{}{"items", 1, "title"}, graphql.ArgumentOmitted},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": []interface{}{single}}, []interface{}{"items", 0, "title"}, graphql.ArgumentSet},
		{`query ($v: [String]) { f(items: [], tags: $v) }`, map[string]interface{}{"v": "x"}, []interface{}{"tags", 0}, graphql.ArgumentSet},
		{`query ($v: [String]) { f(items: [], tags: $v) }`, map[string]interface{}{"v": nil}, []interface{}{"tags", 0}, graphql.ArgumentOmitted},
		{`query ($v: [String]) { f(items: [], tags: $v) }`, map[string]interface{}{"v": (*string)(nil)}, []interface{}{"tags", 0}, graphql.ArgumentOmitted},
		{`query ($v: [String]) { f(items: [], tags: $v) }`, map[string]interface{}{"v": &text}, []interface{}{"tags", 0}, graphql.ArgumentSet},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": single}, []interface{}{"items", "title"}, graphql.ArgumentOmitted},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": single}, []interface{}{"items", 0, "tags", "x"}, graphql.ArgumentOmitted},
		{`query ($v: [String] = "x") { f(items: [], tags: $v) }`, map[string]interface{}{}, []interface{}{"tags", 0}, graphql.ArgumentSet},
		{`query ($v: [[Int]]) { f(items: [], matrix: $v) }`, map[string]interface{}{"v": 1}, []interface{}{"matrix", 0, 0}, graphql.ArgumentSet},
		// Where the schema declares no list, an index finds nothing.
		{`{ f(items: [], item: {title: "a"}) }`, nil, []interface{}{"item", 0}, graphql.ArgumentOmitted},
		{`{ f(items: [], item: {title: "a"}) }`, nil, []interface{}{"item", "title", 0}, graphql.ArgumentOmitted},
		{`{ f(items: [], item: {title: "a"}) }`, nil, []interface{}{"item", "unknown", 0}, graphql.ArgumentOmitted},
		{`{ f(items: [], tag: "x") }`, nil, []interface{}{"tag", 0}, graphql.ArgumentOmitted},
		{`query ($v: Item) { f(items: [], item: $v) }`, map[string]interface{}{"v": single}, []interface{}{"item", 0}, graphql.ArgumentOmitted},
		{`query ($v: Item) { f(items: [], item: $v) }`, map[string]interface{}{"v": single}, []interface{}{"item", "title", 0}, graphql.ArgumentOmitted},
		// A custom scalar has no parts, even when its Go value is a slice or a map.
		{`{ f(items: [], raw: ["x"]) }`, nil, []interface{}{"raw"}, graphql.ArgumentSet},
		{`{ f(items: [], raw: ["x"]) }`, nil, []interface{}{"raw", 0}, graphql.ArgumentOmitted},
		{`{ f(items: [], raw: {k: "x"}) }`, nil, []interface{}{"raw", "k"}, graphql.ArgumentOmitted},
		{`{ f(items: {raw: ["x"]}) }`, nil, []interface{}{"items", 0, "raw"}, graphql.ArgumentSet},
		{`{ f(items: {raw: ["x"]}) }`, nil, []interface{}{"items", 0, "raw", 0}, graphql.ArgumentOmitted},
		{`query ($v: Raw) { f(items: [], raw: $v) }`, map[string]interface{}{"v": []interface{}{"x"}}, []interface{}{"raw", 0}, graphql.ArgumentOmitted},
		{`query ($v: Raw) { f(items: [], raw: $v) }`, map[string]interface{}{"v": map[string]interface{}{"k": "x"}}, []interface{}{"raw", "k"}, graphql.ArgumentOmitted},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": map[string]interface{}{"raw": []interface{}{"x"}}}, []interface{}{"items", 0, "raw"}, graphql.ArgumentSet},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": map[string]interface{}{"raw": []interface{}{"x"}}}, []interface{}{"items", 0, "raw", 0}, graphql.ArgumentOmitted},
		{`query ($v: [Item!]!) { f(items: $v) }`, map[string]interface{}{"v": map[string]interface{}{"raw": map[string]interface{}{"k": "x"}}}, []interface{}{"items", 0, "raw", "k"}, graphql.ArgumentOmitted},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema := newSchema(mode)
		for _, c := range cases {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables})
			if len(result.Errors) > 0 {
				t.Fatalf("%s: unexpected errors: %v", c.query, result.Errors)
			}
			if got := params.ArgumentState(c.path...); got != c.want {
				t.Errorf("mode %d, %s %v, ArgumentState(%v) = %v, want %v", mode, c.query, c.variables, c.path, got, c.want)
			}
		}
	}
}
