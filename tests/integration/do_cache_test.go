package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// hookCounter records the parse and validation hooks that Do runs.
type hookCounter struct {
	parses, validations int
	parseErrs           []error
	validationErrs      [][]gqlerrors.FormattedError
}

func (h *hookCounter) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (h *hookCounter) Name() string                                                { return "counter" }
func (h *hookCounter) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	h.parses++
	return ctx, func(err error) { h.parseErrs = append(h.parseErrs, err) }
}
func (h *hookCounter) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	h.validations++
	return ctx, func(errs []gqlerrors.FormattedError) { h.validationErrs = append(h.validationErrs, errs) }
}
func (h *hookCounter) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}
func (h *hookCounter) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return ctx, func(interface{}, error) {}
}
func (h *hookCounter) HasResult() bool                       { return false }
func (h *hookCounter) GetResult(context.Context) interface{} { return nil }

func doCacheSchema(t *testing.T, extensions ...graphql.Extension) graphql.Schema {
	t.Helper()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"text": {Type: graphql.String}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Args["text"], nil
				},
			},
		}}),
		Extensions: extensions,
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func resultJSON(t *testing.T, result *graphql.Result) string {
	t.Helper()
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// With a plan cache, Do gives the result it gives without one, for valid
// requests, variables, and errors of every stage, and a repeated request is
// a hit.
func TestDo_PlanCacheSameResults(t *testing.T) {
	schema := doCacheSchema(t)
	requests := []graphql.Params{
		{RequestString: `{ echo(text: "a") }`},
		{RequestString: `query Q($t: String) { echo(text: $t) }`, VariableValues: map[string]interface{}{"t": "b"}},
		{RequestString: `{ unknown }`},
		{RequestString: `{`},
		{RequestString: `query A { echo } query B { echo }`, OperationName: "C"},
		{RequestString: `query A { echo } query B { echo }`},
		// No mutation type: normalization fails, and Do runs it uncached.
		{RequestString: `mutation { echo }`},
	}
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		for round := range 2 {
			for _, request := range requests {
				request.Schema = schema
				want := resultJSON(t, graphql.Do(request))
				request.PlanCache = cache
				if got := resultJSON(t, graphql.Do(request)); got != want {
					t.Errorf("normalize %v, round %d, %q:\n got %s\nwant %s", normalize, round, request.RequestString, got, want)
				}
			}
		}
		hits, _ := cache.HitsMisses()
		if hits == 0 {
			t.Errorf("normalize %v: no hits", normalize)
		}
	}
}

// A hit runs the extensions' parse and validation hooks, with the result the
// cache keeps.
func TestDo_PlanCacheRunsHooks(t *testing.T) {
	counter := &hookCounter{}
	schema := doCacheSchema(t, counter)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for range 2 {
		graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(text: "a") }`, PlanCache: cache})
		graphql.Do(graphql.Params{Schema: schema, RequestString: `{ unknown }`, PlanCache: cache})
	}
	if hits, misses := cache.HitsMisses(); hits != 2 || misses != 2 {
		t.Errorf("hits %d, misses %d", hits, misses)
	}
	if counter.parses != 4 || counter.validations != 4 {
		t.Errorf("parses %d, validations %d", counter.parses, counter.validations)
	}
	for i, errs := range counter.validationErrs {
		if invalid := i%2 == 1; invalid != (len(errs) == 1) {
			t.Errorf("validation %d: %v", i, errs)
		}
	}
	for i, err := range counter.parseErrs {
		if err != nil {
			t.Errorf("parse %d: %v", i, err)
		}
	}
}

// Queries that differ only in literal values share one entry when the cache
// normalizes them, and each gets its own values.
func TestDo_PlanCacheNormalize(t *testing.T) {
	schema := doCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, text := range []string{"one", "two", "three"} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(text: "` + text + `") }`, PlanCache: cache})
		if got := result.Data.(map[string]interface{})["echo"]; got != text || len(result.Errors) > 0 {
			t.Errorf("%s: %v %v", text, got, result.Errors)
		}
	}
	if hits, misses := cache.HitsMisses(); hits != 2 || misses != 1 {
		t.Errorf("hits %d, misses %d", hits, misses)
	}
}

// Copies of a schema share its entries, and AppendType makes them stale, so
// that a request rejected before a type is added is valid after.
func TestDo_PlanCacheSchemaChanges(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{"id": {Type: graphql.String}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"node": {Type: node},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	request := `{ node { ... on Late { id } } }`
	copied := schema
	for _, s := range []graphql.Schema{schema, copied} {
		result := graphql.Do(graphql.Params{Schema: s, RequestString: request, PlanCache: cache})
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "Late") {
			t.Fatalf("before AppendType: %v", result.Errors)
		}
	}
	if hits, _ := cache.HitsMisses(); hits != 1 {
		t.Errorf("a copy of the schema did not share its entry: %d hits", hits)
	}
	late := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Late",
		Interfaces: []*graphql.Interface{node},
		Fields:     graphql.Fields{"id": {Type: graphql.String}},
	})
	if err := schema.AppendType(late); err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache}); len(result.Errors) > 0 {
		t.Errorf("after AppendType: %v", result.Errors)
	}
}

// A request over MaxQueryBytes bypasses the cache.
func TestDo_PlanCacheBypass(t *testing.T) {
	schema := doCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{MaxQueryBytes: 8})
	for range 2 {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(text: "a") }`, PlanCache: cache})
		if !reflect.DeepEqual(result.Data, map[string]interface{}{"echo": "a"}) {
			t.Errorf("data %v", result.Data)
		}
	}
	if hits, misses := cache.HitsMisses(); hits != 0 || misses != 0 {
		t.Errorf("hits %d, misses %d", hits, misses)
	}
}

// Concurrent calls may share a cache.
func TestDo_PlanCacheConcurrent(t *testing.T) {
	schema := doCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	done := make(chan struct{})
	for i := range 16 {
		go func() {
			defer func() { done <- struct{}{} }()
			text := strings.Repeat("x", i%4)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(text: "` + text + `") }`, PlanCache: cache})
			if got := result.Data.(map[string]interface{})["echo"]; got != text {
				t.Errorf("got %v, want %q", got, text)
			}
		}()
	}
	for range 16 {
		<-done
	}
}

// keptParams is a hookExtension that keeps the parameters its Init hook
// receives and changes them in a later hook.
type keptParams struct {
	hookExtension
	params *graphql.Params
}

func (e *keptParams) Init(ctx context.Context, p *graphql.Params) context.Context {
	e.params = p
	return ctx
}

func (e *keptParams) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) { e.params.VariableValues = map[string]interface{}{"t": "changed"} }
}

// An extension may keep the parameters that Init receives: what it changes in
// them later is what the request runs with.
func TestDo_ExtensionKeepsParams(t *testing.T) {
	for name, cache := range map[string]*graphql.PlanCache{
		"no cache": nil,
		"cache":    graphql.NewPlanCache(graphql.PlanCacheOptions{}),
	} {
		schema := mustSchema(t, graphql.SchemaConfig{
			Extensions: []graphql.Extension{&keptParams{hookExtension: hookExtension{where: map[string]bool{}}}},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"echo": {
					Type:    graphql.String,
					Args:    graphql.FieldConfigArgument{"text": {Type: graphql.String}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["text"], nil },
				},
			}}),
		})
		for range 2 {
			result := graphql.Do(graphql.Params{
				Schema: schema, RequestString: `query ($t: String) { echo(text: $t) }`,
				VariableValues: map[string]interface{}{"t": "sent"}, PlanCache: cache,
			})
			if got := dataJSON(t, result); got != `{"echo":"changed"}` || len(result.Errors) > 0 {
				t.Errorf("%s: data = %s, %v", name, got, result.Errors)
			}
		}
	}
}

func BenchmarkDo_RepeatedQuery(b *testing.B) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"text": {Type: graphql.String}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Args["text"], nil
				},
			},
		}}),
	})
	if err != nil {
		b.Fatal(err)
	}
	request := `query Q($t: String) { a: echo(text: $t) b: echo(text: $t) c: echo(text: "c") d: echo(text: "d") }`
	vars := map[string]interface{}{"t": "x"}
	for name, cache := range map[string]*graphql.PlanCache{
		"none":  nil,
		"cache": graphql.NewPlanCache(graphql.PlanCacheOptions{}),
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if result := graphql.Do(graphql.Params{Schema: schema, RequestString: request, VariableValues: vars, PlanCache: cache}); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
	}
}

// BenchmarkDo_NormalizedHit measures requests that a normalizing cache holds,
// which are parsed and normalized each time.
func BenchmarkDo_NormalizedHit(b *testing.B) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": {
				Type:    graphql.String,
				Args:    graphql.FieldConfigArgument{"text": {Type: graphql.String}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["text"], nil },
			},
		}}),
	})
	if err != nil {
		b.Fatal(err)
	}
	var many strings.Builder
	for i := range 100 {
		fmt.Fprintf(&many, "f%d: echo(text: \"%d\") ", i, i)
	}
	for _, request := range []struct{ name, query string }{
		{"no literals", `query Q($t: String) { a: echo(text: $t) b: echo(text: $t) }`},
		{"one literal", `query Q($t: String) { a: echo(text: $t) b: echo(text: "b") }`},
		{"100 literals", "{ " + many.String() + "}"},
	} {
		b.Run(request.name, func(b *testing.B) {
			cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
			b.ReportAllocs()
			for b.Loop() {
				if result := graphql.Do(graphql.Params{Schema: schema, RequestString: request.query, PlanCache: cache}); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
	}
}

// BenchmarkDo_OneField measures the fixed cost of a request: one field that
// returns a string, served by the plan cache, with a context that is never
// done, and with one that may be, as a server's request context is, with and
// without waiting for the resolvers.
func BenchmarkDo_OneField(b *testing.B) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"hello": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return "world", nil
			}},
		}}),
	})
	if err != nil {
		b.Fatal(err)
	}
	cancellable, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for _, c := range []struct {
		name string
		ctx  context.Context
		wait bool
	}{{"background", context.Background(), false}, {"cancellable", cancellable, false}, {"waiting", cancellable, true}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ hello }`, Context: c.ctx, PlanCache: cache, WaitForResolvers: c.wait}); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
	}
}

// One cache serves Get and Do: a request that Get cached, a malformed one
// included, gives Do its usual result and hooks.
func TestDo_PlanCacheSharedWithGet(t *testing.T) {
	counter := &hookCounter{}
	schema := doCacheSchema(t, counter)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for _, request := range []string{`{ echo(text: "a") }`, `{ unknown }`, `{`} {
		cache.Get(&schema, request, "")
		want := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request}))
		if got := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache})); got != want {
			t.Errorf("%q:\n got %s\nwant %s", request, got, want)
		}
	}
	// Each request ran Do twice; the malformed one gave its parse hooks the
	// error both times.
	if n := len(counter.parseErrs); n != 6 || counter.parseErrs[4] == nil || counter.parseErrs[5] == nil {
		t.Errorf("parse hooks %v", counter.parseErrs)
	}
	// Do answered the two requests Get cached from the cache; the malformed
	// one, parsed again, is a miss.
	if hits, misses := cache.HitsMisses(); hits != 2 || misses != 4 {
		t.Errorf("hits %d, misses %d", hits, misses)
	}
}

// panicking panics in one of the parse and validation hooks.
type panicking struct {
	hookCounter
	in string
}

func (h *panicking) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	if h.in == "parse start" {
		panic(h.in)
	}
	return ctx, func(error) {
		if h.in == "parse finish" {
			panic(h.in)
		}
	}
}

func (h *panicking) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	if h.in == "validation start" {
		panic(h.in)
	}
	return ctx, func([]gqlerrors.FormattedError) {
		if h.in == "validation finish" {
			panic(h.in)
		}
	}
}

// An extension that fails in a parse or validation hook gives the result it
// gives without a cache, on a miss and on a hit.
func TestDo_PlanCacheExtensionErrors(t *testing.T) {
	for _, in := range []string{"parse start", "parse finish", "validation start", "validation finish"} {
		schema := doCacheSchema(t, &panicking{in: in})
		want := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(text: "a") }`}))
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		for round := range 2 {
			got := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: `{ echo(text: "a") }`, PlanCache: cache}))
			if got != want || !strings.Contains(got, in) {
				t.Errorf("%s, round %d:\n got %s\nwant %s", in, round, got, want)
			}
		}
	}
}

// With Normalize, the variables of the request and the values taken out of
// its literals both reach the resolvers.
func TestDo_PlanCacheNormalizeVariables(t *testing.T) {
	schema := doCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, value := range []string{"x", "y"} {
		result := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  `query Q($t: String) { a: echo(text: $t) b: echo(text: "lit` + value + `") }`,
			VariableValues: map[string]interface{}{"t": value},
			PlanCache:      cache,
		})
		want := map[string]interface{}{"a": value, "b": "lit" + value}
		if !reflect.DeepEqual(result.Data, want) || len(result.Errors) > 0 {
			t.Errorf("%s: %v %v", value, result.Data, result.Errors)
		}
	}
}

// A schema that NewSchema did not build is its own key.
func TestPlanCache_SchemaWithoutState(t *testing.T) {
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	schema := &graphql.Schema{}
	for range 2 {
		cache.Get(schema, `{ a }`, "")
	}
	if hits, _ := cache.HitsMisses(); hits != 1 {
		t.Errorf("hits %d", hits)
	}
}

// Callers and the error presenter get their own copy of cached errors, so
// presenting them leaves the cache as it was, also when calls run at once.
func TestDo_PlanCacheErrorsCopied(t *testing.T) {
	schema := doCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	prefix := func(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
		err.Message = "[p] " + err.Message
		return err
	}
	for _, request := range []graphql.Params{
		{RequestString: `query A { echo }`, OperationName: "C"},
		{RequestString: `{ unknown }`},
	} {
		request.Schema, request.PlanCache, request.ErrorPresenter = schema, cache, prefix
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				result := graphql.Do(request)
				if len(result.Errors) != 1 || strings.Count(result.Errors[0].Message, "[p]") != 1 {
					t.Errorf("%q: %v", request.RequestString, result.Errors)
				}
			}()
		}
		wg.Wait()
	}
	// Without a presenter, changing the locations of a result leaves the
	// next one as it was.
	first := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ unknown }`, PlanCache: cache})
	first.Errors[0].Locations[0].Line = 999
	if next := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ unknown }`, PlanCache: cache}); next.Errors[0].Locations[0].Line != 1 {
		t.Errorf("locations %v", next.Errors[0].Locations)
	}
}

// executions counts the executions an extension sees.
type executions struct {
	hookCounter
	count int
	mu    sync.Mutex
}

func (e *executions) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	e.mu.Lock()
	e.count++
	e.mu.Unlock()
	return ctx, func(*graphql.Result) {}
}

// A copy of a schema given extensions of its own does not reuse the plans of
// the original, which would run without them.
func TestPlanCache_CopyWithExtensions(t *testing.T) {
	schema := doCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	request := `{ echo(text: "a") }`
	graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache})
	cache.Get(&schema, request, "")

	ext := &executions{}
	traced := schema
	traced.AddExtensions(ext)
	graphql.Do(graphql.Params{Schema: traced, RequestString: request, PlanCache: cache})
	if ext.count != 1 {
		t.Errorf("Do: %d executions", ext.count)
	}
	pr := cache.Get(&traced, request, "")
	graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: traced})
	if ext.count != 2 {
		t.Errorf("Get and ExecutePlan: %d executions", ext.count)
	}
}

// With Normalize, enum literals, alone or in a list or an input object, give
// the result they give without a cache, as do custom scalar literals and
// literals that do not fit their type.
func TestDo_PlanCacheNormalizeEnums(t *testing.T) {
	color := graphql.NewEnum(graphql.EnumConfig{Name: "Color", Values: graphql.EnumValueConfigMap{
		"RED":  {Value: 0},
		"BLUE": {Value: 1},
	}})
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"color": {Type: color},
		"name":  {Type: graphql.String},
	}})
	show := func(p graphql.ResolveParams) (interface{}, error) { return fmt.Sprint(p.Args), nil }
	// upper parses a literal string in upper case, and marks a variable, so
	// that an extracted literal gives another result.
	upper := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Upper",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return fmt.Sprint("var:", v) },
		ParseLiteral: func(v ast.Value) interface{} {
			if s, ok := v.(*ast.StringValue); ok {
				return strings.ToUpper(s.Value)
			}
			return nil
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"one":    {Type: graphql.String, Args: graphql.FieldConfigArgument{"c": {Type: color}}, Resolve: show},
			"many":   {Type: graphql.String, Args: graphql.FieldConfigArgument{"c": {Type: graphql.NewList(color)}}, Resolve: show},
			"filter": {Type: graphql.String, Args: graphql.FieldConfigArgument{"f": {Type: filter}}, Resolve: show},
			"upper":  {Type: graphql.String, Args: graphql.FieldConfigArgument{"u": {Type: upper}}, Resolve: show},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, request := range []string{
		`{ one(c: BLUE) }`,
		`{ many(c: [RED, BLUE]) }`,
		`{ filter(f: {color: BLUE, name: "x"}) }`,
		`{ many(c: BLUE) }`,
		`{ upper(u: "abc") }`,
		`{ one(c: GREEN) }`,
		`{ one(c: "BLUE") }`,
		`{ filter(f: 1) }`,
		`{ filter(f: {nope: 1}) }`,
		`{ filter(f: {name: "a", name: "b"}) }`,
	} {
		want := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request}))
		for round := range 2 {
			if got := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache})); got != want {
				t.Errorf("%s, round %d:\n got %s\nwant %s", request, round, got, want)
			}
		}
		// Get and ExecutePlan take the same synthetic arguments.
		pr := cache.Get(&schema, request, "")
		result := &graphql.Result{Errors: pr.Errors}
		if pr.Plan != nil {
			result = graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: schema, Args: pr.SynthArgs})
		}
		if got := resultJSON(t, result); got != want {
			t.Errorf("%s, Get:\n got %s\nwant %s", request, got, want)
		}
	}
}

// Get with no schema reports it, with or without Normalize.
func TestPlanCache_NilSchema(t *testing.T) {
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		if pr := cache.Get(nil, `{ a }`, ""); len(pr.Errors) != 1 || !strings.Contains(pr.Errors[0].Message, "schema") {
			t.Errorf("normalize %v: %v", normalize, pr.Errors)
		}
	}
}

// A single value given for a list argument is extracted as a list.
func TestPlanCache_NormalizeSingleValueList(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"l": {Type: graphql.String, Args: graphql.FieldConfigArgument{"l": {Type: graphql.NewList(graphql.Int)}}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	pr := cache.Get(&schema, `{ l(l: 1) }`, "")
	if len(pr.SynthArgs) != 1 {
		t.Fatalf("synthetic arguments %v", pr.SynthArgs)
	}
	for _, value := range pr.SynthArgs {
		if !reflect.DeepEqual(value, []interface{}{1}) {
			t.Errorf("value %#v", value)
		}
	}
}

// With Normalize, a request that declares a variable named like a synthetic
// one, or that differs from a cached one only in layout, gives the result it
// gives without a cache.
func TestDo_PlanCacheNormalizeNamesAndLayout(t *testing.T) {
	schema := doCacheSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, request := range []graphql.Params{
		{RequestString: `query Q($__pcv0: String) { a: echo(text: $__pcv0) b: echo(text: "b") }`, VariableValues: map[string]interface{}{"__pcv0": "a"}},
		// An undefined variable named like a synthetic one stays undefined.
		{RequestString: `query { a: echo(text: $__pcv0) b: echo(text: "b") }`},
		// Names used only below a fragment or in a directive count as well.
		{RequestString: `query Q($__pcv0: String) { b: echo(text: "b") ...F } fragment F on Query { a: echo(text: $__pcv0) }`, VariableValues: map[string]interface{}{"__pcv0": "a"}},
		{RequestString: `query Q($__pcv0: Boolean!) { b: echo(text: "b") a: echo(text: "a") @include(if: $__pcv0) }`, VariableValues: map[string]interface{}{"__pcv0": false}},
		{RequestString: `{ unknown }`},
		{RequestString: "{\n\n  unknown }"},
	} {
		request.Schema = schema
		want := resultJSON(t, graphql.Do(request))
		request.PlanCache = cache
		if got := resultJSON(t, graphql.Do(request)); got != want {
			t.Errorf("%q:\n got %s\nwant %s", request.RequestString, got, want)
		}
	}
}

// A plan keeps the extensions its schema had when it was planned, which its
// cache entry records, whatever AddExtensions does to that schema later.
func TestPlanCache_PlanKeepsExtensions(t *testing.T) {
	schema := doCacheSchema(t)
	copied := schema
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	request := `{ echo(text: "a") }`
	cache.Get(&schema, request, "")
	ext := &executions{}
	schema.AddExtensions(ext)
	pr := cache.Get(&copied, request, "")
	graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: copied})
	if ext.count != 0 {
		t.Errorf("an extension added later ran %d times", ext.count)
	}
}

// Do parses with its own ParseOptions and does not reuse an entry parsed
// with others, so a document that Get cached under the cache's laxer
// options is rejected by a Do whose limits it exceeds.
func TestDo_PlanCacheParseOptions(t *testing.T) {
	schema := doCacheSchema(t)
	request := `{ a: echo(text: "a") b: echo(text: "b") c: echo(text: "c") }`
	strict := parser.ParseOptions{MaxTokens: 5}
	want := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request, ParseOptions: strict}))
	if !strings.Contains(want, "Syntax Error") {
		t.Fatalf("the limit does not reject the request: %s", want)
	}
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		if pr := cache.Get(&schema, request, ""); len(pr.Errors) > 0 {
			t.Fatal(pr.Errors)
		}
		for round := range 2 {
			got := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request, ParseOptions: strict, PlanCache: cache}))
			if got != want {
				t.Errorf("normalize %v, round %d:\n got %s\nwant %s", normalize, round, got, want)
			}
		}
		// Without limits, the request is valid.
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache}); len(result.Errors) > 0 {
			t.Errorf("normalize %v, no limits: %v", normalize, result.Errors)
		}
		// Only that last call reused the entry; the ones that rejected it
		// are not hits.
		if hits, _ := cache.HitsMisses(); hits != 1 {
			t.Errorf("normalize %v: %d hits", normalize, hits)
		}
	}
}

// A literal that omits a required input field stays in the document, so
// validation rejects it as it does without a cache.
func TestDo_PlanCacheNormalizeRequiredField(t *testing.T) {
	// No field has a default, which would keep the literal in place on its
	// own when omitted.
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Need", Fields: graphql.InputObjectConfigFieldMap{
		"x": {Type: graphql.NewNonNull(graphql.Int)},
		"z": {Type: graphql.Int},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {
				Type:    graphql.String,
				Args:    graphql.FieldConfigArgument{"in": {Type: input}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return fmt.Sprint(p.Args["in"]), nil },
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, request := range []string{`{ f(in: {}) }`, `{ f(in: {x: 1}) }`, `{ f(in: {x: 1, z: 2}) }`, `{ f(in: {x: 3, z: 4}) }`} {
		want := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request}))
		if got := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache})); got != want {
			t.Errorf("%s:\n got %s\nwant %s", request, got, want)
		}
	}
	// The three complete literals are extracted, so their requests share an
	// entry.
	if hits, _ := cache.HitsMisses(); hits != 2 {
		t.Errorf("%d hits", hits)
	}
}

// A cached validation failure answers the same query again, without
// validating it again, with and without Normalize.
func TestPlanCache_ReusesValidationErrors(t *testing.T) {
	schema := doCacheSchema(t)
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		first := cache.Get(&schema, `{ unknown }`, "")
		// A caller that changes its errors does not change the cached ones.
		first.Errors[0].Message = "changed"
		again := cache.Get(&schema, `{ unknown }`, "")
		if hits, _ := cache.HitsMisses(); hits != 1 || len(again.Errors) != 1 || again.Errors[0].Message == "changed" {
			t.Errorf("normalize %v: %d hits, %v", normalize, hits, again.Errors)
		}
	}
}

// named counts the requests it sees under its name.
type named struct {
	hookCounter
	name string
	runs *[]string
}

func (n *named) Name() string { return n.name }
func (n *named) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	*n.runs = append(*n.runs, n.name)
	return ctx, func(*graphql.Result) {}
}

// Copies of a schema that add different extensions keep their own, even
// when they share spare capacity, and a cached plan runs those of the copy
// it was made for.
func TestDo_PlanCacheExtensionsOfCopies(t *testing.T) {
	var runs []string
	// Spare capacity that the copies share.
	extensions := make([]graphql.Extension, 1, 4)
	extensions[0] = &named{name: "base", runs: &runs}
	base := doCacheSchema(t, extensions...)
	first, second := base, base
	first.AddExtensions(&named{name: "first", runs: &runs})
	second.AddExtensions(&named{name: "second", runs: &runs})
	for _, cache := range []*graphql.PlanCache{nil, graphql.NewPlanCache(graphql.PlanCacheOptions{})} {
		runs = nil
		for range 2 {
			graphql.Do(graphql.Params{Schema: first, RequestString: `{ echo }`, PlanCache: cache})
			graphql.Do(graphql.Params{Schema: second, RequestString: `{ echo }`, PlanCache: cache})
		}
		if got := strings.Join(runs, " "); got != "base first base second base first base second" {
			t.Errorf("cache %v: %s", cache != nil, got)
		}
	}
}

// rewriter changes the request in its Init hook.
type rewriter struct {
	hookCounter
	inits int
}

func (r *rewriter) Init(ctx context.Context, p *graphql.Params) context.Context {
	r.inits++
	p.RequestString = `{ b: echo(text: "rewritten") }`
	return ctx
}

// Do runs the request it was given, with or without a cache, even when an
// Init hook changes Params.RequestString.
func TestDo_PlanCacheInitRewrite(t *testing.T) {
	r := &rewriter{}
	schema := doCacheSchema(t, r)
	request := `{ a: echo(text: "given") }`
	want := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request}))
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		if got := resultJSON(t, graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache})); got != want {
			t.Errorf("normalize %v:\n got %s\nwant %s", normalize, got, want)
		}
	}
	// Init ran on each of the three calls.
	if r.inits != 3 {
		t.Errorf("Init ran %d times", r.inits)
	}
}

// BenchmarkDo_CachedField measures the cost that a request served by the
// plan cache pays whatever its document: one field that returns a string.
func BenchmarkDo_CachedField(b *testing.B) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"hello": {
				Type:    graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "world", nil },
			},
		}}),
	})
	if err != nil {
		b.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	b.ReportAllocs()
	for b.Loop() {
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ hello }`, PlanCache: cache}); len(result.Errors) > 0 {
			b.Fatal(result.Errors)
		}
	}
	if _, misses := cache.HitsMisses(); misses != 1 {
		b.Fatalf("%d requests missed the cache, want only the first", misses)
	}
}
