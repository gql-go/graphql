package integration_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

// costSchema has an object type, Item, that reaches itself, fails on demand,
// in a resolver or in the function one returns, and implements an interface,
// and root fields that return lists of any length and take list and input
// object arguments.
func costSchema(t *testing.T) *graphql.Schema {
	t.Helper()
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
	})
	var item *graphql.Object
	item = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Item",
		Interfaces: []*graphql.Interface{node},
		IsTypeOf:   func(p graphql.IsTypeOfParams) bool { return true },
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id": &graphql.Field{Type: graphql.ID, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return "1", nil
				}},
				"name": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return "name", nil
				}},
				"tags": &graphql.Field{Type: graphql.NewList(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return []string{"a", "b"}, nil
				}},
				"fail": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return nil, errors.New("failed")
				}},
				"child": &graphql.Field{Type: item, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return struct{}{}, nil
				}},
				"lazy": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) { return "lazy", nil }, nil
				}},
				"lazyFail": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) { return nil, errors.New("failed") }, nil
				}},
			}
		}),
	})
	list := func(of graphql.Output) *graphql.Field {
		return &graphql.Field{
			Type: graphql.NewList(of),
			Args: graphql.FieldConfigArgument{"n": &graphql.ArgumentConfig{Type: graphql.Int}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return make([]struct{}, p.Args["n"].(int)), nil
			},
		}
	}
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Input",
		Fields: graphql.InputObjectConfigFieldMap{
			"a":    &graphql.InputObjectFieldConfig{Type: graphql.Int},
			"list": &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.Int)},
		},
	})
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"item": &graphql.Field{Type: item, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return struct{}{}, nil
			}},
			"items": list(item),
			"nodes": list(node),
			"echo": &graphql.Field{
				Type: graphql.Int,
				Args: graphql.FieldConfigArgument{
					"list":  &graphql.ArgumentConfig{Type: graphql.NewList(graphql.Int)},
					"input": &graphql.ArgumentConfig{Type: input},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return 1, nil },
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Types: []graphql.Type{item}})
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

// costRequest is a request of size n: its document, its variables and the
// operation to run.
type costRequest struct {
	document  string
	variables map[string]interface{}
	operation string
}

var costShapes = []struct {
	name string
	n    int
	// errors is how many field errors a request of size n reports, and
	// leaves how many scalar values other than null its data holds, so
	// that a request that stopped doing its work, or returned null partway,
	// is noticed.
	errors, leaves func(n int) int
	// planned tells that PlanQuery does more work as the size grows: the
	// size is in the selections of the operation it plans, and not in
	// abstract fields, which are planned as they execute.
	planned bool
	request func(n int) costRequest
}{
	{"aliases", 2000, none, same, true, func(n int) costRequest {
		return costRequest{document: "{ item { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: name", i) }) + "} }"}
	}},
	{"repeated field", 4000, none, one, true, func(n int) costRequest {
		return costRequest{document: "{ item { " + repeatParts(n, func(int) string { return "name" }) + "} }"}
	}},
	{"directives", 1000, none, same, true, func(n int) costRequest {
		return costRequest{document: "{ item { " + repeatParts(n, func(i int) string {
			return fmt.Sprintf("a%d: name @include(if: true) @skip(if: false)", i)
		}) + "} }"}
	}},
	{"fragments", 1000, none, same, true, func(n int) costRequest {
		return costRequest{document: "{ item { " + repeatParts(n, func(i int) string { return fmt.Sprintf("...F%d", i) }) + "} } " +
			repeatParts(n, func(i int) string { return fmt.Sprintf("fragment F%d on Item { a%d: name }", i, i) })}
	}},
	{"abstract fragments", 1000, none, times(10), false, func(n int) costRequest {
		return costRequest{document: "{ nodes(n: 10) { " + repeatParts(n, func(i int) string {
			return fmt.Sprintf("... on Item { a%d: name }", i)
		}) + "} }"}
	}},
	{"nesting", 200, none, one, true, func(n int) costRequest {
		return costRequest{document: "{ item { " + strings.Repeat("child { ", n) + "id" + strings.Repeat(" }", n) + " } }"}
	}},
	{"failing fields", 2000, same, none, true, func(n int) costRequest {
		return costRequest{document: "{ item { " + repeatParts(n, func(i int) string { return fmt.Sprintf("f%d: fail", i) }) + "} }"}
	}},
	{"failing deep field", 200, one, none, true, func(n int) costRequest {
		return costRequest{document: "{ item { " + strings.Repeat("child { ", n) + "fail" + strings.Repeat(" }", n) + " } }"}
	}},
	{"list literal", 10000, none, one, true, func(n int) costRequest {
		return costRequest{document: "{ echo(list: [" + repeatParts(n, func(int) string { return "1" }) + "]) }"}
	}},
	{"operations", 1000, none, one, false, func(n int) costRequest {
		return costRequest{
			document:  repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d { item { id } }", i) }),
			operation: fmt.Sprintf("Q%d", n-1),
		}
	}},
	{"list items", 20000, none, times(4), false, func(n int) costRequest {
		return costRequest{document: fmt.Sprintf("{ items(n: %d) { id name tags } }", n)}
	}},
	{"list items through a fragment", 20000, none, times(2), false, func(n int) costRequest {
		return costRequest{document: fmt.Sprintf("{ items(n: %d) { ...F } } fragment F on Item { id name }", n)}
	}},
	{"abstract list items", 20000, none, times(2), false, func(n int) costRequest {
		return costRequest{document: fmt.Sprintf("{ nodes(n: %d) { id ... on Item { name } } }", n)}
	}},
	{"failing list items", 5000, same, none, false, func(n int) costRequest {
		return costRequest{document: fmt.Sprintf("{ items(n: %d) { fail } }", n)}
	}},
	{"functions of list items", 20000, none, same, false, func(n int) costRequest {
		return costRequest{document: fmt.Sprintf("{ items(n: %d) { lazy } }", n)}
	}},
	// Each item is null for its function that failed, and the function
	// after it is not called.
	{"failing functions of list items", 5000, same, none, false, func(n int) costRequest {
		return costRequest{document: fmt.Sprintf("{ items(n: %d) { lazyFail lazy } }", n)}
	}},
	// Every function is checked against the value that is null.
	{"functions after a failing one", 20000, one, same, false, func(n int) costRequest {
		return costRequest{document: fmt.Sprintf("{ item { lazyFail } items(n: %d) { lazy } }", n)}
	}},
	{"list variable", 20000, none, one, false, func(n int) costRequest {
		return costRequest{
			document:  "query Q($list: [Int]) { echo(list: $list) }",
			variables: map[string]interface{}{"list": intList(n)},
		}
	}},
	{"input object variable", 20000, none, one, false, func(n int) costRequest {
		return costRequest{
			document:  "query Q($input: Input) { echo(input: $input) }",
			variables: map[string]interface{}{"input": map[string]interface{}{"a": 1, "list": intList(n)}},
		}
	}},
}

func none(int) int   { return 0 }
func one(int) int    { return 1 }
func same(n int) int { return n }

func times(k int) func(n int) int { return func(n int) int { return k * n } }

// countLeaves counts the scalar values other than null in the data of a
// result.
func countLeaves(value interface{}) int {
	switch value := value.(type) {
	case map[string]interface{}:
		count := 0
		for _, v := range value {
			count += countLeaves(v)
		}
		return count
	case []interface{}:
		count := 0
		for _, v := range value {
			count += countLeaves(v)
		}
		return count
	case nil:
		return 0
	}
	return 1
}

func intList(n int) []interface{} {
	list := make([]interface{}, n)
	for i := range list {
		list[i] = i
	}
	return list
}

// TestExecutionCostIsLinear runs requests of the shapes a client controls,
// in the document or in its variables and results, at two sizes through
// graphql.Do, without and with a plan cache, and requires the cost to grow
// linearly with the size. With a new cache for each request, Do parses,
// normalizes, validates, plans and runs the plan every time.
func TestExecutionCostIsLinear(t *testing.T) {
	schema := costSchema(t)
	for _, shape := range costShapes {
		for _, cached := range []bool{false, true} {
			name := shape.name + "/Execute"
			if cached {
				name = shape.name + "/PlanCache"
			}
			t.Run(name, func(t *testing.T) {
				testutil.ExpectLinearCost(t, shape.n, func(n int) func() {
					request := shape.request(n)
					run := func() *graphql.Result {
						params := graphql.Params{
							Schema:            *schema,
							RequestString:     request.document,
							VariableValues:    request.variables,
							OperationName:     request.operation,
							ValidationOptions: graphql.NoValidationLimits(),
						}
						if cached {
							params.PlanCache = graphql.NewPlanCache(graphql.PlanCacheOptions{
								Normalize:         true,
								MaxQueryBytes:     1 << 30,
								ValidationOptions: graphql.NoValidationLimits(),
							})
						}
						return graphql.Do(params)
					}
					// The request runs as intended, so that what is
					// measured is its execution.
					result := run()
					if result.Data == nil || len(result.Errors) != shape.errors(n) || countLeaves(result.Data) != shape.leaves(n) {
						t.Fatalf("size %d: %d values, want %d; %d errors, want %d: %v",
							n, countLeaves(result.Data), shape.leaves(n), len(result.Errors), shape.errors(n), result.Errors)
					}
					return func() { run() }
				})
			})
		}
	}
}

// TestPlanningCostIsLinear plans the shapes whose planning grows with their
// size with PlanQuery, at two sizes, and requires the cost to grow linearly
// with the size.
func TestPlanningCostIsLinear(t *testing.T) {
	schema := costSchema(t)
	// PlanQuery looks the operation up among every definition, without
	// allocating; a document of many operations is large enough that a
	// lookup costing the square of their number passes the time floor.
	t.Run("operation lookup", func(t *testing.T) {
		testutil.ExpectLinearCost(t, 20000, func(n int) func() {
			document, err := parser.Parse(parser.ParseParams{
				Source: repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d { item { id } }", i) }),
			})
			if err != nil {
				t.Fatal(err)
			}
			last := fmt.Sprintf("Q%d", n-1)
			return func() {
				if plan, err := graphql.PlanQuery(schema, document, last); plan == nil || err != nil {
					t.Fatalf("size %d: %v", n, err)
				}
			}
		})
	})
	for _, shape := range costShapes {
		if !shape.planned {
			continue
		}
		t.Run(shape.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, shape.n, func(n int) func() {
				request := shape.request(n)
				document, err := parser.Parse(parser.ParseParams{Source: request.document})
				if err != nil {
					t.Fatal(err)
				}
				return func() {
					if plan, err := graphql.PlanQuery(schema, document, request.operation); plan == nil || err != nil {
						t.Fatalf("size %d: %v", n, err)
					}
				}
			})
		})
	}
}

// TestPlanningCostIsLinear_NestedFragments plans fragments that are spread in
// many places whose resolvers return no data, so that what is measured is the
// plan and not the response. Validation, which has limits of its own, is left out.
func TestPlanningCostIsLinear_NestedFragments(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}})
	book := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book", Interfaces: []*graphql.Interface{node}, Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		IsTypeOf: func(graphql.IsTypeOfParams) bool { return true },
	})
	book.AddFieldConfig("next", &graphql.Field{Type: book})
	found := func(graphql.ResolveParams) (interface{}, error) { return 1, nil }
	book.AddFieldConfig("node", &graphql.Field{Type: node, Resolve: found})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query", Fields: graphql.Fields{"book": &graphql.Field{Type: book}, "found": &graphql.Field{Type: book, Resolve: found}},
	}), Types: []graphql.Type{book}})
	if err != nil {
		t.Fatal(err)
	}
	parts := func(n int, part func(i int) string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(part(i))
		}
		return b.String()
	}
	for _, test := range []struct {
		name     string
		document func(n int) string
	}{
		{"nested twice in the one before", func(n int) string {
			return "{ book { ...F0 } }" + parts(n, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { a: next { ...F%d } b: next { ...F%d } }", i, i+1, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { id }", n)
		}},
		{"nested at two depths in the one before", func(n int) string {
			return "{ book { ...F0 } }" + parts(n/2, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { a: next { ...F%d } b: next { next { ...F%d } } }", i, i+1, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { id }", n/2)
		}},
		{"nested at two depths above a field of an interface type", func(n int) string {
			return "{ book { ...F0 } }" + parts(n/2, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { a: next { ...F%d } b: next { next { ...F%d } } }", i, i+1, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { node { id } }", n/2)
		}},
		{"below many aliases", func(n int) string {
			return "{ book {" + parts(n, func(i int) string {
				return fmt.Sprintf(" a%d: next { ...F } b%d: next { ...F }", i, i)
			}) + " } } fragment F on Book {" + parts(n, func(i int) string { return fmt.Sprintf(" i%d: id", i) }) + " }"
		}},
		{"below many fields of an interface type with values", func(n int) string {
			return "{ found {" + parts(n, func(i int) string { return fmt.Sprintf(" a%d: node { ...F } b%d: node { i%d: id ...F }", i, i, i) }) +
				" } } fragment F on Book { next {" + parts(n, func(i int) string { return fmt.Sprintf(" i%d: id", i) }) + " } }"
		}},
		{"nested through two others", func(n int) string {
			return "{ book { ...F0 } }" + parts(n/2, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { ...A%d ...B%d } fragment A%d on Book { a: next { ...F%d } } fragment B%d on Book { b: next { ...F%d } }", i, i, i, i, i+1, i, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { id }", n/2)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			// The levels stay below the depth limit of an operation.
			testutil.ExpectLinearCost(t, 100, func(n int) func() {
				document, err := parser.Parse(parser.ParseParams{Source: test.document(n)})
				if err != nil {
					t.Fatal(err)
				}
				return func() {
					if r := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document}); len(r.Errors) > 0 {
						t.Fatalf("size %d: %v", n, r.Errors)
					}
				}
			})
		})
	}
}
