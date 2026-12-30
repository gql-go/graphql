package integration_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/testutil"
)

// argumentCostSchema has a field f with arguments below an object, a list and
// an interface.
func argumentCostSchema(t *testing.T, coercion graphql.CoercionConfig) graphql.Schema {
	t.Helper()
	f := &graphql.Field{
		Type: graphql.Int,
		Args: graphql.FieldConfigArgument{
			"v": {Type: graphql.NewList(graphql.Int)},
			"w": {Type: graphql.Int},
			"in": {Type: graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
				"a": {Type: graphql.Int},
			}})},
		},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) { return 1, nil },
	}
	var item *graphql.Object
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{"f": {Type: graphql.Int, Args: f.Args}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return item },
	})
	item = graphql.NewObject(graphql.ObjectConfig{Name: "Item", Interfaces: []*graphql.Interface{node}, Fields: graphql.Fields{"f": f}})
	value := func(graphql.ResolveParams) (interface{}, error) { return struct{}{}, nil }
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Coercion: coercion,
		Types:    []graphql.Type{item},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"one":  {Type: item, Resolve: value},
			"node": {Type: node, Resolve: value},
			"items": {
				Type: graphql.NewList(item),
				Args: graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return make([]struct{}, p.Args["n"].(int)), nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// TestArgumentCostIsLinear runs a field with a list of n integers in its
// arguments n times, for the items of a list and for the places that spread a
// fragment, and requires the cost to grow linearly with n.
func TestArgumentCostIsLinear(t *testing.T) {
	modes := []struct {
		name     string
		coercion graphql.CoercionConfig
	}{
		{"legacy", graphql.CoercionConfig{}},
		{"spec", graphql.CoercionConfig{Mode: graphql.CoercionSpec}},
		{"report", graphql.CoercionConfig{
			Mode:         graphql.CoercionReport,
			OnDifference: func(context.Context, graphql.CoercionDifference) {},
		}},
	}
	spreads := func(field string) func(n int) string {
		return func(n int) string {
			return repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: %s { ...F }", i, field) })
		}
	}
	places := []struct {
		name string
		body func(n int) string
	}{
		{"list items", func(n int) string { return fmt.Sprintf("items(n: %d) { ...F }", n) }},
		{"spreads", spreads("one")},
		{"spreads in an abstract field", spreads("node")},
	}
	arguments := []struct{ name, format string }{
		{"literals", "v: [%s 1], w: 1"},
		{"a variable", "v: [%s 1], w: $x"},
		{"a variable in the list", "v: [%s $x]"},
	}
	for _, mode := range modes {
		schema := argumentCostSchema(t, mode.coercion)
		for _, place := range places {
			for _, args := range arguments {
				t.Run(mode.name+"/"+place.name+"/"+args.name, func(t *testing.T) {
					testutil.ExpectLinearCost(t, 200, func(n int) func() {
						written := fmt.Sprintf(args.format, strings.Repeat("1, ", n))
						operation, variables := "query", map[string]interface{}(nil)
						if strings.Contains(written, "$x") {
							operation, variables = "query($x: Int)", map[string]interface{}{"x": 1}
						}
						document := fmt.Sprintf("%s { %s } fragment F on Item { f(%s) }", operation, place.body(n), written)
						return func() {
							result := graphql.Do(graphql.Params{Schema: schema, RequestString: document, VariableValues: variables})
							if len(result.Errors) != 0 || countLeaves(result.Data) != n {
								t.Fatalf("size %d: %d values: %v", n, countLeaves(result.Data), result.Errors)
							}
						}
					})
				})
			}
		}
	}
}

// Execute also runs documents that were not validated, whose fields may have
// arguments that are not defined or are repeated.
func TestArgumentCostWithoutValidationIsLinear(t *testing.T) {
	one := func(graphql.ResolveParams) (interface{}, error) { return 1, nil }
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"leaf": {Type: graphql.Int, Resolve: one},
		"f":    {Type: graphql.Int, Args: graphql.FieldConfigArgument{"w": {Type: graphql.Int}, "l": {Type: graphql.NewList(graphql.Int)}}, Resolve: one},
	}})
	shapes := []struct {
		name  string
		n     int
		field func(n int) string
	}{
		// Only searched for variables, so it takes more to show in the time.
		{"undefined argument", 5000, func(n int) string { return "leaf(x: [" + strings.Repeat("1, ", n) + "1])" }},
		{"repeated argument", 1000, func(n int) string { return "f(" + strings.Repeat("w: 1, ", n) + "w: 1)" }},
		{"repeated list argument", 1000, func(n int) string {
			return "f(" + strings.Repeat("l: 1, ", n) + "l: [" + strings.Repeat("1, ", n) + "1])"
		}},
		{"repeated argument with a variable", 1000, func(n int) string { return "f(" + strings.Repeat("w: 1, ", n) + "w: $x)" }},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"one": {Type: item, Resolve: one},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, shape := range shapes {
			t.Run(fmt.Sprintf("%d/%s", mode, shape.name), func(t *testing.T) {
				testutil.ExpectLinearCost(t, shape.n, func(n int) func() {
					document := testutil.TestParse(t, "query($x: Int) { "+
						repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: one { ...F }", i) })+
						"} fragment F on Item { "+shape.field(n)+" }")
					params := graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"x": 1}}
					return func() {
						if result := graphql.Execute(params); len(result.Errors) != 0 || countLeaves(result.Data) != n {
							t.Fatalf("size %d: %d values: %v", n, countLeaves(result.Data), result.Errors)
						}
					}
				})
			})
		}
	}
}

// A long literal of a scalar next to a variable is parsed once for the
// request, however many items the field runs for.
func TestLongLiteralsAreCoercedOnce(t *testing.T) {
	parsed := 0
	text := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Text",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} {
			parsed++
			return v.GetValue()
		},
	})
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"f": {
		Type:    graphql.Int,
		Args:    graphql.FieldConfigArgument{"text": {Type: text}, "w": {Type: graphql.Int}},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) { return len(p.Args["text"].(string)), nil },
	}}})
	// The spec mode coerces the arguments with the legacy rules too.
	for mode, want := range map[graphql.CoercionMode]int{graphql.CoercionLegacy: 1, graphql.CoercionSpec: 2} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]struct{}, 50), nil }},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		document := testutil.TestParse(t, `query($x: Int) { items { f(text: "`+strings.Repeat("a", 65)+`", w: $x) } }`)
		parsed = 0
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"x": 1}})
		if len(result.Errors) != 0 || countLeaves(result.Data) != 50 {
			t.Fatalf("mode %d: %d values: %v", mode, countLeaves(result.Data), result.Errors)
		}
		if parsed != want {
			t.Errorf("mode %d: parsed the literal %d times, want %d", mode, parsed, want)
		}
	}
}

// The arguments of a field below nested abstract fields are planned once,
// whatever the number of paths of concrete types that lead to it.
func TestArgumentsBelowAbstractFieldsArePlannedOnce(t *testing.T) {
	parsed := 0
	number := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Number",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} {
			parsed++
			return v.GetValue()
		},
	})
	types := map[string]*graphql.Object{}
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return types[p.Value.(string)] },
	})
	kids := &graphql.Field{
		Type:    graphql.NewList(node),
		Resolve: func(graphql.ResolveParams) (interface{}, error) { return []string{"A", "B"}, nil },
	}
	f := &graphql.Field{
		Type:    graphql.Int,
		Args:    graphql.FieldConfigArgument{"v": {Type: graphql.NewList(number)}},
		Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
	}
	node.AddFieldConfig("kids", kids)
	node.AddFieldConfig("f", f)
	for _, name := range []string{"A", "B"} {
		types[name] = graphql.NewObject(graphql.ObjectConfig{Name: name, Interfaces: []*graphql.Interface{node}, Fields: graphql.Fields{"kids": kids, "f": f}})
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Types: []graphql.Type{types["A"], types["B"]},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"kids": kids}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(depth int) int {
		parsed = 0
		document := testutil.TestParse(t, "{ "+strings.Repeat("kids { ", depth)+"f(v: [1, 2, 3])"+strings.Repeat(" }", depth)+" }")
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
		if len(result.Errors) != 0 || countLeaves(result.Data) != 1<<depth {
			t.Fatalf("depth %d: %d values: %v", depth, countLeaves(result.Data), result.Errors)
		}
		return parsed
	}
	// A and B define f apart, and each definition coerces the literals once
	// for the plan and once for the request.
	for _, depth := range []int{2, 6} {
		if got := run(depth); got != 12 {
			t.Errorf("depth %d: parsed %d literals, want 12", depth, got)
		}
	}
}

// Comparing the two modes for OnDifference walks the value of a variable once
// for the request, however many calls and fields use it.
func TestVariableDifferencesCostIsLinear(t *testing.T) {
	uses := []struct {
		name     string
		document func(n int) string
	}{
		{"list items", func(n int) string { return fmt.Sprintf("query($v: [Int]) { items(n: %d) { f(v: $v) } }", n) }},
		{"aliases", func(n int) string {
			return "query($v: [Int]) { one { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: f(v: $v)", i) }) + "} }"
		}},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionReport, graphql.CoercionSpec} {
		schema := argumentCostSchema(t, graphql.CoercionConfig{Mode: mode, OnDifference: func(context.Context, graphql.CoercionDifference) {
			t.Error("a difference was reported")
		}})
		for _, use := range uses {
			t.Run(fmt.Sprintf("%d/%s", mode, use.name), func(t *testing.T) {
				testutil.ExpectLinearCost(t, 1000, func(n int) func() {
					params := graphql.Params{Schema: schema, RequestString: use.document(n), VariableValues: map[string]interface{}{"v": intList(n)}}
					return func() {
						if result := graphql.Do(params); len(result.Errors) != 0 || countLeaves(result.Data) != n {
							t.Fatalf("size %d: %d values: %v", n, countLeaves(result.Data), result.Errors)
						}
					}
				})
			})
		}
	}
}

// Every use of a variable reports its differences, with a path of its own.
func TestVariableDifferencesAreReportedForEachUse(t *testing.T) {
	var got []string
	schema := argumentCostSchema(t, graphql.CoercionConfig{Mode: graphql.CoercionReport, OnDifference: func(_ context.Context, d graphql.CoercionDifference) {
		got = append(got, fmt.Sprint(d.Path, d.Argument, d.Kind))
		d.Argument[0] = "changed"
	}})
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query($in: In) { items(n: 2) { f(in: $in) g: f(v: [1], w: null) } }`,
		VariableValues: map[string]interface{}{"in": map[string]interface{}{"a": nil}},
	})
	if len(result.Errors) != 0 {
		t.Fatal(result.Errors)
	}
	want := []string{
		"[items 0 f] [in a] null dropped", "[items 0 g] [w] null dropped",
		"[items 1 f] [in a] null dropped", "[items 1 g] [w] null dropped",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A resolver that adds a field to the value of a variable does not have it
// reported, or the value compared again, for the calls after it.
func TestVariableDifferencesIgnoreWhatResolversAdd(t *testing.T) {
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"f": {
		Type: graphql.Int,
		Args: graphql.FieldConfigArgument{"in": {Type: graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
			"a": {Type: graphql.Int},
		}})}},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			p.Args["in"].(map[string]interface{})["added"] = true
			return 1, nil
		},
	}}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec, OnDifference: func(_ context.Context, d graphql.CoercionDifference) {
			t.Errorf("reported %v at %v", d.Argument, d.Path)
		}},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]struct{}, 3), nil }},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query($in: In) { items { f(in: $in) } }`,
		VariableValues: map[string]interface{}{"in": map[string]interface{}{"a": 1}},
	})
	if len(result.Errors) != 0 || countLeaves(result.Data) != 3 {
		t.Errorf("got %v, %v", result.Data, result.Errors)
	}
}

// Each call of a field receives a map of arguments of its own.
func TestCallsDoNotShareTheMapOfArguments(t *testing.T) {
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport, graphql.CoercionSpec} {
		item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"f": {
			Type: graphql.Int,
			Args: graphql.FieldConfigArgument{"v": {Type: graphql.NewList(graphql.Int)}, "w": {Type: graphql.Int}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				defer delete(p.Args, "v")
				return len(p.Args), nil
			},
		}}})
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]struct{}, 2), nil }},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  `query($x: Int) { items { literals: f(v: [1], w: 1) variable: f(v: [1], w: $x) } }`,
			VariableValues: map[string]interface{}{"x": 1},
		})
		item0 := map[string]interface{}{"literals": 2, "variable": 2}
		want := map[string]interface{}{"items": []interface{}{item0, item0}}
		if len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
			t.Errorf("mode %d: got %v, %v; want %v", mode, result.Data, result.Errors, want)
		}
	}
}

// A scalar whose ParseLiteral panics fails every call of the field, without
// parsing the literals before it again for each one.
func TestArgumentsThatPanicAreCoercedOnce(t *testing.T) {
	const items = 50
	parsed := 0
	picky := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Picky",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} {
			parsed++
			if v.GetValue() == "bad" {
				panic("a bad value")
			}
			return v.GetValue()
		},
	})
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"items": {
					Type: graphql.NewList(graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
						"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"v": {Type: graphql.NewList(picky)}}},
					}})),
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]struct{}, items), nil },
				},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		document := testutil.TestParse(t, `{ items { f(v: ["a", "b", "bad"]) } }`)
		parsed = 0
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
		if len(result.Errors) != items {
			t.Fatalf("mode %d: %d errors, want %d", mode, len(result.Errors), items)
		}
		for _, err := range result.Errors {
			if err.Message != "a bad value" {
				t.Fatalf("mode %d: message %q", mode, err.Message)
			}
		}
		// Once for the plan and once for the request.
		if parsed != 6 {
			t.Errorf("mode %d: parsed %d literals, want 6", mode, parsed)
		}
	}
}

// Checking a variable for the values that spec mode rejects walks it once,
// however deep those values are and however many uses it has.
func TestVariableCheckCostIsLinear(t *testing.T) {
	var tree *graphql.InputObject
	tree = graphql.NewInputObject(graphql.InputObjectConfig{Name: "Tree", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{"child": {Type: tree}, "values": {Type: graphql.NewList(graphql.Int)}}
	})})
	shapes := map[string]func(n int) interface{}{
		"a list": func(n int) interface{} {
			return map[string]interface{}{"values": rejectedList(n)}
		},
		"a deep list": func(n int) interface{} {
			value := map[string]interface{}{"values": rejectedList(n)}
			for range n {
				value = map[string]interface{}{"child": value}
			}
			return value
		},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionReport, graphql.CoercionSpec} {
		told := 0
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"f": {
				Type:    graphql.Int,
				Args:    graphql.FieldConfigArgument{"t": {Type: tree}},
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
			}}}),
			Coercion: graphql.CoercionConfig{Mode: mode, OnDifference: func(context.Context, graphql.CoercionDifference) { told++ }},
		})
		if err != nil {
			t.Fatal(err)
		}
		for name, shape := range shapes {
			t.Run(fmt.Sprintf("%d/%s", mode, name), func(t *testing.T) {
				testutil.ExpectLinearCost(t, 500, func(n int) func() {
					// As many uses of the variable as values in it.
					uses := repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: f(t: $t)", i) })
					params := graphql.Params{Schema: schema, RequestString: `query($t: Tree) { ` + uses + ` }`, VariableValues: map[string]interface{}{"t": shape(n)}}
					return func() {
						told = 0
						if graphql.Do(params); told != 50 {
							t.Fatalf("size %d: %d differences, want 50", n, told)
						}
					}
				})
			})
		}
	}
}

// rejectedList returns n strings that legacy mode converts to an Int.
func rejectedList(n int) []interface{} {
	list := make([]interface{}, n)
	for i := range list {
		list[i] = "1"
	}
	return list
}

// Null variables are looked up among those of the directives, both as many as
// the client writes.
func TestNullVariablesCostIsLinear(t *testing.T) {
	for _, mode := range []graphql.CoercionMode{graphql.CoercionReport, graphql.CoercionSpec} {
		schema := argumentCostSchema(t, graphql.CoercionConfig{Mode: mode, OnDifference: func(context.Context, graphql.CoercionDifference) {}})
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			testutil.ExpectLinearCost(t, 500, func(n int) func() {
				document := "query(" + repeatParts(n, func(i int) string { return fmt.Sprintf("$n%d: Int, $d%d: Boolean = true", i, i) }) +
					") { one { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: f(w: $n%d) @include(if: $d%d)", i, i, i) }) + "} }"
				variables := map[string]interface{}{}
				for i := range n {
					variables[fmt.Sprintf("n%d", i)] = nil
				}
				params := graphql.Params{Schema: schema, RequestString: document, VariableValues: variables}
				return func() {
					if result := graphql.Do(params); len(result.Errors) != 0 || countLeaves(result.Data) != n {
						t.Fatalf("size %d: %d values: %v", n, countLeaves(result.Data), result.Errors)
					}
				}
			})
		})
	}
}

// TestNormalizedArgumentsCostIsLinear normalizes a field with n arguments that
// the request gives, for a hit of the cache.
func TestNormalizedArgumentsCostIsLinear(t *testing.T) {
	testutil.ExpectLinearCost(t, 4000, func(n int) func() {
		args := graphql.FieldConfigArgument{}
		var query strings.Builder
		query.WriteString("{ f(")
		for i := range n {
			name := fmt.Sprintf("argument%d", i)
			args[name] = &graphql.ArgumentConfig{Type: graphql.Int}
			fmt.Fprintf(&query, "%s: 1 ", name)
		}
		query.WriteString(") }")
		schema := mustSchema(t, graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query", Fields: graphql.Fields{"f": {Type: graphql.Int, Args: args}},
		})})
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true, MaxQueryBytes: 1 << 20})
		if result := cache.Get(&schema, query.String(), ""); result.Plan == nil {
			t.Fatal(result.Errors)
		}
		return func() {
			before, _ := cache.HitsMisses()
			if result := cache.Get(&schema, query.String(), ""); len(result.SynthArgs) != n {
				t.Fatalf("got %d values, want %d", len(result.SynthArgs), n)
			}
			if after, _ := cache.HitsMisses(); after != before+1 {
				t.Fatal("the request was not a hit")
			}
		}
	})
}
