package graphql_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

type defListArgs struct {
	Name    string `gql:"description:Name to look for."`
	OrderBy string `gql:"?;default:\"id DESC\";description:Sort order\\; defaults to id DESC."`
	Size    int    `gql:"?;default:10"`
	From    int    `gql:"default:0"`
}

type defColor int

const (
	defRed defColor = iota + 1
	defBlue
)

type defPoint struct {
	X int
	Y int `gql:"default:7"`
}

type defKinds struct {
	Colors  []defColor `gql:"default:[RED, BLUE]"`
	One     []int      `gql:"default:3"`
	Holes   []*int     `gql:"default:[1, null]"`
	Ratio   float64    `gql:"default:1.5"`
	Flag    *bool      `gql:"default:true"`
	Point   defPoint   `gql:"default:{x: 1}"`
	Points  []defPoint `gql:"default:[{x: 2, y: 3}]"`
	Spaced  string     `gql:"default: \"a\\;b\" "`
	Unicode string     `gql:"default:\"caf\\u00e9\""`
	Ignored int        `gql:"default:10, # ten"`
}

// defSchema returns a schema with a field list, whose arguments are args, and
// a field echo, whose argument in is the input object type input.
func defSchema(t *testing.T, args graphql.FieldConfigArgument, input *graphql.InputObject, resolve graphql.FieldResolveFn) graphql.Schema {
	t.Helper()
	fields := graphql.Fields{"list": &graphql.Field{Type: graphql.String, Args: args, Resolve: resolve}}
	if input != nil {
		fields["echo"] = &graphql.Field{Type: graphql.String, Args: graphql.FieldConfigArgument{"in": {Type: input}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				out, err := json.Marshal(p.Args["in"])
				return string(out), err
			}}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func defDo(t *testing.T, schema graphql.Schema, query string) string {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// The arguments ArgsOf derives have the defaults of the gql tag, which
// introspection shows and execution applies before ArgsAs decodes them.
func TestGQLTag_DefaultArgs(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	args := graphql.ArgsOf[defListArgs](reg)
	want := map[string]struct {
		typ string
		def interface{}
	}{
		"name":    {"String!", nil},
		"orderBy": {"String", "id DESC"},
		"size":    {"Int", 10},
		"from":    {"Int!", 0},
	}
	for name, w := range want {
		arg := args[name]
		if arg == nil || arg.Type.String() != w.typ || arg.DefaultValue != w.def {
			t.Errorf("%s: got %+v, want type %s and default %v", name, arg, w.typ, w.def)
		}
	}
	if got := args["orderBy"].Description; got != "Sort order; defaults to id DESC." {
		t.Errorf("description %q", got)
	}

	var got defListArgs
	schema := defSchema(t, args, nil, func(p graphql.ResolveParams) (interface{}, error) {
		var err error
		got, err = graphql.ArgsAs[defListArgs](p)
		return "ok", err
	})
	if out := defDo(t, schema, `{ list(name: "a") }`); out != `{"data":{"list":"ok"}}` {
		t.Fatal(out)
	}
	if want := (defListArgs{Name: "a", OrderBy: "id DESC", Size: 10}); got != want {
		t.Errorf("decoded %+v, want %+v", got, want)
	}
	if out := defDo(t, schema, `{ list(name: "a", size: 2, from: 4, orderBy: "name") }`); out != `{"data":{"list":"ok"}}` {
		t.Fatal(out)
	}
	if want := (defListArgs{Name: "a", OrderBy: "name", Size: 2, From: 4}); got != want {
		t.Errorf("decoded %+v, want %+v", got, want)
	}

	out := defDo(t, schema, `{ __type(name: "Query") { fields { args { name defaultValue } } } }`)
	for _, want := range []string{`{"defaultValue":null,"name":"name"}`, `{"defaultValue":"\"id DESC\"","name":"orderBy"}`,
		`{"defaultValue":"10","name":"size"}`, `{"defaultValue":"0","name":"from"}`} {
		if !strings.Contains(out, want) {
			t.Errorf("introspection lacks %s: %s", want, out)
		}
	}
}

// Each kind of literal becomes the value a query with that literal gets.
func TestGQLTag_DefaultKinds(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[defColor](reg, graphql.EnumOfConfig[defColor]{Name: "DefColor", Values: map[string]defColor{"RED": defRed, "BLUE": defBlue}}); err != nil {
		t.Fatal(err)
	}
	input := graphql.InputOf[defKinds](reg, graphql.InputOfConfig{})
	fields := inputFields(t, input)
	want := map[string]interface{}{
		"colors":  []interface{}{defRed, defBlue},
		"one":     []interface{}{3},
		"holes":   []interface{}{1, nil},
		"ratio":   1.5,
		"flag":    true,
		"point":   map[string]interface{}{"x": 1, "y": 7},
		"points":  []interface{}{map[string]interface{}{"x": 2, "y": 3}},
		"spaced":  "a;b",
		"unicode": "café",
		"ignored": 10,
	}
	for name, w := range want {
		if got := fields[name].DefaultValue; !reflect.DeepEqual(got, w) {
			t.Errorf("%s: default %#v, want %#v", name, got, w)
		}
	}

	var got defKinds
	schema := defSchema(t, graphql.ArgsOf[struct {
		In defKinds `gql:"name:in"`
	}](reg), input, func(p graphql.ResolveParams) (interface{}, error) {
		args, err := graphql.ArgsAs[struct {
			In defKinds `gql:"name:in"`
		}](p)
		got = args.In
		return "ok", err
	})
	if out := defDo(t, schema, `{ list(in: {}) }`); out != `{"data":{"list":"ok"}}` {
		t.Fatal(out)
	}
	if got.Colors[1] != defBlue || got.One[0] != 3 || *got.Holes[0] != 1 || got.Holes[1] != nil || got.Ratio != 1.5 || !*got.Flag ||
		got.Point != (defPoint{X: 1, Y: 7}) || got.Points[0] != (defPoint{X: 2, Y: 3}) || got.Spaced != "a;b" || got.Unicode != "café" {
		t.Errorf("decoded %+v", got)
	}
	out := defDo(t, schema, `{ __type(name: "defKindsInput") { inputFields { name defaultValue } } }`)
	for _, want := range []string{`"[RED, BLUE]"`, `"{x: 1, y: 7}"`, `"\"a;b\""`} {
		if !strings.Contains(out, want) {
			t.Errorf("introspection lacks %s: %s", want, out)
		}
	}
}

type defNode struct {
	Name string
	Next *defNode `gql:"default:{name: \"end\", next: {name: \"last\", next: null}}"`
}

type defLoopA struct {
	B *defLoopB
}

type defLoopB struct {
	A *defLoopA `gql:"default:{b: {a: null}}"`
}

// A default that reaches an input object type still being derived, as in a
// recursive type, is checked once that type is complete.
func TestGQLTag_DefaultRecursive(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	fields := inputFields(t, graphql.InputOf[defNode](reg, graphql.InputOfConfig{}))
	want := map[string]interface{}{"name": "end", "next": map[string]interface{}{"name": "last", "next": nil}}
	if got := fields["next"].DefaultValue; !reflect.DeepEqual(got, want) {
		t.Errorf("default %#v", got)
	}

	inputFields(t, graphql.InputOf[defLoopA](reg, graphql.InputOfConfig{}))
	b := inputFields(t, graphql.InputOf[defLoopB](reg, graphql.InputOfConfig{}))
	if got := b["a"].DefaultValue; !reflect.DeepEqual(got, map[string]interface{}{"b": map[string]interface{}{"a": nil}}) {
		t.Errorf("default %#v", got)
	}

	args := graphql.ArgsOf[struct{ Node defNode }](graphql.NewTypeRegistry())
	if args["node"] == nil || args["node"].Type.String() != "defNodeInput!" {
		t.Errorf("args %v", args)
	}
}

type defOrderA struct {
	B *defOrderB
	Y int `gql:"?;default:3"`
}

type defOrderB struct {
	A *defOrderA `gql:"default:{}"`
}

// An object literal takes the defaults of the fields it leaves out, whichever
// type of a recursive pair is derived first.
func TestGQLTag_DefaultOrder(t *testing.T) {
	want := map[string]interface{}{"y": 3}
	for name, derive := range map[string]func(*graphql.TypeRegistry) *graphql.InputObject{
		"A first": func(reg *graphql.TypeRegistry) *graphql.InputObject {
			inputFields(t, graphql.InputOf[defOrderA](reg, graphql.InputOfConfig{}))
			return graphql.InputOf[defOrderB](reg, graphql.InputOfConfig{})
		},
		"B first": func(reg *graphql.TypeRegistry) *graphql.InputObject {
			return graphql.InputOf[defOrderB](reg, graphql.InputOfConfig{})
		},
	} {
		if got := inputFields(t, derive(graphql.NewTypeRegistry()))["a"].DefaultValue; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: default %#v, want %#v", name, got, want)
		}
	}
}

type defSelf struct {
	Name string
	Next *defSelf `gql:"default:{name: \"end\"}"`
}

type defCycleA struct {
	B *defCycleB `gql:"default:{}"`
}

type defCycleB struct {
	A *defCycleA `gql:"default:{}"`
}

type defUsesBad struct {
	P defBadPoint `gql:"default:{x: 1}"`
}

type defBadPoint struct {
	X int
	Y int `gql:"default:\"y\""`
}

type defBadMid struct {
	Bad defBadType
}

type defOuter struct {
	Mid defBadMid
}

type defOuter2 struct {
	Mid defBadMid
}

// A default that takes itself, or an invalid default, through the fields its
// literal leaves out is invalid, whichever type is derived first; and a type
// derived with one that reaches an invalid default is invalid, as for any
// invalid field type.
func TestGQLTag_DefaultTakesInvalid(t *testing.T) {
	takesSelf := "graphql: field Next of graphql_test.defSelf: default {name: \"end\"} takes the default of field Next of graphql_test.defSelf, which takes it in turn; give next a value in the literal"
	if err := inputError(graphql.InputOf[defSelf](graphql.NewTypeRegistry(), graphql.InputOfConfig{})); err == nil || err.Error() != takesSelf {
		t.Errorf("got %v", err)
	}
	for _, first := range []bool{true, false} {
		reg := graphql.NewTypeRegistry()
		var a, b *graphql.InputObject
		if first {
			a = graphql.InputOf[defCycleA](reg, graphql.InputOfConfig{})
			b = graphql.InputOf[defCycleB](reg, graphql.InputOfConfig{})
		} else {
			b = graphql.InputOf[defCycleB](reg, graphql.InputOfConfig{})
			a = graphql.InputOf[defCycleA](reg, graphql.InputOfConfig{})
		}
		for _, input := range []*graphql.InputObject{a, b} {
			if err := inputError(input); err == nil || !strings.Contains(err.Error(), "takes the default of field") {
				t.Errorf("A first %v: %s: %v", first, input, err)
			}
		}
	}

	err := inputError(graphql.InputOf[defUsesBad](graphql.NewTypeRegistry(), graphql.InputOfConfig{}))
	if err == nil || err.Error() != `graphql: field P of graphql_test.defUsesBad: default {x: 1} takes the default of field Y of graphql_test.defBadPoint, which is invalid` {
		t.Errorf("got %v", err)
	}

	// The outer types are derived before the invalid default is checked,
	// and later ones see the invalid type.
	reg := graphql.NewTypeRegistry()
	nested := `field Mid of graphql_test.defOuter: graphql: field Bad of graphql_test.defBadMid: graphql: field A of graphql_test.defBadType: default "1"`
	if err := inputError(graphql.InputOf[defOuter](reg, graphql.InputOfConfig{})); err == nil || !strings.Contains(err.Error(), nested) {
		t.Errorf("outer: %v", err)
	}
	if err := inputError(graphql.InputOf[defOuter2](reg, graphql.InputOfConfig{})); err == nil || !strings.Contains(err.Error(), `field A of graphql_test.defBadType: default "1"`) {
		t.Errorf("outer derived later: %v", err)
	}
	args := graphql.ArgsOf[defOuter](graphql.NewTypeRegistry())
	if len(args) != 1 || args["invalid"] == nil || !strings.Contains(args["invalid"].Type.Error().Error(), nested) {
		t.Errorf("arguments: %v", args)
	}
}

func inputError(input *graphql.InputObject) error {
	input.Fields()
	return input.Error()
}

type defKeyed struct {
	ID int `gql:"input"`
}

// A panic while arguments are derived, here in KeyField, leaves the registry
// able to set the defaults of later derivations.
func TestGQLTag_DefaultAfterPanic(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	reg.KeyField = func(reflect.Type, reflect.StructField) bool { panic("key") }
	func() {
		defer func() { _ = recover() }()
		graphql.ArgsOf[defKeyed](reg, graphql.Create)
	}()
	reg.KeyField = nil
	if got := graphql.ArgsOf[defListArgs](reg)["size"].DefaultValue; got != 10 {
		t.Errorf("default %v", got)
	}
}

type defOps struct {
	ID    int    `gql:"key;create;default:7"`
	Title string `gql:"input?;default:\"untitled\""`
}

// Create and Update inputs have the default, and Patch inputs leave it out,
// since a field left out of a patch keeps its value. A key has it only in
// Create inputs, since a client always selects the record to change.
func TestGQLTag_DefaultOperations(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	for op, want := range map[graphql.Operation][2]interface{}{
		0:              {7, "untitled"},
		graphql.Create: {7, "untitled"},
		graphql.Update: {nil, "untitled"},
		graphql.Patch:  {nil, nil},
	} {
		fields := inputFields(t, graphql.InputOf[defOps](reg, graphql.InputOfConfig{Operation: op}))
		args := graphql.ArgsOf[defOps](reg, op)
		for i, name := range []string{"id", "title"} {
			if got := fields[name].DefaultValue; got != want[i] {
				t.Errorf("%v %s: default %v, want %v", op, name, got, want[i])
			}
			if got := args[name].DefaultValue; got != want[i] {
				t.Errorf("%v arguments %s: default %v, want %v", op, name, got, want[i])
			}
		}
	}
}

type defKeyedArgs struct {
	ID int `gql:"key"`
}

// ArgsOf called while the registry derives another type, as from KeyField,
// returns arguments with their defaults.
func TestGQLTag_DefaultNestedArgsOf(t *testing.T) {
	refused := "was called while the registry derives another type, as from KeyField, with defaults of the gql tag"
	tests := []struct {
		name   string
		outer  func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		hookOn reflect.Type
		nested func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		want   string
	}{
		{"no defaults", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			return graphql.ArgsOf[defKeyedArgs](reg, graphql.Update)
		},
			reflect.TypeFor[defKeyedArgs](), argsOf[struct{ N int }], ""},
		{"defaults of its own", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			return graphql.ArgsOf[defKeyedArgs](reg, graphql.Update)
		},
			reflect.TypeFor[defKeyedArgs](), argsOf[defListArgs], refused},
		{"defaults pending outside", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			return graphql.ArgsOf[defNestOuter](reg, graphql.Update)
		},
			reflect.TypeFor[defNestC](), argsOf[struct{ N int }], refused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := graphql.NewTypeRegistry()
			var nested graphql.FieldConfigArgument
			reg.KeyField = func(owner reflect.Type, _ reflect.StructField) bool {
				if owner == tt.hookOn && nested == nil {
					nested = tt.nested(reg)
				}
				return false
			}
			if outer := tt.outer(reg); outer["invalid"] != nil {
				t.Fatalf("outer: %v", outer["invalid"].Type.Error())
			}
			switch {
			case tt.want == "" && (nested["n"] == nil || nested["invalid"] != nil):
				t.Errorf("nested %v", nested)
			case tt.want != "" && (nested["invalid"] == nil || !strings.Contains(nested["invalid"].Type.Error().Error(), tt.want)):
				t.Errorf("nested %v", nested)
			}
		})
	}
}

type defNestB struct {
	X int `gql:"update?;default:7"`
}

type defNestC struct {
	ID int `gql:"key"`
}

type defNestOuter struct {
	ID int      `gql:"key"`
	B  defNestB `gql:"update"`
	C  defNestC `gql:"update"`
}

type defObject struct {
	Name  string `gql:"default:{;deprecated:Use title\\; or label."`
	Title string `gql:"description:One\\;two"`
}

// ObjectOf ignores the default option, even an invalid one, so that one struct
// serves as object and input, and unescapes semicolons in its values.
func TestGQLTag_DefaultIgnoredByObjectOf(t *testing.T) {
	object := graphql.ObjectOf[defObject](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{})
	fields := object.Fields()
	if err := object.Error(); err != nil {
		t.Fatal(err)
	}
	if got := fields["name"].DeprecationReason; got != "Use title; or label." {
		t.Errorf("deprecation %q", got)
	}
	if got := fields["title"].Description; got != "One;two" {
		t.Errorf("description %q", got)
	}
}

type defReplaced struct {
	Size int `gql:"default:oops"`
	Page int `gql:"default:1"`
}

// A field given in InputOfConfig.Fields replaces the derived one, default
// included, and its tag is not read.
func TestGQLTag_DefaultReplacedByConfig(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[defReplaced](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{
		"size": {Type: graphql.Int, DefaultValue: 20},
	}}); err != nil {
		t.Fatal(err)
	}
	args := graphql.ArgsOf[defReplaced](reg)
	if args["size"].DefaultValue != 20 || args["page"].DefaultValue != 1 {
		t.Errorf("size %v, page %v", args["size"].DefaultValue, args["page"].DefaultValue)
	}
	fields := inputFields(t, graphql.InputOf[defReplaced](reg, graphql.InputOfConfig{}))
	if fields["size"].DefaultValue != 20 || fields["page"].DefaultValue != 1 {
		t.Errorf("size %v, page %v", fields["size"].DefaultValue, fields["page"].DefaultValue)
	}
}

type (
	defBadSyntax struct {
		A int `gql:"default:{"`
	}
	defBadTrailing struct {
		A int `gql:"default:1 2"`
	}
	defBadVariable struct {
		A []int `gql:"default:[1, $v]"`
	}
	defBadObjectVar struct {
		P defPoint `gql:"default:{x: $v}"`
	}
	defBadNull struct {
		A *int `gql:"default:null"`
	}
	defBadType struct {
		A int `gql:"default:\"1\""`
	}
	defBadEmpty struct {
		A int `gql:"default:"`
	}
	defBadField struct {
		P defPoint `gql:"default:{z: 1}"`
	}
	defBadNested struct {
		In defBadType
	}
	defBadTwice struct {
		A int `gql:"default:x"`
		M map[string]int
	}
	defBadInList struct {
		Ps []defBadPoint `gql:"default:[{x: 1}]"`
	}
	defBadWrap struct {
		P defBadPoint
	}
	defBadInObject struct {
		W defBadWrap `gql:"default:{p: {x: 1}}"`
	}
	defNotObject struct {
		P defPoint `gql:"default:1"`
	}
	defBadDup struct {
		Ps []defPoint `gql:"default:[{x: 1, x: 2}]"`
	}
)

func inputOf[T any](reg *graphql.TypeRegistry) *graphql.InputObject {
	return graphql.InputOf[T](reg, graphql.InputOfConfig{})
}

func argsOf[T any](reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
	return graphql.ArgsOf[T](reg)
}

// An invalid default makes the derived type or arguments invalid, so that
// NewSchema rejects them.
func TestGQLTag_DefaultErrors(t *testing.T) {
	tests := []struct {
		name  string
		input func(*graphql.TypeRegistry) *graphql.InputObject
		args  func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		want  string
	}{
		{"syntax", inputOf[defBadSyntax], argsOf[defBadSyntax],
			"graphql: field A of graphql_test.defBadSyntax: default { is not a GraphQL value"},
		{"trailing", inputOf[defBadTrailing], argsOf[defBadTrailing],
			`default 1 2 is not a single GraphQL value: " 2" follows it`},
		{"variable", inputOf[defBadVariable], argsOf[defBadVariable],
			"default [1, $v] has the variable $v; a default is a constant"},
		{"variable in object", inputOf[defBadObjectVar], argsOf[defBadObjectVar],
			"has the variable $v"},
		{"null", inputOf[defBadNull], argsOf[defBadNull],
			"default null is the same as no default; leave it out"},
		{"type", inputOf[defBadType], argsOf[defBadType],
			`default "1" is not a valid Int!: Expected type "Int", found "1".`},
		{"empty", inputOf[defBadEmpty], argsOf[defBadEmpty],
			"gql tag option default has no value; write a GraphQL value, as default:10"},
		{"unknown field", inputOf[defBadField], argsOf[defBadField],
			`In field "z": Unknown field.`},
		{"nested", inputOf[defBadNested], argsOf[defBadNested],
			`field A of graphql_test.defBadType: default "1"`},
		{"first error wins", inputOf[defBadTwice], argsOf[defBadTwice],
			"no GraphQL type for map[string]int"},
		{"invalid default in a list item", inputOf[defBadInList], argsOf[defBadInList],
			"default [{x: 1}] takes the default of field Y of graphql_test.defBadPoint, which is invalid"},
		{"invalid default in a nested object", inputOf[defBadInObject], argsOf[defBadInObject],
			"default {p: {x: 1}} takes the default of field Y of graphql_test.defBadPoint, which is invalid"},
		{"not an object", inputOf[defNotObject], argsOf[defNotObject],
			`default 1 is not a valid defPointInput!: Expected "defPointInput", found not an object.`},
		{"field given twice", inputOf[defBadDup], argsOf[defBadDup],
			"default [{x: 1, x: 2}] gives the field x more than once"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A nested type with an invalid default is invalid itself, and
			// the schema that reaches it is rejected.
			for role, args := range map[string]graphql.FieldConfigArgument{
				"InputOf": {"in": {Type: tt.input(graphql.NewTypeRegistry())}},
				"ArgsOf":  tt.args(graphql.NewTypeRegistry()),
			} {
				_, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"x": &graphql.Field{Type: graphql.String, Args: args},
				}})})
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("%s: got %v, want %q", role, err, tt.want)
				}
			}
		})
	}
}

type defRetryA struct {
	X int `gql:"update?;default:7"`
}

type defRetryB struct {
	A *defRetryA `gql:"update;default:{}"`
}

type defRetryN struct {
	B defRetryB `gql:"update"`
}

// A nested ArgsOf refused for its defaults leaves the types it derived to
// the outer derivation, which sets their defaults once its own types are
// complete, so a later ArgsOf succeeds.
func TestGQLTag_DefaultNestedArgsOfRetry(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	var nested graphql.FieldConfigArgument
	reg.KeyField = func(owner reflect.Type, _ reflect.StructField) bool {
		if owner == reflect.TypeFor[defRetryA]() && nested == nil {
			nested = graphql.ArgsOf[defRetryN](reg, graphql.Update)
		}
		return false
	}
	inputFields(t, graphql.InputOf[defRetryA](reg, graphql.InputOfConfig{Operation: graphql.Update}))
	if nested["invalid"] == nil {
		t.Fatalf("nested %v", nested)
	}
	args := graphql.ArgsOf[defRetryN](reg, graphql.Update)
	if args["invalid"] != nil {
		t.Fatal(args["invalid"].Type.Error())
	}
	b := inputFields(t, graphql.InputOf[defRetryB](reg, graphql.InputOfConfig{Operation: graphql.Update}))
	if got := b["a"].DefaultValue; !reflect.DeepEqual(got, map[string]interface{}{"x": 7}) {
		t.Errorf("default %#v", got)
	}
}
