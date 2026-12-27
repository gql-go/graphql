package unit_test

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

var coercionInput = graphql.NewInputObject(graphql.InputObjectConfig{
	Name: "CoercionInput",
	Fields: graphql.InputObjectConfigFieldMap{
		"a": &graphql.InputObjectFieldConfig{Type: graphql.String, DefaultValue: "da"},
		"b": &graphql.InputObjectFieldConfig{Type: graphql.String},
		"c": &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.String)},
	},
})

var coercionColor = graphql.NewEnum(graphql.EnumConfig{
	Name: "CoercionColor",
	Values: graphql.EnumValueConfigMap{
		"RED": &graphql.EnumValueConfig{Value: 1},
	},
})

var coercionArgs = graphql.FieldConfigArgument{
	"color": &graphql.ArgumentConfig{Type: coercionColor, DefaultValue: 1},
	"arg":   &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "def"},
	"plain": &graphql.ArgumentConfig{Type: graphql.String},
	"input": &graphql.ArgumentConfig{Type: coercionInput},
	"list":  &graphql.ArgumentConfig{Type: graphql.NewList(graphql.String)},
	"items": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
}

// coercionRecorder captures what the echo resolver receives.
type coercionRecorder struct {
	mu          sync.Mutex
	args        map[string]interface{}
	params      graphql.ResolveParams
	differences []graphql.CoercionDifference
	contexts    []context.Context
}

func (r *coercionRecorder) resolve(p graphql.ResolveParams) (interface{}, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.args = p.Args
	r.params = p
	return "ok", nil
}

func (r *coercionRecorder) onDifference(ctx context.Context, d graphql.CoercionDifference) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.differences = append(r.differences, d)
	r.contexts = append(r.contexts, ctx)
}

func coercionSchema(t *testing.T, mode graphql.CoercionMode, r *coercionRecorder) graphql.Schema {
	t.Helper()
	nested := graphql.NewObject(graphql.ObjectConfig{Name: "Nested", Fields: graphql.Fields{
		"echo": &graphql.Field{Type: graphql.String, Args: coercionArgs, Resolve: r.resolve},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": &graphql.Field{Type: graphql.String, Args: coercionArgs, Resolve: r.resolve},
			"nested": &graphql.Field{Type: graphql.NewList(nested), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return []interface{}{struct{}{}}, nil
			}},
			"noArgs": &graphql.Field{Type: graphql.String, Resolve: r.resolve},
		}}),
		Coercion: graphql.CoercionConfig{Mode: mode, OnDifference: r.onDifference},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

type coercionCase struct {
	name      string
	query     string
	variables map[string]interface{}
	legacy    map[string]interface{}
	spec      map[string]interface{}
	diffs     []graphql.CoercionDifference
}

var coercionCases = []coercionCase{
	{
		name:   "omitted",
		query:  `{ echo }`,
		legacy: map[string]interface{}{"color": 1, "arg": "def"},
		spec:   map[string]interface{}{"color": 1, "arg": "def"},
	},
	{
		name:   "null literal with default",
		query:  `{ echo(arg: null) }`,
		legacy: map[string]interface{}{"color": 1, "arg": "def"},
		spec:   map[string]interface{}{"color": 1, "arg": nil},
		diffs:  []graphql.CoercionDifference{{Kind: graphql.CoercionNullDefaulted, Argument: []interface{}{"arg"}, LegacyValue: "def"}},
	},
	{
		name:   "null literal without default",
		query:  `{ echo(plain: null) }`,
		legacy: map[string]interface{}{"color": 1, "arg": "def"},
		spec:   map[string]interface{}{"color": 1, "arg": "def", "plain": nil},
		diffs:  []graphql.CoercionDifference{{Kind: graphql.CoercionNullDropped, Argument: []interface{}{"plain"}}},
	},
	{
		name:   "null literals in an input object",
		query:  `{ echo(input: {a: null, b: null, c: ["x", null]}) }`,
		legacy: map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"c": []interface{}{"x", nil}}},
		spec:   map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": nil, "b": nil, "c": []interface{}{"x", nil}}},
		diffs: []graphql.CoercionDifference{
			{Kind: graphql.CoercionNullDropped, Argument: []interface{}{"input", "a"}},
			{Kind: graphql.CoercionNullDropped, Argument: []interface{}{"input", "b"}},
		},
	},
	{
		name:   "omitted input fields",
		query:  `{ echo(input: {}) }`,
		legacy: map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da"}},
		spec:   map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da"}},
	},
	{
		name:   "values",
		query:  `{ echo(arg: "x", plain: "y", list: ["l"]) }`,
		legacy: map[string]interface{}{"color": 1, "arg": "x", "plain": "y", "list": []interface{}{"l"}},
		spec:   map[string]interface{}{"color": 1, "arg": "x", "plain": "y", "list": []interface{}{"l"}},
	},
	{
		name:      "enum variable",
		query:     `query($c: CoercionColor) { echo(color: RED) nested { echo(color: $c) } }`,
		variables: map[string]interface{}{"c": "RED"},
		legacy:    map[string]interface{}{"color": 1, "arg": "def"},
		spec:      map[string]interface{}{"color": 1, "arg": "def"},
	},
	{
		name:   "enum null",
		query:  `{ echo(color: null) }`,
		legacy: map[string]interface{}{"color": 1, "arg": "def"},
		spec:   map[string]interface{}{"color": nil, "arg": "def"},
		diffs:  []graphql.CoercionDifference{{Kind: graphql.CoercionNullDefaulted, Argument: []interface{}{"color"}, LegacyValue: 1}},
	},
	{
		name:   "enum literal",
		query:  `{ echo(color: RED) }`,
		legacy: map[string]interface{}{"color": 1, "arg": "def"},
		spec:   map[string]interface{}{"color": 1, "arg": "def"},
	},
	{
		name:      "list variable inside an input object",
		query:     `query($v: CoercionInput) { echo(input: $v) }`,
		variables: map[string]interface{}{"v": map[string]interface{}{"c": []interface{}{"x", nil}, "b": nil}},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da", "c": []interface{}{"x", nil}}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da", "b": nil, "c": []interface{}{"x", nil}}},
		diffs:     []graphql.CoercionDifference{{Kind: graphql.CoercionNullDropped, Argument: []interface{}{"input", "b"}}},
	},
	{
		name:      "non-null list items",
		query:     `query($v: [String!]) { echo(items: ["a"]) nested { echo(items: $v) } }`,
		variables: map[string]interface{}{"v": []interface{}{"b"}},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "items": []interface{}{"b"}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "items": []interface{}{"b"}},
	},
	{
		name:      "variable not sent inside an input object literal",
		query:     `query($v: String) { echo(input: {a: $v}) }`,
		variables: map[string]interface{}{},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da"}},
		diffs:     []graphql.CoercionDifference{{Kind: graphql.CoercionDefaultApplied, Argument: []interface{}{"input", "a"}, SpecValue: "da"}},
	},
	{
		name:      "variable sent as null inside a list",
		query:     `query($v: String = "d") { echo(list: [$v, "x"]) }`,
		variables: map[string]interface{}{"v": nil},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "list": []interface{}{"d", "x"}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "list": []interface{}{nil, "x"}},
		diffs:     []graphql.CoercionDifference{{Kind: graphql.CoercionNullDefaulted, Argument: []interface{}{"list", 0}, LegacyValue: "d"}},
	},
	{
		name:      "variable not sent",
		query:     `query($v: String) { echo(arg: $v, plain: $v) }`,
		variables: map[string]interface{}{},
		legacy:    map[string]interface{}{"color": 1, "arg": "def"},
		spec:      map[string]interface{}{"color": 1, "arg": "def"},
	},
	{
		name:      "variable sent as null",
		query:     `query($v: String) { echo(arg: $v, plain: $v) }`,
		variables: map[string]interface{}{"v": nil},
		legacy:    map[string]interface{}{"color": 1, "arg": "def"},
		spec:      map[string]interface{}{"color": 1, "arg": nil, "plain": nil},
		diffs: []graphql.CoercionDifference{
			{Kind: graphql.CoercionNullDefaulted, Argument: []interface{}{"arg"}, LegacyValue: "def"},
			{Kind: graphql.CoercionNullDropped, Argument: []interface{}{"plain"}},
		},
	},
	{
		name:      "variable default",
		query:     `query($v: String = "vd") { echo(arg: $v) }`,
		variables: map[string]interface{}{},
		legacy:    map[string]interface{}{"color": 1, "arg": "vd"},
		spec:      map[string]interface{}{"color": 1, "arg": "vd"},
	},
	{
		name:      "input object variable with null field",
		query:     `query($v: CoercionInput) { echo(input: $v) }`,
		variables: map[string]interface{}{"v": map[string]interface{}{"a": nil, "b": "y"}},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da", "b": "y"}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": nil, "b": "y"}},
		diffs:     []graphql.CoercionDifference{{Kind: graphql.CoercionNullDefaulted, Argument: []interface{}{"input", "a"}, LegacyValue: "da"}},
	},
	{
		name:      "input object variable with omitted fields",
		query:     `query($v: CoercionInput) { echo(input: $v) }`,
		variables: map[string]interface{}{"v": map[string]interface{}{"c": []interface{}{"x"}}},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da", "c": []interface{}{"x"}}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": "da", "c": []interface{}{"x"}}},
	},
	{
		name:      "variable inside an input object literal",
		query:     `query($v: String) { echo(input: {a: $v}) }`,
		variables: map[string]interface{}{"v": nil},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "input": map[string]interface{}{"a": nil}},
		diffs:     []graphql.CoercionDifference{{Kind: graphql.CoercionNullDropped, Argument: []interface{}{"input", "a"}}},
	},
	{
		name:      "list items",
		query:     `query($v: String, $w: [String]) { echo(list: ["x", $v], plain: "p") nested { echo(list: $w) } }`,
		variables: map[string]interface{}{"w": []interface{}{nil, "y"}},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "list": []interface{}{nil, "y"}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "list": []interface{}{nil, "y"}},
	},
	{
		name:      "single value for a list",
		query:     `query($w: [String]) { echo(list: "x") nested { echo(list: $w) } }`,
		variables: map[string]interface{}{"w": "y"},
		legacy:    map[string]interface{}{"color": 1, "arg": "def", "list": []interface{}{"y"}},
		spec:      map[string]interface{}{"color": 1, "arg": "def", "list": []interface{}{"y"}},
	},
}

func TestCoercion_Args(t *testing.T) {
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport, graphql.CoercionSpec} {
		for _, c := range coercionCases {
			t.Run(c.name, func(t *testing.T) {
				r := &coercionRecorder{}
				schema := coercionSchema(t, mode, r)
				result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables})
				if len(result.Errors) > 0 {
					t.Fatalf("mode %d: unexpected errors: %v", mode, result.Errors)
				}
				want := c.legacy
				if mode == graphql.CoercionSpec {
					want = c.spec
				}
				if !reflect.DeepEqual(r.args, want) {
					t.Errorf("mode %d: Args = %#v, want %#v", mode, r.args, want)
				}
				var wantDiffs []graphql.CoercionDifference
				if mode != graphql.CoercionLegacy {
					for _, d := range c.diffs {
						d.Path = []interface{}{"echo"}
						d.ParentType = "Query"
						d.FieldName = "echo"
						wantDiffs = append(wantDiffs, d)
					}
				}
				if !reflect.DeepEqual(r.differences, wantDiffs) {
					t.Errorf("mode %d: differences = %#v, want %#v", mode, r.differences, wantDiffs)
				}
			})
		}
	}
}

func TestCoercion_DifferencePathAndContext(t *testing.T) {
	r := &coercionRecorder{}
	schema := coercionSchema(t, graphql.CoercionReport, r)
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "request")
	result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, RequestString: `{ nested { echo(plain: null) } }`})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	want := []graphql.CoercionDifference{{
		Kind:       graphql.CoercionNullDropped,
		Path:       []interface{}{"nested", 0, "echo"},
		ParentType: "Nested",
		FieldName:  "echo",
		Argument:   []interface{}{"plain"},
	}}
	if !reflect.DeepEqual(r.differences, want) {
		t.Fatalf("differences = %#v, want %#v", r.differences, want)
	}
	if r.contexts[0].Value(key{}) != "request" {
		t.Errorf("OnDifference did not receive the request context")
	}
}

func TestCoercion_SpecWithoutOnDifference(t *testing.T) {
	var args map[string]interface{}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": &graphql.Field{Type: graphql.String, Args: coercionArgs, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				args = p.Args
				return "ok", nil
			}},
		}}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		t.Fatal(err)
	}
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(arg: null) }`})
	want := map[string]interface{}{"color": 1, "arg": nil}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("Args = %#v, want %#v", args, want)
	}
}

func TestCoercion_FieldWithoutArguments(t *testing.T) {
	r := &coercionRecorder{}
	schema := coercionSchema(t, graphql.CoercionSpec, r)
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ noArgs }`})
	if len(r.args) != 0 || len(r.differences) != 0 {
		t.Fatalf("Args = %#v, differences = %#v", r.args, r.differences)
	}
}

func TestCoercion_NullForNonNullIsInvalid(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"req": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)}},
			},
		}}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(req: null) }`})
	if len(result.Errors) != 1 || result.Errors[0].Message != `Argument "req" has invalid value null.`+"\n"+`Expected "String!", found null.` {
		t.Fatalf("errors = %v", result.Errors)
	}
}

func TestCoercion_PlanCache(t *testing.T) {
	for _, normalize := range []bool{false, true} {
		r := &coercionRecorder{}
		schema := coercionSchema(t, graphql.CoercionSpec, r)
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		for i := 0; i < 2; i++ {
			pr := cache.Get(&schema, `{ echo(arg: null, plain: "p", input: {a: null, b: "x"}, list: ["l", null]) }`, "")
			if len(pr.Errors) > 0 {
				t.Fatalf("normalize %v: errors: %v", normalize, pr.Errors)
			}
			result := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: schema, Args: pr.SynthArgs})
			if len(result.Errors) > 0 {
				t.Fatalf("normalize %v: errors: %v", normalize, result.Errors)
			}
			want := map[string]interface{}{"color": 1, "arg": nil, "plain": "p", "input": map[string]interface{}{"a": nil, "b": "x"}, "list": []interface{}{"l", nil}}
			if !reflect.DeepEqual(r.args, want) {
				t.Fatalf("normalize %v, run %d: Args = %#v, want %#v", normalize, i, r.args, want)
			}
			if got := r.params.ArgumentState("input", "a"); got != graphql.ArgumentNull {
				t.Fatalf("normalize %v: ArgumentState = %v", normalize, got)
			}
		}
	}
}

func TestCoercion_StaticArgsAreNotShared(t *testing.T) {
	var calls int
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": &graphql.Field{Type: graphql.String, Args: coercionArgs, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				calls++
				if _, ok := p.Args["mutated"]; ok {
					t.Errorf("Args carry a mutation from an earlier request")
				}
				p.Args["mutated"] = true
				return "ok", nil
			}},
		}}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for i := 0; i < 2; i++ {
		pr := cache.Get(&schema, `{ echo(arg: "x") }`, "")
		graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: schema})
	}
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestCoercion_Subscription(t *testing.T) {
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		var args map[string]interface{}
		var state graphql.ArgumentState
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"ok": &graphql.Field{Type: graphql.String},
			}}),
			Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
				"events": &graphql.Field{
					Type: graphql.String,
					Args: coercionArgs,
					Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
						args = p.Args
						state = p.ArgumentState("arg")
						c := make(chan interface{})
						close(c)
						return c, nil
					},
				},
			}}),
			Coercion: graphql.CoercionConfig{Mode: mode},
		})
		if err != nil {
			t.Fatal(err)
		}
		for range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription($v: String) { events(arg: $v) }`, VariableValues: map[string]interface{}{"v": nil}}) {
		}
		want := map[string]interface{}{"color": 1, "arg": "def"}
		if mode == graphql.CoercionSpec {
			want = map[string]interface{}{"color": 1, "arg": nil}
		}
		if !reflect.DeepEqual(args, want) {
			t.Errorf("mode %d: Args = %#v, want %#v", mode, args, want)
		}
		if state != graphql.ArgumentNull {
			t.Errorf("mode %d: ArgumentState = %v", mode, state)
		}
	}
}

func TestResolveParams_ArgumentState(t *testing.T) {
	cases := []struct {
		query     string
		variables map[string]interface{}
		path      []interface{}
		want      graphql.ArgumentState
	}{
		{`{ echo }`, nil, []interface{}{"arg"}, graphql.ArgumentOmitted},
		{`{ echo(arg: null) }`, nil, []interface{}{"arg"}, graphql.ArgumentNull},
		{`{ echo(arg: "x") }`, nil, []interface{}{"arg"}, graphql.ArgumentSet},
		{`{ echo(arg: "x") }`, nil, []interface{}{"arg", "deeper"}, graphql.ArgumentOmitted},
		{`{ echo(arg: null) }`, nil, []interface{}{"arg", "deeper"}, graphql.ArgumentOmitted},
		{`{ echo(input: {a: null}) }`, nil, []interface{}{"input"}, graphql.ArgumentSet},
		{`{ echo(input: {a: null}) }`, nil, []interface{}{"input", "a"}, graphql.ArgumentNull},
		{`{ echo(input: {a: null}) }`, nil, []interface{}{"input", "b"}, graphql.ArgumentOmitted},
		{`{ echo(input: {a: null}) }`, nil, []interface{}{"input", 0}, graphql.ArgumentOmitted},
		{`{ echo(input: {c: ["x", null]}) }`, nil, []interface{}{"input", "c", 1}, graphql.ArgumentNull},
		{`{ echo(list: ["x", null]) }`, nil, []interface{}{"list"}, graphql.ArgumentSet},
		{`{ echo(list: ["x", null]) }`, nil, []interface{}{"list", 0}, graphql.ArgumentSet},
		{`{ echo(list: ["x", null]) }`, nil, []interface{}{"list", 1}, graphql.ArgumentNull},
		{`{ echo(list: ["x", null]) }`, nil, []interface{}{"list", 2}, graphql.ArgumentOmitted},
		{`{ echo(list: ["x", null]) }`, nil, []interface{}{"list", "a"}, graphql.ArgumentOmitted},
		{`query($v: String) { echo(arg: $v) }`, map[string]interface{}{}, []interface{}{"arg"}, graphql.ArgumentOmitted},
		{`query($v: String) { echo(arg: $v) }`, map[string]interface{}{"v": nil}, []interface{}{"arg"}, graphql.ArgumentNull},
		{`query($v: String) { echo(arg: $v) }`, map[string]interface{}{"v": "x"}, []interface{}{"arg"}, graphql.ArgumentSet},
		{`query($v: String = "vd") { echo(arg: $v) }`, map[string]interface{}{}, []interface{}{"arg"}, graphql.ArgumentSet},
		{`query($v: String = null) { echo(arg: $v) }`, map[string]interface{}{}, []interface{}{"arg"}, graphql.ArgumentNull},
		{`query($v: CoercionInput) { echo(input: $v) }`, map[string]interface{}{"v": map[string]interface{}{"a": nil}}, []interface{}{"input", "a"}, graphql.ArgumentNull},
		{`query($v: CoercionInput) { echo(input: $v) }`, map[string]interface{}{"v": map[string]interface{}{"a": nil}}, []interface{}{"input", "b"}, graphql.ArgumentOmitted},
		{`query($v: CoercionInput = {b: "x"}) { echo(input: $v) }`, map[string]interface{}{}, []interface{}{"input", "a"}, graphql.ArgumentOmitted},
		{`query($v: CoercionInput = {b: "x"}) { echo(input: $v) }`, map[string]interface{}{}, []interface{}{"input", "b"}, graphql.ArgumentSet},
		{`query($v: [String]) { echo(list: $v) }`, map[string]interface{}{"v": []string{"x"}}, []interface{}{"list", 0}, graphql.ArgumentSet},
		{`query($v: [String]) { echo(list: $v) }`, map[string]interface{}{"v": []interface{}{"x", nil}}, []interface{}{"list", 1}, graphql.ArgumentNull},
		{`query($v: String) { echo(list: ["x", $v]) }`, map[string]interface{}{}, []interface{}{"list", 1}, graphql.ArgumentNull},
		{`query($v: String) { echo(list: ["x", $v]) }`, map[string]interface{}{}, []interface{}{"list", 1, "a"}, graphql.ArgumentOmitted},
		{`query($v: String = "vd") { echo(list: ["x", $v]) }`, map[string]interface{}{}, []interface{}{"list", 1}, graphql.ArgumentSet},
		{`query($v: String) { echo(list: ["x", $v]) }`, map[string]interface{}{"v": "y"}, []interface{}{"list", 1}, graphql.ArgumentSet},
		{`{ echo(arg: "x") }`, nil, nil, graphql.ArgumentOmitted},
		{`{ echo(arg: "x") }`, nil, []interface{}{0}, graphql.ArgumentOmitted},
		{`{ echo(arg: "x") }`, nil, []interface{}{"unknown"}, graphql.ArgumentOmitted},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		for _, c := range cases {
			r := &coercionRecorder{}
			schema := coercionSchema(t, mode, r)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables})
			if len(result.Errors) > 0 {
				t.Fatalf("%s: unexpected errors: %v", c.query, result.Errors)
			}
			if got := r.params.ArgumentState(c.path...); got != c.want {
				t.Errorf("mode %d, %s %v, ArgumentState(%v) = %v, want %v", mode, c.query, c.variables, c.path, got, c.want)
			}
		}
	}
}

func TestResolveParams_ArgumentStateOutsideExecution(t *testing.T) {
	p := graphql.ResolveParams{Args: map[string]interface{}{
		"null":  nil,
		"set":   "x",
		"input": map[string]interface{}{"a": nil, "list": []interface{}{"y", nil}},
	}}
	cases := []struct {
		path []interface{}
		want graphql.ArgumentState
	}{
		{[]interface{}{"null"}, graphql.ArgumentNull},
		{[]interface{}{"set"}, graphql.ArgumentSet},
		{[]interface{}{"missing"}, graphql.ArgumentOmitted},
		{[]interface{}{"input", "a"}, graphql.ArgumentNull},
		{[]interface{}{"input", "list", 0}, graphql.ArgumentSet},
		{[]interface{}{"input", "list", 1}, graphql.ArgumentNull},
		{[]interface{}{"input", "list", 2}, graphql.ArgumentOmitted},
		{[]interface{}{"input", "list", "x"}, graphql.ArgumentOmitted},
		{[]interface{}{"set", "x"}, graphql.ArgumentOmitted},
		{[]interface{}{"set", 0}, graphql.ArgumentOmitted},
		{[]interface{}{"input", 1.5}, graphql.ArgumentOmitted},
	}
	for _, c := range cases {
		if got := p.ArgumentState(c.path...); got != c.want {
			t.Errorf("ArgumentState(%v) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestCoercion_Strings(t *testing.T) {
	cases := map[string]string{
		graphql.CoercionNullDropped.String():       "null dropped",
		graphql.CoercionNullDefaulted.String():     "null defaulted",
		graphql.CoercionDefaultApplied.String():    "default applied",
		graphql.CoercionNullRejected.String():      "null rejected",
		graphql.CoercionValueRejected.String():     "value rejected",
		graphql.CoercionDifferenceKind(0).String(): "CoercionDifferenceKind(0)",
		graphql.ArgumentOmitted.String():           "omitted",
		graphql.ArgumentNull.String():              "null",
		graphql.ArgumentSet.String():               "set",
		graphql.ArgumentState(9).String():          "ArgumentState(9)",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

var strictInput = graphql.NewInputObject(graphql.InputObjectConfig{
	Name: "StrictInput",
	Fields: graphql.InputObjectConfigFieldMap{
		"n": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String)},
	},
})

func strictSchema(t *testing.T, mode graphql.CoercionMode, r *coercionRecorder) graphql.Schema {
	t.Helper()
	args := graphql.FieldConfigArgument{
		"req":   &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
		"input": &graphql.ArgumentConfig{Type: strictInput},
		"items": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"strict": &graphql.Field{Type: graphql.String, Args: args, Resolve: r.resolve},
		}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"strict": &graphql.Field{Type: graphql.String, Args: args, Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{})
				close(c)
				return c, nil
			}},
		}}),
		Coercion: graphql.CoercionConfig{Mode: mode, OnDifference: r.onDifference},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestCoercion_NullInNonNullPosition(t *testing.T) {
	cases := []struct {
		name     string
		query    string
		argument string
		legacy   interface{}
		message  string
	}{
		{
			name:     "argument",
			query:    `query($v: String = "d") { strict(req: $v) }`,
			argument: "req",
			legacy:   "d",
			message:  `Argument "req" of non-null type "String!" must not be null.`,
		},
		{
			name:     "input field",
			query:    `query($v: String = "d") { strict(req: "x", input: {n: $v}) }`,
			argument: "input",
			legacy:   map[string]interface{}{"n": "d"},
			message:  `Argument "input" has invalid value at .n: Expected variable "$v" provided to non-null type "String!" not to be null.`,
		},
		{
			name:     "list item",
			query:    `query($v: String = "d") { strict(req: "x", items: ["a", $v]) }`,
			argument: "items",
			legacy:   []interface{}{"a", "d"},
			message:  `Argument "items" has invalid value at [1]: Expected variable "$v" provided to non-null type "String!" not to be null.`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			null := map[string]interface{}{"v": nil}
			for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport} {
				r := &coercionRecorder{}
				result := graphql.Do(graphql.Params{Schema: strictSchema(t, mode, r), RequestString: c.query, VariableValues: null})
				if len(result.Errors) > 0 {
					t.Fatalf("mode %d: unexpected errors: %v", mode, result.Errors)
				}
				if got := r.args[c.argument]; !reflect.DeepEqual(got, c.legacy) {
					t.Errorf("mode %d: Args[%q] = %#v, want %#v", mode, c.argument, got, c.legacy)
				}
				var want []graphql.CoercionDifference
				if mode == graphql.CoercionReport {
					want = []graphql.CoercionDifference{{
						Kind:        graphql.CoercionNullRejected,
						Path:        []interface{}{"strict"},
						ParentType:  "Query",
						FieldName:   "strict",
						Argument:    []interface{}{c.argument},
						LegacyValue: c.legacy,
					}}
				}
				if !reflect.DeepEqual(r.differences, want) {
					t.Errorf("mode %d: differences = %#v, want %#v", mode, r.differences, want)
				}
			}

			r := &coercionRecorder{}
			schema := strictSchema(t, graphql.CoercionSpec, r)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: null})
			if r.args != nil {
				t.Errorf("spec mode ran the resolver with %#v", r.args)
			}
			if len(result.Errors) != 1 || result.Errors[0].Message != c.message {
				t.Fatalf("spec mode errors = %v, want %q", result.Errors, c.message)
			}
			if !reflect.DeepEqual(result.Errors[0].Path, []interface{}{"strict"}) {
				t.Errorf("error path = %v", result.Errors[0].Path)
			}
			if !reflect.DeepEqual(result.Data, map[string]interface{}{"strict": nil}) {
				t.Errorf("data = %#v", result.Data)
			}

			result = graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: map[string]interface{}{"v": "y"}})
			if len(result.Errors) > 0 {
				t.Fatalf("spec mode with a value: unexpected errors: %v", result.Errors)
			}

			subscription := "subscription" + c.query[len("query"):]
			var errs []string
			for res := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: subscription, VariableValues: null}) {
				for _, e := range res.Errors {
					errs = append(errs, e.Message)
				}
			}
			if !reflect.DeepEqual(errs, []string{c.message}) {
				t.Errorf("subscription errors = %v, want %q", errs, c.message)
			}
		})
	}
}

func TestCoercion_NullVariableDefaultInNonNullPosition(t *testing.T) {
	r := &coercionRecorder{}
	schema := strictSchema(t, graphql.CoercionLegacy, r)
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `query($v: String = null) { strict(req: $v) }`})
	want := `Variable "$v" of type "String" used in position expecting type "String!".`
	if len(result.Errors) != 1 || result.Errors[0].Message != want {
		t.Fatalf("errors = %v, want %q", result.Errors, want)
	}
	if r.args != nil {
		t.Errorf("the resolver ran with %#v", r.args)
	}
}

func TestCoercion_NormalizeKeepsOmittedFields(t *testing.T) {
	r := &coercionRecorder{}
	schema := coercionSchema(t, graphql.CoercionSpec, r)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, query := range []string{`{ echo(input: {}) }`, `{ echo(input: {b: "x", c: ["y"]}) }`} {
		pr := cache.Get(&schema, query, "")
		if len(pr.Errors) > 0 {
			t.Fatalf("%s: errors: %v", query, pr.Errors)
		}
		result := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: schema, Args: pr.SynthArgs})
		if len(result.Errors) > 0 {
			t.Fatalf("%s: errors: %v", query, result.Errors)
		}
		if got := r.params.ArgumentState("input", "a"); got != graphql.ArgumentOmitted {
			t.Errorf("%s: ArgumentState(input, a) = %v, want omitted", query, got)
		}
		if got := r.args["input"].(map[string]interface{})["a"]; got != "da" {
			t.Errorf("%s: input.a = %#v, want the default", query, got)
		}
	}
}

func TestCoercion_NullForNonNullList(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"ids": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.NewList(graphql.String))}},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(ids: null) }`})
	want := `Argument "ids" has invalid value null.` + "\n" + `Expected "[String]!", found null.`
	if len(result.Errors) != 1 || result.Errors[0].Message != want {
		t.Fatalf("errors = %v, want %q", result.Errors, want)
	}
}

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

// In spec mode, executed without validation, a literal of a OneOf Input
// Object that is not exactly one non-null field gives the argument no value.
func TestCoercion_InvalidOneOfLiteral(t *testing.T) {
	expectInvalidOneOfLiteral(t, graphql.CoercionSpec)
}

// The error of a rejected argument tells where the null is and why it is not
// valid, as graphql-js does, and not the value.
func TestCoercion_RejectedArgumentMessages(t *testing.T) {
	required := graphql.NewNonNull(graphql.Int)
	var node *graphql.InputObject
	node = graphql.NewInputObject(graphql.InputObjectConfig{Name: "Node", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{
			"a":    {Type: graphql.Int},
			"n":    {Type: required},
			"d":    {Type: required, DefaultValue: 1},
			"kids": {Type: graphql.NewList(node)},
		}
	})})
	by := graphql.NewInputObject(graphql.InputObjectConfig{Name: "By", IsOneOf: true, Fields: graphql.InputObjectConfigFieldMap{
		"id": {Type: graphql.Int}, "name": {Type: graphql.String}, "ids": {Type: graphql.NewList(graphql.Int)}, "node": {Type: node},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{
				"list": {Type: graphql.NewList(required)},
				"rows": {Type: graphql.NewNonNull(graphql.NewList(graphql.NewList(required))), DefaultValue: []interface{}{}},
				"node": {Type: node},
				"by":   {Type: by},
				"all":  {Type: graphql.NewList(graphql.NewNonNull(by))},
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]string{
		`list: [1, $null]`:                           `"list" has invalid value at [1]: Expected variable "$null" provided to non-null type "Int!" not to be null.`,
		`list: [1, $unsent]`:                         `"list" has invalid value at [1]: Expected variable "$unsent" provided to type "Int!" to provide a runtime value.`,
		`list: [null]`:                               `"list" has invalid value at [0]: Expected value of non-null type "Int!" not to be null.`,
		`rows: [[1], [2, $null]]`:                    `"rows" has invalid value at [1][1]: Expected variable "$null" provided to non-null type "Int!" not to be null.`,
		`rows: null`:                                 `"rows" has invalid value: Expected value of non-null type "[[Int!]]!" not to be null.`,
		`node: {n: 1, d: $null}`:                     `"node" has invalid value at .d: Expected variable "$null" provided to non-null type "Int!" not to be null.`,
		`node: {n: $unsent}`:                         `"node" has invalid value at .n: Expected variable "$unsent" provided to type "Int!" to provide a runtime value.`,
		`node: {a: 1}`:                               `"node" has invalid value: Expected value of type "Node" to include required field "n".`,
		`node: {n: 1, kids: [{n: 1}, {n: null}]}`:    `"node" has invalid value at .kids[1].n: Expected value of non-null type "Int!" not to be null.`,
		`node: {n: 1, d: $unsent, kids: {n: $null}}`: `"node" has invalid value at .kids.n: Expected variable "$null" provided to non-null type "Int!" not to be null.`,
		`by: {id: $null}`:                            `"by" has invalid value: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
		`all: [{id: 1}, $by]`:                        `"all" has invalid value at [1]: Expected variable "$by" provided to type "By!" to provide a runtime value.`,
		`all: [{ids: 1}, {node: {n: 1}}, $by]`:       `"all" has invalid value at [2]: Expected variable "$by" provided to type "By!" to provide a runtime value.`,
		`all: [{id: 1}, {node: 1}]`:                  `"all" has invalid value at [1]: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
		`all: [{id: 1, name: "x"}]`:                  `"all" has invalid value at [0]: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
		`all: [{other: 1}]`:                          `"all" has invalid value at [0]: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
		`by: {ids: null}`:                            `"by" has invalid value: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
		`by: {ids: $null}`:                           `"by" has invalid value: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
		`by: {ids: $unsent}`:                         `"by" has invalid value: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
		`by: {}`:                                     `"by" has invalid value: Within OneOf Input Object type "By", exactly one field must be specified, and the value for that field must be non-null.`,
	} {
		document := testutil.TestParse(t, `query($null: Int, $unsent: Int, $by: By) { f(`+args+`) }`)
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"null": nil}})
		if len(result.Errors) != 1 || result.Errors[0].Message != "Argument "+want {
			t.Errorf("%s: got %v, want %s", args, result.Errors, want)
		}
	}

	// A document built by hand may have a field without a value.
	document := testutil.TestParse(t, `{ f(by: {ids: 1}) }`)
	field := document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	field.Arguments[0].Value.(*ast.ObjectValue).Fields[0].Value = nil
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
	if len(result.Errors) != 1 || !strings.HasPrefix(result.Errors[0].Message, `Argument "by" has invalid value: Within OneOf`) {
		t.Errorf("without a value: got %v", result.Errors)
	}
}

// A document that was not validated may repeat an argument or an object field;
// the first one counts, however many there are.
func TestArgumentState_ManyRepeatedNames(t *testing.T) {
	var got []graphql.ArgumentState
	in := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.Int}}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"u": {Type: graphql.Int}, "in": {Type: in}, "last": {Type: graphql.Int}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			got = append(got, p.ArgumentState("u"), p.ArgumentState("last"), p.ArgumentState("in", "a"), p.ArgumentState("in", "b"))
			return 1, nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{1, 100} {
		got = nil
		document := testutil.TestParse(t, `{ f(u: 1, `+strings.Repeat("u: null, ", count)+`last: null, in: {a: null, `+strings.Repeat("a: 1, ", count)+`}) }`)
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
		want := []graphql.ArgumentState{graphql.ArgumentSet, graphql.ArgumentNull, graphql.ArgumentNull, graphql.ArgumentOmitted}
		if len(result.Errors) != 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%d repetitions: got %v, %v; want %v", count, got, result.Errors, want)
		}
	}
}

type coercionName string

// coercionValuer is a boolean type that says itself what it stands for.
type coercionValuer bool

func (coercionValuer) Value() (driver.Value, error) { return true, nil }

// Go values that ParseValue does not read as what they hold are rejected in
// spec mode, instead of reaching the resolver as something else.
func TestCoercion_VariableValuesOfOtherGoTypes(t *testing.T) {
	number, name, boolean := 3, coercionName("a"), true
	for _, tc := range []struct {
		scalar string
		value  interface{}
		valid  bool
	}{
		{"ID", &number, false},
		{"ID", &name, false},
		{"String", &name, false},
		{"Boolean", coercionValuer(true), false},
		{"Boolean", &boolean, true},
	} {
		var received interface{}
		schema := coercionValueSchema(t, graphql.CoercionConfig{Mode: graphql.CoercionSpec}, &received)
		result := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  fmt.Sprintf(`query($v: %s) { f%s(v: $v) }`, tc.scalar, tc.scalar),
			VariableValues: map[string]interface{}{"v": tc.value},
		})
		if (len(result.Errors) == 0) != tc.valid {
			t.Errorf("%s with a %T: errors %v, resolver got %v", tc.scalar, tc.value, result.Errors, received)
		}
	}
}

// coercionValueSchema has a field for each built-in scalar, with arguments of
// that scalar, a list of it and an input object with it.
func coercionValueSchema(t *testing.T, config graphql.CoercionConfig, received *interface{}) graphql.Schema {
	t.Helper()
	upper := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Upper",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return strings.ToUpper(fmt.Sprint(v)) },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	fields := graphql.Fields{}
	for _, scalar := range []*graphql.Scalar{graphql.Int, graphql.Float, graphql.String, graphql.Boolean, graphql.ID, graphql.DateTime, upper} {
		input := graphql.NewInputObject(graphql.InputObjectConfig{Name: scalar.Name() + "Input", Fields: graphql.InputObjectConfigFieldMap{
			"v": {Type: scalar},
		}})
		fields["f"+scalar.Name()] = &graphql.Field{
			Type: graphql.Boolean,
			Args: graphql.FieldConfigArgument{"v": {Type: scalar}, "list": {Type: graphql.NewList(scalar)}, "in": {Type: input}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				*received = p.Args["v"]
				return true, nil
			},
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Coercion: config,
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Spec mode takes for a built-in scalar only values of its JSON type, as the
// coerceInputValue and getVariableValues of graphql-js do; the other modes
// convert the rest, and tell OnDifference in report mode.
func TestCoercion_VariableValues(t *testing.T) {
	three, text := 3, "3"
	for _, tc := range []struct {
		scalar string
		value  interface{}
		legacy interface{}
		valid  bool
	}{
		{"Int", 1, 1, true},
		{"Int", 3.0, 3, true},
		{"Int", int64(3), 3, true},
		{"Int", uint8(3), 3, true},
		{"Int", &three, 3, true},
		{"Int", json.Number("3"), 3, true},
		{"Int", json.Number("3.0"), 3, true},
		{"Int", 3.5, 3, false},
		{"Int", "3", 3, false},
		{"Int", &text, 3, false},
		{"Int", true, 1, false},
		{"Float", 3.5, 3.5, true},
		{"Float", 3, 3.0, true},
		{"Float", json.Number("3.5"), 3.5, true},
		{"Float", "3.5", 3.5, false},
		{"Float", true, 1.0, false},
		{"String", "a", "a", true},
		{"String", "", "", true},
		{"String", &text, "3", true},
		{"String", coercionName("a"), "a", true},
		{"String", 3.0, "3", false},
		{"String", json.Number("3"), "3", false},
		{"String", true, "true", false},
		{"String", map[string]interface{}{"a": 1}, "map[a:1]", false},
		{"String", []interface{}{1}, "[1]", false},
		{"Boolean", true, true, true},
		{"Boolean", false, false, true},
		{"Boolean", 1.0, true, false},
		{"Boolean", 0.0, false, false},
		{"Boolean", "x", true, false},
		{"ID", "a", "a", true},
		{"ID", 3, "3", true},
		{"ID", 3.0, "3", true},
		{"ID", json.Number("3"), "3", true},
		{"ID", 3.5, "3.5", false},
		{"ID", json.Number("3.5"), "3.5", false},
		{"ID", json.Number("1e400"), "1e400", true},
		{"ID", json.Number("{}"), "{}", false},
		{"ID", json.Number("1 "), "1 ", false},
		{"ID", json.Number(""), "", false},
		{"ID", true, "true", false},
		{"ID", map[string]interface{}{"a": 1}, "map[a:1]", false},
		{"Upper", 3.5, "3.5", true},
		{"Upper", true, "TRUE", true},
	} {
		for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport, graphql.CoercionSpec} {
			t.Run(fmt.Sprintf("%s/%T(%v)/%d", tc.scalar, tc.value, tc.value, mode), func(t *testing.T) {
				var received interface{}
				var differences []graphql.CoercionDifference
				schema := coercionValueSchema(t, graphql.CoercionConfig{Mode: mode, OnDifference: func(_ context.Context, d graphql.CoercionDifference) {
					differences = append(differences, d)
				}}, &received)
				result := graphql.Do(graphql.Params{
					Schema:         schema,
					RequestString:  fmt.Sprintf(`query($v: %s) { f%s(v: $v) }`, tc.scalar, tc.scalar),
					VariableValues: map[string]interface{}{"v": tc.value},
				})
				if !tc.valid && mode == graphql.CoercionSpec {
					want := fmt.Sprintf(`Expected type "%s", found "`, tc.scalar)
					if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, want) || len(result.Errors[0].Locations) != 1 || result.Errors[0].Kind() != gqlerrors.KindVariables || result.Data != nil || received != nil {
						t.Errorf("data %v, errors %v, resolver got %v; want the error %s", result.Data, result.Errors, received, want)
					}
				} else if len(result.Errors) != 0 || !reflect.DeepEqual(received, tc.legacy) {
					t.Errorf("errors %v, resolver got %v (%T); want %v (%T)", result.Errors, received, received, tc.legacy, tc.legacy)
				}
				var want []graphql.CoercionDifference
				if !tc.valid && mode != graphql.CoercionLegacy {
					want = []graphql.CoercionDifference{{Kind: graphql.CoercionValueRejected, Variable: "v", LegacyValue: tc.legacy}}
				}
				if !reflect.DeepEqual(differences, want) {
					t.Errorf("differences %+v, want %+v", differences, want)
				}
			})
		}
	}
}

// A value is checked wherever it is in a variable, an infinity is no Float,
// and a single value is a list of one.
func TestCoercion_VariableValuesInside(t *testing.T) {
	for _, tc := range []struct {
		query string
		value interface{}
		want  string
		paths []string
	}{
		{`query($v: [Int]) { fInt(list: $v) }`, []interface{}{1.0, "2", nil, true}, "In element #1: Expected type \"Int\", found \"2\".\nIn element #3: Expected type \"Int\", found \"true\".", []string{"[1]", "[3]"}},
		{`query($v: [Int]) { fInt(list: $v) }`, "2", `Expected type "Int", found "2".`, []string{"[]"}},
		{`query($v: [Int]) { fInt(list: $v) }`, 2.0, "", nil},
		{`query($v: IntInput) { fInt(in: $v) }`, map[string]interface{}{"v": 1.5}, `In field "v": Expected type "Int", found "1.5".`, []string{"[v]"}},
		{`query($v: Float) { fFloat(v: $v) }`, math.Inf(1), `Expected type "Float", found "+Inf".`, []string{"[]"}},
		{`query($v: String = "a") { fString(v: $v) }`, nil, "", nil},
	} {
		var received interface{}
		var paths []string
		schema := coercionValueSchema(t, graphql.CoercionConfig{Mode: graphql.CoercionSpec, OnDifference: func(_ context.Context, d graphql.CoercionDifference) {
			if d.Kind == graphql.CoercionValueRejected {
				paths = append(paths, fmt.Sprint(d.Argument))
			}
		}}, &received)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: tc.query, VariableValues: map[string]interface{}{"v": tc.value}})
		if tc.want == "" && len(result.Errors) != 0 || tc.want != "" && (len(result.Errors) != 1 || !strings.HasSuffix(result.Errors[0].Message, "\n"+tc.want)) {
			t.Errorf("%s with %v: errors %v, want %q", tc.query, tc.value, result.Errors, tc.want)
		}
		if !reflect.DeepEqual(paths, tc.paths) {
			t.Errorf("%s with %v: differences at %q, want %q", tc.query, tc.value, paths, tc.paths)
		}
	}
}

// A request that the legacy rules reject too has no difference to tell, and at
// most 50 values of a variable are told.
func TestCoercion_VariableDifferences(t *testing.T) {
	many := make([]interface{}, 60)
	for i := range many {
		many[i] = "1"
	}
	for _, tc := range []struct {
		name      string
		query     string
		variables map[string]interface{}
		want      int
		report    int // errors in report mode
	}{
		{"an invalid value in the same variable", `query($v: [Int]) { fInt(list: $v) }`, map[string]interface{}{"v": []interface{}{"1", "x"}}, 0, 1},
		{"an invalid value in another variable", `query($v: Int, $w: Int) { a: fInt(v: $v) b: fInt(v: $w) }`, map[string]interface{}{"v": "1", "w": "x"}, 0, 1},
		{"an invalid value after many", `query($v: [Int]) { fInt(list: $v) }`, map[string]interface{}{"v": append(slices.Clone(many), "x")}, 0, 1},
		{"an invalid value after a null directive variable", `query($v: Boolean = true, $w: Int) { fInt(v: $w) @include(if: $v) }`, map[string]interface{}{"v": nil, "w": "x"}, 0, 1},
		{"values in two variables", `query($v: Int, $w: Int) { a: fInt(v: $v) b: fInt(v: $w) }`, map[string]interface{}{"v": "1", "w": "2"}, 2, 0},
		{"a value and a null directive variable", `query($v: Int, $w: Boolean = true) { fInt(v: $v) @include(if: $w) }`, map[string]interface{}{"v": "1", "w": nil}, 2, 0},
		{"two null directive variables", `query($v: Boolean = true, $w: Boolean = true) { a: fInt @include(if: $v) b: fInt @include(if: $w) }`, map[string]interface{}{"v": nil, "w": nil}, 2, 0},
		{"a null below a directive with a rejected value", `query($v: Boolean!, $w: Boolean = true) { fInt ... @skip(if: $v) { b: fInt @include(if: $w) } }`, map[string]interface{}{"v": 1, "w": nil}, 1, 0},
		{"many values", `query($v: [Int]) { fInt(list: $v) }`, map[string]interface{}{"v": many}, 50, 0},
	} {
		for _, mode := range []graphql.CoercionMode{graphql.CoercionReport, graphql.CoercionSpec} {
			var received interface{}
			told := 0
			schema := coercionValueSchema(t, graphql.CoercionConfig{Mode: mode, OnDifference: func(context.Context, graphql.CoercionDifference) { told++ }}, &received)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tc.query, VariableValues: tc.variables})
			errors := tc.report
			if mode == graphql.CoercionSpec {
				errors = 1
			}
			want := tc.want
			if len(result.Errors) != errors || told != want {
				t.Errorf("%s, mode %d: %d errors and %d differences, want %d and %d", tc.name, mode, len(result.Errors), told, errors, want)
			}
		}
	}
}

// A null variable of a @skip or @include directive that the request reaches
// is a request error in spec mode, where the others use the default of the
// variable.
func TestCoercion_NullDirectiveVariable(t *testing.T) {
	const reached = `query A($v: Boolean = true) { ...F fInt } fragment F on Query { fString @include(if: $v) }`
	const other = `query A($v: Boolean) { fBoolean(v: $v) } query B($v: Boolean = true) { ...F } fragment F on Query { fString @include(if: $v) }`
	for _, tc := range []struct {
		name, query string
		variables   map[string]interface{}
		rejected    bool
	}{
		{"null", reached, map[string]interface{}{"v": nil}, true},
		{"skip", `query A($v: Boolean = true) { fInt @skip(if: $v) }`, map[string]interface{}{"v": nil}, true},
		{"not sent", reached, nil, false},
		{"set", reached, map[string]interface{}{"v": false}, false},
		{"in a fragment of another operation", other, map[string]interface{}{"v": nil}, false},
		{"in another spread of a fragment", `query A($v: Boolean = true) { ...F ... { ...F @include(if: $v) } } fragment F on Query { fInt }`, map[string]interface{}{"v": nil}, true},
		{"in the first spread of a fragment", `query A($v: Boolean = true) { ...F @include(if: $v) ...F fInt } fragment F on Query { fInt }`, map[string]interface{}{"v": nil}, true},
		{"in a fragment of two fields", `query A($v: Boolean = true) { __schema { queryType { ...T } types { ...T } } } fragment T on __Type { name @include(if: $v) }`, map[string]interface{}{"v": nil}, true},
		{"in an inline fragment", `query A($v: Boolean = true) { fInt ... { fString @include(if: $v) } }`, map[string]interface{}{"v": nil}, true},
		{"below a skipped fragment", `query A($v: Boolean = true) { fInt ... @skip(if: true) { fString @include(if: $v) } }`, map[string]interface{}{"v": nil}, false},
		{"below a skipped fragment spread", `query A($v: Boolean = true, $w: Boolean!) { fInt ...F @include(if: $w) } fragment F on Query { fString @include(if: $v) }`, map[string]interface{}{"v": nil, "w": false}, false},
		{"below a field", `query A($v: Boolean = true) { __schema { types @include(if: $v) { name } } }`, map[string]interface{}{"v": nil}, true},
		{"below a skipped field", `query A($v: Boolean = true) { fInt __schema @skip(if: true) { types @include(if: $v) { name } } }`, map[string]interface{}{"v": nil}, false},
		{"after a skip", `query A($v: Boolean = true) { fInt fString @include(if: $v) @skip(if: true) }`, map[string]interface{}{"v": nil}, false},
		{"in a fragment spread again", `query A($v: Boolean = true) { fInt ...F @skip(if: true) ...F } fragment F on Query { fString @include(if: $v) }`, map[string]interface{}{"v": nil}, true},
	} {
		for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport, graphql.CoercionSpec} {
			var received interface{}
			var differences []graphql.CoercionDifference
			schema := coercionValueSchema(t, graphql.CoercionConfig{Mode: mode, OnDifference: func(_ context.Context, d graphql.CoercionDifference) {
				if d.Variable != "" {
					differences = append(differences, d)
				}
			}}, &received)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tc.query, OperationName: "A", VariableValues: tc.variables})
			if tc.rejected && mode == graphql.CoercionSpec {
				want := `Expected variable "$v" provided to non-null type "Boolean!" not to be null.`
				if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, want) || result.Data != nil || result.Errors[0].Kind() != gqlerrors.KindVariables {
					t.Errorf("%s, mode %d: data %v, errors %v; want %s", tc.name, mode, result.Data, result.Errors, want)
				}
			} else if len(result.Errors) != 0 {
				t.Errorf("%s, mode %d: %v", tc.name, mode, result.Errors)
			}
			var want []graphql.CoercionDifference
			if tc.rejected && mode != graphql.CoercionLegacy {
				want = []graphql.CoercionDifference{{Kind: graphql.CoercionNullRejected, Variable: "v", LegacyValue: true}}
			}
			if !reflect.DeepEqual(differences, want) {
				t.Errorf("%s, mode %d: differences %+v, want %+v", tc.name, mode, differences, want)
			}
		}
	}
}

// Subscribe checks the variables too, before it calls the field's Subscribe,
// and so does the plan of a normalizing cache, whose literals become
// variables.
func TestCoercion_VariableValuesOnEveryPath(t *testing.T) {
	var received interface{}
	base := coercionValueSchema(t, graphql.CoercionConfig{}, &received)
	subscribed := false
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: base.QueryType(),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"s": {
			Type: graphql.Int,
			Args: graphql.FieldConfigArgument{"v": {Type: graphql.Int}},
			Subscribe: func(graphql.ResolveParams) (interface{}, error) {
				subscribed = true
				return nil, errors.New("subscribed")
			},
		}}}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		t.Fatal(err)
	}
	results := 0
	for result := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription($v: Int) { s(v: $v) }`, VariableValues: map[string]interface{}{"v": "3"}}) {
		results++
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, `Expected type "Int", found "3".`) {
			t.Errorf("Subscribe: errors %v", result.Errors)
		}
	}
	if results != 1 || subscribed {
		t.Errorf("Subscribe: %d results, subscribed %t; want one, without a call of Subscribe", results, subscribed)
	}

	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for query, want := range map[string]interface{}{
		`{ fInt(v: 3) }`: 3, `{ fFloat(v: 3) }`: 3.0, `{ fFloat(v: 3.5) }`: 3.5, `{ fString(v: "a") }`: "a",
		`{ fBoolean(v: true) }`: true, `{ fID(v: 3) }`: "3", `{ fID(v: "a") }`: "a",
	} {
		received = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, PlanCache: cache})
		if len(result.Errors) != 0 || received != want {
			t.Errorf("%s: errors %v, resolver got %v (%T), want %v", query, result.Errors, received, received, want)
		}
	}
	cache = graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for range 2 {
		received = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `query($v: Int) { fInt(v: $v) }`, VariableValues: map[string]interface{}{"v": "3"}, PlanCache: cache})
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, `Expected type "Int", found "3".`) || received != nil {
			t.Errorf("a cached plan: errors %v, resolver got %v", result.Errors, received)
		}
	}
	if hits, misses := cache.HitsMisses(); hits != 1 || misses != 1 {
		t.Errorf("hits = %d, misses = %d, want 1 and 1", hits, misses)
	}
}

// A scalar of the application parses the value of a variable as often in the
// check of spec mode as without one, and one that panics on a later variable
// does not replace the error.
func TestCoercion_VariableCheckRunsScalarsOnce(t *testing.T) {
	parsed := 0
	custom := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Custom",
		Serialize: func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} {
			parsed++
			if v == "panic" {
				panic("cannot parse")
			}
			return v
		},
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
		"c": {Type: custom}, "n": {Type: graphql.Int},
	}})
	told := 0
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"f": {
			Type: graphql.Int, Args: graphql.FieldConfigArgument{"in": {Type: input}, "c": {Type: custom}},
		}}}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec, OnDifference: func(context.Context, graphql.CoercionDifference) { told++ }},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		c            interface{}
		parsed, told int
	}{{"x", 3, 1}, {"panic", 2, 0}} {
		parsed, told = 0, 0
		result := graphql.Do(graphql.Params{
			Schema:        schema,
			RequestString: `query($in: In, $c: Custom) { f(in: $in, c: $c) }`,
			VariableValues: map[string]interface{}{
				"in": map[string]interface{}{"c": "x", "n": "3"}, "c": tc.c,
			},
		})
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, `In field "n": Expected type "Int", found "3".`) {
			t.Errorf("%v: errors %v", tc.c, result.Errors)
		}
		if parsed != tc.parsed || told != tc.told {
			t.Errorf("%v: parsed %d times and %d differences, want %d and %d", tc.c, parsed, told, tc.parsed, tc.told)
		}
	}
}

// Only the argument that a directive evaluates counts, in a document that was
// not validated.
func TestCoercion_NullVariableInOtherDirectiveArguments(t *testing.T) {
	var received interface{}
	schema := coercionValueSchema(t, graphql.CoercionConfig{Mode: graphql.CoercionSpec}, &received)
	document, err := parser.Parse(parser.ParseParams{Source: `query($v: Int) { fInt @include(if: true, extra: $v) }`})
	if err != nil {
		t.Fatal(err)
	}
	// A definition without a name is ignored.
	operation := document.Definitions[0].(*ast.OperationDefinition)
	operation.VariableDefinitions = append(operation.VariableDefinitions, ast.NewVariableDefinition(&ast.VariableDefinition{Variable: ast.NewVariable(nil)}))
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"v": nil}})
	if len(result.Errors) != 0 {
		t.Error(result.Errors)
	}
}

// Past the limit of errors, a scalar that panics in the same variable does not
// replace the errors of the check, with or without an OnDifference.
func TestCoercion_PanicPastTheLimitOfErrors(t *testing.T) {
	custom := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Custom",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(interface{}) interface{} { panic("cannot parse") },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
		"a": {Type: graphql.NewList(graphql.Int)}, "b": {Type: custom},
	}})
	for _, tc := range []struct {
		values int
		want   string
	}{{60, "Too many errors, error limit reached."}, {1, "cannot parse"}} {
		told := 0
		for name, onDifference := range map[string]func(context.Context, graphql.CoercionDifference){
			"with OnDifference": func(context.Context, graphql.CoercionDifference) { told++ }, "without": nil,
		} {
			schema, err := graphql.NewSchema(graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"f": {
					Type: graphql.Int, Args: graphql.FieldConfigArgument{"in": {Type: input}},
				}}}),
				Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec, OnDifference: onDifference},
			})
			if err != nil {
				t.Fatal(err)
			}
			list := make([]interface{}, tc.values)
			for i := range list {
				list[i] = "1"
			}
			result := graphql.Do(graphql.Params{
				Schema: schema, RequestString: `query($in: In) { f(in: $in) }`,
				VariableValues: map[string]interface{}{"in": map[string]interface{}{"a": list, "b": 1}},
			})
			if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, tc.want) || told != 0 {
				t.Errorf("%d values, %s: %d differences, errors %v; want %q", tc.values, name, told, result.Errors, tc.want)
			}
		}
	}
}

// A condition that cannot be read, in a document built by hand, does not fail
// a request whose execution does not reach it.
func TestCoercion_UnreadableDirectiveCondition(t *testing.T) {
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"name": {Type: graphql.String}}})
	for _, mode := range []graphql.CoercionMode{graphql.CoercionReport, graphql.CoercionSpec} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"item": {
				Type:    graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"name": {Type: graphql.String}}, ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return item }}),
				Args:    graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, nil },
			}}}),
			Coercion: graphql.CoercionConfig{Mode: mode, OnDifference: func(context.Context, graphql.CoercionDifference) {}},
		})
		if err != nil {
			t.Fatal(err)
		}
		for name, condition := range map[string]ast.Value{
			"variable without a name": ast.NewVariable(nil), "nil boolean": (*ast.BooleanValue)(nil),
		} {
			document, err := parser.Parse(parser.ParseParams{Source: `query($n: Int) { item(n: $n) { name @include(if: true) } }`})
			if err != nil {
				t.Fatal(err)
			}
			field := document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
			field.SelectionSet.Selections[0].(*ast.Field).Directives[0].Arguments[0].Value = condition
			result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"n": nil}})
			if len(result.Errors) != 0 {
				t.Errorf("mode %d, %s: %v", mode, name, result.Errors)
			}
		}
	}
}

// Subscribe checks the variables without a plan, and calls no resolver below
// the field for a stream that ends without an event.
func TestCoercion_UnreadableNodesInSubscribe(t *testing.T) {
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport, graphql.CoercionSpec} {
		subscribed := 0
		item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"name": {Type: graphql.String}}})
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"item": {Type: item}}}),
			Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"item": {
				Type: item,
				Args: graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					subscribed++
					events := make(chan interface{})
					close(events)
					return events, nil
				},
			}}}),
			Coercion: graphql.CoercionConfig{Mode: mode, OnDifference: func(context.Context, graphql.CoercionDifference) {}},
		})
		if err != nil {
			t.Fatal(err)
		}
		for name, breakNode := range map[string]func(*ast.SelectionSet){
			"nil variable": func(s *ast.SelectionSet) {
				s.Selections[0].(*ast.Field).Directives[0].Arguments[0].Value = (*ast.Variable)(nil)
			},
			"nil field":           func(s *ast.SelectionSet) { s.Selections[0] = (*ast.Field)(nil) },
			"nil inline fragment": func(s *ast.SelectionSet) { s.Selections[0] = (*ast.InlineFragment)(nil) },
			"nil spread":          func(s *ast.SelectionSet) { s.Selections[0] = (*ast.FragmentSpread)(nil) },
		} {
			document, err := parser.Parse(parser.ParseParams{Source: `subscription($n: Int) { item(n: $n) { name @include(if: true) } }`})
			if err != nil {
				t.Fatal(err)
			}
			subscribed = 0
			breakNode(document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field).SelectionSet)
			for result := range graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"n": nil}}) {
				t.Errorf("mode %d, %s: %v", mode, name, result.Errors)
			}
			if subscribed != 1 {
				t.Errorf("mode %d, %s: Subscribe ran %d times, want 1", mode, name, subscribed)
			}
		}
	}
}

// A selection that cannot be read does not hide the null variables of the
// directives before and after it.
func TestCoercion_NullDirectiveVariableNextToAnUnreadableNode(t *testing.T) {
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"name": {Type: graphql.String}}})
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Node", Fields: graphql.Fields{"name": {Type: graphql.String}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return item },
	})
	for _, query := range []string{
		`query($n: Boolean) { other @include(if: $n) item { name @include(if: true) } }`,
		`query($n: Boolean) { item { name @include(if: true) } other @include(if: $n) }`,
		`query($n: Boolean) { item { name @include(if: true) other: name @include(if: $n) } }`,
		`query($n: Boolean) { item { other: name @include(if: $n) name @include(if: true) } }`,
	} {
		told := 0
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"other": {Type: graphql.String}, "item": {Type: node}}}),
			Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec, OnDifference: func(context.Context, graphql.CoercionDifference) { told++ }},
		})
		if err != nil {
			t.Fatal(err)
		}
		document, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		for _, selection := range document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections {
			field := selection.(*ast.Field)
			if field.SelectionSet == nil {
				continue
			}
			for _, selection := range field.SelectionSet.Selections {
				if nested := selection.(*ast.Field); nested.Alias == nil {
					nested.Directives[0].Arguments[0].Value = (*ast.BooleanValue)(nil)
				}
			}
		}
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"n": nil}})
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, `Expected variable "$n"`) || told != 1 {
			t.Errorf("%s: %d differences, errors %v", query, told, result.Errors)
		}
	}
}
