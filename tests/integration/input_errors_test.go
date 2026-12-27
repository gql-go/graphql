package integration_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/testutil"
)

// inputErrorsSchema has a field find whose argument is an input object that
// holds itself.
func inputErrorsSchema(t *testing.T) graphql.Schema {
	t.Helper()
	var filter *graphql.InputObject
	filter = graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{
			"and": {Type: graphql.NewList(filter)},
			"ids": {Type: graphql.NewList(graphql.Int)},
			"x":   {Type: graphql.Int},
		}
	})})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"find": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"f": {Type: filter}}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// invalidIDs returns n values that are not integers.
func invalidIDs(n int) []interface{} {
	ids := make([]interface{}, n)
	for i := range ids {
		ids[i] = "a"
	}
	return ids
}

// TestInputErrorsCostIsLinear sends values with n errors to a type that holds
// itself, as variables and as literals, and requires the cost of reporting
// them to grow linearly with the size of the value.
func TestInputErrorsCostIsLinear(t *testing.T) {
	schema := inputErrorsSchema(t)
	const variable = "query($f: Filter) { find(f: $f) }"
	literal := func(value string) graphql.Params {
		return graphql.Params{RequestString: "{ find(f: " + value + ") }"}
	}
	shapes := []struct {
		name string
		n    int
		of   func(n int) graphql.Params
	}{
		{"variable with an error at each level", 200, func(n int) graphql.Params {
			var value interface{}
			for range n {
				value = map[string]interface{}{"x": "bad", "and": value}
			}
			return graphql.Params{RequestString: variable, VariableValues: map[string]interface{}{"f": value}}
		}},
		{"variable with errors at the last level", 200, func(n int) graphql.Params {
			value := map[string]interface{}{"ids": invalidIDs(n)}
			for range n {
				value = map[string]interface{}{"and": value}
			}
			return graphql.Params{RequestString: variable, VariableValues: map[string]interface{}{"f": value}}
		}},
		{"literal with an error at each level", 200, func(n int) graphql.Params {
			return literal(strings.Repeat(`{x: "bad", and: `, n) + "{}" + strings.Repeat("}", n))
		}},
		{"literal with errors at the last level", 200, func(n int) graphql.Params {
			return literal(strings.Repeat("{and: ", n) + "{ids: [" + strings.Repeat(`"a", `, n) + "]}" + strings.Repeat("}", n))
		}},
	}
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, shape.n, func(n int) func() {
				params := shape.of(n)
				params.Schema = schema
				return func() {
					if result := graphql.Do(params); len(result.Errors) != 1 {
						t.Fatalf("size %d: %d errors: %v", n, len(result.Errors), result.Errors)
					}
				}
			})
		})
	}
}

// The errors of a value are listed up to 50, in an order that does not change,
// and a last line tells that there are more.
func TestInputErrorsAreLimited(t *testing.T) {
	schema := inputErrorsSchema(t)
	for _, c := range []struct {
		errors, lines int
		limited       bool
	}{{1, 1, false}, {50, 50, false}, {51, 51, true}, {200, 51, true}} {
		// One error comes from x, which is checked last.
		ids := c.errors - 1
		values := map[string]graphql.Params{
			"variable": {
				RequestString: "query($f: Filter) { find(f: $f) }",
				VariableValues: map[string]interface{}{"f": map[string]interface{}{
					"and": []interface{}{map[string]interface{}{"ids": invalidIDs(ids)}}, "x": "bad",
				}},
			},
			"literal": {RequestString: `{ find(f: {x: "bad", and: [{ids: [` + strings.Repeat(`"a", `, ids) + `]}]}) }`},
		}
		for name, params := range values {
			params.Schema = schema
			result := graphql.Do(params)
			if len(result.Errors) != 1 {
				t.Fatalf("%s, %d: %v", name, c.errors, result.Errors)
			}
			// The first line holds the value.
			lines := strings.Split(result.Errors[0].Message, "\n")[1:]
			if len(lines) != c.lines {
				t.Fatalf("%s, %d: %d lines, want %d", name, c.errors, len(lines), c.lines)
			}
			for i := range min(ids, 50) {
				want := fmt.Sprintf(`In field "and": In element #0: In field "ids": In element #%d: Expected type "Int", found "a".`, i)
				if lines[i] != want {
					t.Fatalf("%s, %d: line %d is %q, want %q", name, c.errors, i, lines[i], want)
				}
			}
			last := `In field "x": Expected type "Int", found "bad".`
			if c.limited {
				last = "Too many errors, error limit reached."
			}
			if got := lines[len(lines)-1]; got != last {
				t.Errorf("%s, %d: the last line is %q, want %q", name, c.errors, got, last)
			}
		}
	}
}
