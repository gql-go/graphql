package integration_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

// subscribeCacheSchema has a subscription field "tick" that gives two events,
// each a Tick, and the type Tick.
func subscribeCacheSchema(t *testing.T) (graphql.Schema, *graphql.Object) {
	t.Helper()
	echo := func(p graphql.ResolveParams) (interface{}, error) { return fmt.Sprint(p.Source, p.Args["x"]), nil }
	args := graphql.FieldConfigArgument{"x": &graphql.ArgumentConfig{Type: graphql.String}}
	tick := graphql.NewObject(graphql.ObjectConfig{Name: "Tick", Fields: graphql.Fields{
		"a": &graphql.Field{Type: graphql.String, Args: args, Resolve: echo},
	}})
	self := func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil }
	tick.AddFieldConfig("tick", &graphql.Field{Type: tick, Resolve: self})
	return mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.String}}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"tick": &graphql.Field{
			Type: tick,
			Args: args,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				events := make(chan interface{}, 2)
				events <- fmt.Sprint("first ", p.Args["x"], " ")
				events <- fmt.Sprint("second ", p.Args["x"], " ")
				close(events)
				return events, nil
			},
			Resolve: self,
		}}}),
	}), tick
}

// subscribeAll returns the results of a subscription, as JSON.
func subscribeAll(t *testing.T, params graphql.Params) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	params.Context = ctx
	var results []string
	for result := range graphql.Subscribe(params) {
		results = append(results, resultJSON(t, result))
		// What the caller changes must not reach the other subscribers.
		for i := range result.Errors {
			result.Errors[i].Message = "changed"
			for j := range result.Errors[i].Locations {
				result.Errors[i].Locations[j].Line = -1
			}
		}
	}
	return strings.Join(results, "\n")
}

func TestSubscribe_PlanCacheSameResults(t *testing.T) {
	schema, _ := subscribeCacheSchema(t)
	// Each fragment nests the next, past the depth that planning allows.
	var deep strings.Builder
	deep.WriteString("subscription { tick { ...F0 } }")
	for i := 0; i < parser.DefaultMaxDepth; i++ {
		fmt.Fprintf(&deep, " fragment F%d on Tick { tick { ...F%d } }", i, i+1)
	}
	fmt.Fprintf(&deep, " fragment F%d on Tick { a }", parser.DefaultMaxDepth)
	requests := map[string]graphql.Params{
		"no arguments": {RequestString: `subscription { tick { a } }`},
		"literals":     {RequestString: `subscription { tick(x: "one") { a(x: "two") } }`},
		"other values": {RequestString: `subscription { tick(x: "three") { a(x: "four") } }`},
		"variables": {
			RequestString:  `subscription ($x: String, $full: Boolean!) { tick(x: $x) { a(x: "l") b: a @include(if: $full) } }`,
			VariableValues: map[string]interface{}{"x": "v", "full": true},
		},
		"missing variable":  {RequestString: `subscription ($x: String!) { tick(x: $x) { a } }`},
		"syntax error":      {RequestString: `subscription { tick { a }`},
		"unknown field":     {RequestString: `subscription { tick { b } }`},
		"unknown operation": {RequestString: `subscription S { tick { a } }`, OperationName: "T"},
		"not planned":       {RequestString: deep.String()},
		"query":             {RequestString: `{ ok }`},
	}
	for cacheName, options := range map[string]graphql.PlanCacheOptions{
		"text": {}, "normalized": {Normalize: true}, "too long": {MaxQueryBytes: 1},
	} {
		cache := graphql.NewPlanCache(options)
		for name, params := range requests {
			t.Run(cacheName+"/"+name, func(t *testing.T) {
				params.Schema = schema
				want := subscribeAll(t, params)
				if want == "" {
					t.Fatal("no results")
				}
				params.PlanCache = cache
				for _, call := range []string{"first", "second"} {
					if got := subscribeAll(t, params); got != want {
						t.Errorf("%s call: got\n%s\nwant\n%s", call, got, want)
					}
				}
			})
		}
	}
}

// Requests that differ in literals share an entry of a cache that normalizes,
// and one that Do or Get made.
func TestSubscribe_PlanCacheHits(t *testing.T) {
	const query = `subscription { tick(x: "1") { a } }`
	schema, _ := subscribeCacheSchema(t)
	for cacheName, test := range map[string]struct {
		options graphql.PlanCacheOptions
		second  string
	}{
		"text":       {graphql.PlanCacheOptions{}, query},
		"normalized": {graphql.PlanCacheOptions{Normalize: true}, `subscription { tick(x: "2") { a } }`},
	} {
		for name, first := range map[string]func(*graphql.PlanCache){
			"Subscribe": func(c *graphql.PlanCache) {
				subscribeAll(t, graphql.Params{Schema: schema, PlanCache: c, RequestString: query})
			},
			"Do": func(c *graphql.PlanCache) {
				graphql.Do(graphql.Params{Schema: schema, PlanCache: c, RequestString: query})
			},
			"Get": func(c *graphql.PlanCache) { c.Get(&schema, query, "") },
		} {
			t.Run(cacheName+"/"+name, func(t *testing.T) {
				cache := graphql.NewPlanCache(test.options)
				first(cache)
				subscribeAll(t, graphql.Params{Schema: schema, PlanCache: cache, RequestString: test.second})
				if hits, misses := cache.HitsMisses(); hits != 1 || misses != 1 {
					t.Errorf("got %d hits and %d misses, want 1 and 1", hits, misses)
				}
			})
		}
	}
}

// A rule of the application may decide from what changes between requests, so
// each subscription runs it, once, and the cache does not keep what it decides.
func TestSubscribe_PlanCacheRunsTheRulesOfTheCaller(t *testing.T) {
	schema, _ := subscribeCacheSchema(t)
	const query = `subscription { tick(x: "1") { a } }`
	allowed, runs := true, 0
	rules := []graphql.ValidationRuleFn{func(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		runs++
		if !allowed {
			context.ReportError(errors.New("not allowed"))
		}
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{}}
	}}
	for name, options := range map[string]graphql.PlanCacheOptions{"text": {}, "normalized": {Normalize: true}} {
		for _, first := range []bool{true, false} {
			t.Run(fmt.Sprint(name, "/first allowed ", first), func(t *testing.T) {
				cache := graphql.NewPlanCache(options)
				params := graphql.Params{Schema: schema, PlanCache: cache, ValidationRules: rules, RequestString: query}
				runs = 0
				for i := 0; i < 5; i++ {
					allowed = (i%2 == 0) == first
					got := subscribeAll(t, params)
					if denied := strings.Contains(got, "not allowed"); denied == allowed || strings.Contains(got, `"tick"`) != allowed {
						t.Errorf("subscription %d, allowed %v: got %s", i, allowed, got)
					}
				}
				if hits, misses := cache.HitsMisses(); runs != 5 || hits != 4 || misses != 1 {
					t.Errorf("got %d runs, %d hits and %d misses, want 5, 4 and 1", runs, hits, misses)
				}
				allowed = true
				if result := graphql.Do(params); result.HasErrors() {
					t.Errorf("Do got the error of a subscription: %v", result.Errors)
				}
			})
		}
	}

	// The results are those without a cache for requests that are not run.
	for name, params := range map[string]graphql.Params{
		"not valid":   {RequestString: `subscription { tick { b } }`},
		"not planned": {RequestString: `subscription S { tick { a } }`, OperationName: "T"},
	} {
		for _, allow := range []bool{true, false} {
			t.Run(fmt.Sprint(name, "/allowed ", allow), func(t *testing.T) {
				allowed = allow
				params.Schema, params.ValidationRules = schema, rules
				want := subscribeAll(t, params)
				params.PlanCache = graphql.NewPlanCache(graphql.PlanCacheOptions{})
				for i := 0; i < 2; i++ {
					runs = 0
					if got := subscribeAll(t, params); got != want || runs != 1 {
						t.Errorf("subscription %d: got\n%s\nand %d runs, want 1 and\n%s", i, got, runs, want)
					}
				}
			})
		}
	}
}

// A subscription does not start with an entry made before AddFieldConfig, be
// it a plan or an error.
func TestSubscribe_PlanCacheAfterAddFieldConfig(t *testing.T) {
	schema, tick := subscribeCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	subscribe := func(query string) string {
		return subscribeAll(t, graphql.Params{Schema: schema, PlanCache: cache, RequestString: query})
	}
	subscribe(`subscription { tick { a } }`)
	if got := subscribe(`subscription { tick { added } }`); !strings.Contains(got, `Cannot query field`) {
		t.Fatalf("got %s, want an unknown field", got)
	}
	value := func(value string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return value, nil }}
	}
	tick.AddFieldConfig("a", value("replaced"))
	tick.AddFieldConfig("added", value("new"))
	for query, want := range map[string]string{
		`subscription { tick { a } }`:     `{"data":{"tick":{"a":"replaced"}}}`,
		`subscription { tick { added } }`: `{"data":{"tick":{"added":"new"}}}`,
	} {
		for call, wantHits := range []uint64{0, 1} {
			hitsBefore, missesBefore := cache.HitsMisses()
			if got := subscribe(query); got != want+"\n"+want {
				t.Errorf("%s: got\n%s\nwant twice\n%s", query, got, want)
			}
			hits, misses := cache.HitsMisses()
			if hits-hitsBefore != wantHits || misses-missesBefore != 1-wantHits {
				t.Errorf("%s, call %d: got %d hits and %d misses", query, call, hits-hitsBefore, misses-missesBefore)
			}
		}
	}
}

func TestSubscribe_PlanCacheConcurrent(t *testing.T) {
	schema, _ := subscribeCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x := fmt.Sprint(i)
			got := subscribeAll(t, graphql.Params{
				Schema: schema, PlanCache: cache, VariableValues: map[string]interface{}{"full": i%2 == 0},
				RequestString: `subscription ($full: Boolean!) { tick(x: "` + x + `") { a @include(if: $full) c: a(x: "` + x + `") } }`,
			})
			if want := "first " + x + " " + x; !strings.Contains(got, want) || strings.Contains(got, `"a"`) != (i%2 == 0) {
				t.Errorf("subscriber %d got %s", i, got)
			}
		}()
	}
	wg.Wait()
}
