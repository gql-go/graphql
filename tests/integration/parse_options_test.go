package integration_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
)

func parseOptionsSchema(t *testing.T) graphql.Schema {
	t.Helper()
	var a *graphql.Object
	a = graphql.NewObject(graphql.ObjectConfig{
		Name: "A",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"n": &graphql.Field{Type: graphql.Int},
				"a": &graphql.Field{Type: a},
			}
		}),
	})
	resolveA := func(graphql.ResolveParams) (interface{}, error) { return map[string]interface{}{"n": 1}, nil }
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"a": &graphql.Field{Type: a, Resolve: resolveA}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{"a": &graphql.Field{
				Type: a,
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					c := make(chan interface{})
					close(c)
					return c, nil
				},
				Resolve: resolveA,
			}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func expectDepthError(t *testing.T, errs []gqlerrors.FormattedError, column int) {
	t.Helper()
	if len(errs) != 1 {
		t.Fatalf("expected one error, got %v", errs)
	}
	if !strings.Contains(errs[0].Message, "Document contains more than 2 levels of nesting. Parsing aborted.") {
		t.Errorf("message = %q", errs[0].Message)
	}
	want := location.SourceLocation{Line: 1, Column: column}
	if len(errs[0].Locations) != 1 || errs[0].Locations[0] != want {
		t.Errorf("locations = %v, want %v", errs[0].Locations, want)
	}
}

func TestDoParseOptions(t *testing.T) {
	schema := parseOptionsSchema(t)
	limits := parser.ParseOptions{MaxDepth: 2}
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ a { n } }", ParseOptions: limits}); len(r.Errors) != 0 {
		t.Fatalf("depth 2: %v", r.Errors)
	}
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ a { a { n } } }", ParseOptions: limits})
	expectDepthError(t, r.Errors, 9)
	if r.Data != nil {
		t.Errorf("data = %v, want nil", r.Data)
	}
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ a { a { n } } }"}); len(r.Errors) != 0 {
		t.Fatalf("no limits: %v", r.Errors)
	}
}

func TestSubscribeParseOptions(t *testing.T) {
	schema := parseOptionsSchema(t)
	results := graphql.Subscribe(graphql.Params{
		Schema:        schema,
		RequestString: "subscription { a { a { n } } }",
		ParseOptions:  parser.ParseOptions{MaxDepth: 2},
	})
	r, ok := <-results
	if !ok {
		t.Fatal("expected a result")
	}
	expectDepthError(t, r.Errors, 22)
}

func TestPlanCacheParseOptions(t *testing.T) {
	schema := parseOptionsSchema(t)
	const deep = "{ a { a { n } } }"
	for _, test := range []struct {
		name string
		opts graphql.PlanCacheOptions
	}{
		{"plain", graphql.PlanCacheOptions{}},
		{"normalized", graphql.PlanCacheOptions{Normalize: true}},
		{"over the size cap", graphql.PlanCacheOptions{MaxQueryBytes: 4}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.opts.ParseOptions = parser.ParseOptions{MaxDepth: 2}
			cache := graphql.NewPlanCache(test.opts)
			if pr := cache.Get(&schema, "{ a { n } }", ""); len(pr.Errors) != 0 || pr.Plan == nil {
				t.Fatalf("depth 2: %+v", pr)
			}
			for i := 0; i < 2; i++ {
				pr := cache.Get(&schema, deep, "")
				if pr.Plan != nil {
					t.Fatal("expected no plan")
				}
				expectDepthError(t, pr.Errors, 9)
			}
		})
	}
	var nilCache *graphql.PlanCache
	if pr := nilCache.Get(&schema, deep, ""); len(pr.Errors) != 0 {
		t.Fatalf("a nil cache parses without limits: %v", pr.Errors)
	}
}
