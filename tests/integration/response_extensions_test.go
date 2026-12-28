package integration_test

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"weak"

	"github.com/gql-go/graphql"
)

// reportingSchema has fields that call report: one, a list of 50 items with a
// resolver and a batch resolver, and one that fails after it.
func reportingSchema(t *testing.T, config graphql.SchemaConfig, report func(p graphql.ResolveParams)) graphql.Schema {
	t.Helper()
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		report(p)
		return 1, nil
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"one": {Type: graphql.Int, Resolve: resolve},
		"batch": {Type: graphql.Int, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			for _, call := range calls {
				report(call)
			}
			return make([]graphql.BatchResult, len(calls))
		}},
	}})
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"one":   {Type: graphql.Int, Resolve: resolve, CacheHint: &graphql.CacheHint{MaxAge: time.Hour, Scope: graphql.CacheShared}},
		"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]int, 50), nil }},
		"fail": {Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			report(p)
			return nil, errors.New("failed")
		}},
	}})
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Every resolver, also at the same time and of a batch, adds to one list.
func TestResponseExtensions_ManyResolvers(t *testing.T) {
	for name, concurrency := range map[string]graphql.ConcurrencyConfig{"serial": {}, "concurrent": {Resolvers: true}} {
		schema := reportingSchema(t, graphql.SchemaConfig{Concurrency: concurrency}, func(p graphql.ResolveParams) {
			if !graphql.AppendResponseExtension(p, "fields", p.Info.FieldName) || !graphql.SetResponseExtension(p, "last", "x") {
				t.Errorf("%s: %v was refused", name, p.Info.Path.AsArray())
			}
		})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { one batch } }`})
		fields, _ := result.Extensions["fields"].([]interface{})
		count := map[interface{}]int{}
		for _, field := range fields {
			count[field]++
		}
		if want := map[interface{}]int{"one": 50, "batch": 50}; !reflect.DeepEqual(count, want) || result.Extensions["last"] != "x" || len(result.Extensions) != 2 {
			t.Errorf("%s: extensions %v, want the fields %v", name, result.Extensions, want)
		}
	}
}

// Field middleware, and the function that a resolver returned, write too, the
// latter also with what a loader fetched.
func TestResponseExtensions_MiddlewareAndFunctions(t *testing.T) {
	loader := graphql.NewLoader(func(_ context.Context, keys []string) []graphql.LoaderResult[int] {
		return make([]graphql.LoaderResult[int], len(keys))
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"loaded": {Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				load := loader.Thunk(p, "key")
				return func() (interface{}, error) {
					value, err := load()
					graphql.AppendResponseExtension(p, "seen", "function")
					return value, err
				}, nil
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				graphql.AppendResponseExtension(p, "seen", "middleware")
				return next(p)
			}, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ loaded }`})
	if got, want := resultJSON(t, result), `{"data":{"loaded":0},"extensions":{"seen":["middleware","function"]}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestResponseExtensions_SetAndAppend(t *testing.T) {
	set := func(value interface{}) func(p graphql.ResolveParams) bool {
		return func(p graphql.ResolveParams) bool { return graphql.SetResponseExtension(p, "key", value) }
	}
	add := func(value interface{}) func(p graphql.ResolveParams) bool {
		return func(p graphql.ResolveParams) bool { return graphql.AppendResponseExtension(p, "key", value) }
	}
	for name, c := range map[string]struct {
		calls []func(p graphql.ResolveParams) bool
		want  []bool
		json  string
	}{
		"nothing":          {json: `{"data":{"one":1}}`},
		"the last set":     {[]func(p graphql.ResolveParams) bool{set(1), set(2)}, []bool{true, true}, `{"data":{"one":1},"extensions":{"key":2}}`},
		"nil":              {[]func(p graphql.ResolveParams) bool{set(nil)}, []bool{true}, `{"data":{"one":1},"extensions":{"key":null}}`},
		"a list":           {[]func(p graphql.ResolveParams) bool{add(1), add(nil), add([]int{2})}, []bool{true, true, true}, `{"data":{"one":1},"extensions":{"key":[1,null,[2]]}}`},
		"set after append": {[]func(p graphql.ResolveParams) bool{add(1), set(2)}, []bool{true, true}, `{"data":{"one":1},"extensions":{"key":2}}`},
		"append after set": {[]func(p graphql.ResolveParams) bool{set(2), add(1)}, []bool{true, false}, `{"data":{"one":1},"extensions":{"key":2}}`},
	} {
		var got []bool
		schema := reportingSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
			for _, call := range c.calls {
				got = append(got, call(p))
			}
		})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`})
		if out := resultJSON(t, result); out != c.json || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %s, %v, want %s, %v", name, out, got, c.json, c.want)
		}
	}
}

// What a resolver reported before a failure is in the response with the error.
func TestResponseExtensions_WithErrors(t *testing.T) {
	schema := reportingSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) { graphql.AppendResponseExtension(p, "seen", p.Info.FieldName) })
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one fail }`})
	if len(result.Errors) != 1 || result.Data != nil && result.Data.(map[string]interface{}) != nil {
		t.Fatalf("data %v, errors %v", result.Data, result.Errors)
	}
	if want := map[string]interface{}{"seen": []interface{}{"one", "fail"}}; !reflect.DeepEqual(result.Extensions, want) {
		t.Errorf("got %v, want %v", result.Extensions, want)
	}
}

// resultExtension is an extension of the schema that has a result.
type resultExtension struct{ trailExtension }

func (e *resultExtension) Name() string                          { return "result" }
func (e *resultExtension) HasResult() bool                       { return true }
func (e *resultExtension) GetResult(context.Context) interface{} { return "of the extension" }

// The names of the extensions of the schema are theirs, with a result or not.
func TestResponseExtensions_NamesOfExtensions(t *testing.T) {
	schema := reportingSchema(t, graphql.SchemaConfig{Extensions: []graphql.Extension{
		&resultExtension{trailExtension{seen: map[string]string{}}}, &trailExtension{seen: map[string]string{}},
	}}, func(p graphql.ResolveParams) {
		for _, name := range []string{"result", "trail"} {
			if graphql.SetResponseExtension(p, name, 1) || graphql.AppendResponseExtension(p, name, 1) {
				t.Errorf("%s was taken", name)
			}
		}
		graphql.SetResponseExtension(p, "own", 1)
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`})
	if want := map[string]interface{}{"result": "of the extension", "own": 1}; !reflect.DeepEqual(result.Extensions, want) {
		t.Errorf("got %v, want %v", result.Extensions, want)
	}
}

// Each event of a subscription has its own entries, and the Subscribe function
// none.
func TestResponseExtensions_Subscription(t *testing.T) {
	refused := true
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.Int}}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"event": {
			Type: graphql.Int,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				graphql.AppendResponseExtension(p, "event", p.Source)
				return p.Source, nil
			},
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				refused = !graphql.SetResponseExtension(p, "subscribe", 1) && !graphql.AppendResponseExtension(p, "subscribe", 1)
				events := make(chan interface{}, 2)
				events <- 1
				events <- 2
				close(events)
				return events, nil
			},
		}}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for result := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { event }`, Context: context.Background()}) {
		got = append(got, resultJSON(t, result))
	}
	want := []string{`{"data":{"event":1},"extensions":{"event":[1]}}`, `{"data":{"event":2},"extensions":{"event":[2]}}`}
	if !reflect.DeepEqual(got, want) || !refused {
		t.Errorf("got %v, want %v; Subscribe was refused: %v", got, want, refused)
	}
}

// Without an execution, or once it has ended, nothing is written.
func TestResponseExtensions_OutsideAnExecution(t *testing.T) {
	refused := func(p graphql.ResolveParams) bool {
		return !graphql.SetResponseExtension(p, "late", 1) && !graphql.AppendResponseExtension(p, "late", 1)
	}
	if !refused(graphql.ResolveParams{}) {
		t.Error("params built by hand were not refused")
	}
	var kept graphql.ResolveParams
	schema := reportingSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		kept = p
		graphql.SetResponseExtension(p, "key", 1)
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`})
	if !refused(kept) || len(result.Extensions) != 1 {
		t.Errorf("a write after the execution was not refused: %v", result.Extensions)
	}
}

// ResolveParams that code keeps do not keep what was reported.
func TestResponseExtensions_KeptParams(t *testing.T) {
	var kept graphql.ResolveParams
	var value weak.Pointer[[64]byte]
	schema := reportingSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		kept = p
		big := new([64]byte)
		value = weak.Make(big)
		graphql.SetResponseExtension(p, "big", big)
	})
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`}); result.Extensions["big"] == nil {
		t.Fatalf("extensions %v", result.Extensions)
	}
	for i := 0; i < 10 && value.Value() != nil; i++ {
		runtime.GC()
	}
	if value.Value() != nil {
		t.Error("the params keep the value after the result is gone")
	}
	runtime.KeepAlive(kept)
}

// A resolver whose result was discarded writes to the response only when the
// call waits for it.
func TestResponseExtensions_DiscardedResolver(t *testing.T) {
	for _, wait := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			wrote := make(chan bool, 1)
			schema, err := graphql.NewSchema(graphql.SchemaConfig{
				Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
				Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"fail": {Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errors.New("failed") }},
					"slow": {Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						time.Sleep(time.Second)
						wrote <- graphql.SetResponseExtension(p, "slow", 1)
						return 1, nil
					}},
				}}),
			})
			if err != nil {
				t.Fatal(err)
			}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ fail slow }`, WaitForResolvers: wait})
			if written := <-wrote; written != wait || (len(result.Extensions) == 1) != wait || len(result.Errors) != 1 {
				t.Errorf("waiting %v: written %v, result %v", wait, written, result)
			}
		})
	}
}

// When the context of the request ends first, the result is its error alone, also
// when the call waits for the resolvers.
func TestResponseExtensions_EndedContext(t *testing.T) {
	for _, wait := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			schema := reportingSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
				if !graphql.SetResponseExtension(p, "before", 1) {
					t.Errorf("waiting %v: refused before the context ended", wait)
				}
				cancel()
				time.Sleep(time.Second)
				if graphql.SetResponseExtension(p, "after", 1) || graphql.AppendResponseExtension(p, "list", 1) {
					t.Errorf("waiting %v: written after the context ended", wait)
				}
			})
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`, Context: ctx, WaitForResolvers: wait})
			time.Sleep(2 * time.Second)
			if len(result.Errors) != 1 || !errors.Is(result.Errors[0].Cause(), context.Canceled) || result.Data != nil || result.Extensions != nil {
				t.Errorf("waiting %v: got %+v, want the error of the context alone", wait, result)
			}
		})
	}
}

// memoryStore is a ResponseStore that counts what it stores.
type memoryStore struct {
	mu     sync.Mutex
	values map[string][]byte
}

func (s *memoryStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.values[key]
	return append([]byte(nil), value...), ok, nil
}

func (s *memoryStore) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = append([]byte(nil), value...)
	return nil
}

// A result with entries of resolvers is not stored, and one without them is,
// whatever the extensions of the schema add.
func TestResponseExtensions_ResponseCache(t *testing.T) {
	for name, extensions := range map[string][]graphql.Extension{"no extension": nil, "extension": {&resultExtension{trailExtension{seen: map[string]string{}}}}} {
		report := true
		schema := reportingSchema(t, graphql.SchemaConfig{Extensions: extensions}, func(p graphql.ResolveParams) {
			if report {
				graphql.AppendResponseExtension(p, "warnings", "stale")
			}
		})
		cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: &memoryStore{values: map[string][]byte{}}, AllowExtensions: true})
		if err != nil {
			t.Fatal(err)
		}
		do := func() *graphql.Result {
			return graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`, ResponseCache: cache})
		}
		for range 2 {
			if result := do(); result.FromCache() || result.Extensions["warnings"] == nil {
				t.Errorf("%s: from the cache: %v, extensions %v", name, result.FromCache(), result.Extensions)
			}
		}
		if stored := cache.Stats().Stored; stored != 0 {
			t.Errorf("%s: %d results with warnings are stored", name, stored)
		}
		report = false
		do()
		if result := do(); !result.FromCache() || result.Extensions["warnings"] != nil {
			t.Errorf("%s: without warnings, from the cache: %v, extensions %v", name, result.FromCache(), result.Extensions)
		}
	}
}

// Requests that wait for an identical one whose result has entries run on their
// own.
func TestResponseExtensions_SingleFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		release := make(chan struct{})
		schema := reportingSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
			n := calls.Add(1)
			<-release
			graphql.SetResponseExtension(p, "call", n)
		})
		cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: &memoryStore{values: map[string][]byte{}}, SingleFlight: true})
		if err != nil {
			t.Fatal(err)
		}
		const n = 5
		results := make([]*graphql.Result, n)
		var wg sync.WaitGroup
		do := func(i int) {
			wg.Go(func() {
				results[i] = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`, ResponseCache: cache, Context: context.Background()})
			})
		}
		do(0)
		synctest.Wait()
		for i := 1; i < n; i++ {
			do(i)
		}
		synctest.Wait()
		// The others wait for the first, or they would be in the resolver.
		if calls.Load() != 1 {
			t.Errorf("the resolver ran %d times before the first request ended, want 1", calls.Load())
		}
		close(release)
		wg.Wait()
		seen := map[interface{}]bool{}
		for i, result := range results {
			call, ok := result.Extensions["call"].(int32)
			if !ok {
				t.Errorf("request %d has the extensions %v, want its call", i, result.Extensions)
			}
			seen[call] = true
		}
		if calls.Load() != n || len(seen) != n {
			t.Errorf("the resolver ran %d times, for the results of %d calls, want %d", calls.Load(), len(seen), n)
		}
	})
}

// A request that asks resolvers to report is no hit without the cache, and
// leaves what is stored alone.
func TestRequestExtensions_WithoutTheResponseCache(t *testing.T) {
	schema := reportingSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		if p.Info.RequestExtensions["trace"] == true {
			graphql.SetResponseExtension(p, "trace", "one")
		}
	})
	cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: &memoryStore{values: map[string][]byte{}}})
	if err != nil {
		t.Fatal(err)
	}
	cached := graphql.Params{Schema: schema, RequestString: `{ one }`, ResponseCache: cache}
	graphql.Do(cached)
	traced := cached
	traced.RequestExtensions = map[string]interface{}{"trace": true}
	if result := graphql.Do(traced); !result.FromCache() || result.Extensions != nil {
		t.Errorf("with the cache: from the cache %v, extensions %v, want a hit without any", result.FromCache(), result.Extensions)
	}
	traced.ResponseCache = nil
	if result := graphql.Do(traced); result.FromCache() || result.Extensions["trace"] != "one" {
		t.Errorf("without the cache: from the cache %v, extensions %v, want the trace", result.FromCache(), result.Extensions)
	}
	if result := graphql.Do(cached); !result.FromCache() {
		t.Error("the stored result is gone")
	}
}

// The extensions of a request are in the key of neither cache.
func TestRequestExtensions_AreNotInTheKeys(t *testing.T) {
	schema := reportingSchema(t, graphql.SchemaConfig{}, func(graphql.ResolveParams) {})
	plans := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: &memoryStore{values: map[string][]byte{}}})
	if err != nil {
		t.Fatal(err)
	}
	for i, extensions := range []map[string]interface{}{nil, {"a": 1}, {"a": 2}} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one }`, PlanCache: plans, ResponseCache: cache, RequestExtensions: extensions})
		if result.FromCache() != (i > 0) {
			t.Errorf("%v: from the cache: %v", extensions, result.FromCache())
		}
	}
	if hits, misses := plans.HitsMisses(); hits != 2 || misses != 1 {
		t.Errorf("the plan cache had %d hits and %d misses, want 2 and 1", hits, misses)
	}
}
