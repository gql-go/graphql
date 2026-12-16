package graphql

import (
	"context"
	"testing"

	"github.com/gql-go/graphql/language/parser"
)

func TestConcurrencyLimits(t *testing.T) {
	cases := []struct {
		name      string
		config    *ConcurrencyConfig
		requested int
		wantLimit int
		wantTotal int
	}{
		{"no configuration", nil, 0, DefaultMaxConcurrentResolvers, 0},
		{"no configuration, request", nil, 7, 7, 0},
		{"zero is the default", &ConcurrencyConfig{Resolvers: true}, 0, DefaultMaxConcurrentResolvers, 0},
		{"a limit", &ConcurrencyConfig{MaxPerRequest: 3, MaxTotal: 9}, 0, 3, 9},
		{"negative removes it", &ConcurrencyConfig{MaxPerRequest: -1, MaxTotal: -1}, 0, 0, 0},
		{"the request replaces it", &ConcurrencyConfig{MaxPerRequest: 3, MaxTotal: 9}, 5, 5, 9},
		{"the request removes it", &ConcurrencyConfig{MaxPerRequest: 3, MaxTotal: 9}, -1, 0, 9},
		{"the request sets it", &ConcurrencyConfig{MaxPerRequest: -1}, 2, 2, 0},
	}
	for _, c := range cases {
		var options *concurrencyOptions
		if c.config != nil {
			options = newConcurrencyOptions(*c.config)
		}
		eCtx := &executionContext{}
		eCtx.setConcurrency(options, c.requested)
		if eCtx.concurrency.limit != c.wantLimit || cap(eCtx.concurrency.total) != c.wantTotal {
			t.Errorf("%s: %d for the request and %d in total, want %d and %d",
				c.name, eCtx.concurrency.limit, cap(eCtx.concurrency.total), c.wantLimit, c.wantTotal)
		}
		if c.config != nil && eCtx.concurrency.resolvers != c.config.Resolvers {
			t.Errorf("%s: resolvers = %v, want %v", c.name, eCtx.concurrency.resolvers, c.config.Resolvers)
		}
	}
}

// ConcurrencyConfig.Resolvers leaves out the introspection fields and the
// fields served by the default resolver; Field.Concurrency decides for its
// field.
func TestRunsConcurrently(t *testing.T) {
	resolve := func(ResolveParams) (interface{}, error) { return nil, nil }
	schema, err := NewSchema(SchemaConfig{
		Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
			"resolved":   {Type: String, Resolve: resolve},
			"defaulted":  {Type: String},
			"off":        {Type: String, Resolve: resolve, Concurrency: FieldConcurrencyOff},
			"on":         {Type: String, Resolve: resolve, Concurrency: FieldConcurrencyOn},
			"defaultOn":  {Type: String, Concurrency: FieldConcurrencyOn},
			"defaultOff": {Type: String, Concurrency: FieldConcurrencyOff},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{
		Source: `{ resolved defaulted off on defaultOn defaultOff __typename __schema { types { name } } __type(name: "Query") { name } }`,
	})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	root, err := plan.rootFor(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]bool{
		"resolved":   {false, true},
		"defaulted":  {false, false},
		"off":        {false, false},
		"on":         {true, true},
		"defaultOn":  {true, true},
		"defaultOff": {false, false},
		"__typename": {false, false},
		"__schema":   {false, false},
		"__type":     {false, false},
	}
	check := func(parent *Object, fp *fieldPlan) {
		for i, resolvers := range []bool{false, true} {
			eCtx := &executionContext{callerContext: context.Background()}
			eCtx.concurrency.resolvers = resolvers
			if got := eCtx.runsConcurrently(parent, fp.fieldDef); got != want[fp.fieldName][i] {
				t.Errorf("%s with Resolvers %v: concurrent = %v, want %v", fp.fieldName, resolvers, got, want[fp.fieldName][i])
			}
		}
	}
	if len(root.fields) != len(want) {
		t.Fatalf("%d fields planned, want %d", len(root.fields), len(want))
	}
	for _, fp := range root.fields {
		check(schema.QueryType(), fp)
	}
	// The fields of the introspection types have resolvers of their own.
	want["types"] = [2]bool{false, false}
	for _, fp := range root.fields {
		if fp.fieldName == "__schema" {
			check(SchemaType, fp.sub.fields[0])
		}
	}
}

// A place that is free when the context has already ended is given back.
func TestAcquireAfterTheContextEnded(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	eCtx := &executionContext{callerContext: ctx}
	eCtx.setConcurrency(newConcurrencyOptions(ConcurrencyConfig{MaxPerRequest: 1, MaxTotal: 1}), 0)
	for range 3 {
		if err := eCtx.acquire(); err != context.Canceled {
			t.Fatalf("acquire returned %v, want the context's error", err)
		}
	}
	if len(eCtx.concurrency.slots) != 0 || len(eCtx.concurrency.total) != 0 {
		t.Errorf("%d places of the request and %d of the schema are taken, want none",
			len(eCtx.concurrency.slots), len(eCtx.concurrency.total))
	}
}
