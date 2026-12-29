package unit_test

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

const jsonDocument = `{"a": [1, 2.5, "x", true, null], "b": {"c": {}}, "d": []}`

// A literal and a variable with the same JSON give the resolver the same
// value, the one encoding/json decodes, and it serializes back unchanged.
func TestJSON_Input(t *testing.T) {
	var want interface{}
	if err := json.Unmarshal([]byte(jsonDocument), &want); err != nil {
		t.Fatal(err)
	}
	const literal = `{ echo(v: {a: [1, 2.5, "x", true, null], b: {c: {}}, d: []}) }`
	for _, scalar := range []*graphql.Scalar{graphql.JSON, graphql.JSONObject} {
		for name, request := range map[string][2]string{
			"literal":  {literal, ""},
			"variable": {`query($v: ` + scalar.Name() + `) { echo(v: $v) }`, `{"v": ` + jsonDocument + `}`},
		} {
			out, got := scalarEcho(t, scalar, request[0], request[1])
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%v %s: resolver got %#v, want %#v", scalar, name, got, want)
			}
			if response := `{"data":{"echo":{"a":[1,2.5,"x",true,null],"b":{"c":{}},"d":[]}}}`; out != response {
				t.Errorf("%v %s: got %s", scalar, name, out)
			}
		}
	}
}

func TestJSON_InputValues(t *testing.T) {
	for _, c := range []struct {
		literal, encoded string
		want             interface{}
	}{
		{`"x"`, `"x"`, "x"},
		{`3`, `3`, 3.0},
		{`false`, `false`, false},
		{`[]`, `[]`, []interface{}{}},
		{`null`, `null`, nil},
	} {
		for name, request := range map[string][2]string{
			"literal":  {`{ echo(v: ` + c.literal + `) }`, ""},
			"variable": {`query($v: JSON) { echo(v: $v) }`, `{"v": ` + c.encoded + `}`},
		} {
			if out, got := scalarEcho(t, graphql.JSON, request[0], request[1]); !reflect.DeepEqual(got, c.want) || out != `{"data":{"echo":`+c.encoded+`}}` {
				t.Errorf("JSON %s %s: resolver got %#v, response %s", name, c.encoded, got, out)
			}
			if c.want == nil {
				continue
			}
			if out, got := scalarEcho(t, graphql.JSONObject, strings.Replace(request[0], "JSON", "JSONObject", 1), request[1]); got != nil || !strings.Contains(out, `Expected type \"JSONObject\", found `) {
				t.Errorf("JSONObject %s %s: resolver got %#v, response %s", name, c.encoded, got, out)
			}
		}
	}
}

func TestJSON_InvalidLiterals(t *testing.T) {
	for query, want := range map[string]string{
		`{ echo(v: {a: RED}) }`:                 `Expected type \"JSON\", found {a: RED}.`,
		`{ echo(v: [1e999]) }`:                  `Expected type \"JSON\", found [1e999].`,
		`query($x: Int) { echo(v: {a: [$x]}) }`: `found {a: [$x]}; a JSON literal cannot contain variables, such as $x; send the whole value as one variable`,
	} {
		if out, got := scalarEcho(t, graphql.JSON, query, `{"x": 1}`); got != nil || !strings.Contains(out, want) {
			t.Errorf("%s: resolver got %#v, response %s, want %s", query, got, out, want)
		}
	}
}

func TestJSON_Serialize(t *testing.T) {
	type point struct {
		X int `json:"x"`
	}
	cyclic := map[string]interface{}{}
	cyclic["self"] = cyclic
	deep := interface{}("end")
	for range 150 {
		deep = []interface{}{deep}
	}
	const failed = "cannot represent value: "
	for _, c := range []struct {
		name         string
		value        interface{}
		json, object string // the JSON of v, or an error starting with failed
	}{
		{"map", map[string]interface{}{"a": 1, "b": []interface{}{nil}}, `{"a":1,"b":[null]}`, `{"a":1,"b":[null]}`},
		{"struct", point{X: 1}, `{"x":1}`, `{"x":1}`},
		{"typed map", map[string]int{"a": 1}, `{"a":1}`, `{"a":1}`},
		{"raw", json.RawMessage(`{"a": 1}`), `{"a":1}`, `{"a":1}`},
		{"list", []interface{}{1, "x"}, `[1,"x"]`, failed + "not an object"},
		{"string", "x", `"x"`, failed + "not an object"},
		{"nil map", map[string]interface{}(nil), `null`, `null`},
		{"nil list", []interface{}(nil), `null`, `null`},
		{"raw null", json.RawMessage(`null`), `null`, `null`},
		{"NaN inside", map[string]interface{}{"a": math.NaN()}, failed + "json: unsupported value: NaN", failed + "json: unsupported value: NaN"},
		{"NaN in a list", []interface{}{math.NaN()}, failed + "json: unsupported value: NaN", failed + "json: unsupported value: NaN"},
		{"function inside", map[string]interface{}{"a": func() {}}, failed + "json: unsupported type: func()", failed + "json: unsupported type: func()"},
		{"several without JSON", map[string]interface{}{"a": math.Inf(1), "b": func() {}, "c": math.NaN(), "d": func() {}}, failed + "json: unsupported value: +Inf", failed + "json: unsupported value: +Inf"},
		{"NaN itself", math.NaN(), `null`, `null`},
		{"invalid raw", json.RawMessage(`{`), failed, failed},
		{"cyclic", cyclic, failed, failed},
		{"deep", map[string]interface{}{"a": deep}, `{"a":` + strings.Repeat("[", 150) + `"end"` + strings.Repeat("]", 150) + `}`, `{"a":` + strings.Repeat("[", 150) + `"end"` + strings.Repeat("]", 150) + `}`},
	} {
		for scalar, want := range map[*graphql.Scalar]string{graphql.JSON: c.json, graphql.JSONObject: c.object} {
			schema := typedSchema(t, graphql.Fields{
				"v":     {Type: scalar, Resolve: func(graphql.ResolveParams) (interface{}, error) { return c.value, nil }},
				"other": {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
			})
			got := typedDo(t, schema, nil, `{ other v }`)
			prefix := `{"data":{"other":1,"v":` + want + `}}`
			if strings.HasPrefix(want, failed) {
				prefix = `{"data":{"other":1,"v":null},"errors":[{"message":"` + scalar.Name() + " " + want
			}
			if !strings.HasPrefix(got, prefix) {
				t.Errorf("%v %s: got %s, want %s", scalar, c.name, got, prefix)
			}
		}
	}
}

// A raw value nested as deep as encoding/json refuses is a field error, and
// does not make encoding the response fail; brackets in strings do not count.
func TestJSON_SerializeDepth(t *testing.T) {
	nested := func(depth int) json.RawMessage {
		return json.RawMessage(strings.Repeat("[", depth) + strings.Repeat("]", depth))
	}
	for _, c := range []struct {
		name  string
		value interface{}
		fails bool
	}{
		{"at the limit", nested(5000), false},
		{"past the limit", nested(5001), true},
		{"past the limit in a list", []interface{}{nested(5000)}, true},
		{"refused by the encoder", nested(10000), true},
		{"brackets in a string", json.RawMessage(`"\"` + strings.Repeat("[", 6000) + `"`), false},
	} {
		schema := typedSchema(t, graphql.Fields{"v": {Type: graphql.JSON, Resolve: func(graphql.ResolveParams) (interface{}, error) { return c.value, nil }}})
		want := `{"data":{"v":null},"errors":[{"message":"JSON cannot represent value: nested more than 5000 levels deep"`
		if !c.fails {
			want = `{"data":{"v":` + string(c.value.(json.RawMessage)) + `}}`
		}
		if got := typedDo(t, schema, nil, `{ v }`); got != want && (!c.fails || !strings.HasPrefix(got, want)) {
			t.Errorf("%s: got %.200s, want %.200s", c.name, got, want)
		}
	}
}

type panickingJSON struct{}

func (panickingJSON) MarshalJSON() ([]byte, error) { panic("no JSON") }

// Defaults print as literals of the scalar in the schema and in
// introspection, and one that has none is left out.
func TestJSON_Defaults(t *testing.T) {
	for _, c := range []struct {
		name  string
		value interface{}
		want  string
	}{
		{"object", map[string]interface{}{"b": []interface{}{nil, 1.5, 1e21}, "a": 1}, `{a: 1, b: [null, 1.5, 1e+21]}`},
		{"empty list", []interface{}{}, `[]`},
		{"string", "x", `"x"`},
		{"boolean", false, `false`},
		{"raw", json.RawMessage(`{"a": [true]}`), `{a: [true]}`},
		{"struct", struct {
			A int `json:"a"`
		}{1}, `{a: 1}`},
		{"key that is not a name", map[string]interface{}{"content-type": "x"}, ""},
		{"inner key that is not a name", []interface{}{map[string]interface{}{"": 1}}, ""},
		{"panics", panickingJSON{}, ""},
		{"no JSON", map[string]interface{}{"f": func() {}}, ""},
		{"number out of range", json.RawMessage(`1E400`), ""},
		{"inner number out of range", json.RawMessage(`{"a": 1E400}`), ""},
	} {
		schema := typedSchemaAnyDefaults(t, graphql.Fields{"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"v": {Type: graphql.JSON, DefaultValue: c.value}}}})
		field, defaultValue := "  f(v: JSON): Int", "null"
		if c.want != "" {
			field = "  f(v: JSON = " + c.want + "): Int"
			encoded, _ := json.Marshal(c.want)
			defaultValue = string(encoded)
		}
		sdl := graphql.PrintSchema(schema)
		if !strings.Contains(sdl, field+"\n") {
			t.Errorf("%s: schema\n%s\nwant %s", c.name, sdl, field)
		}
		got := typedDo(t, schema, nil, `{ __type(name: "Query") { fields { args { defaultValue } } } }`)
		if want := `{"data":{"__type":{"fields":[{"args":[{"defaultValue":` + defaultValue + `}]}]}}}`; got != want {
			t.Errorf("%s: introspection %s, want %s", c.name, got, want)
		}
	}
}

// A nil map is null, which has no literal for a non-null argument.
func TestJSON_NilDefault(t *testing.T) {
	for want, scalar := range map[string]graphql.Input{
		"f(v: JSON = null): JSON\n": graphql.JSON,
		"f(v: JSON!): JSON\n":       graphql.NewNonNull(graphql.JSON),
	} {
		schema := typedSchemaAnyDefaults(t, graphql.Fields{"f": {
			Type:    graphql.JSON,
			Args:    graphql.FieldConfigArgument{"v": {Type: scalar, DefaultValue: map[string]interface{}(nil)}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil },
		}})
		if sdl := graphql.PrintSchema(schema); !strings.Contains(sdl, want) {
			t.Errorf("schema\n%s\nwant %s", sdl, want)
		}
		if got := typedDo(t, schema, nil, `{ f }`); got != `{"data":{"f":null}}` {
			t.Errorf("got %s", got)
		}
	}
}

// The JSON null is a GraphQL null, which a non-null field cannot hold.
func TestJSON_NonNull(t *testing.T) {
	schema := typedSchema(t, graphql.Fields{"v": {
		Type:    graphql.NewNonNull(graphql.JSON),
		Resolve: func(graphql.ResolveParams) (interface{}, error) { return map[string]interface{}(nil), nil },
	}})
	if got := typedDo(t, schema, nil, `{ v }`); !strings.HasPrefix(got, `{"data":null,"errors":[{"message":"Cannot return null for non-nullable field Query.v."`) {
		t.Errorf("got %s", got)
	}
}

// A map field takes the scalar through ConfigureType, in objects and
// arguments, and a default value prints as a literal that parses back.
func TestJSON_ConfigureType(t *testing.T) {
	type event struct {
		Payload map[string]interface{} `json:"payload"`
	}
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[map[string]interface{}](reg, graphql.ScalarOfConfig{Scalar: graphql.JSONObject}); err != nil {
		t.Fatal(err)
	}
	args := graphql.ArgsOf[event](reg)
	args["options"] = &graphql.ArgumentConfig{Type: graphql.JSON, DefaultValue: map[string]interface{}{"deep": true, "tags": []interface{}{"x"}}}
	schema := typedSchema(t, graphql.Fields{"event": {
		Type: graphql.ObjectOf[event](reg, graphql.ObjectOfConfig{Name: "Event"}),
		Args: args,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			e, err := graphql.ArgsAs[event](p)
			e.Payload["options"] = p.Args["options"]
			return e, err
		},
	}})
	if got, want := typedDo(t, schema, nil, `{ event(payload: {n: 1}) { payload } }`), `{"data":{"event":{"payload":{"n":1,"options":{"deep":true,"tags":["x"]}}}}}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if sdl := graphql.PrintSchema(schema); !strings.Contains(sdl, `event(options: JSON = {deep: true, tags: ["x"]}, payload: JSONObject!): Event`) {
		t.Errorf("schema:\n%s", sdl)
	}
}

// A default that has no literal is left out of the printed schema, but a
// change to it is still reported, since execution uses it.
func TestJSON_DefaultChanges(t *testing.T) {
	schema := func(value interface{}) graphql.Schema {
		return typedSchemaAnyDefaults(t, graphql.Fields{"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"v": {Type: graphql.JSON, DefaultValue: value}}}})
	}
	cyclic := map[string]interface{}{}
	cyclic["self"] = cyclic
	pointer := func(value string) interface{} { return map[string]interface{}{"content-type": &value} }
	header := func(value string) interface{} { return map[string]interface{}{"content-type": value} }
	for _, c := range []struct {
		name     string
		from, to interface{}
		want     string
	}{
		{"without a literal", header("x"), header("y"), `from {"content-type": "x"} to {"content-type": "y"}`},
		{"with a literal", map[string]interface{}{"a": "x"}, map[string]interface{}{"a": "y"}, `from {a: "x"} to {a: "y"}`},
		{"the same", header("x"), header("x"), ""},
		{"to a string with its JSON", header("x"), `{"content-type":"x"}`, `to "{\"content-type\":\"x\"}"`},
		{"number out of range", json.RawMessage(`1E400`), json.RawMessage(`1E401`), "from 1E400 to 1E401"},
		{"equal pointers", pointer("x"), pointer("x"), ""},
		{"panics", panickingJSON{}, 1, "from no JSON to 1"},
		{"contains itself", cyclic, map[string]interface{}{"a": 1}, "to {a: 1}"},
		{"without JSON", map[string]interface{}{"f": math.NaN()}, map[string]interface{}{"f": 1}, "to {f: 1}"},
	} {
		changes := graphql.FindDangerousChanges(schema(c.from), schema(c.to))
		if c.want == "" && len(changes) == 0 {
			continue
		}
		if len(changes) != 1 || c.want == "" || !strings.Contains(changes[0].Description, c.want) {
			t.Errorf("%s: got %v, want %q", c.name, changes, c.want)
		}
	}
}

// An object field without a name, which only a document built by hand has,
// makes the literal invalid.
func TestJSON_ObjectFieldWithoutAName(t *testing.T) {
	schema := typedSchema(t, graphql.Fields{"f": {
		Type:    graphql.JSON,
		Args:    graphql.FieldConfigArgument{"v": {Type: graphql.JSON}},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) { return len(p.Args), nil },
	}})
	document, err := parser.Parse(parser.ParseParams{Source: `{ f(v: {a: 1}) }`})
	if err != nil {
		t.Fatal(err)
	}
	field := document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	field.Arguments[0].Value.(*ast.ObjectValue).Fields[0].Name = nil
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
	if want := map[string]interface{}{"f": 0}; len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
		t.Errorf("got %v, %v; want %v", result.Data, result.Errors, want)
	}
}

// A variable without a name, which only a document built by hand has, makes
// the literal invalid.
func TestJSON_VariableWithoutAName(t *testing.T) {
	object := func(value ast.Value) ast.Value {
		return ast.NewObjectValue(&ast.ObjectValue{Fields: []*ast.ObjectField{
			ast.NewObjectField(&ast.ObjectField{Name: ast.NewName(&ast.Name{Value: "a"}), Value: value}),
		}})
	}
	for _, scalar := range []*graphql.Scalar{graphql.JSON, graphql.JSONObject} {
		for name, variable := range map[string]*ast.Variable{"no name": ast.NewVariable(&ast.Variable{}), "nil": nil} {
			for place, literal := range map[string]ast.Value{"literal": variable, "field": object(variable)} {
				if got := scalar.ParseLiteral(literal); got != nil {
					t.Errorf("%s, %s variable as the %s: got %v, want nil", scalar.Name(), name, place, got)
				}
			}
		}
	}
}

// Execute leaves out an argument whose literal has a variable without a name,
// and runs the rest of a document built by hand.
func TestJSON_ExecuteVariableWithoutAName(t *testing.T) {
	for _, scalar := range []*graphql.Scalar{graphql.JSON, graphql.JSONObject} {
		schema := typedSchema(t, graphql.Fields{"f": {
			Type:    graphql.Int,
			Args:    graphql.FieldConfigArgument{"v": {Type: scalar}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) { return len(p.Args), nil },
		}})
		document, err := parser.Parse(parser.ParseParams{Source: `{ f(v: {a: 1}) other: f(v: {a: 1}) }`})
		if err != nil {
			t.Fatal(err)
		}
		field := document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
		field.Arguments[0].Value.(*ast.ObjectValue).Fields[0].Value = ast.NewVariable(&ast.Variable{})
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
		if want := map[string]interface{}{"f": 0, "other": 1}; len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
			t.Errorf("%s: got %v, %v; want %v", scalar.Name(), result.Data, result.Errors, want)
		}
	}
}

// typedSchemaAnyDefaults is typedSchema for default values that NewSchema
// reports.
func typedSchemaAnyDefaults(t *testing.T, fields graphql.Fields) graphql.Schema {
	t.Helper()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		AllowInvalidDefaultValues: true,
		Query:                     graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}
