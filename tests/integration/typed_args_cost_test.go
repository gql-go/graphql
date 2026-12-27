package integration_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/testutil"
)

type decodedFilter struct {
	IDs  []int
	Tags []*string
	Name graphql.Optional[string]
}

type decodedArgs struct {
	Filter *decodedFilter
	IDs    []int
}

// typedArgsSchema has the field given as f, below one object and a list of n.
func typedArgsSchema(t *testing.T, coercion graphql.CoercionMode, field graphql.Field) graphql.Schema {
	t.Helper()
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"ids":  {Type: graphql.NewList(graphql.NewNonNull(graphql.Int))},
		"tags": {Type: graphql.NewList(graphql.String)},
		"name": {Type: graphql.String},
	}})
	field.Type = graphql.Int
	field.Args = graphql.FieldConfigArgument{"filter": {Type: filter}, "ids": {Type: graphql.NewList(graphql.NewNonNull(graphql.Int))}}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"f": &field}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Coercion: graphql.CoercionConfig{Mode: coercion},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"one": {Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) { return struct{}{}, nil }},
			"items": {
				Type:    graphql.NewList(item),
				Args:    graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return make([]struct{}, p.Args["n"].(int)), nil },
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// TestTypedArgumentCostIsLinear decodes a list of n integers in n calls and
// requires the cost to grow linearly with n.
func TestTypedArgumentCostIsLinear(t *testing.T) {
	decoders := map[string]func(p graphql.ResolveParams) (decodedArgs, error){
		"ArgsAs": graphql.ArgsAs[decodedArgs],
		"ArgsAsGiven": func(p graphql.ResolveParams) (decodedArgs, error) {
			args, _, err := graphql.ArgsAsGiven[decodedArgs](p)
			return args, err
		},
	}
	aliases := func(n int, args string) string {
		return "one { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: f(%s)", i, args) }) + "}"
	}
	shapes := []struct {
		name string
		body func(n int) string
	}{
		{"list items", func(n int) string {
			return fmt.Sprintf("items(n: %d) { f(ids: [%s1]) }", n, strings.Repeat("1, ", n-1))
		}},
		{"list items with an object", func(n int) string {
			return fmt.Sprintf("items(n: %d) { f(filter: {ids: [%s1]}) }", n, strings.Repeat("1, ", n-1))
		}},
		{"aliases with a variable", func(n int) string { return aliases(n, "ids: $ids") }},
		{"aliases with a variable in an object", func(n int) string { return aliases(n, "filter: {ids: $ids}") }},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		for name, decode := range decoders {
			schema := typedArgsSchema(t, mode, graphql.Field{Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				args, err := decode(p)
				if err != nil {
					return nil, err
				}
				if args.Filter != nil {
					return len(args.Filter.IDs), nil
				}
				return len(args.IDs), nil
			}})
			for _, shape := range shapes {
				t.Run(fmt.Sprintf("%d/%s/%s", mode, name, shape.name), func(t *testing.T) {
					testutil.ExpectLinearCost(t, 400, func(n int) func() {
						params := graphql.Params{
							Schema:         schema,
							RequestString:  "query($ids: [Int!]) { " + shape.body(n) + " }",
							VariableValues: map[string]interface{}{"ids": intList(n)},
						}
						if !strings.Contains(shape.body(1), "$ids") {
							params.RequestString = "{ " + shape.body(n) + " }"
						}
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
}

// The error of an argument that spec coercion rejects does not repeat the
// value, which would multiply its size by the number of calls.
func TestRejectedArgumentCostIsLinear(t *testing.T) {
	schema := typedArgsSchema(t, graphql.CoercionSpec, graphql.Field{})
	testutil.ExpectLinearCost(t, 2000, func(n int) func() {
		params := graphql.Params{
			Schema:         schema,
			RequestString:  fmt.Sprintf("query($x: Int = 1) { items(n: %d) { f(ids: [%s$x]) } }", n, strings.Repeat("1, ", n)),
			VariableValues: map[string]interface{}{"x": nil},
		}
		return func() {
			result := graphql.Do(params)
			if _, err := json.Marshal(result); err != nil || len(result.Errors) != n {
				t.Fatalf("size %d: %d errors, %v", n, len(result.Errors), err)
			}
		}
	})
}

// ArgumentState finds the default of a variable that is not sent without
// searching every definition.
func TestArgumentStateCostIsLinear(t *testing.T) {
	schema := typedArgsSchema(t, graphql.CoercionLegacy, graphql.Field{Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		if state := p.ArgumentState("ids"); state != graphql.ArgumentOmitted {
			return nil, fmt.Errorf("state %v", state)
		}
		return 1, nil
	}})
	for name, args := range map[string]func(n int) string{
		"arguments":     func(n int) string { return repeatParts(n, func(int) string { return "u: 1" }) },
		"object fields": func(n int) string { return "filter: {" + repeatParts(n, func(int) string { return "u: 1" }) + "}" },
	} {
		t.Run(name, func(t *testing.T) {
			schema := typedArgsSchema(t, graphql.CoercionLegacy, graphql.Field{Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if p.ArgumentState("ids") != graphql.ArgumentOmitted || p.ArgumentState("filter", "name") != graphql.ArgumentOmitted {
					return nil, fmt.Errorf("an argument is given")
				}
				return 1, nil
			}})
			testutil.ExpectLinearCost(t, 5000, func(n int) func() {
				document := testutil.TestParse(t, fmt.Sprintf("{ items(n: %d) { f(%s) } }", n, args(n)))
				return func() {
					if result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document}); len(result.Errors) != 0 {
						t.Fatal(result.Errors[0])
					}
				}
			})
		})
	}
	testutil.ExpectLinearCost(t, 3000, func(n int) func() {
		document := testutil.TestParse(t, "query("+repeatParts(n, func(i int) string { return fmt.Sprintf("$v%d: [Int!] ", i) })+") { one { "+
			repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: f(ids: $v%d)", i, i) })+"} }")
		return func() {
			if result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document}); len(result.Errors) != 0 {
				t.Fatal(result.Errors[0])
			}
		}
	})
}

type treeArgs struct {
	Tree *treeInput
}

type treeInput struct {
	Left, Right *treeInput
	IDs         []int8
	Name        graphql.Optional[string]
}

// treeSchema has a field f whose argument is an input object that holds two of
// its own.
func treeSchema(t *testing.T, resolve graphql.FieldResolveFn) graphql.Schema {
	t.Helper()
	var tree *graphql.InputObject
	tree = graphql.NewInputObject(graphql.InputObjectConfig{Name: "Tree", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{
			"left": {Type: tree}, "right": {Type: tree}, "ids": {Type: graphql.NewList(graphql.Int)}, "name": {Type: graphql.String},
		}
	})})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"tree": {Type: tree}}, Resolve: resolve},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// balancedTree returns a value of the type Tree with n nodes.
func balancedTree(n int) map[string]interface{} {
	node := map[string]interface{}{"name": "x"}
	if n > 1 {
		node["left"] = balancedTree(n / 2)
	}
	if n > 2 {
		node["right"] = balancedTree(n - 1 - n/2)
	}
	return node
}

// placedAt returns a literal of the type Tree with value at the end of the
// path of left and right that the bits of i give.
func placedAt(i, depth int, value string) string {
	for range depth {
		value = "{" + []string{"left", "right"}[i%2] + ": " + value + "}"
		i /= 2
	}
	return value
}

// Nested input objects are decoded once also when the fields given are
// collected, and so is a value that does not fit, wherever it is written.
func TestTypedArgumentTreeCostIsLinear(t *testing.T) {
	const depth = 14
	t.Run("given", func(t *testing.T) {
		schema := treeSchema(t, func(p graphql.ResolveParams) (interface{}, error) {
			args, given, err := graphql.ArgsAsGiven[treeArgs](p)
			if err == nil && (args.Tree == nil || !given.Has("Tree.Left.Name")) {
				err = fmt.Errorf("got %v", args)
			}
			return 1, err
		})
		testutil.ExpectLinearCost(t, 1000, func(n int) func() {
			params := graphql.Params{
				Schema:         schema,
				RequestString:  "query($tree: Tree) { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: f(tree: $tree)", i) }) + "}",
				VariableValues: map[string]interface{}{"tree": balancedTree(n)},
			}
			return func() {
				if result := graphql.Do(params); len(result.Errors) != 0 {
					t.Fatal(result.Errors[0])
				}
			}
		})
	})
	t.Run("rejected", func(t *testing.T) {
		schema := treeSchema(t, func(p graphql.ResolveParams) (interface{}, error) {
			_, err := graphql.ArgsAs[treeArgs](p)
			return 1, err
		})
		testutil.ExpectLinearCost(t, 1000, func(n int) func() {
			params := graphql.Params{
				Schema: schema,
				RequestString: "query($ids: [Int]) { " + repeatParts(n, func(i int) string {
					return fmt.Sprintf("a%d: f(tree: %s)", i, placedAt(i, depth, "{ids: $ids}"))
				}) + "}",
				VariableValues: map[string]interface{}{"ids": append(intList(100)[:100:100], append(repeatedOnes(n), 1000)...)},
			}
			return func() {
				if result := graphql.Do(params); len(result.Errors) != n {
					t.Fatalf("size %d: %d errors", n, len(result.Errors))
				}
			}
		})
	})
}

func repeatedOnes(n int) []interface{} {
	list := make([]interface{}, n)
	for i := range list {
		list[i] = 1
	}
	return list
}

// The fields given are those of each call, also for a value that several
// share.
func TestTypedArgumentTreeOfEachCall(t *testing.T) {
	var paths, leaves [][]string
	schema := treeSchema(t, func(p graphql.ResolveParams) (interface{}, error) {
		_, given, err := graphql.ArgsAsGiven[treeArgs](p)
		paths, leaves = append(paths, given.Paths()), append(leaves, given.Leaves())
		if err == nil && (given.Has("Tree.Lef") || !given.Has("Tree.Left") || !reflect.DeepEqual(given.Names(), []string{"Tree"})) {
			err = fmt.Errorf("names %v", given.Names())
		}
		return 1, err
	})
	run := func(tree map[string]interface{}) *graphql.Result {
		return graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  `query($t: Tree) { a: f(tree: {left: $t}) b: f(tree: {left: $t, right: {left: $t, name: "y"}}) }`,
			VariableValues: map[string]interface{}{"t": tree},
		})
	}
	if result := run(map[string]interface{}{"left": map[string]interface{}{}, "ids": []interface{}{1}}); len(result.Errors) != 0 {
		t.Fatal(result.Errors)
	}
	wantPaths := [][]string{
		{"Tree", "Tree.Left", "Tree.Left.Left", "Tree.Left.IDs"},
		{"Tree", "Tree.Left", "Tree.Left.Left", "Tree.Left.IDs", "Tree.Right", "Tree.Right.Left", "Tree.Right.Left.Left", "Tree.Right.Left.IDs", "Tree.Right.Name"},
	}
	wantLeaves := [][]string{{"Tree.Left.IDs"}, {"Tree.Left.IDs", "Tree.Right.Left.IDs", "Tree.Right.Name"}}
	if !reflect.DeepEqual(paths, wantPaths) || !reflect.DeepEqual(leaves, wantLeaves) {
		t.Errorf("got %q and %q, want %q and %q", paths, leaves, wantPaths, wantLeaves)
	}
}

// A default value that the operation also gives is omitted for one call and
// given for the other, and values of two types are not taken for each other.
func TestTypedArgumentsOfScalars(t *testing.T) {
	type named map[string]interface{}
	identity := func(v interface{}) interface{} { return v }
	any := graphql.NewScalar(graphql.ScalarConfig{Name: "Any", Serialize: identity, ParseValue: identity, ParseLiteral: func(v ast.Value) interface{} { return v.GetValue() }})
	shared := map[string]interface{}{"tag": "x"}
	type args struct {
		Meta struct{ Tag graphql.Optional[string] }
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"meta": {Type: any, DefaultValue: shared}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			a, err := graphql.ArgsAs[args](p)
			if err != nil {
				return nil, err
			}
			return a.Meta.Tag.State().String(), nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query($m: Any, $n: Any, $i: Any) { a: f b: f(meta: $m) c: f d: f(meta: $n) e: f(meta: $i) }`,
		VariableValues: map[string]interface{}{"m": shared, "n": named(nil), "i": map[string]int(nil)},
	})
	want := map[string]interface{}{"a": "omitted", "b": "set", "c": "omitted", "d": "omitted", "e": nil}
	if !reflect.DeepEqual(result.Data, want) || len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "map[string]int does not fit") {
		t.Errorf("got %v, %v; want %v", result.Data, result.Errors, want)
	}
}

// Every call decodes the same arguments whether or not the values are shared,
// with concurrent resolvers too, and may change its own struct and pointers.
func TestTypedArgumentsOfEachCall(t *testing.T) {
	x := "x"
	want := decodedArgs{Filter: &decodedFilter{IDs: []int{1, 2}, Tags: []*string{&x, nil}, Name: graphql.Optional[string]{}}, IDs: []int{3}}
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		args, err := graphql.ArgsAs[decodedArgs](p)
		if err != nil {
			return nil, err
		}
		if state := args.Filter.Name.State(); state != graphql.ArgumentNull {
			return nil, fmt.Errorf("name is %v", state)
		}
		if !reflect.DeepEqual(args.Filter.IDs, want.Filter.IDs) || !reflect.DeepEqual(args.Filter.Tags, want.Filter.Tags) || !reflect.DeepEqual(args.IDs, want.IDs) {
			return nil, fmt.Errorf("got %+v %+v", args, *args.Filter)
		}
		args.IDs = append(args.IDs, 4)
		args.Filter.IDs = nil
		args.Filter = nil
		return 1, nil
	}
	schema := typedArgsSchema(t, graphql.CoercionLegacy, graphql.Field{Resolve: resolve, Concurrency: graphql.FieldConcurrencyOn})
	for _, request := range []graphql.Params{
		{RequestString: `{ items(n: 100) { f(filter: {ids: [1, 2], tags: ["x", null], name: null}, ids: [3]) } }`},
		{
			RequestString:  `query($f: Filter, $ids: [Int!]) { items(n: 100) { f(filter: $f, ids: $ids) } }`,
			VariableValues: map[string]interface{}{"f": map[string]interface{}{"ids": []interface{}{1, 2}, "tags": []interface{}{"x", nil}, "name": nil}, "ids": []interface{}{3}},
		},
	} {
		request.Schema = schema
		if result := graphql.Do(request); len(result.Errors) != 0 || countLeaves(result.Data) != 100 {
			t.Errorf("%s: %d values: %v", request.RequestString, countLeaves(result.Data), result.Errors)
		}
	}
}

// An argument that code replaces before it is decoded is decoded as it is, and
// the error of a shared value names the argument of each call.
func TestTypedArgumentsReplacedAndRejected(t *testing.T) {
	schema := typedArgsSchema(t, graphql.CoercionLegacy, graphql.Field{Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		first, err := graphql.ArgsAs[decodedArgs](p)
		if err != nil {
			return nil, err
		}
		p.Args["ids"] = []interface{}{5, 6}
		second, err := graphql.ArgsAs[decodedArgs](p)
		return len(first.IDs)*10 + len(second.IDs), err
	}})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items(n: 2) { f(ids: [1]) } }`})
	want := map[string]interface{}{"items": []interface{}{map[string]interface{}{"f": 12}, map[string]interface{}{"f": 12}}}
	if len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
		t.Errorf("got %v, %v; want %v", result.Data, result.Errors, want)
	}

	type narrow struct {
		IDs    []int8
		Filter struct{ IDs []int8 }
	}
	schema = typedArgsSchema(t, graphql.CoercionLegacy, graphql.Field{Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		_, err := graphql.ArgsAs[narrow](p)
		return 1, err
	}})
	result = graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query($v: [Int!]) { one { a: f(ids: $v) b: f(filter: {ids: $v}) c: f(ids: $v) } }`,
		VariableValues: map[string]interface{}{"v": []interface{}{1, 1000}},
	})
	var got []string
	for _, err := range result.Errors {
		got = append(got, err.Message)
	}
	message := `graphql: cannot decode argument "%s[1]": int 1000 does not fit int8`
	wantErrors := []string{fmt.Sprintf(message, "ids"), fmt.Sprintf(message, "filter.ids"), fmt.Sprintf(message, "ids")}
	if !reflect.DeepEqual(got, wantErrors) {
		t.Errorf("got %q, want %q", got, wantErrors)
	}
}

type textLabel struct{ value string }

var textLabelsDecoded atomic.Int64

func (l *textLabel) UnmarshalText(text []byte) error {
	textLabelsDecoded.Add(1)
	l.value = string(text)
	return nil
}

// A string longer than 64 bytes is decoded once for the request, as a literal
// or as a variable, and does not get in the way of the other arguments.
func TestTypedArgumentsWithLongStrings(t *testing.T) {
	type args struct {
		Text textLabel
		IDs  []int
	}
	long := strings.Repeat("a", 65)
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {
			Type: graphql.NewList(graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"f": {
				Type: graphql.Int,
				Args: graphql.FieldConfigArgument{"text": {Type: graphql.String}, "ids": {Type: graphql.NewList(graphql.Int)}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					a, err := graphql.ArgsAs[args](p)
					if err == nil && (a.Text.value != long || len(a.IDs) != 1) {
						err = fmt.Errorf("got %+v", a)
					}
					return 1, err
				},
			}}})),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]struct{}, 50), nil },
		},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []graphql.Params{
		{RequestString: `{ items { f(ids: [1], text: "` + long + `") } }`},
		{RequestString: `query($s: String, $ids: [Int]) { items { f(ids: $ids, text: $s) } }`, VariableValues: map[string]interface{}{"s": long, "ids": []interface{}{1}}},
	} {
		request.Schema = schema
		textLabelsDecoded.Store(0)
		result := graphql.Do(request)
		if len(result.Errors) != 0 || countLeaves(result.Data) != 50 {
			t.Fatalf("%s: %v", request.RequestString, result.Errors)
		}
		if got := textLabelsDecoded.Load(); got != 1 {
			t.Errorf("%s: decoded the string %d times, want 1", request.RequestString, got)
		}
	}
}
