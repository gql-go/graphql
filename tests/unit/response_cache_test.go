package unit_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

// cacheStore is a ResponseStore in memory that can be made to fail.
type cacheStore struct {
	mu       sync.Mutex
	values   map[string][]byte
	ttls     map[string]time.Duration
	gets     int
	sets     int
	getErr   error
	setErr   error
	getPanic bool
	setPanic bool
	// getGate, when set, is called by Get before it reads.
	getGate func()
}

func newCacheStore() *cacheStore {
	return &cacheStore{values: map[string][]byte{}, ttls: map[string]time.Duration{}}
}

func (s *cacheStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	gate := s.getGate
	s.mu.Unlock()
	if gate != nil {
		gate()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets++
	if s.getPanic {
		panic("get")
	}
	if s.getErr != nil {
		return nil, false, s.getErr
	}
	value, ok := s.values[key]
	return append([]byte(nil), value...), ok, nil
}

func (s *cacheStore) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sets++
	if s.setPanic {
		panic("set")
	}
	if s.setErr != nil {
		return s.setErr
	}
	s.values[key] = append([]byte(nil), value...)
	s.ttls[key] = ttl
	return nil
}

func (s *cacheStore) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.values)
}

// only returns the single key of the store and its value.
func (s *cacheStore) only(t *testing.T) (string, []byte) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.values) != 1 {
		t.Fatalf("the store has %d entries, want 1", len(s.values))
	}
	for key, value := range s.values {
		return key, value
	}
	return "", nil
}

type cacheTenantKey struct{}

func cacheCtx(caller, tenant string) context.Context {
	ctx := context.Background()
	if caller != "" {
		ctx = context.WithValue(ctx, cacheCallerKey{}, caller)
	}
	if tenant != "" {
		ctx = context.WithValue(ctx, cacheTenantKey{}, tenant)
	}
	return ctx
}

func cacheScopes() map[graphql.CacheScope]func(context.Context) (string, bool) {
	return map[graphql.CacheScope]func(context.Context) (string, bool){
		graphql.CachePerCaller: func(ctx context.Context) (string, bool) {
			caller, ok := ctx.Value(cacheCallerKey{}).(string)
			return caller, ok
		},
		cacheTenant: func(ctx context.Context) (string, bool) {
			tenant, _ := ctx.Value(cacheTenantKey{}).(string)
			return tenant, true
		},
	}
}

func newResponseCache(t testing.TB, config graphql.ResponseCacheConfig) *graphql.ResponseCache {
	t.Helper()
	if config.Scopes == nil {
		config.Scopes = cacheScopes()
	}
	cache, err := graphql.NewResponseCache(config)
	if err != nil {
		t.Fatal(err)
	}
	return cache
}

func cacheJSON(t testing.TB, result *graphql.Result) string {
	t.Helper()
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func cacheStats(t *testing.T, cache *graphql.ResponseCache, want graphql.ResponseCacheStats) {
	t.Helper()
	if got := cache.Stats(); got != want {
		t.Errorf("stats = %+v\n       want %+v", got, want)
	}
}

// The cache keeps its own copy of the scope functions.
func TestNewResponseCache_CopiesScopes(t *testing.T) {
	scopes := cacheScopes()
	cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: newCacheStore(), Scopes: scopes})
	if err != nil {
		t.Fatal(err)
	}
	clear(scopes)
	params := graphql.Params{
		Schema: cacheSchema(t, &cacheCalls{}), RequestString: `{ flag }`, Context: cacheCtx("ana", "t1"), ResponseCache: cache,
	}
	graphql.Do(params)
	if !graphql.Do(params).FromCache() {
		t.Error("clearing the caller's map removed the cache's scope functions")
	}
}

func TestNewResponseCache_Errors(t *testing.T) {
	scope := func(context.Context) (string, bool) { return "x", true }
	cases := []struct {
		name   string
		config graphql.ResponseCacheConfig
		want   string
	}{
		{"no store", graphql.ResponseCacheConfig{}, "Store is nil"},
		{"a function for shared", graphql.ResponseCacheConfig{
			Store:  newCacheStore(),
			Scopes: map[graphql.CacheScope]func(context.Context) (string, bool){graphql.CacheShared: scope},
		}, "CacheShared"},
		{"a nil function", graphql.ResponseCacheConfig{
			Store:  newCacheStore(),
			Scopes: map[graphql.CacheScope]func(context.Context) (string, bool){cacheTenant: nil},
		}, `scope "tenant" is nil`},
	}
	for _, c := range cases {
		cache, err := graphql.NewResponseCache(c.config)
		if cache != nil || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: cache = %v, err = %v, want an error with %q", c.name, cache, err, c.want)
		}
	}
	var none *graphql.ResponseCache
	if none.Stats() != (graphql.ResponseCacheStats{}) || none.CheckSchema(nil) != nil {
		t.Error("a nil cache has stats or schema errors")
	}
}

func TestResponseCache_HitServesTheStoredBytes(t *testing.T) {
	calls := &cacheCalls{}
	schema := cacheSchema(t, calls)
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store})
	params := graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, ResponseCache: cache}

	miss := graphql.Do(params)
	if miss.FromCache() || miss.HasErrors() {
		t.Fatalf("first result: FromCache = %v, errors = %v", miss.FromCache(), miss.Errors)
	}
	hit := graphql.Do(params)
	if !hit.FromCache() {
		t.Fatal("the second result did not come from the cache")
	}
	if calls.countries.Load() != 1 {
		t.Errorf("the resolver ran %d times, want 1", calls.countries.Load())
	}
	const want = `{"data":{"countries":[{"code":"BR"},{"code":"PT"}]}}`
	if got := cacheJSON(t, miss); got != want {
		t.Errorf("miss = %s", got)
	}
	if got := cacheJSON(t, hit); got != want {
		t.Errorf("hit = %s", got)
	}
	key, value := store.only(t)
	if raw, ok := hit.Data.(json.RawMessage); !ok || string(raw) != string(value) {
		t.Errorf("Data = %T %s, want the stored bytes as a json.RawMessage", hit.Data, hit.Data)
	}
	if len(key) != 64 {
		t.Errorf("key = %q, want a SHA-256 in hexadecimal", key)
	}
	if ttl := store.ttls[key]; ttl != 30*time.Minute {
		t.Errorf("ttl = %v, want the policy's MaxAge", ttl)
	}
	cacheStats(t, cache, graphql.ResponseCacheStats{Hits: 1, Misses: 1, Stored: 1})
}

func TestResponseCache_KeyStability(t *testing.T) {
	const withVariable = `query ($o: Filter) { echo(v: 1, o: $o) }`
	ordered := func(keys ...string) map[string]interface{} {
		filter := map[string]interface{}{}
		for _, key := range keys {
			filter[key] = map[string]int{"a": 1, "b": 2}[key]
		}
		return map[string]interface{}{"o": filter}
	}
	type request struct {
		query     string
		variables map[string]interface{}
	}
	cases := []struct {
		name     string
		requests []request
		keys     int
	}{
		{"another layout", []request{{query: `{ echo(v: 1) }`}, {query: "{\n  echo( v:1 )\n}"}}, 1},
		{"another literal", []request{{query: `{ echo(v: 1) }`}, {query: `{ echo(v: 2) }`}}, 2},
		{"a literal and a variable", []request{
			{query: `query ($v: Int) { echo(v: $v) }`, variables: map[string]interface{}{"v": 1}},
			{query: `query ($v: Int) { echo(v: $v) }`, variables: map[string]interface{}{"v": 2}},
		}, 2},
		{"variables in another order", []request{
			{withVariable, ordered("a", "b")},
			{withVariable, ordered("b", "a")},
		}, 1},
		{"a variable the operation does not declare", []request{
			{withVariable, ordered("a", "b")},
			{withVariable, map[string]interface{}{"o": ordered("a", "b")["o"], "unused": 7}},
		}, 1},
		{"another variable value", []request{
			{withVariable, ordered("a", "b")},
			{withVariable, ordered("a")},
		}, 2},
		{"another operation name", []request{{query: `query A { echo(v: 1) }`}, {query: `query B { echo(v: 1) }`}}, 2},
	}
	for _, normalize := range []bool{true, false} {
		for _, c := range cases {
			name := c.name
			if !normalize {
				name += ", plan cache without normalization"
			}
			t.Run(name, func(t *testing.T) {
				calls := &cacheCalls{}
				schema := cacheSchema(t, calls)
				store := newCacheStore()
				cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store})
				plans := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
				for _, r := range c.requests {
					result := graphql.Do(graphql.Params{
						Schema: schema, RequestString: r.query, VariableValues: r.variables,
						PlanCache: plans, ResponseCache: cache,
					})
					if result.HasErrors() {
						t.Fatal(result.Errors)
					}
				}
				if store.len() != c.keys || int(calls.echo.Load()) != c.keys {
					t.Errorf("%d keys and %d executions, want %d of each", store.len(), calls.echo.Load(), c.keys)
				}
			})
		}
	}
}

func TestResponseCache_NotCached(t *testing.T) {
	scopesWithout := func(level graphql.CacheScope) map[graphql.CacheScope]func(context.Context) (string, bool) {
		scopes := cacheScopes()
		delete(scopes, level)
		return scopes
	}
	cases := []struct {
		name   string
		config graphql.ResponseCacheConfig
		params graphql.Params
		calls  *cacheCalls
		want   graphql.ResponseCacheStats
		errors bool
	}{
		{
			name:   "a result that panics when encoded",
			params: graphql.Params{RequestString: `{ nan }`},
			calls:  &cacheCalls{nanValue: cachePanicsInJSON{}},
			want:   graphql.ResponseCacheStats{Misses: 2},
		},
		{
			name:   "a mutation",
			params: graphql.Params{RequestString: `mutation { bump }`},
			want:   graphql.ResponseCacheStats{Uncacheable: 2},
		},
		{
			name:   "a field without a hint",
			params: graphql.Params{RequestString: `{ plain }`},
			want:   graphql.ResponseCacheStats{Uncacheable: 2},
		},
		{
			name:   "a result with errors",
			params: graphql.Params{RequestString: `{ fails countries { code } }`},
			want:   graphql.ResponseCacheStats{Misses: 2},
			errors: true,
		},
		{
			name:   "the scope function declines",
			params: graphql.Params{RequestString: `{ me { name } }`, Context: cacheCtx("", "t1")},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name:   "an empty scope",
			params: graphql.Params{RequestString: `{ flag }`, Context: cacheCtx("ana", "")},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name: "a scope function that panics",
			config: graphql.ResponseCacheConfig{Scopes: map[graphql.CacheScope]func(context.Context) (string, bool){
				cacheTenant: func(context.Context) (string, bool) { panic("scope") },
			}},
			params: graphql.Params{RequestString: `{ flag }`},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name:   "a scope level without a function",
			config: graphql.ResponseCacheConfig{Scopes: scopesWithout(cacheTenant)},
			params: graphql.Params{RequestString: `{ flag }`, Context: cacheCtx("ana", "t1")},
			want:   graphql.ResponseCacheStats{Misconfigured: 2},
		},
		{
			name:   "per caller without a function",
			config: graphql.ResponseCacheConfig{Scopes: scopesWithout(graphql.CachePerCaller)},
			params: graphql.Params{RequestString: `{ me { name } }`, Context: cacheCtx("ana", "t1")},
			want:   graphql.ResponseCacheStats{Misconfigured: 2},
		},
		{
			name:   "a root value",
			params: graphql.Params{RequestString: `{ countries { code } }`, Root: "root"},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name:   "a root object",
			params: graphql.Params{RequestString: `{ countries { code } }`, RootObject: map[string]interface{}{"user": "ana"}},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name: "Version fails",
			config: graphql.ResponseCacheConfig{Version: func(context.Context, graphql.CacheSelection) (string, error) {
				return "", errors.New("no versions")
			}},
			params: graphql.Params{RequestString: `{ countries { code } }`},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name: "Version panics",
			config: graphql.ResponseCacheConfig{Version: func(context.Context, graphql.CacheSelection) (string, error) {
				panic("version")
			}},
			params: graphql.Params{RequestString: `{ countries { code } }`},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name: "variables that cannot be encoded",
			params: graphql.Params{
				RequestString:  `query ($v: Int) { echo(v: $v) }`,
				VariableValues: map[string]interface{}{"v": func() {}},
			},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
			errors: true,
		},
		{
			name: "variables that panic when encoded",
			params: graphql.Params{
				RequestString:  `query ($v: Int) { echo(v: $v) }`,
				VariableValues: map[string]interface{}{"v": cachePanicsInJSON{}},
			},
			want:   graphql.ResponseCacheStats{Bypassed: 2},
			errors: true,
		},
		{
			name: "variables that contain themselves",
			params: graphql.Params{
				RequestString:  `query ($v: Raw) { kind(v: $v) }`,
				VariableValues: map[string]interface{}{"v": cacheCyclic()},
			},
			want: graphql.ResponseCacheStats{Bypassed: 2},
		},
		{
			name:   "a result that cannot be encoded",
			params: graphql.Params{RequestString: `{ nan }`},
			want:   graphql.ResponseCacheStats{Misses: 2},
		},
		{
			name:   "a result larger than MaxValueBytes",
			config: graphql.ResponseCacheConfig{MaxValueBytes: 10},
			params: graphql.Params{RequestString: `{ countries { code } }`},
			want:   graphql.ResponseCacheStats{Misses: 2},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := newCacheStore()
			c.config.Store = store
			cache := newResponseCache(t, c.config)
			if c.calls == nil {
				c.calls = &cacheCalls{}
			}
			c.params.Schema = cacheSchema(t, c.calls)
			c.params.ResponseCache = cache
			for range 2 {
				result := graphql.Do(c.params)
				if result.FromCache() || result.HasErrors() != c.errors {
					t.Fatalf("FromCache = %v, errors = %v", result.FromCache(), result.Errors)
				}
			}
			if store.len() != 0 {
				t.Errorf("the store has %d entries, want none", store.len())
			}
			cacheStats(t, cache, c.want)
		})
	}
}

// cacheCyclic returns a list that contains itself.
func cacheCyclic() []interface{} {
	list := make([]interface{}, 1)
	list[0] = list
	return list
}

type cachePanicsInJSON struct{}

func (cachePanicsInJSON) MarshalJSON() ([]byte, error) { panic("marshal") }

func TestResponseCache_AllowRootAndNoLimit(t *testing.T) {
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore(), AllowRoot: true, MaxValueBytes: -1})
	params := graphql.Params{
		Schema: cacheSchema(t, &cacheCalls{}), RequestString: `{ countries { code } }`,
		Root: "root", ResponseCache: cache,
	}
	graphql.Do(params)
	if !graphql.Do(params).FromCache() {
		t.Error("a request with a root was not cached with AllowRoot")
	}
}

// Values that encode to the same JSON may be coerced differently by a
// scalar, so their Go types keep them apart.
func TestResponseCache_VariablesOfAnotherGoType(t *testing.T) {
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
	do := func(value interface{}) (string, bool) {
		result := graphql.Do(graphql.Params{
			Schema: cacheSchema(t, &cacheCalls{}), RequestString: `query ($v: Raw) { kind(v: $v) }`,
			VariableValues: map[string]interface{}{"v": value}, ResponseCache: cache,
		})
		return cacheJSON(t, result), result.FromCache()
	}
	if got, _ := do(1); got != `{"data":{"kind":"int"}}` {
		t.Errorf("int: %s", got)
	}
	if got, fromCache := do(float64(1)); got != `{"data":{"kind":"float64"}}` || fromCache {
		t.Errorf("float64: %s, from the cache: %v", got, fromCache)
	}
	if got, fromCache := do(1); got != `{"data":{"kind":"int"}}` || !fromCache {
		t.Errorf("int again: %s, from the cache: %v", got, fromCache)
	}
	// Strings that differ only in bytes that are not UTF-8, which JSON
	// would write alike.
	do("\xff")
	if _, fromCache := do("\xfe"); fromCache {
		t.Error("another invalid byte hit")
	}
	// A nil list and an empty one.
	do([]interface{}(nil))
	if _, fromCache := do([]interface{}{}); fromCache {
		t.Error("an empty list hit the entry of a nil one")
	}
	do(map[string]interface{}(nil))
	if _, fromCache := do(map[string]interface{}{}); fromCache {
		t.Error("an empty map hit the entry of a nil one")
	}
	// Inside lists and maps too.
	do([]interface{}{map[string]interface{}{"a": 1}, nil})
	if _, fromCache := do([]interface{}{map[string]interface{}{"a": float64(1)}, nil}); fromCache {
		t.Error("a nested value of another type hit")
	}
	if _, fromCache := do([]interface{}{map[string]interface{}{"a": 1}, nil}); !fromCache {
		t.Error("the same nested value missed")
	}
}

// A hint whose MaxAge changed, with the same schema otherwise, does not
// reach the entries stored for the time it gave before.
func TestResponseCache_MaxAgeEntersTheKey(t *testing.T) {
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store})
	do := func(maxAge time.Duration) bool {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"x": {
					Type:      graphql.Int,
					CacheHint: &graphql.CacheHint{MaxAge: maxAge, Scope: graphql.CacheShared},
					Resolve:   func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
				},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x }`, ResponseCache: cache}).FromCache()
	}
	do(time.Hour)
	if do(time.Minute) {
		t.Error("an entry stored for an hour was served under a hint of a minute")
	}
	if !do(time.Minute) || !do(time.Hour) {
		t.Error("the same MaxAge missed")
	}
}

// A request whose context ended gets the context's error, as without a
// cache, even when the store answers.
func TestResponseCache_HitAfterTheContextEnded(t *testing.T) {
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store})
	ctx, cancel := context.WithCancel(context.Background())
	params := graphql.Params{
		Schema: cacheSchema(t, &cacheCalls{}), RequestString: `{ countries { code } }`, Context: ctx, ResponseCache: cache,
	}
	graphql.Do(params)
	store.getGate = cancel
	result := graphql.Do(params)
	if result.FromCache() || len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
		t.Errorf("result = %s, from the cache: %v", cacheJSON(t, result), result.FromCache())
	}
}

// TestResponseCacheVariablesCostIsLinear serves a request with variables of
// two sizes from the cache and requires the cost of its key to grow
// linearly with them.
func TestResponseCacheVariablesCostIsLinear(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	shapes := map[string]func(n int) interface{}{
		"a long list": func(n int) interface{} {
			list := make([]interface{}, n)
			for i := range list {
				list[i] = i
			}
			return list
		},
		"a wide map": func(n int) interface{} {
			wide := make(map[string]interface{}, n)
			for i := range n {
				wide["k"+strconv.Itoa(i)] = "v"
			}
			return wide
		},
		"nested lists": func(n int) interface{} {
			var nested interface{} = "leaf"
			for range min(n, 900) {
				nested = []interface{}{nested}
			}
			return []interface{}{nested, make([]interface{}, n)}
		},
	}
	for name, shape := range shapes {
		t.Run(name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, 4000, func(n int) func() {
				cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
				params := graphql.Params{
					Schema: schema, RequestString: `query ($v: Raw) { kind(v: $v) }`,
					VariableValues: map[string]interface{}{"v": shape(n)},
					PlanCache:      graphql.NewPlanCache(graphql.PlanCacheOptions{}), ResponseCache: cache,
				}
				graphql.Do(params)
				return func() {
					if !graphql.Do(params).FromCache() {
						t.Fatalf("size %d missed", n)
					}
				}
			})
		})
	}
}

// A resolver can tell no root from an empty map, so the two do not share
// an entry.
func TestResponseCache_NilAndEmptyRoot(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store})
	plan := cachePlan(t, &schema, `{ countries { code } }`)
	do := func(root interface{}) bool {
		return graphql.ExecutePlan(plan, graphql.ExecuteParams{Root: root, ResponseCache: cache}).FromCache()
	}
	do(nil)
	if do(map[string]interface{}{}) {
		t.Error("an empty map as the root hit the entry of no root")
	}
	if do(map[string]interface{}(nil)) {
		t.Error("a nil map as the root hit the entry of an empty one")
	}
	// An empty root does not reach what a cache with AllowRoot stored for
	// a root with values.
	allowing := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, AllowRoot: true})
	graphql.ExecutePlan(plan, graphql.ExecuteParams{Root: map[string]interface{}{"user": "ana"}, ResponseCache: allowing})
	if stored := store.len(); stored != 4 {
		t.Errorf("%d entries, want one for each kind of root", stored)
	}
	if !do(map[string]interface{}{}) || !do(nil) || !do(map[string]interface{}(nil)) {
		t.Error("the same root missed")
	}
}

func TestResponseCache_CheckSchema(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	if err := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()}).CheckSchema(&schema); err != nil {
		t.Errorf("every level has a function, got %v", err)
	}
	cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: newCacheStore()})
	if err != nil {
		t.Fatal(err)
	}
	err = cache.CheckSchema(&schema)
	if err == nil {
		t.Fatal("no error for a schema with scoped hints and no scope function")
	}
	const want = `graphql: Query.flag is cached with scope "tenant", which has no function in ResponseCacheConfig.Scopes
graphql: Query.me is cached with scope "", which has no function in ResponseCacheConfig.Scopes
graphql: User is cached with scope "", which has no function in ResponseCacheConfig.Scopes`
	if err.Error() != want {
		t.Errorf("error:\n%v\nwant:\n%v", err, want)
	}
}

func TestResponseCache_ScopesKeepCallersApart(t *testing.T) {
	calls := &cacheCalls{}
	schema := cacheSchema(t, calls)
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
	do := func(query, caller, tenant string) (string, bool) {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: cacheCtx(caller, tenant), ResponseCache: cache})
		return cacheJSON(t, result), result.FromCache()
	}

	ana, _ := do(`{ me { name } }`, "ana", "t1")
	bia, fromCache := do(`{ me { name } }`, "bia", "t1")
	if fromCache || ana == bia || !strings.Contains(bia, "name of bia") {
		t.Errorf("bia got %s, from the cache: %v", bia, fromCache)
	}
	if again, fromCache := do(`{ me { name } }`, "ana", "t2"); !fromCache || again != ana {
		t.Errorf("ana got %s, from the cache: %v", again, fromCache)
	}

	// A level of the application is shared by its callers only.
	do(`{ flag }`, "ana", "t1")
	if _, fromCache := do(`{ flag }`, "bia", "t1"); !fromCache {
		t.Error("another caller of the tenant missed")
	}
	if _, fromCache := do(`{ flag }`, "bia", "t2"); fromCache {
		t.Error("another tenant hit")
	}

	// Both levels enter the key of a response that selects both.
	do(`{ flag me { name } }`, "ana", "t1")
	for _, other := range [][2]string{{"bia", "t1"}, {"ana", "t2"}} {
		if _, fromCache := do(`{ flag me { name } }`, other[0], other[1]); fromCache {
			t.Errorf("caller %v in tenant %v hit the entry of ana in t1", other[0], other[1])
		}
	}
	if _, fromCache := do(`{ flag me { name } }`, "ana", "t1"); !fromCache {
		t.Error("the same caller and tenant missed")
	}
}

func TestResponseCache_VersionMakesEntriesUnreachable(t *testing.T) {
	calls := &cacheCalls{}
	var (
		mu       sync.Mutex
		versions = map[string]int{}
		seen     graphql.CacheSelection
	)
	cache := newResponseCache(t, graphql.ResponseCacheConfig{
		Store: newCacheStore(),
		Version: func(_ context.Context, selection graphql.CacheSelection) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seen = selection
			var version strings.Builder
			for _, name := range selection.Types {
				version.WriteString(name + "=" + strings.Repeat("i", versions[name]) + ";")
			}
			return version.String(), nil
		},
	})
	params := graphql.Params{Schema: cacheSchema(t, calls), RequestString: `{ countries { code } }`, ResponseCache: cache}
	graphql.Do(params)
	if !graphql.Do(params).FromCache() {
		t.Fatal("the same version missed")
	}
	if want := []string{"Country", "Query"}; !reflect.DeepEqual(seen.Types, want) {
		t.Errorf("Version saw the types %q, want %q", seen.Types, want)
	}

	mu.Lock()
	versions["Country"]++
	mu.Unlock()
	if graphql.Do(params).FromCache() {
		t.Error("an entry of the old version was served")
	}
	if !graphql.Do(params).FromCache() || calls.countries.Load() != 2 {
		t.Errorf("the new version was not cached: %d executions", calls.countries.Load())
	}

	mu.Lock()
	versions["User"]++
	mu.Unlock()
	if !graphql.Do(params).FromCache() {
		t.Error("the version of a type that is not selected changed the key")
	}
}

func TestResponseCache_NamespaceAndSchemaEnterTheKey(t *testing.T) {
	store := newCacheStore()
	const query = `{ countries { code } }`
	first := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, Namespace: "build-1"})
	graphql.Do(graphql.Params{Schema: cacheSchema(t, &cacheCalls{}), RequestString: query, ResponseCache: first})

	// Another process with the same schema and namespace reaches the entry.
	same := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, Namespace: "build-1"})
	if !graphql.Do(graphql.Params{Schema: cacheSchema(t, &cacheCalls{}), RequestString: query, ResponseCache: same}).FromCache() {
		t.Error("the same schema built again missed")
	}
	other := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, Namespace: "build-2"})
	if graphql.Do(graphql.Params{Schema: cacheSchema(t, &cacheCalls{}), RequestString: query, ResponseCache: other}).FromCache() {
		t.Error("another namespace hit")
	}

	changed := cacheSchema(t, &cacheCalls{})
	if err := changed.AppendType(graphql.NewObject(graphql.ObjectConfig{
		Name: "Extra", Fields: graphql.Fields{"x": {Type: graphql.String}},
	})); err != nil {
		t.Fatal(err)
	}
	if graphql.Do(graphql.Params{Schema: changed, RequestString: query, ResponseCache: same}).FromCache() {
		t.Error("a schema with another type hit the entry of the old one")
	}
}

func TestResponseCache_ManySchemas(t *testing.T) {
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store})
	// More schema generations than the cache keeps fingerprints of, each
	// with a type of its own.
	for i := range 10 {
		schema := cacheSchema(t, &cacheCalls{})
		if err := schema.AppendType(graphql.NewObject(graphql.ObjectConfig{
			Name: "Extra" + strings.Repeat("x", i), Fields: graphql.Fields{"x": {Type: graphql.String}},
		})); err != nil {
			t.Fatal(err)
		}
		params := graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, ResponseCache: cache}
		graphql.Do(params)
		if !graphql.Do(params).FromCache() {
			t.Errorf("schema %d missed its own entry", i)
		}
	}
	if store.len() != 10 {
		t.Errorf("%d entries, want one for each schema", store.len())
	}
}

func TestResponseCache_StoreErrorsFallBackToExecution(t *testing.T) {
	const want = `{"data":{"countries":[{"code":"BR"},{"code":"PT"}]}}`
	down := errors.New("store down")
	cases := []struct {
		name   string
		break_ func(*cacheStore)
		sets   int
	}{
		{"Get fails", func(s *cacheStore) { s.getErr = down }, 0},
		{"Get panics", func(s *cacheStore) { s.getPanic = true }, 0},
		{"Set fails", func(s *cacheStore) { s.setErr = down }, 2},
		{"Set panics", func(s *cacheStore) { s.setPanic = true }, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := &cacheCalls{}
			store := newCacheStore()
			c.break_(store)
			cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store})
			params := graphql.Params{Schema: cacheSchema(t, calls), RequestString: `{ countries { code } }`, ResponseCache: cache}
			for range 2 {
				result := graphql.Do(params)
				if got := cacheJSON(t, result); got != want || result.FromCache() {
					t.Errorf("result = %s, from the cache: %v", got, result.FromCache())
				}
			}
			if calls.countries.Load() != 2 || store.sets != c.sets {
				t.Errorf("%d executions and %d calls of Set, want 2 and %d", calls.countries.Load(), store.sets, c.sets)
			}
			cacheStats(t, cache, graphql.ResponseCacheStats{Misses: 2, StoreErrors: 2})
		})
	}

	t.Run("a stored value that is not JSON", func(t *testing.T) {
		for _, decode := range []bool{false, true} {
			calls := &cacheCalls{}
			store := newCacheStore()
			cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, DecodeHits: decode})
			params := graphql.Params{Schema: cacheSchema(t, calls), RequestString: `{ countries { code } }`, ResponseCache: cache}
			graphql.Do(params)
			key, _ := store.only(t)
			// Cut short, empty, and JSON that is not the data of an
			// operation.
			for _, bad := range []string{`{"countries":`, ``, `[]`, `{} {}`, `{}}`} {
				store.values[key] = []byte(bad)
				result := graphql.Do(params)
				if got := cacheJSON(t, result); got != want || result.FromCache() {
					t.Errorf("%q: result = %s, from the cache: %v", bad, got, result.FromCache())
				}
				// The execution stored a good value over the bad one.
				if !graphql.Do(params).FromCache() {
					t.Errorf("%q was not replaced", bad)
				}
			}
			cacheStats(t, cache, graphql.ResponseCacheStats{Hits: 5, Misses: 6, Stored: 6, StoreErrors: 5})
		}
	})
}

func TestResponseCache_NoMemorySharedWithALiveResult(t *testing.T) {
	const want = `{"data":{"countries":[{"code":"BR"},{"code":"PT"}]}}`
	t.Run("raw", func(t *testing.T) {
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
		params := graphql.Params{Schema: cacheSchema(t, &cacheCalls{}), RequestString: `{ countries { code } }`, ResponseCache: cache}
		live := graphql.Do(params)
		// Changing the live result changes no later one.
		live.Data.(map[string]interface{})["countries"].([]interface{})[0].(map[string]interface{})["code"] = "changed"
		first, second := graphql.Do(params), graphql.Do(params)
		firstRaw, secondRaw := first.Data.(json.RawMessage), second.Data.(json.RawMessage)
		if &firstRaw[0] == &secondRaw[0] {
			t.Fatal("two hits hold the same bytes")
		}
		for i := range firstRaw {
			firstRaw[i] = 'x'
		}
		if got := cacheJSON(t, second); got != want {
			t.Errorf("a hit changed with another: %s", got)
		}
		if got := cacheJSON(t, graphql.Do(params)); got != want {
			t.Errorf("a later hit = %s", got)
		}
	})
	t.Run("decoded", func(t *testing.T) {
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore(), DecodeHits: true})
		params := graphql.Params{
			Schema: cacheSchema(t, &cacheCalls{}), RequestString: `{ countries { code } echo(v: 7) }`, ResponseCache: cache,
		}
		graphql.Do(params)
		first := graphql.Do(params)
		data, ok := first.Data.(map[string]interface{})
		if !ok || !first.FromCache() {
			t.Fatalf("Data = %T, from the cache: %v", first.Data, first.FromCache())
		}
		if data["echo"] != json.Number("7") {
			t.Errorf("echo = %#v, want a json.Number", data["echo"])
		}
		data["countries"].([]interface{})[0].(map[string]interface{})["code"] = "changed"
		const want = `{"data":{"countries":[{"code":"BR"},{"code":"PT"}],"echo":7}}`
		if got := cacheJSON(t, graphql.Do(params)); got != want {
			t.Errorf("a hit changed with another: %s", got)
		}
	})
}

// cacheGate holds the slow field until release is closed, and tells when a
// call arrives.
type cacheGate struct {
	arrived chan struct{}
	release chan struct{}
}

func newCacheGate(calls *cacheCalls, buffer int) *cacheGate {
	gate := &cacheGate{arrived: make(chan struct{}, buffer), release: make(chan struct{})}
	calls.slowGate = func() {
		gate.arrived <- struct{}{}
		<-gate.release
	}
	return gate
}

// The subtests run in a synctest bubble, where synctest.Wait returns once
// every other request is blocked: the leader in the gate and the others
// waiting for it. Each request has a context made in the bubble, since a
// request also waits for its context.
func TestResponseCache_ConcurrentIdenticalRequests(t *testing.T) {
	const n = 8
	bubble := func(name string, test func(t *testing.T, ctx context.Context)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				test(t, ctx)
			})
		})
	}
	const slowResult = `{"data":{"slow":"done"}}`

	bubble("single flight shares one execution", func(t *testing.T, ctx context.Context) {
		calls := &cacheCalls{}
		gate := newCacheGate(calls, n)
		schema := cacheSchema(t, calls)
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore(), SingleFlight: true})
		results := make([]*graphql.Result, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				results[i] = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow }`, Context: ctx, ResponseCache: cache})
			})
		}
		<-gate.arrived
		synctest.Wait()
		close(gate.release)
		wg.Wait()

		if calls.slow.Load() != 1 {
			t.Errorf("the resolver ran %d times, want 1", calls.slow.Load())
		}
		cacheStats(t, cache, graphql.ResponseCacheStats{Misses: 1, Shared: n - 1, Stored: 1})
		live := 0
		for _, result := range results {
			if got := cacheJSON(t, result); got != slowResult {
				t.Errorf("result = %s", got)
			}
			raw, ok := result.Data.(json.RawMessage)
			if !ok {
				live++
				continue
			}
			// Every follower holds bytes of its own.
			for i := range raw {
				raw[i] = 'x'
			}
		}
		if live != 1 {
			t.Errorf("%d results were executed, want 1", live)
		}
	})

	bubble("without single flight each one executes", func(t *testing.T, ctx context.Context) {
		calls := &cacheCalls{}
		gate := newCacheGate(calls, n)
		schema := cacheSchema(t, calls)
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
		var wg sync.WaitGroup
		for range n {
			wg.Go(func() {
				graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow }`, Context: ctx, ResponseCache: cache})
			})
		}
		for range n {
			<-gate.arrived
		}
		close(gate.release)
		wg.Wait()
		if calls.slow.Load() != n {
			t.Errorf("the resolver ran %d times, want %d", calls.slow.Load(), n)
		}
		cacheStats(t, cache, graphql.ResponseCacheStats{Misses: n, Stored: n})
	})

	bubble("single flight shares one lookup of a stored result", func(t *testing.T, ctx context.Context) {
		calls := &cacheCalls{}
		schema := cacheSchema(t, calls)
		store := newCacheStore()
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, SingleFlight: true})
		params := graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, Context: ctx, ResponseCache: cache}
		graphql.Do(params)

		arrived, release := make(chan struct{}, n), make(chan struct{})
		store.mu.Lock()
		store.gets = 0
		store.getGate = func() {
			arrived <- struct{}{}
			<-release
		}
		store.mu.Unlock()
		results := make([]*graphql.Result, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { results[i] = graphql.Do(params) })
		}
		<-arrived
		synctest.Wait()
		close(release)
		wg.Wait()
		for _, result := range results {
			if got := cacheJSON(t, result); got != `{"data":{"countries":[{"code":"BR"},{"code":"PT"}]}}` || !result.FromCache() {
				t.Errorf("result = %s, from the cache: %v", got, result.FromCache())
			}
			// Every result holds bytes of its own.
			raw := result.Data.(json.RawMessage)
			for i := range raw {
				raw[i] = 'x'
			}
		}
		if store.gets != 1 || calls.countries.Load() != 1 {
			t.Errorf("%d lookups and %d executions, want 1 of each", store.gets, calls.countries.Load())
		}
		cacheStats(t, cache, graphql.ResponseCacheStats{Hits: 1, Misses: 1, Shared: n - 1, Stored: 1})
	})

	bubble("a result that cannot be cached is not shared", func(t *testing.T, ctx context.Context) {
		calls := &cacheCalls{}
		gate := newCacheGate(calls, n)
		schema := cacheSchema(t, calls)
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore(), SingleFlight: true})
		results := make([]*graphql.Result, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				results[i] = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow fails }`, Context: ctx, ResponseCache: cache})
			})
		}
		<-gate.arrived
		synctest.Wait()
		close(gate.release)
		// The others execute once the leader's errors release them.
		for range n - 1 {
			<-gate.arrived
		}
		wg.Wait()
		if calls.fails.Load() != n {
			t.Errorf("the failing resolver ran %d times, want %d", calls.fails.Load(), n)
		}
		for _, result := range results {
			if !result.HasErrors() || result.FromCache() {
				t.Errorf("errors = %v, from the cache: %v", result.Errors, result.FromCache())
			}
		}
		cacheStats(t, cache, graphql.ResponseCacheStats{Misses: n})
	})

	// The leader waits for its hooks before it releases the flight, so a
	// hook that ran the same request and joined it would wait forever; in
	// a bubble that is a deadlock, which fails the test.
	bubble("a hook that runs the same request does not wait for it", func(t *testing.T, ctx context.Context) {
		type nested struct{}
		calls := &cacheCalls{}
		schema := cacheSchema(t, calls)
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore(), SingleFlight: true, AllowExtensions: true})
		var inner *graphql.Result
		schema.AddExtensions(&cacheExtension{finish: func(ctx context.Context, _ *graphql.Result) {
			if ctx.Value(nested{}) != nil {
				return
			}
			inner = graphql.Do(graphql.Params{
				Schema: schema, RequestString: `{ countries { code } }`,
				Context: context.WithValue(ctx, nested{}, true), ResponseCache: cache,
			})
		}})
		outer := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, Context: ctx, ResponseCache: cache})
		const want = `{"countries":[{"code":"BR"},{"code":"PT"}]}`
		for name, result := range map[string]*graphql.Result{"outer": outer, "inner": inner} {
			if data, _ := json.Marshal(result.Data); string(data) != want || result.FromCache() {
				t.Errorf("%s = %s, from the cache: %v", name, data, result.FromCache())
			}
		}
		if calls.countries.Load() != 2 {
			t.Errorf("the resolver ran %d times, want once for each request", calls.countries.Load())
		}
		cacheStats(t, cache, graphql.ResponseCacheStats{Misses: 2, Stored: 2})
		// The flight is gone: the next request is served from the store.
		if !graphql.Do(graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, Context: ctx, ResponseCache: cache}).FromCache() {
			t.Error("the request after them missed")
		}
	})

	bubble("a follower stops waiting when its context ends", func(t *testing.T, ctx context.Context) {
		calls := &cacheCalls{}
		gate := newCacheGate(calls, n)
		schema := cacheSchema(t, calls)
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore(), SingleFlight: true})
		leader := make(chan *graphql.Result, 1)
		go func() {
			leader <- graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow }`, Context: ctx, ResponseCache: cache})
		}()
		<-gate.arrived
		short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		follower := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow }`, Context: short, ResponseCache: cache})
		if !follower.HasErrors() || follower.FromCache() {
			t.Errorf("the follower got %s", cacheJSON(t, follower))
		}
		close(gate.release)
		if result := <-leader; result.HasErrors() {
			t.Errorf("the leader failed: %v", result.Errors)
		}
		if calls.slow.Load() != 1 {
			t.Errorf("the resolver ran %d times, want 1", calls.slow.Load())
		}
	})

	bubble("a follower whose context ended does not take the shared result", func(t *testing.T, ctx context.Context) {
		calls := &cacheCalls{}
		gate := newCacheGate(calls, n)
		schema := cacheSchema(t, calls)
		cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore(), SingleFlight: true})
		do := func(ctx context.Context) chan *graphql.Result {
			out := make(chan *graphql.Result, 1)
			go func() {
				out <- graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow }`, Context: ctx, ResponseCache: cache})
			}()
			return out
		}
		leader := do(ctx)
		<-gate.arrived
		// The follower's context ends while it waits. Whichever it sees
		// first, its context or the leader's result, it reports the
		// context's error; the gate is removed so that it could not hang.
		followerCtx, cancel := context.WithCancel(ctx)
		follower := do(followerCtx)
		synctest.Wait()
		calls.slowGate = nil
		cancel()
		close(gate.release)
		if result := <-follower; !result.HasErrors() || result.FromCache() {
			t.Errorf("the follower got %s", cacheJSON(t, result))
		}
		if result := <-leader; result.HasErrors() {
			t.Errorf("the leader failed: %v", result.Errors)
		}
	})
}

// cacheExtension counts the hooks it receives and adds a result.
type cacheExtension struct {
	executions, fields, results int
	// finish, when set, runs as the execution finish hook.
	finish func(context.Context, *graphql.Result)
}

func (e *cacheExtension) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (e *cacheExtension) Name() string                                                { return "counter" }
func (e *cacheExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (e *cacheExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (e *cacheExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	e.executions++
	return ctx, func(result *graphql.Result) {
		if e.finish != nil {
			e.finish(ctx, result)
		}
	}
}
func (e *cacheExtension) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.fields++
	return ctx, func(interface{}, error) {}
}
func (e *cacheExtension) HasResult() bool { return true }
func (e *cacheExtension) GetResult(context.Context) interface{} {
	e.results++
	return e.results
}

func TestResponseCache_ExtensionsRunOnAHit(t *testing.T) {
	extension := &cacheExtension{}
	schema := cacheSchema(t, &cacheCalls{})
	schema.AddExtensions(extension)
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, AllowExtensions: true})
	if err := cache.CheckSchema(&schema); err != nil {
		t.Errorf("CheckSchema with AllowExtensions: %v", err)
	}
	params := graphql.Params{Schema: schema, RequestString: `{ flag }`, Context: cacheCtx("ana", "t1"), ResponseCache: cache}

	miss := graphql.Do(params)
	fieldsOfMiss := extension.fields
	hit := graphql.Do(params)
	if !hit.FromCache() {
		t.Fatal("the second result did not come from the cache")
	}
	if extension.executions != 2 || extension.fields != fieldsOfMiss || fieldsOfMiss == 0 {
		t.Errorf("%d execution hooks and %d field hooks, want 2 and the %d of the miss", extension.executions, extension.fields, fieldsOfMiss)
	}
	// Extension data belongs to its request and is not stored.
	if got := cacheJSON(t, miss); got != `{"data":{"flag":true},"extensions":{"counter":1}}` {
		t.Errorf("miss = %s", got)
	}
	if got := cacheJSON(t, hit); got != `{"data":{"flag":true},"extensions":{"counter":2}}` {
		t.Errorf("hit = %s", got)
	}
	if _, value := store.only(t); string(value) != `{"flag":true}` {
		t.Errorf("stored %s, want only the data", value)
	}
}

// A hook that changes the data of a map does nothing to the bytes of a hit,
// so a schema with extensions is cached only when the application states
// that its hooks handle a cached result.
func TestResponseCache_ExtensionsNeedAllowExtensions(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	schema.AddExtensions(&cacheExtension{})
	store := newCacheStore()
	var reason string
	cache := newResponseCache(t, graphql.ResponseCacheConfig{
		Store:      store,
		OnDecision: func(_ context.Context, decision graphql.CacheDecision) { reason = decision.Reason },
	})
	params := graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, ResponseCache: cache}
	for range 2 {
		if graphql.Do(params).FromCache() {
			t.Error("a schema with extensions was cached without AllowExtensions")
		}
	}
	if store.len() != 0 {
		t.Errorf("the store has %d entries, want none", store.len())
	}
	cacheStats(t, cache, graphql.ResponseCacheStats{Misconfigured: 2})
	const want = "graphql: the schema has extensions, whose execution finish hooks receive a cached result as it was stored; set ResponseCacheConfig.AllowExtensions when they handle it"
	if reason != want {
		t.Errorf("reason = %q", reason)
	}
	if err := cache.CheckSchema(&schema); err == nil || err.Error() != want {
		t.Errorf("CheckSchema = %v", err)
	}
	// A request that is not cacheable anyway is not a configuration error.
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ plain }`, ResponseCache: cache})
	cacheStats(t, cache, graphql.ResponseCacheStats{Misconfigured: 2, Uncacheable: 1})
}

// A hook may change the data for its request, such as to add something of
// the caller's. The cache keeps the data as execution gave it, and the hook
// runs again on a hit.
func TestResponseCache_StoresDataBeforeTheHooks(t *testing.T) {
	extension := &cacheExtension{finish: func(ctx context.Context, result *graphql.Result) {
		if data, ok := result.Data.(map[string]interface{}); ok {
			data["seenBy"] = ctx.Value(cacheCallerKey{})
		}
	}}
	schema := cacheSchema(t, &cacheCalls{})
	schema.AddExtensions(extension)
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: store, DecodeHits: true, AllowExtensions: true})
	do := func(caller string) *graphql.Result {
		return graphql.Do(graphql.Params{
			Schema: schema, RequestString: `{ echo(v: 1) }`, Context: cacheCtx(caller, ""), ResponseCache: cache,
		})
	}
	if got := cacheJSON(t, do("ana")); got != `{"data":{"echo":1,"seenBy":"ana"},"extensions":{"counter":1}}` {
		t.Errorf("miss = %s", got)
	}
	if _, value := store.only(t); string(value) != `{"echo":1}` {
		t.Errorf("stored %s, want the data before the hook", value)
	}
	hit := do("bia")
	if got := cacheJSON(t, hit); got != `{"data":{"echo":1,"seenBy":"bia"},"extensions":{"counter":2}}` || !hit.FromCache() {
		t.Errorf("hit = %s, from the cache: %v", got, hit.FromCache())
	}
}

func TestResponseCache_ErrorPresenterSeesUncachedErrors(t *testing.T) {
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
	params := graphql.Params{
		Schema: cacheSchema(t, &cacheCalls{}), RequestString: `{ fails }`, ResponseCache: cache,
		ErrorPresenter: func(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
			err.Message = "presented"
			return err
		},
	}
	for range 2 {
		if result := graphql.Do(params); len(result.Errors) != 1 || result.Errors[0].Message != "presented" {
			t.Errorf("errors = %v", result.Errors)
		}
	}
	cacheStats(t, cache, graphql.ResponseCacheStats{Misses: 2})
}

func TestResponseCache_ExecutePlanAndExecute(t *testing.T) {
	calls := &cacheCalls{}
	schema := cacheSchema(t, calls)
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
	plan := cachePlan(t, &schema, `{ countries { code } }`)
	graphql.ExecutePlan(plan, graphql.ExecuteParams{ResponseCache: cache})
	if !graphql.ExecutePlan(plan, graphql.ExecuteParams{ResponseCache: cache}).FromCache() {
		t.Error("ExecutePlan missed")
	}
	// Another plan of the same document reaches the same entry, and so
	// does Execute, which plans it on every call.
	other := cachePlan(t, &schema, `{ countries { code } }`)
	if !graphql.ExecutePlan(other, graphql.ExecuteParams{ResponseCache: cache}).FromCache() {
		t.Error("another plan of the same document missed")
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ countries { code } }`})
	if err != nil {
		t.Fatal(err)
	}
	if !graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, ResponseCache: cache}).FromCache() {
		t.Error("Execute missed")
	}
	if calls.countries.Load() != 1 {
		t.Errorf("the resolver ran %d times, want 1", calls.countries.Load())
	}
}

// A document built by hand may hold a variable definition that is nil,
// which execution skips; so does the key.
func TestResponseCache_NilVariableDefinition(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
	doc, err := parser.Parse(parser.ParseParams{Source: `query ($v: Int) { echo(v: $v) }`})
	if err != nil {
		t.Fatal(err)
	}
	operation := doc.Definitions[0].(*ast.OperationDefinition)
	operation.VariableDefinitions = append(operation.VariableDefinitions, nil)
	params := graphql.ExecuteParams{Schema: schema, AST: doc, Args: map[string]interface{}{"v": 3}, ResponseCache: cache}
	if result := graphql.Execute(params); cacheJSON(t, result) != `{"data":{"echo":3}}` {
		t.Fatalf("result = %s", cacheJSON(t, result))
	}
	if !graphql.Execute(params).FromCache() {
		t.Error("the second call missed")
	}
}

func TestResponseCache_RequestTooLargeForThePlanCache(t *testing.T) {
	cache := newResponseCache(t, graphql.ResponseCacheConfig{Store: newCacheStore()})
	params := graphql.Params{
		Schema: cacheSchema(t, &cacheCalls{}), RequestString: `{ countries { code } }`, ResponseCache: cache,
		PlanCache: graphql.NewPlanCache(graphql.PlanCacheOptions{MaxQueryBytes: 5}),
	}
	graphql.Do(params)
	if graphql.Do(params).FromCache() {
		t.Error("a request the plan cache does not keep was cached")
	}
	cacheStats(t, cache, graphql.ResponseCacheStats{})
}

func TestResponseCache_OnDecision(t *testing.T) {
	var (
		mu        sync.Mutex
		decisions []graphql.CacheDecision
	)
	store := newCacheStore()
	cache := newResponseCache(t, graphql.ResponseCacheConfig{
		Store: store,
		OnDecision: func(_ context.Context, decision graphql.CacheDecision) {
			mu.Lock()
			defer mu.Unlock()
			decisions = append(decisions, decision)
			// The callback's copy of the scopes is its own.
			for i := range decision.Policy.Scopes {
				decision.Policy.Scopes[i] = "changed"
			}
			panic("discarded")
		},
	})
	schema := cacheSchema(t, &cacheCalls{})
	do := func(query string, ctx context.Context) {
		graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx, ResponseCache: cache})
	}
	do(`query Flag { flag }`, cacheCtx("ana", "t1"))
	do(`query Flag { flag }`, cacheCtx("ana", "t1"))
	do(`{ plain }`, nil)
	do(`{ flag }`, cacheCtx("ana", ""))
	store.setErr = errors.New("store down")
	do(`{ countries { code } }`, nil)

	type summary struct {
		operation, outcome, blocker, reason string
		stored, err                         bool
	}
	want := []summary{
		{operation: "Flag", outcome: "miss", stored: true},
		{operation: "Flag", outcome: "hit"},
		{outcome: "uncacheable", blocker: "Query.plain"},
		{outcome: "bypassed", reason: `scope "tenant" declined`},
		{outcome: "miss", err: true},
	}
	var got []summary
	for _, d := range decisions {
		got = append(got, summary{d.OperationName, d.Outcome.String(), d.Policy.Blocker, d.Reason, d.Stored, d.Err != nil})
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("decisions:\n got %+v\nwant %+v", got, want)
	}
	if scopes := decisions[1].Policy.Scopes; len(scopes) != 1 || scopes[0] != "changed" {
		t.Errorf("the decision's scopes = %q", scopes)
	}
	// The key still carries the tenant, whatever the callback did.
	do(`query Flag { flag }`, cacheCtx("ana", "t2"))
	if last := decisions[len(decisions)-1]; last.Outcome != graphql.CacheOutcomeMiss {
		t.Errorf("another tenant: %v, want a miss", last.Outcome)
	}
}

func TestCacheOutcome_String(t *testing.T) {
	want := map[graphql.CacheOutcome]string{
		graphql.CacheOutcomeHit:           "hit",
		graphql.CacheOutcomeMiss:          "miss",
		graphql.CacheOutcomeShared:        "shared",
		graphql.CacheOutcomeUncacheable:   "uncacheable",
		graphql.CacheOutcomeBypassed:      "bypassed",
		graphql.CacheOutcomeMisconfigured: "misconfigured",
		0:                                 "CacheOutcome(0)",
	}
	for outcome, name := range want {
		if outcome.String() != name {
			t.Errorf("%d: %q, want %q", int(outcome), outcome.String(), name)
		}
	}
}

// BenchmarkResponseCache_Off is the request BenchmarkResponseCache_Hit
// serves, against a schema with cache hints, without a response cache: it
// costs what it costs without the feature.
func BenchmarkResponseCache_Off(b *testing.B) {
	schema := cacheSchema(b, &cacheCalls{})
	plans := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	b.ReportAllocs()
	for b.Loop() {
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, PlanCache: plans}); result.HasErrors() {
			b.Fatal(result.Errors)
		}
	}
}

func BenchmarkResponseCache_Hit(b *testing.B) {
	schema := cacheSchema(b, &cacheCalls{})
	plans := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	cache := newResponseCache(b, graphql.ResponseCacheConfig{Store: newCacheStore()})
	b.ReportAllocs()
	for b.Loop() {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ countries { code } }`, PlanCache: plans, ResponseCache: cache})
		if result.HasErrors() {
			b.Fatal(result.Errors)
		}
	}
	if stats := cache.Stats(); stats.Misses != 1 {
		b.Fatalf("%d requests missed, want only the first", stats.Misses)
	}
}
