package graphql_test

import (
	"testing"
	"time"

	"github.com/gql-go/graphql"
)

func TestIntrospection_DefaultValueIsPrintedWithItsType(t *testing.T) {
	color := graphql.NewEnum(graphql.EnumConfig{Name: "Color", Values: graphql.EnumValueConfigMap{
		"RED":  {Value: 1},
		"BLUE": {Value: 2},
	}})
	size := graphql.NewEnum(graphql.EnumConfig{Name: "Size", Values: graphql.EnumValueConfigMap{
		"SMALL": {}, "LARGE": {},
	}})
	date := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Date",
		Serialize: func(v interface{}) interface{} {
			if d, ok := v.(time.Time); ok {
				return d.Format("2006-01-02")
			}
			return nil
		},
	})
	inner := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Inner", Fields: graphql.InputObjectConfigFieldMap{
		"n": {Type: graphql.Int},
	}})
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"color": {Type: color, DefaultValue: 2},
		"name":  {Type: graphql.String},
		"inner": {Type: inner},
		"tags":  {Type: graphql.NewList(graphql.String)},
	}})

	tests := []struct {
		name  string
		typ   graphql.Input
		value interface{}
		want  string
	}{
		{"int", graphql.Int, 5, "5"},
		{"int64", graphql.Int, int64(5), "5"},
		{"uint8", graphql.Int, uint8(5), "5"},
		{"float", graphql.Float, 1.5, "1.5"},
		{"floatFromInt", graphql.Float, 5, "5"},
		{"float32", graphql.Float, float32(1.5), "1.5"},
		{"string", graphql.String, `a"b`, `"a\"b"`},
		{"boolean", graphql.Boolean, true, "true"},
		{"id", graphql.ID, "123", `"123"`},
		{"idFromInt", graphql.ID, 123, "123"},
		{"nonNull", graphql.NewNonNull(graphql.Int), 7, "7"},
		{"enumInternalValue", color, 1, "RED"},
		{"enumName", color, "BLUE", "BLUE"},
		{"enumWithoutValues", size, "LARGE", "LARGE"},
		{"enumUnknownValueKept", color, 99, "99"},
		{"customScalar", date, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), `"2026-12-07"`},
		{"list", graphql.NewList(graphql.Int), []int{1, 2}, "[1, 2]"},
		{"listOfEnum", graphql.NewList(color), []interface{}{1, 2}, "[RED, BLUE]"},
		{"singleValueForList", graphql.NewList(graphql.Int), 3, "3"},
		{"inputObject", filter, map[string]interface{}{
			"name":  "x",
			"color": 1,
			"inner": map[string]interface{}{"n": 4},
			"tags":  []string{"a", "b"},
		}, `{color: RED, inner: {n: 4}, name: "x", tags: ["a", "b"]}`},
		{"inputObjectTypedMap", inner, map[string]int{"n": 4}, "{n: 4}"},
		{"inputObjectExplicitNull", filter, map[string]interface{}{"name": nil}, "{name: null}"},
		{"listWithNull", graphql.NewList(graphql.Int), []interface{}{1, nil, 2}, "[1, null, 2]"},
		{"enumUnknownNameQuoted", color, "not a color", `"not a color"`},
		{"namedIntWithStringer", graphql.Int, stringerInt(5), "5"},
	}

	args := graphql.FieldConfigArgument{}
	for _, tc := range tests {
		args[tc.name] = &graphql.ArgumentConfig{Type: tc.typ, DefaultValue: tc.value}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"f":      {Type: graphql.String, Args: args},
			"filter": {Type: graphql.String, Args: graphql.FieldConfigArgument{"by": {Type: filter}}},
		},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		query: __type(name: "Query") { fields { name args { name defaultValue } } }
		filter: __type(name: "Filter") { inputFields { name defaultValue } }
	}`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	data := result.Data.(map[string]interface{})
	got := map[string]interface{}{}
	for _, f := range data["query"].(map[string]interface{})["fields"].([]interface{}) {
		if f.(map[string]interface{})["name"] != "f" {
			continue
		}
		for _, a := range f.(map[string]interface{})["args"].([]interface{}) {
			arg := a.(map[string]interface{})
			got[arg["name"].(string)] = arg["defaultValue"]
		}
	}
	for _, tc := range tests {
		if got[tc.name] != tc.want {
			t.Errorf("%s: defaultValue = %v, want %s", tc.name, got[tc.name], tc.want)
		}
	}

	inputFields := map[string]interface{}{}
	for _, f := range data["filter"].(map[string]interface{})["inputFields"].([]interface{}) {
		field := f.(map[string]interface{})
		inputFields[field["name"].(string)] = field["defaultValue"]
	}
	if inputFields["color"] != "BLUE" || inputFields["name"] != nil {
		t.Errorf("input field defaults = %v, want color BLUE and name null", inputFields)
	}
}

// stringerInt is a named integer whose String method is not its number.
type stringerInt int

func (stringerInt) String() string { return "five" }
