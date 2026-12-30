package unit_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// buildNormalizeTestSchema builds a small schema with enough type
// variety to exercise the fingerprint walker's branches: scalar
// args (Int, Float, Bool, String, Enum), List arg, NonNull arg,
// InputObject arg, an inline-fragmentable interface, and a
// fragment-spreadable object.
func buildNormalizeTestSchema(t *testing.T) graphql.Schema {
	t.Helper()
	color := graphql.NewEnum(graphql.EnumConfig{
		Name: "Color",
		Values: graphql.EnumValueConfigMap{
			"RED":  &graphql.EnumValueConfig{Value: "RED"},
			"BLUE": &graphql.EnumValueConfig{Value: "BLUE"},
		},
	})
	point := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Point",
		Fields: graphql.InputObjectConfigFieldMap{
			"x": &graphql.InputObjectFieldConfig{Type: graphql.Int},
			"y": &graphql.InputObjectFieldConfig{Type: graphql.Int},
		},
	})
	thingIface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Thing",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return nil
		},
	})
	widget := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Widget",
		Interfaces: []*graphql.Interface{thingIface},
		Fields: graphql.Fields{
			"name":   &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return "w", nil }},
			"weight": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return 1, nil }},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool { return true },
	})
	q := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"echoInt": &graphql.Field{
				Type: graphql.Int,
				Args: graphql.FieldConfigArgument{
					"v": &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil },
			},
			"echoFloat": &graphql.Field{
				Type: graphql.Float,
				Args: graphql.FieldConfigArgument{
					"v": &graphql.ArgumentConfig{Type: graphql.Float},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil },
			},
			"echoBool": &graphql.Field{
				Type: graphql.Boolean,
				Args: graphql.FieldConfigArgument{
					"v": &graphql.ArgumentConfig{Type: graphql.Boolean},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil },
			},
			"echoColor": &graphql.Field{
				Type: color,
				Args: graphql.FieldConfigArgument{
					"v": &graphql.ArgumentConfig{Type: color},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil },
			},
			"echoIntList": &graphql.Field{
				Type: graphql.NewList(graphql.Int),
				Args: graphql.FieldConfigArgument{
					"vs": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.Int)},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["vs"], nil },
			},
			"echoNonNull": &graphql.Field{
				Type: graphql.Int,
				Args: graphql.FieldConfigArgument{
					"v": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.Int)},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil },
			},
			"echoPoint": &graphql.Field{
				Type: graphql.Int,
				Args: graphql.FieldConfigArgument{
					"p": &graphql.ArgumentConfig{Type: point},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					if m, ok := p.Args["p"].(map[string]interface{}); ok {
						return m["x"], nil
					}
					return 0, nil
				},
			},
			"thing": &graphql.Field{
				Type:    thingIface,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return struct{}{}, nil },
			},
			"widget": &graphql.Field{
				Type:    widget,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return struct{}{}, nil },
			},
		},
	})
	thingIface.ResolveType = func(p graphql.ResolveTypeParams) *graphql.Object { return widget }
	s, err := graphql.NewSchema(graphql.SchemaConfig{Query: q, Types: []graphql.Type{widget}})
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	return s
}

// TestPlanCacheNormalizeArgKinds drives every arm of the literal
// extractor + fingerprint writeValue: Int / Float / Bool / Enum /
// List / InputObject. Two identical-shape queries with different
// literals must collapse to the same plan; a different-shape query
// (different field) must miss.
func TestPlanCacheNormalizeArgKinds(t *testing.T) {
	schema := buildNormalizeTestSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	cases := []struct {
		name string
		a, b string
	}{
		{"Int", `{ echoInt(v: 1) }`, `{ echoInt(v: 999) }`},
		{"Float", `{ echoFloat(v: 1.5) }`, `{ echoFloat(v: 9.5) }`},
		{"Bool", `{ echoBool(v: true) }`, `{ echoBool(v: false) }`},
		{"Enum", `{ echoColor(v: RED) }`, `{ echoColor(v: BLUE) }`},
		{"List", `{ echoIntList(vs: [1,2,3]) }`, `{ echoIntList(vs: [9,8]) }`},
		{"NonNull", `{ echoNonNull(v: 1) }`, `{ echoNonNull(v: 99) }`},
		{"InputObject", `{ echoPoint(p: {x: 1, y: 2}) }`, `{ echoPoint(p: {x: 9, y: 9}) }`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r1 := cache.Get(&schema, tc.a, "")
			if len(r1.Errors) > 0 || r1.Plan == nil {
				t.Fatalf("a: %v", r1.Errors)
			}
			r2 := cache.Get(&schema, tc.b, "")
			if len(r2.Errors) > 0 {
				t.Fatalf("b: %v", r2.Errors)
			}
			if r1.Plan != r2.Plan {
				t.Fatalf("normalized literal-only variations must share *Plan (kind=%s)", tc.name)
			}
		})
	}
}

// TestPlanCacheNormalizeFragmentSpreadFingerprint verifies that
// fragment definitions participate in the cache key — two queries
// whose only difference is the body of a spread fragment must miss.
func TestPlanCacheNormalizeFragmentSpreadFingerprint(t *testing.T) {
	schema := buildNormalizeTestSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	q1 := `query { widget { ...F } } fragment F on Widget { name }`
	q2 := `query { widget { ...F } } fragment F on Widget { weight }`

	r1 := cache.Get(&schema, q1, "")
	if len(r1.Errors) > 0 || r1.Plan == nil {
		t.Fatalf("q1: %v", r1.Errors)
	}
	r2 := cache.Get(&schema, q2, "")
	if len(r2.Errors) > 0 || r2.Plan == nil {
		t.Fatalf("q2: %v", r2.Errors)
	}
	if r1.Plan == r2.Plan {
		t.Fatalf("queries with different fragment bodies must produce different *Plan")
	}
}

// Same fragment body, two queries that spread it identically must
// share a plan — exercises writeFragmentBody's visited-cache path.
func TestPlanCacheNormalizeFragmentSpreadShared(t *testing.T) {
	schema := buildNormalizeTestSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	q := `query { widget { ...F ...F } } fragment F on Widget { name weight }`
	r1 := cache.Get(&schema, q, "")
	if len(r1.Errors) > 0 || r1.Plan == nil {
		t.Fatalf("q: %v", r1.Errors)
	}
	r2 := cache.Get(&schema, q, "")
	if r1.Plan != r2.Plan {
		t.Fatalf("identical query must hit cache")
	}
}

// TestPlanCacheNormalizeInlineFragmentPath drills the InlineFragment
// arm of normalizeSelectionSet — the planner must follow inline
// fragments' selection sets during literal extraction.
func TestPlanCacheNormalizeInlineFragmentPath(t *testing.T) {
	schema := buildNormalizeTestSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	q1 := `{ thing { ... on Widget { name } } }`
	q2 := `{ thing { ... on Widget { weight } } }`

	r1 := cache.Get(&schema, q1, "")
	if len(r1.Errors) > 0 || r1.Plan == nil {
		t.Fatalf("q1: %v", r1.Errors)
	}
	r2 := cache.Get(&schema, q2, "")
	if r1.Plan == r2.Plan {
		t.Fatalf("inline fragments selecting different fields must miss the cache")
	}
}

// TestPlanCacheNormalizeUnextractableLiteralsFingerprinted exercises
// the literal-kind arms of writeValue. Values containing a nested
// variable are not extractable into synth vars, so the literal
// survives in the document and writeValue's Int/Float/Bool/Enum/
// String/List/ObjectValue branches must produce kind-distinct
// fingerprints.
func TestPlanCacheNormalizeUnextractableLiteralsFingerprinted(t *testing.T) {
	schema := buildNormalizeTestSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	// List with nested variable can't be extracted as a whole.
	a := `query Q($x: Int) { echoIntList(vs: [1, $x, 3]) }`
	b := `query Q($x: Int) { echoIntList(vs: [9, $x, 9]) }`
	c := `query Q($x: Int) { echoIntList(vs: [1, $x, 9]) }`

	r1 := cache.Get(&schema, a, "Q")
	if len(r1.Errors) > 0 || r1.Plan == nil {
		t.Fatalf("a: %v", r1.Errors)
	}
	r2 := cache.Get(&schema, b, "Q")
	if len(r2.Errors) > 0 {
		t.Fatalf("b: %v", r2.Errors)
	}
	if r1.Plan == r2.Plan {
		t.Fatalf("un-extractable literal differences must not collapse to one plan")
	}
	r3 := cache.Get(&schema, c, "Q")
	if len(r3.Errors) > 0 {
		t.Fatalf("c: %v", r3.Errors)
	}
	if r1.Plan == r3.Plan || r2.Plan == r3.Plan {
		t.Fatalf("each distinct literal layout must produce its own plan")
	}
}

// TestPlanCacheNormalizeVariableTypes exercises writeType against
// NonNull and List wrappings in the operation's VariableDefinitions.
func TestPlanCacheNormalizeVariableTypes(t *testing.T) {
	schema := buildNormalizeTestSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})

	queries := []string{
		`query Q($v: Int!) { echoNonNull(v: $v) }`,
		`query Q($v: Int) { echoInt(v: $v) }`,
		`query Q($vs: [Int]) { echoIntList(vs: $vs) }`,
	}
	plans := map[*graphql.Plan]bool{}
	for _, q := range queries {
		r := cache.Get(&schema, q, "Q")
		if len(r.Errors) > 0 || r.Plan == nil {
			t.Fatalf("%q: %v", q, r.Errors)
		}
		plans[r.Plan] = true
	}
	if len(plans) != len(queries) {
		t.Fatalf("expected %d distinct plans across NonNull/Nullable/List variable shapes, got %d", len(queries), len(plans))
	}
}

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
	// hitBytes returns the bytes allocated by a cache hit on a document whose
	// type definition nests lists depth deep.
	hitBytes := func(depth int) uint64 {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{
			Normalize:     true,
			MaxQueryBytes: 1 << 20,
			ParseOptions:  parser.ParseOptions{MaxDepth: -1},
		})
		query := `{ g(v: 1) } type Extra @d(a: ` + strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth) + `) { a: Int }`
		if got := cachedResult(t, &schema, cache, query, ""); !strings.HasPrefix(got, "error: ") {
			t.Fatalf("result = %s, want a validation error", got)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if got := cachedResult(t, &schema, cache, query, ""); !strings.HasPrefix(got, "error: ") {
			t.Fatalf("cached result = %s, want the validation error", got)
		}
		runtime.ReadMemStats(&after)
		if hits, _ := cache.HitsMisses(); hits != 1 {
			t.Fatalf("hits = %d, want 1", hits)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	// Four times the depth allocates about four times as much in linear time,
	// and sixteen times as much in quadratic time.
	small, large := hitBytes(1000), hitBytes(4000)
	if large > 8*small {
		t.Errorf("a cache hit allocated %d bytes at depth 4000 and %d at depth 1000, want linear growth", large, small)
	}
}

// With Normalize, documents that differ only in the directives of a variable
// definition do not share an entry, so each is validated.
func TestPlanCache_NormalizeVariableDirectives(t *testing.T) {
	onVariable := graphql.NewDirective(graphql.DirectiveConfig{Name: "v", Locations: []string{graphql.DirectiveLocationVariableDefinition}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int}}},
		}}),
		Directives: append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), onVariable),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `query ($a: Int @v) { f(a: $a) }`, PlanCache: cache}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	for _, request := range []string{
		`query ($a: Int @unknown) { f(a: $a) }`,
		`query ($a: Int @skip(if: true)) { f(a: $a) }`,
	} {
		want := graphql.Do(graphql.Params{Schema: schema, RequestString: request})
		got := graphql.Do(graphql.Params{Schema: schema, RequestString: request, PlanCache: cache})
		if len(want.Errors) == 0 || len(got.Errors) != len(want.Errors) || got.Errors[0].Message != want.Errors[0].Message {
			t.Errorf("%s: got %v, want %v", request, got.Errors, want.Errors)
		}
	}
}

// TestNormalizedPlanCacheCostIsLinear plans, through a normalizing cache,
// documents nested deep with many variables at the bottom, whose names the
// normalization collects, and requires four times the document to allocate
// less than eight times as much.
func TestNormalizedPlanCacheCostIsLinear(t *testing.T) {
	schema := ancestorsSchema(t)
	document := func(n int) string {
		depth := n / 40
		return "query ($v: Int) { human {" + strings.Repeat(" friend {", depth) + " tag(x: [" + strings.Repeat("$v, ", n) + "])" + strings.Repeat(" }", depth) + " } }"
	}
	measure := func(query string) uint64 {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true, MaxQueryBytes: 1 << 22})
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		pr := cache.Get(&schema, query, "")
		runtime.ReadMemStats(&after)
		if len(pr.Errors) != 0 {
			t.Fatal(pr.Errors)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	n := 5000
	if raceEnabled {
		n = 2000
	}
	small, large := measure(document(n)), measure(document(4*n))
	if large > 8*small {
		t.Fatalf("%d variables allocated %d bytes, %d allocated %d", n, small, 4*n, large)
	}
	t.Logf("%d variables allocated %d bytes, %d allocated %d (%.2fx)", n, small, 4*n, large, float64(large)/float64(small))
}

// With Normalize, the operation a resolver sees keeps its description, and
// documents that differ only in a description do not share an entry.
func TestPlanCache_NormalizeKeepsOperationDescription(t *testing.T) {
	var got string
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if op, ok := p.Info.Operation.(*ast.OperationDefinition); ok && op.Description != nil {
					got = op.Description.Value
				}
				return p.Args["a"], nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, tc := range []struct{ request, operation, want string }{
		{`"A" query { f(a: 1) }`, "", "A"},
		{`"B" query { f(a: 2) }`, "", "B"},
		{`"C" query { f }`, "", "C"},
		{`"D" query { f }`, "", "D"},
		{`"E" query { ...F } fragment F on Query { f }`, "", "E"},
		{`"E" query { ...F } "G" fragment F on Query { f }`, "", "E"},
		{`"E" query ("V" $a: Int) { f(a: $a) }`, "", "E"},
		{`"E" query ("W" $a: Int) { f(a: $a) }`, "", "E"},
		{`"E" query Q { f } "X" query R { f }`, "Q", "E"},
		{`"E" query Q { f } "Y" query R { f }`, "Q", "E"},
	} {
		got = ""
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: tc.request, OperationName: tc.operation, PlanCache: cache})
		if len(result.Errors) > 0 || got != tc.want {
			t.Errorf("%s: errors %v, description %q", tc.request, result.Errors, got)
		}
	}
	if hits, _ := cache.HitsMisses(); hits != 0 {
		t.Errorf("%d hits, want none", hits)
	}
}

// A field with many arguments finds the definition of each of them.
func TestPlanCache_NormalizeManyArguments(t *testing.T) {
	args := graphql.FieldConfigArgument{}
	var query strings.Builder
	query.WriteString("{ f(")
	for i := range 20 {
		name, typ, value := fmt.Sprintf("x%d", i), graphql.Input(graphql.Int), fmt.Sprint(i)
		if i%2 == 0 {
			typ, value = graphql.String, fmt.Sprintf("%q", value)
		}
		args[name] = &graphql.ArgumentConfig{Type: typ}
		fmt.Fprintf(&query, "%s: %s ", name, value)
	}
	query.WriteString(") }")
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: args, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return fmt.Sprintf("%#v", p.Args), nil }},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	want := graphql.Do(graphql.Params{Schema: schema, RequestString: query.String()})
	if want.HasErrors() {
		t.Fatal(want.Errors)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	if result := cache.Get(&schema, query.String(), ""); len(result.SynthArgs) != 20 {
		t.Fatalf("got %d values, %v, want 20", len(result.SynthArgs), result.Errors)
	}
	if got := graphql.Do(graphql.Params{Schema: schema, RequestString: query.String(), PlanCache: cache}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if hits, _ := cache.HitsMisses(); hits != 1 {
		t.Errorf("got %d hits, want 1", hits)
	}
}
