package graphql_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

func fingerprintSchema(t *testing.T) graphql.Schema {
	t.Helper()
	echo := func(p graphql.ResolveParams) (interface{}, error) {
		b, err := json.Marshal(p.Args)
		return string(b), err
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"a": &graphql.ArgumentConfig{Type: graphql.String},
						"b": &graphql.ArgumentConfig{Type: graphql.String},
					},
					Resolve: echo,
				},
				"g": &graphql.Field{
					Type:    graphql.Int,
					Args:    graphql.FieldConfigArgument{"v": &graphql.ArgumentConfig{Type: graphql.Int}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil },
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// runCached takes the schema by pointer: the cache keys entries by schema
// pointer, so a copy per call would never hit.
func runCached(t *testing.T, schema *graphql.Schema, cache *graphql.PlanCache, query string) string {
	t.Helper()
	pr := cache.Get(schema, query, "")
	if len(pr.Errors) > 0 {
		t.Fatalf("%s: %v", query, pr.Errors)
	}
	r := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: *schema, Args: pr.SynthArgs})
	if len(r.Errors) > 0 {
		t.Fatalf("%s: %v", query, r.Errors)
	}
	b, err := json.Marshal(r.Data)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// With Normalize, documents that differ in a directive, a variable default or
// a literal string used to share one cache entry, and the second ran with the
// first one's plan.
func TestPlanCache_NormalizeKeepsDistinctDocumentsApart(t *testing.T) {
	schema := fingerprintSchema(t)
	pairs := [][2]string{
		{`{ f @skip(if: true) g(v: 1) }`, `{ f @skip(if: false) g(v: 1) }`},
		{`{ ...F @include(if: false) g(v: 1) } fragment F on Query { f }`, `{ ...F @include(if: true) g(v: 1) } fragment F on Query { f }`},
		{`query($v: Int = 5) { g(v: $v) }`, `query($v: Int = 7) { g(v: $v) }`},
		{`{ ...F } fragment F on Query { f(a: "1,b=s2") }`, `{ ...F } fragment F on Query { f(a: "1", b: "2") }`},
	}
	for _, p := range pairs {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
		runCached(t, &schema, cache, p[0])
		got := runCached(t, &schema, cache, p[1])
		want := runCached(t, &schema, graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true}), p[1])
		if got != want {
			t.Errorf("after %s\n  %s = %s, want %s", p[0], p[1], got, want)
		}
	}
}

// Documents that differ only in extracted literals still share one entry.
func TestPlanCache_NormalizeStillSharesLiterals(t *testing.T) {
	schema := fingerprintSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	if got := runCached(t, &schema, cache, `{ g(v: 1) f(a: "x") }`); got != `{"f":"{\"a\":\"x\"}","g":1}` {
		t.Fatalf("first = %s", got)
	}
	if got := runCached(t, &schema, cache, `{ g(v: 2) f(a: "y") }`); got != `{"f":"{\"a\":\"y\"}","g":2}` {
		t.Fatalf("second = %s", got)
	}
	if hits, misses := cache.HitsMisses(); hits != 1 || misses != 1 {
		t.Errorf("hits, misses = %d, %d; want 1, 1", hits, misses)
	}
}

// cachedResult returns the data of query through cache, or its first error.
func cachedResult(t *testing.T, schema *graphql.Schema, cache *graphql.PlanCache, query, operationName string) string {
	t.Helper()
	pr := cache.Get(schema, query, operationName)
	if len(pr.Errors) > 0 {
		return "error: " + pr.Errors[0].Message
	}
	r := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: *schema, Args: pr.SynthArgs, OperationName: operationName})
	if len(r.Errors) > 0 {
		return "error: " + r.Errors[0].Message
	}
	b, err := json.Marshal(r.Data)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Validation checks the whole document, so documents that differ only in
// definitions the operation does not use must not share a cached result.
func TestPlanCache_NormalizeKeysTheWholeDocument(t *testing.T) {
	schema := fingerprintSchema(t)
	cases := []struct {
		operationName string
		first, second string
	}{
		{"", `{ g(v: 1) } fragment Unused on Query { f }`, `{ g(v: 2) }`},
		{"", `{ g(v: 1) }`, `{ g(v: 2) } fragment Unused on Query { nope }`},
		{"", `{ g(v: 1) } fragment A on Query { f }`, `{ g(v: 2) } fragment B on Query { f }`},
		{"A", `query A { g(v: 1) } query B { nope }`, `query A { g(v: 2) }`},
		{"A", `query A { g(v: 1) }`, `query A { g(v: 2) } query B { nope }`},
		{"", `{ g(v: 1) } type Extra { a: Int }`, `{ g(v: 2) }`},
	}
	for _, c := range cases {
		for _, order := range [][2]string{{c.first, c.second}, {c.second, c.first}} {
			cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
			cachedResult(t, &schema, cache, order[0], c.operationName)
			got := cachedResult(t, &schema, cache, order[1], c.operationName)
			want := cachedResult(t, &schema, graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true}), order[1], c.operationName)
			if got != want {
				t.Errorf("after %s\n  %s = %s\n  want %s", order[0], order[1], got, want)
			}
		}
	}
}

// Type definitions in an executable document are rejected by validation; on a
// cache hit, their key is built from the document's source in linear time,
// even when they hold deeply nested values.
func TestPlanCache_NormalizeTypeDefinitionKeyIsLinear(t *testing.T) {
	schema := fingerprintSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{
		Normalize:     true,
		MaxQueryBytes: 1 << 20,
		ParseOptions:  parser.ParseOptions{MaxDepth: -1},
	})
	depth := 3000
	query := `{ g(v: 1) } type Extra @d(a: ` + strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth) + `) { a: Int }`
	if got := cachedResult(t, &schema, cache, query, ""); !strings.HasPrefix(got, "error: ") {
		t.Fatalf("result = %s, want a validation error", got)
	}
	start := time.Now()
	for i := 0; i < 2; i++ {
		if got := cachedResult(t, &schema, cache, query, ""); !strings.HasPrefix(got, "error: ") {
			t.Fatalf("cached result = %s, want the validation error", got)
		}
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("two cache hits took %v", elapsed)
	}
	if hits, _ := cache.HitsMisses(); hits != 2 {
		t.Errorf("hits = %d, want 2", hits)
	}
}
