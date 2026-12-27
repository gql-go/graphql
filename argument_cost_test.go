package graphql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// A literal is parsed as many times however many calls the field has: for the
// items of a list, for the places that spread its fragment and for the paths
// of concrete types that lead to it, also when a scalar panics.
func TestArgumentsAreCoercedOnce(t *testing.T) {
	parsed := 0
	number := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Number",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} {
			parsed++
			if v.GetValue() == "13" {
				panic("a bad number")
			}
			return v.GetValue()
		},
	})
	types := map[string]*graphql.Object{}
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return types[p.Value.(string)] },
	})
	list := func(names func(n int) []string) *graphql.Field {
		return &graphql.Field{
			Type: graphql.NewList(node),
			Args: graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Args["n"].(int)
				return names(n), nil
			},
		}
	}
	kids := list(func(int) []string { return []string{"A", "B"} })
	items := list(func(n int) []string { return strings.Split(strings.Repeat("A,", n-1)+"A", ",") })
	f := &graphql.Field{
		Type: graphql.Int,
		Args: graphql.FieldConfigArgument{"v": {Type: graphql.NewList(number)}, "w": {Type: graphql.Int}},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			// Each call has a map of its own.
			defer delete(p.Args, "v")
			return len(p.Args["v"].([]interface{})), nil
		},
	}
	node.AddFieldConfig("kids", kids)
	node.AddFieldConfig("f", f)
	for _, name := range []string{"A", "B"} {
		types[name] = graphql.NewObject(graphql.ObjectConfig{Name: name, Interfaces: []*graphql.Interface{node}, Fields: graphql.Fields{"kids": kids, "f": f}})
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Types: []graphql.Type{types["A"], types["B"]},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"kids": kids, "items": items,
			"one": {Type: types["A"], Resolve: func(graphql.ResolveParams) (interface{}, error) { return "A", nil }},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	spreads := func(n int, args string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "a%d: one { ...F } ", i)
		}
		return "{ " + b.String() + "} fragment F on A { f(" + args + ") }"
	}
	for name, document := range map[string]func(n int) string{
		"list items":              func(n int) string { return fmt.Sprintf("{ items(n: %d) { f(v: [1, 2, 3], w: $x) } }", n) },
		"spreads":                 func(n int) string { return spreads(n, "v: [1, 2, 3]") },
		"spreads with a variable": func(n int) string { return spreads(n, "v: [1, 2, 3], w: $x") },
		"abstract fields": func(n int) string {
			depth := 2
			if n > 2 {
				depth = 6
			}
			return strings.Repeat("{ kids ", depth) + "{ f(v: [1, 2, 3]) }" + strings.Repeat(" }", depth)
		},
		"a panic with literals only": func(n int) string { return fmt.Sprintf("{ items(n: %d) { f(v: [1, 2, 13]) } }", n) },
		"a panic in spreads":         func(n int) string { return spreads(n, "v: [1, 2, 13]") },
		"a panic":                    func(n int) string { return fmt.Sprintf("{ items(n: %d) { f(v: [1, 2, 13], w: $x) } }", n) },
	} {
		counts := map[int]int{}
		for _, n := range []int{2, 50} {
			source := document(n)
			if strings.Contains(source, "$x") {
				source = "query($x: Int) " + source
			}
			doc, err := parser.Parse(parser.ParseParams{Source: source})
			if err != nil {
				t.Fatal(err)
			}
			parsed = 0
			result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, Args: map[string]interface{}{"x": 1}})
			errors := 0
			if strings.HasPrefix(name, "a panic") {
				errors = n
			}
			if len(result.Errors) != errors {
				t.Fatalf("%s, %d: %d errors, want %d: %v", name, n, len(result.Errors), errors, result.Errors)
			}
			for _, err := range result.Errors {
				if err.Message != "a bad number" || err.Path[len(err.Path)-1] != "f" {
					t.Fatalf("%s: got %v at %v", name, err, err.Path)
				}
			}
			counts[n] = parsed
		}
		if counts[2] != counts[50] || counts[2] == 0 {
			t.Errorf("%s: parsed %d literals for 2 and %d for 50", name, counts[2], counts[50])
		}
	}
}
