package graphql_test

import (
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// TestEnum_ConcurrentFirstUse runs the first serializations and parses of an
// enum concurrently. Run with -race, it fails if the lookup maps are built
// without synchronization.
func TestEnum_ConcurrentFirstUse(t *testing.T) {
	color := graphql.NewEnum(graphql.EnumConfig{
		Name: "Color",
		Values: graphql.EnumValueConfigMap{
			"RED":  {Value: 0},
			"BLUE": {Value: 1},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"color": {
					Type: color,
					Args: graphql.FieldConfigArgument{"c": {Type: color}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return p.Args["c"], nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	const n = 8
	var wg sync.WaitGroup
	errs := make(chan string, 2*n)
	for i := 0; i < n; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ color(c: BLUE) }`})
			if len(result.Errors) != 0 || result.Data.(map[string]interface{})["color"] != "BLUE" {
				errs <- "literal: unexpected result"
			}
		}()
		go func() {
			defer wg.Done()
			result := graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  `query ($c: Color) { color(c: $c) }`,
				VariableValues: map[string]interface{}{"c": "RED"},
			})
			if len(result.Errors) != 0 || result.Data.(map[string]interface{})["color"] != "RED" {
				errs <- "variable: unexpected result"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestEnum_UnhashableValuePanicsOnEveryUse(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:   "E",
		Values: graphql.EnumValueConfigMap{"A": {Value: []int{1}}},
	})
	for i := 0; i < 2; i++ {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Serialize call %d: want a panic building the lookup of an unhashable value", i+1)
				}
			}()
			// A hashable argument: only building the lookup can panic, so a
			// second call that returns means an empty map was cached.
			e.Serialize(0)
		}()
	}
	// The name lookup does not hash values and keeps working.
	if got, ok := e.ParseValue("A").([]int); !ok || len(got) != 1 || got[0] != 1 {
		t.Errorf("ParseValue(A) = %v, want [1]", e.ParseValue("A"))
	}
	if got := e.ParseLiteral(&ast.EnumValue{Value: "A"}); got == nil {
		t.Errorf("ParseLiteral(A) = nil, want [1]")
	}
}

func TestEnum_ZeroValueHasNoValues(t *testing.T) {
	var e graphql.Enum
	for i := 0; i < 2; i++ {
		if got := e.Serialize("A"); got != nil {
			t.Errorf("Serialize = %v, want nil", got)
		}
		if got := e.ParseValue("A"); got != nil {
			t.Errorf("ParseValue = %v, want nil", got)
		}
	}
}
