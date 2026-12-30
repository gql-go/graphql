package unit_test

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/benchutil"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// TestPlanCacheBasicHits exercises the un-normalized path: identical
// raw query strings hit the same cache entry; different ones miss.
func TestPlanCacheBasicHits(t *testing.T) {
	schema := benchutil.WideArgedSchemaWithXFieldsAndYItems(5, 1)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})

	q := `{ wide { a(value: "x") } }`
	r1 := cache.Get(&schema, q, "")
	if len(r1.Errors) > 0 || r1.Plan == nil {
		t.Fatalf("first call: %v", r1.Errors)
	}
	hits, misses := cache.HitsMisses()
	if hits != 0 || misses != 1 {
		t.Fatalf("after first miss: hits=%d misses=%d", hits, misses)
	}

	r2 := cache.Get(&schema, q, "")
	if len(r2.Errors) > 0 {
		t.Fatalf("second call: %v", r2.Errors)
	}
	if r1.Plan != r2.Plan {
		t.Fatalf("expected same *Plan pointer on cache hit")
	}
	hits, misses = cache.HitsMisses()
	if hits != 1 || misses != 1 {
		t.Fatalf("after hit: hits=%d misses=%d", hits, misses)
	}

	// Different literal → different raw key → miss (un-normalized).
	r3 := cache.Get(&schema, `{ wide { a(value: "y") } }`, "")
	if r1.Plan == r3.Plan {
		t.Fatalf("un-normalized: different literals must miss the cache")
	}
}

// TestPlanCacheNormalizeCollapsesLiterals exercises the normalize path:
// queries that differ only in literal values must hit the same plan.
func TestPlanCacheNormalizeCollapsesLiterals(t *testing.T) {
	schema := benchutil.WideArgedSchemaWithXFieldsAndYItems(5, 1)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	r1 := cache.Get(&schema, `{ wide { a(value: "asdf") } }`, "")
	if len(r1.Errors) > 0 || r1.Plan == nil {
		t.Fatalf("first call: %v", r1.Errors)
	}
	if got := r1.SynthArgs["__pcv0"]; got != "asdf" {
		t.Fatalf("synthArgs[__pcv0] = %v, want asdf", got)
	}

	r2 := cache.Get(&schema, `{ wide { a(value: "qwer") } }`, "")
	if len(r2.Errors) > 0 {
		t.Fatalf("second call: %v", r2.Errors)
	}
	if r1.Plan != r2.Plan {
		t.Fatalf("normalized: different literals must reuse the same *Plan pointer")
	}
	if got := r2.SynthArgs["__pcv0"]; got != "qwer" {
		t.Fatalf("synthArgs[__pcv0] = %v, want qwer", got)
	}
	hits, _ := cache.HitsMisses()
	if hits != 1 {
		t.Fatalf("expected 1 hit, got %d", hits)
	}
}

// TestPlanCacheExecutesNormalizedPlan verifies the full end-to-end
// path: cache hit + ExecutePlan + merged Args produces the right
// resolver output.
func TestPlanCacheExecutesNormalizedPlan(t *testing.T) {
	schema := benchutil.WideArgedSchemaWithXFieldsAndYItems(2, 1)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	for _, lit := range []string{"asdf", "qwer", "zxcv"} {
		query := `{ wide { a(value: "` + lit + `") } }`
		pr := cache.Get(&schema, query, "")
		if len(pr.Errors) > 0 {
			t.Fatalf("Get %q: %v", query, pr.Errors)
		}
		result := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{
			Schema: schema,
			Args:   pr.SynthArgs,
		})
		if len(result.Errors) > 0 {
			t.Fatalf("ExecutePlan %q: %v", query, result.Errors)
		}
		// Each item's "a" field echoes the value arg.
		got := result.Data
		want := map[string]interface{}{"wide": []interface{}{map[string]interface{}{"a": lit}}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("query %q: got %v, want %v", query, got, want)
		}
	}
}

// TestPlanCacheNormalizeUnnormalizableNoCollision exercises the
// fallback for documents that normalizeDocument can't analyse
// (ambiguous multi-op without operationName, named op not found in
// the document). Two such queries must not collide on the cache key
// — without the raw-doc fingerprint fallback, both would land in the
// same "" slot and the second Get would incorrectly hit the first's
// cached errors.
func TestPlanCacheNormalizeUnnormalizableNoCollision(t *testing.T) {
	schema := benchutil.WideArgedSchemaWithXFieldsAndYItems(2, 1)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	q1 := `query A { wide { a(value: "x") } } query B { wide { a(value: "y") } }`
	q2 := `query A { wide { a(value: "x") } } query C { wide { a(value: "z") } }`

	if r := cache.Get(&schema, q1, ""); len(r.Errors) == 0 {
		t.Fatalf("expected errors on ambiguous multi-op q1")
	}
	if r := cache.Get(&schema, q2, ""); len(r.Errors) == 0 {
		t.Fatalf("expected errors on ambiguous multi-op q2")
	}
	hits, misses := cache.HitsMisses()
	if hits != 0 || misses != 2 {
		t.Fatalf("distinct unnormalizable queries collided: hits=%d misses=%d (want 0/2)", hits, misses)
	}

	// Re-fetch both: each should hit its own slot.
	_ = cache.Get(&schema, q1, "")
	_ = cache.Get(&schema, q2, "")
	hits, misses = cache.HitsMisses()
	if hits != 2 || misses != 2 {
		t.Fatalf("re-fetch didn't hit own slots: hits=%d misses=%d (want 2/2)", hits, misses)
	}
}

// TestPlanCacheSchemaRebuildInvalidation confirms the schema-pointer
// guard: an entry planned against one *Schema falls out of the cache
// when looked up against a freshly built one, even when the schemas
// are structurally identical.
func TestPlanCacheSchemaRebuildInvalidation(t *testing.T) {
	s1 := benchutil.WideArgedSchemaWithXFieldsAndYItems(2, 1)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})

	q := `{ wide { a(value: "x") } }`
	r1 := cache.Get(&s1, q, "")
	if len(r1.Errors) > 0 || r1.Plan == nil {
		t.Fatalf("first call against s1: %v", r1.Errors)
	}

	s2 := benchutil.WideArgedSchemaWithXFieldsAndYItems(2, 1)
	r2 := cache.Get(&s2, q, "")
	if len(r2.Errors) > 0 || r2.Plan == nil {
		t.Fatalf("first call against s2: %v", r2.Errors)
	}
	if r1.Plan == r2.Plan {
		t.Fatalf("rebuilt schema reused stale *Plan pointer")
	}

	// s1 is now invalidated for the same key (cache replaced its slot
	// with the s2-bound plan), so a re-lookup against s1 must miss
	// and re-plan.
	r1b := cache.Get(&s1, q, "")
	if r1b.Plan == r2.Plan {
		t.Fatalf("post-rebuild lookup against s1 returned the s2-bound plan")
	}
}

// TestPlanCacheConcurrentGets exercises the LRU/mutex behavior under
// concurrent access. Many goroutines hammer the same key; we don't
// guarantee they share a single planning pass (that would need
// singleflight) but we do guarantee no panics, no data races (use
// `go test -race`), and consistent results.
func TestPlanCacheConcurrentGets(t *testing.T) {
	schema := benchutil.WideArgedSchemaWithXFieldsAndYItems(2, 1)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	q := `{ wide { a(value: "x") } }`

	const goroutines = 16
	const perG = 32

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < perG; j++ {
				r := cache.Get(&schema, q, "")
				if len(r.Errors) > 0 || r.Plan == nil {
					t.Errorf("concurrent Get: %v", r.Errors)
					return
				}
			}
		}()
	}
	wg.Wait()

	hits, misses := cache.HitsMisses()
	if hits+misses != goroutines*perG {
		t.Fatalf("hits+misses=%d, want %d", hits+misses, goroutines*perG)
	}
	if misses == 0 {
		t.Fatalf("expected at least one miss")
	}
}

// TestPlanCacheReset clears the cache so subsequent lookups miss.
func TestPlanCacheReset(t *testing.T) {
	schema := benchutil.WideArgedSchemaWithXFieldsAndYItems(2, 1)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	q := `{ wide { a(value: "x") } }`
	_ = cache.Get(&schema, q, "")
	cache.Reset()
	_, _ = cache.HitsMisses()
	r := cache.Get(&schema, q, "")
	_, misses := cache.HitsMisses()
	if misses != 2 {
		t.Fatalf("expected 2 misses after Reset, got %d", misses)
	}
	if r.Plan == nil {
		t.Fatalf("expected new plan after Reset, got nil")
	}
}

func TestDoRootValueWithPlanCache(t *testing.T) {
	type root struct{ Name string }
	var source interface{}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query", Fields: graphql.Fields{"value": &graphql.Field{Type: graphql.Boolean, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			source = p.Source
			return true, nil
		}}},
	})})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	want := &root{"cached"}
	// The first call builds the cached plan and the second reuses it.
	for i := 0; i < 2; i++ {
		source = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ value }", PlanCache: cache, Root: want})
		if len(result.Errors) != 0 {
			t.Fatalf("call %d: errors: %v", i, result.Errors)
		}
		if source != want {
			t.Fatalf("call %d: Source = %#v, want %#v", i, source, want)
		}
	}
}

// Two requests whose operation name and text differ are different entries,
// whatever bytes they hold.
func TestPlanCache_OperationNameAndTextAreKeptApart(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "a", nil }},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	requests := []graphql.Params{
		{RequestString: "A\x00{ a }"},
		{OperationName: "\x00A", RequestString: "{ a }"},
	}
	var want []string
	for _, request := range requests {
		request.Schema = schema
		result := graphql.Do(request)
		if len(result.Errors) != 1 {
			t.Fatalf("%q: errors %v, want one", request.RequestString, result.Errors)
		}
		want = append(want, result.Errors[0].Message)
	}
	if want[0] == want[1] {
		t.Fatalf("the two requests fail alike: %q", want[0])
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for run := 0; run < 2; run++ {
		for i, request := range requests {
			request.Schema = schema
			request.PlanCache = cache
			result := graphql.Do(request)
			if len(result.Errors) != 1 || result.Errors[0].Message != want[i] {
				t.Errorf("run %d, %q: errors %v, want %q", run, request.RequestString, result.Errors, want[i])
			}
		}
	}
	// The cache keeps the request that parses and answers its second run;
	// the one that does not parse is parsed each time.
	if hits, misses := cache.HitsMisses(); hits != 1 || misses != 3 {
		t.Errorf("%d hits and %d misses, want 1 and 3", hits, misses)
	}
}

// Two documents whose canonical forms have the same 64-bit FNV-1a hash keep
// entries of their own with Normalize: each request runs its own operation.
func TestPlanCacheNormalizeDocumentsWithTheSameHash(t *testing.T) {
	deleted := 0
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"hello": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "world", nil }},
		}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"deleteAccount": &graphql.Field{Type: graphql.Boolean, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				deleted++
				return true, nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	const (
		mutation = `mutation { a4wvkleyau5ume:deleteAccount }`
		query    = `query { av35nyq2ldbnqf:hello }`
	)

	t.Run("Do", func(t *testing.T) {
		deleted = 0
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
		graphql.Do(graphql.Params{Schema: schema, RequestString: mutation, PlanCache: cache})
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: query, PlanCache: cache})
		if want := map[string]interface{}{"av35nyq2ldbnqf": "world"}; !reflect.DeepEqual(r.Data, want) || len(r.Errors) > 0 {
			t.Errorf("query after the mutation = %v, %v; want %v", r.Data, r.Errors, want)
		}
		if deleted != 1 {
			t.Errorf("mutation ran %d times, want 1", deleted)
		}
	})

	t.Run("Get", func(t *testing.T) {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
		first := cache.Get(&schema, mutation, "")
		second := cache.Get(&schema, query, "")
		if first.Plan == nil || second.Plan == nil || first.Plan == second.Plan {
			t.Errorf("plans %p and %p, want two different plans", first.Plan, second.Plan)
		}
		if hits, _ := cache.HitsMisses(); hits != 0 {
			t.Errorf("hits = %d, want 0", hits)
		}
	})
}

// With Normalize, documents that differ only in the name of their single
// operation keep entries of their own: resolvers see the name of their request.
func TestPlanCacheNormalizeKeepsTheOperationName(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if name := p.Info.Operation.(*ast.OperationDefinition).Name; name != nil {
					return name.Value, nil
				}
				return nil, nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, c := range []struct {
		query string
		want  interface{}
	}{
		{`query Foo { name }`, "Foo"},
		{`query Bar { name }`, "Bar"},
		{`{ name }`, nil},
	} {
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, PlanCache: cache})
		if want := map[string]interface{}{"name": c.want}; !reflect.DeepEqual(r.Data, want) || len(r.Errors) > 0 {
			t.Errorf("%s = %v, %v; want %v", c.query, r.Data, r.Errors, want)
		}
	}
}

// A schema without a record of its types, which NewSchema always makes, is
// known by its address: two of them passed to Do by value never share an
// entry, whatever the memory their copies were in.
func TestPlanCache_SchemaWithoutTypesIsNotShared(t *testing.T) {
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for range 3 {
		graphql.Do(graphql.Params{Schema: graphql.Schema{}, RequestString: `{ a }`, PlanCache: cache})
	}
	if hits, misses := cache.HitsMisses(); hits != 0 || misses != 3 {
		t.Errorf("hits, misses = %d, %d; want 0, 3", hits, misses)
	}
}

// A cached request without extensions keeps its parameters on the stack: a
// pointer to them that escapes anywhere on that path costs an allocation of
// several hundred bytes for each request.
func TestDo_CachedRequestAllocations(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates")
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "a", nil }},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	params := graphql.Params{Schema: schema, RequestString: `{ a }`, PlanCache: graphql.NewPlanCache(graphql.PlanCacheOptions{})}
	if got := testing.AllocsPerRun(100, func() { graphql.Do(params) }); got > 8 {
		t.Errorf("allocations = %v, want at most 8", got)
	}
}

// A resolver that changes the contents of its literal arguments does not change
// what later requests served by the same plan receive.
func TestPlanCache_ArgumentsAreNotShared(t *testing.T) {
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"tags": {Type: graphql.NewList(graphql.String)},
	}})
	type options struct{ Word string }
	words := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Words",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} { return []string{v.GetValue().(string)} },
	})
	pointer := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Options",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} { return &options{Word: v.GetValue().(string)} },
	})
	type box struct{ Words []string }
	value := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Box",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} { return box{Words: []string{v.GetValue().(string)}} },
	})
	change := func(p graphql.ResolveParams) (interface{}, error) {
		received := ""
		if filter, ok := p.Args["filter"].(map[string]interface{}); ok {
			received = fmt.Sprint(filter)
			filter["tags"].([]interface{})[0] = "changed"
			filter["added"] = true
		}
		if list, ok := p.Args["words"].([]string); ok {
			received = fmt.Sprint(list)
			list[0] = "changed"
		}
		if o, ok := p.Args["options"].(*options); ok {
			received = o.Word
			o.Word = "changed"
		}
		if b, ok := p.Args["box"].(box); ok {
			received = b.Words[0]
			b.Words[0] = "changed"
		}
		return received, nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {
				Type:    graphql.String,
				Args:    graphql.FieldConfigArgument{"filter": {Type: input}, "words": {Type: words}, "options": {Type: pointer}, "box": {Type: value}},
				Resolve: change,
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	want := map[string]interface{}{"a": "map[tags:[x]]", "b": "[x]", "c": "x", "d": "x"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				result := graphql.Do(graphql.Params{Schema: schema, PlanCache: cache, RequestString: `{ a: f(filter: {tags: ["x"]}) b: f(words: "x") c: f(options: "x") d: f(box: "x") }`})
				if len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
					t.Errorf("got %v, %v; want %v", result.Data, result.Errors, want)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// Literal arguments are coerced once for a request however many times the field
// runs, and a default value is passed as it is, even one that holds itself.
func TestPlanCache_ArgumentsAreCoercedOnce(t *testing.T) {
	parsed, named := 0, 0
	bag := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Bag",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} {
			parsed++
			return map[string]interface{}{}
		},
	})
	name := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Name",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} {
			named++
			return v.GetValue()
		},
	})
	cyclic := map[string]interface{}{}
	cyclic["self"] = cyclic
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"f": {
			Type: graphql.Boolean,
			Args: graphql.FieldConfigArgument{"given": {Type: bag}, "name": {Type: name}, "omitted": {Type: bag, DefaultValue: cyclic}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				omitted := p.Args["omitted"].(map[string]interface{})
				return p.Args["name"] == "x" && p.Args["given"] != nil && reflect.ValueOf(omitted).Pointer() == reflect.ValueOf(cyclic).Pointer(), nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]int, 50), nil }},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	run := func() {
		result := graphql.Do(graphql.Params{Schema: schema, PlanCache: cache, RequestString: `{ items { f(given: {}, name: "x") } }`})
		if len(result.Errors) != 0 {
			t.Fatal(result.Errors)
		}
		for _, i := range result.Data.(map[string]interface{})["items"].([]interface{}) {
			if i.(map[string]interface{})["f"] != true {
				t.Fatal("an argument is missing, or the default value was copied")
			}
		}
	}
	run()
	parsed, named = 0, 0
	run()
	if parsed != 1 {
		t.Errorf("a request served by the cache parsed the literal %d times, want 1", parsed)
	}
	if named != 0 {
		t.Errorf("a request served by the cache parsed the literal of a string %d times, want 0", named)
	}
}

// Besides parsing, what normalization costs a request that takes no literal
// out does not grow with its arguments.
func TestPlanCache_AllocationsOfNormalizing(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates")
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"x": {Type: graphql.NewList(graphql.String)}}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	normalizing := func(variables int) float64 {
		query := "query ($v: String) { f(x: [" + strings.Repeat("$v ", variables) + "]) }"
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
		if result := cache.Get(&schema, query, ""); result.Plan == nil {
			t.Fatal(result.Errors)
		}
		get := testing.AllocsPerRun(20, func() { cache.Get(&schema, query, "") })
		return get - testing.AllocsPerRun(20, func() {
			if _, err := parser.Parse(parser.ParseParams{Source: query}); err != nil {
				t.Fatal(err)
			}
		})
	}
	// The key grows as it is written, which takes a few more.
	if few, many := normalizing(10), normalizing(1000); many > few+20 {
		t.Errorf("normalizing takes %v allocations with 1000 variables and %v with 10", many, few)
	}
}
