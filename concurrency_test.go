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
			if got := eCtx.runsConcurrently(parent, fp.fieldDef, fp.fieldDef.Resolve); got != want[fp.fieldName][i] {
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

// A field that the library derived from a struct is concurrent only when it is
// asked to be, or when its resolver is not the one the library gave it.
func TestRunsConcurrently_DerivedFields(t *testing.T) {
	type Embedded struct{ Promoted string }
	type item struct {
		Embedded
		Read, On, Replaced, Wrapped string
		Pointer                     *int
	}
	other := func(ResolveParams) (interface{}, error) { return nil, nil }
	given := BindFields(struct {
		Bound    string `json:"bound"`
		BoundOwn string `json:"boundOwn"`
	}{})
	given["boundOwn"].Resolve = other
	given["given"] = &Field{Type: String, Resolve: other}
	object := ObjectOf[item](NewTypeRegistry(), ObjectOfConfig{Fields: given})
	fields := object.Fields()
	if err := object.Error(); err != nil {
		t.Fatal(err)
	}
	fields["on"].Concurrency = FieldConcurrencyOn
	fields["replaced"].Resolve = other
	read := fields["wrapped"].Resolve
	fields["wrapped"].Resolve = func(p ResolveParams) (interface{}, error) { return read(p) }

	eCtx := &executionContext{callerContext: context.Background()}
	eCtx.concurrency.resolvers = true
	for name, want := range map[string]bool{
		"read": false, "pointer": false, "promoted": false, "bound": false,
		"on": true, "replaced": true, "wrapped": true, "boundOwn": true, "given": true,
	} {
		field := fields[name]
		if field == nil {
			t.Errorf("no field %s", name)
			continue
		}
		if got := eCtx.runsConcurrently(object, field, field.Resolve); got != want {
			t.Errorf("%s: concurrent = %v, want %v", name, got, want)
		}
	}
}

// endedContext is a context that has ended and whose Done is never ready,
// as a context is to a select that found a free place first.
type endedContext struct{ context.Context }

func (endedContext) Done() <-chan struct{} { return nil }
func (endedContext) Err() error            { return context.Canceled }

// A place that is free when the context has already ended is given back,
// whether acquire noticed the context while it waited or after it.
func TestAcquireAfterTheContextEnded(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	contexts := map[string]context.Context{
		"noticed while waiting or after": cancelled,
		"noticed after":                  endedContext{context.Background()},
	}
	configs := []ConcurrencyConfig{
		{MaxPerRequest: 1, MaxTotal: 1},
		{MaxPerRequest: 1},
		{MaxPerRequest: -1, MaxTotal: 1},
		{MaxPerRequest: -1},
	}
	for name, ctx := range contexts {
		for _, config := range configs {
			eCtx := &executionContext{callerContext: ctx}
			eCtx.setConcurrency(newConcurrencyOptions(config), 0)
			for range 3 {
				if err := eCtx.acquire(); err != context.Canceled {
					t.Fatalf("%s, %+v: acquire returned %v, want the context's error", name, config, err)
				}
				// Checked after each call: a place left taken would keep
				// the next call waiting.
				if len(eCtx.concurrency.slots) != 0 || len(eCtx.concurrency.total) != 0 {
					t.Fatalf("%s, %+v: %d places of the request and %d of the schema are taken, want none",
						name, config, len(eCtx.concurrency.slots), len(eCtx.concurrency.total))
				}
			}
		}
	}
}

// A result that is there when the context has ended is taken, whichever of
// the two the wait notices first, and a batch that is not called yet is not
// called for a request whose context has ended.
func TestReceiveTakesAResultThatIsThere(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	eCtx := &executionContext{callerContext: ctx}
	var calls int
	field := &FieldDefinition{Name: "field", BatchResolve: func([]ResolveParams) []BatchResult {
		calls++
		return []BatchResult{{Value: "batched"}}
	}}
	for range 64 {
		calls = 0
		placeholder, err := enqueueBatchCall(field, ResolveParams{exec: eCtx})
		if err != nil {
			t.Fatal(err)
		}
		if r, err := eCtx.receive(nil, placeholder.(*batchCall)); err != context.Canceled {
			t.Fatalf("a call of a batch not called yet resolved to %v, %v, %v; want context.Canceled", r.value, r.err, err)
		}
		if calls != 0 {
			t.Fatalf("BatchResolve was called %d times for a canceled uncalled batch; want 0", calls)
		}
		called, _ := enqueueBatchCall(field, ResolveParams{exec: eCtx})
		if err := called.(*batchCall).batch.call(false, context.Background()); err != nil {
			t.Fatal(err)
		}
		if r, err := eCtx.receive(nil, called.(*batchCall)); err != nil || r.err != nil || r.value != "batched" {
			t.Fatalf("a call of a batch resolved to %v, %v, %v; want its value", r.value, r.err, err)
		}
		if calls != 1 {
			t.Fatalf("BatchResolve was called %d times for an already-called batch; want 1", calls)
		}
		result := make(chan resolved, 1)
		result <- resolved{value: "concurrent"}
		if r, err := eCtx.receive(result, nil); err != nil || r.value != "concurrent" {
			t.Fatalf("a concurrent resolver resolved to %v, %v; want its value", r.value, err)
		}
	}
}
