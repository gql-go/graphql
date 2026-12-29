package integration_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
)

// quietExtension is an extension whose hooks do nothing.
type quietExtension struct{ name string }

func (e quietExtension) Name() string                                                { return e.name }
func (e quietExtension) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (e quietExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (e quietExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (e quietExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}
func (e quietExtension) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return ctx, func(interface{}, error) {}
}
func (e quietExtension) HasResult() bool                       { return false }
func (e quietExtension) GetResult(context.Context) interface{} { return nil }

// eventLog collects the calls of hooks from any goroutine.
type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) add(format string, args ...interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, fmt.Sprintf(format, args...))
}

// take returns the events and forgets them.
func (l *eventLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	events := l.events
	l.events = nil
	return events
}

func (l *eventLog) expect(t *testing.T, want ...string) {
	t.Helper()
	if got := l.take(); !slices.Equal(got, want) {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

type operationKey struct{}

// operationExtension records the operations and the fields it sees, and leaves
// out the fields of the operations named in skip.
type operationExtension struct {
	quietExtension
	log  *eventLog
	skip string
}

func (e operationExtension) OperationDidStart(ctx context.Context, operation graphql.OperationInfo) (context.Context, graphql.OperationHooks) {
	name := ""
	if operation.Definition.Name != nil {
		name = operation.Definition.Name.Value
	}
	e.log.add("%s: %s %q %v", e.name, operation.Type, operation.Name, name == operation.Name)
	return context.WithValue(ctx, operationKey{}, operation.Name), graphql.OperationHooks{SkipFields: operation.Name == e.skip}
}
func (e operationExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	e.log.add("%s: execution of %q", e.name, ctx.Value(operationKey{}))
	return ctx, func(*graphql.Result) {}
}
func (e operationExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.log.add("%s: %s", e.name, info.FieldName)
	return ctx, func(_ interface{}, err error) { e.log.add("%s: %s done, %v", e.name, info.FieldName, err) }
}

func operationSchema(t testing.TB, extensions ...graphql.Extension) graphql.Schema {
	t.Helper()
	a := graphql.Fields{"a": &graphql.Field{
		Type:    graphql.String,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Context.Value(operationKey{}), nil },
	}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: a}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: a}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"a": &graphql.Field{
			Type:    graphql.String,
			Resolve: a["a"].Resolve,
			Subscribe: func(graphql.ResolveParams) (interface{}, error) {
				events := make(chan interface{}, 2)
				events <- 1
				events <- 2
				close(events)
				return events, nil
			},
		}}}),
		Extensions: extensions,
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// An extension learns the operation on every way to execute it, before its
// ExecutionDidStart, and the context it returns reaches the resolvers.
func TestOperationExtension_Paths(t *testing.T) {
	log := &eventLog{}
	schema := operationSchema(t, operationExtension{quietExtension: quietExtension{"op"}, log: log, skip: "-"})
	const query = `query A { a } mutation B { a }`
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, result *graphql.Result, kind, name string) {
		t.Helper()
		if want := map[string]interface{}{"a": name}; result.HasErrors() || !reflect.DeepEqual(result.Data, want) {
			t.Errorf("result = %v, %v, want %v", result.Data, result.Errors, want)
		}
		log.expect(t, fmt.Sprintf("op: %s %q true", kind, name), fmt.Sprintf("op: execution of %q", name), "op: a", "op: a done, <nil>")
	}
	t.Run("Do", func(t *testing.T) {
		check(t, graphql.Do(graphql.Params{Schema: schema, RequestString: query, OperationName: "A"}), "query", "A")
		check(t, graphql.Do(graphql.Params{Schema: schema, RequestString: query, OperationName: "B"}), "mutation", "B")
		check(t, graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`}), "query", "")
	})
	t.Run("Execute", func(t *testing.T) {
		check(t, graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, OperationName: "B"}), "mutation", "B")
	})
	t.Run("ExecutePlan", func(t *testing.T) {
		plan, err := graphql.PlanQuery(&schema, doc, "A")
		if err != nil {
			t.Fatal(err)
		}
		check(t, graphql.ExecutePlan(plan, graphql.ExecuteParams{}), "query", "A")
	})
	t.Run("PlanCache", func(t *testing.T) {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		for i := 0; i < 2; i++ {
			check(t, graphql.Do(graphql.Params{Schema: schema, RequestString: query, OperationName: "A", PlanCache: cache}), "query", "A")
		}
	})
	t.Run("Subscribe", func(t *testing.T) {
		// The next event may be executed while a result is read.
		events := 0
		for result := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription C { a }`}) {
			events++
			if want := map[string]interface{}{"a": "C"}; result.HasErrors() || !reflect.DeepEqual(result.Data, want) {
				t.Errorf("result = %v, %v, want %v", result.Data, result.Errors, want)
			}
		}
		if events != 2 {
			t.Errorf("%d events, want 2", events)
		}
		event := []string{`op: subscription "C" true`, `op: execution of "C"`, "op: a", "op: a done, <nil>"}
		log.expect(t, append(event, event...)...)
	})
}

// rejectionExtension records the requests rejected for their operation, after
// changing the errors it receives, and panics when fail is set.
type rejectionExtension struct {
	operationExtension
	fail bool
}

func (e rejectionExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return context.WithValue(ctx, operationKey{}, "validated"), func(errs []gqlerrors.FormattedError) {
		e.log.add("%s: %d validation errors", e.name, len(errs))
	}
}

func (e rejectionExtension) OperationRejected(ctx context.Context, errs []gqlerrors.FormattedError) {
	for i := range errs {
		e.log.add("%s: rejected, %v, %s, %v", e.name, ctx.Value(operationKey{}), errs[i].Message, errs[i].Kind() == gqlerrors.KindOperation)
		errs[i].Message = "changed"
	}
	if e.fail {
		panic("cannot record")
	}
}

func newRejectionExtension(name string, log *eventLog) rejectionExtension {
	return rejectionExtension{operationExtension: operationExtension{quietExtension: quietExtension{name}, log: log, skip: "-"}}
}

// A request whose operation cannot be executed calls OperationRejected once,
// with the errors of the result, and no hook of the execution.
func TestRejectionExtension_Paths(t *testing.T) {
	log := &eventLog{}
	// The second extension does not implement the hook.
	schema := operationSchema(t, newRejectionExtension("r", log), quietExtension{"quiet"})
	for _, test := range []struct{ name, query, operation, message string }{
		{"unknown name", `query A { a } query B { a }`, "C", `Unknown operation named "C".`},
		{"several operations", `query A { a } query B { a }`, "", "Must provide operation name if query contains multiple operations."},
	} {
		t.Run(test.name, func(t *testing.T) {
			check := func(t *testing.T, result *graphql.Result, events ...string) {
				t.Helper()
				if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != test.message {
					t.Errorf("result = %v, %v, want the error %q", result.Data, result.Errors, test.message)
				}
				log.expect(t, events...)
			}
			params := graphql.Params{Schema: schema, RequestString: test.query, OperationName: test.operation}
			events := []string{"r: 0 validation errors", "r: rejected, validated, " + test.message + ", true"}
			check(t, graphql.Do(params), events...)
			for _, normalize := range []bool{false, true} {
				params.PlanCache = graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
				for range 2 {
					check(t, graphql.Do(params), events...)
				}
				if hits, misses := params.PlanCache.HitsMisses(); hits != 1 || misses != 1 {
					t.Errorf("Normalize %v: %d hits and %d misses, want 1 of each", normalize, hits, misses)
				}
			}
			doc, err := parser.Parse(parser.ParseParams{Source: test.query})
			if err != nil {
				t.Fatal(err)
			}
			check(t, graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, OperationName: test.operation}),
				"r: rejected, <nil>, "+test.message+", true")
		})
	}
}

// An operation whose root type the schema does not have is rejected too.
func TestRejectionExtension_NoRootType(t *testing.T) {
	log := &eventLog{}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:      graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}}),
		Extensions: []graphql.Extension{newRejectionExtension("r", log)},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { a }`})
	if len(result.Errors) != 1 {
		t.Fatalf("errors %v, want 1", result.Errors)
	}
	log.expect(t, "r: 0 validation errors", "r: rejected, validated, "+result.Errors[0].Message+", true")
}

// The other failures of a request do not call OperationRejected.
func TestRejectionExtension_OtherFailures(t *testing.T) {
	log := &eventLog{}
	schema := operationSchema(t, newRejectionExtension("r", log))
	for query, kind := range map[string]gqlerrors.Kind{
		`{`:           gqlerrors.KindSyntax,
		`{ missing }`: gqlerrors.KindValidation,
		`query A($v: Boolean!) { a @skip(if: $v) }`: gqlerrors.KindVariables,
	} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		if len(result.Errors) != 1 || result.Errors[0].Kind() != kind {
			t.Errorf("%s: errors %v, want one of the kind %v", query, result.Errors, kind)
		}
	}
	for _, event := range log.take() {
		if strings.Contains(event, "rejected") {
			t.Error(event)
		}
	}
}

// A panic in OperationRejected adds its error, and the next extension is
// still called.
func TestRejectionExtension_Panic(t *testing.T) {
	log := &eventLog{}
	failing := newRejectionExtension("failing", log)
	failing.fail = true
	schema := operationSchema(t, failing, newRejectionExtension("next", log))
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `query A { a }`, OperationName: "C"})
	var messages []string
	for _, err := range result.Errors {
		messages = append(messages, err.Message)
	}
	if want := []string{`Unknown operation named "C".`, "failing.OperationRejected: cannot record"}; !slices.Equal(messages, want) {
		t.Errorf("errors %q, want %q", messages, want)
	}
	log.expect(t, "failing: 0 validation errors", "next: 0 validation errors",
		`failing: rejected, validated, Unknown operation named "C"., true`, `next: rejected, validated, Unknown operation named "C"., true`)
}

// cachedExtension records whether the plan of each execution was cached.
type cachedExtension struct {
	quietExtension
	log *eventLog
}

func (e cachedExtension) OperationDidStart(ctx context.Context, operation graphql.OperationInfo) (context.Context, graphql.OperationHooks) {
	e.log.add("%v", operation.PlanCached)
	return ctx, graphql.OperationHooks{SkipFields: true}
}

// PlanCached is set for a plan that the cache had, and only then.
func TestOperationExtension_PlanCached(t *testing.T) {
	log := &eventLog{}
	schema := operationSchema(t, cachedExtension{quietExtension{"cached"}, log})
	const query = `query A { a }`
	graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	log.expect(t, "false", "false")
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		for range 3 {
			graphql.Do(graphql.Params{Schema: schema, RequestString: query, PlanCache: cache})
		}
		log.expect(t, "false", "true", "true")
		// Another request is planned for itself.
		graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation B { a }`, PlanCache: cache})
		log.expect(t, "false")
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for _, want := range []string{"false", "true"} {
		for range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription C { a }`, PlanCache: cache}) {
		}
		log.expect(t, want, want)
	}
}

// plainExtension records its field hooks, and does not implement
// OperationExtension.
type plainExtension struct {
	quietExtension
	log *eventLog
}

func (e plainExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.log.add("%s: %s", e.name, info.FieldName)
	return ctx, func(interface{}, error) {}
}

// Each extension chooses for itself, in each request, whether its field hooks
// run; one without the interface always gets them.
func TestOperationExtension_SkipFields(t *testing.T) {
	log := &eventLog{}
	first := operationExtension{quietExtension: quietExtension{"first"}, log: log, skip: "A"}
	second := operationExtension{quietExtension: quietExtension{"second"}, log: log, skip: "B"}
	schema := operationSchema(t, first, plainExtension{quietExtension{"plain"}, log}, second)
	fields := func(name string) []string {
		graphql.Do(graphql.Params{Schema: schema, RequestString: `query ` + name + ` { a }`})
		return slices.DeleteFunc(log.take(), func(event string) bool { return !strings.HasSuffix(event, ": a") })
	}
	for name, want := range map[string][]string{
		"A": {"plain: a", "second: a"},
		"B": {"first: a", "plain: a"},
		"C": {"first: a", "plain: a", "second: a"},
	} {
		if got := fields(name); !slices.Equal(got, want) {
			t.Errorf("field hooks of %s: %q, want %q", name, got, want)
		}
	}
	schema.AddExtensions(operationExtension{quietExtension: quietExtension{"third"}, log: log, skip: "A"})
	for name, want := range map[string][]string{
		"A": {"plain: a", "second: a"},
		"C": {"first: a", "plain: a", "second: a", "third: a"},
	} {
		if got := fields(name); !slices.Equal(got, want) {
			t.Errorf("field hooks of %s once added: %q, want %q", name, got, want)
		}
	}
}

// failingOperation is an OperationExtension whose hook fails, or returns a nil
// context.
type failingOperation struct {
	quietExtension
	fail bool
}

func (e failingOperation) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	if e.fail {
		panic("started without its operation")
	}
	return ctx, func(*graphql.Result) {}
}

func (e failingOperation) OperationDidStart(context.Context, graphql.OperationInfo) (context.Context, graphql.OperationHooks) {
	if e.fail {
		panic("no operation")
	}
	return nil, graphql.OperationHooks{}
}

func TestOperationExtension_Failures(t *testing.T) {
	schema := operationSchema(t, failingOperation{quietExtension{"op"}, true})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`})
	if len(result.Errors) != 1 || result.Errors[0].Message != "op.OperationDidStart: no operation" || result.Data != nil {
		t.Errorf("result = %v, %v, want the panic of the hook alone", result.Data, result.Errors)
	}
	schema = operationSchema(t, failingOperation{quietExtension{"op"}, false})
	ctx := context.WithValue(context.Background(), operationKey{}, "kept")
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`, Context: ctx})
	if want := map[string]interface{}{"a": "kept"}; result.HasErrors() || !reflect.DeepEqual(result.Data, want) {
		t.Errorf("result = %v, %v, want %v", result.Data, result.Errors, want)
	}
}

type skipFieldsExtension struct{ quietExtension }

func (skipFieldsExtension) OperationDidStart(ctx context.Context, _ graphql.OperationInfo) (context.Context, graphql.OperationHooks) {
	return ctx, graphql.OperationHooks{SkipFields: true}
}

func wideListSchema(tb testing.TB, extensions ...graphql.Extension) graphql.Schema {
	tb.Helper()
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"id": &graphql.Field{Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
	}})
	items := make([]interface{}, 1000)
	for i := range items {
		items[i] = i
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": &graphql.Field{
				Type:    graphql.NewList(item),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return items, nil },
			},
		}}),
		Extensions: extensions,
	})
	if err != nil {
		tb.Fatal(err)
	}
	return schema
}

func executeWideList(tb testing.TB, extensions ...graphql.Extension) func() {
	tb.Helper()
	schema := wideListSchema(tb, extensions...)
	doc, err := parser.Parse(parser.ParseParams{Source: `{ items { id } }`})
	if err != nil {
		tb.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, doc, "")
	if err != nil {
		tb.Fatal(err)
	}
	return func() {
		if result := graphql.ExecutePlan(plan, graphql.ExecuteParams{}); result.HasErrors() {
			tb.Fatal(result.Errors)
		}
	}
}

// The fields of a request whose extensions all skip them allocate nothing for
// the hooks.
func TestOperationExtension_SkippedFieldsAllocateNothing(t *testing.T) {
	without := testing.AllocsPerRun(20, executeWideList(t))
	skipped := testing.AllocsPerRun(20, executeWideList(t, skipFieldsExtension{quietExtension{"skips"}}))
	if extra := skipped - without; extra > 20 {
		t.Errorf("%.0f allocations more than without extensions for 1,001 fields, want a few for the request", extra)
	}
}

func BenchmarkExtensions(b *testing.B) {
	for _, bench := range []struct {
		name       string
		extensions []graphql.Extension
	}{
		{"none", nil},
		{"quiet", []graphql.Extension{quietExtension{"quiet"}}},
		{"skipped", []graphql.Extension{skipFieldsExtension{quietExtension{"skips"}}}},
	} {
		b.Run(bench.name, func(b *testing.B) {
			execute := executeWideList(b, bench.extensions...)
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				execute()
			}
		})
	}
}

type (
	batchSpan struct{}
	fieldSpan struct{}
)

// batchExtension records the batches it sees and, with span set, adds their
// name to the contexts. The field hooks set a context for each field.
type batchExtension struct {
	quietExtension
	log  *eventLog
	span bool
	fail string
}

func (e batchExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return context.WithValue(ctx, fieldSpan{}, strings.Trim(fmt.Sprint(info.Path.AsArray()), "[]")), func(interface{}, error) {}
}

func (e batchExtension) BatchDidStart(ctx context.Context, info graphql.BatchInfo) (graphql.BatchContextFunc, graphql.BatchFinishFunc) {
	if e.fail == "start" {
		panic("no batch")
	}
	if e.fail == "nil" {
		return nil, func(int, error) {}
	}
	kind := map[graphql.BatchKind]string{graphql.BatchField: "field", graphql.BatchLoader: "loader"}[info.Kind]
	name := fmt.Sprintf("%s: %s %q of %d", e.name, kind, info.Name, info.Size)
	e.log.add("%s from %v", name, ctx.Value(fieldSpan{}))
	var span graphql.BatchContextFunc
	if e.span {
		span = func(ctx context.Context) context.Context { return context.WithValue(ctx, batchSpan{}, info.Name) }
	}
	return span, func(failed int, err error) {
		if e.fail == "finish" {
			panic("no finish")
		}
		var formatted gqlerrors.FormattedError
		if errors.As(err, &formatted) {
			e.log.add("%s: %d failed, %v, panic %v", name, failed, err, formatted.Kind() == gqlerrors.KindPanic)
			return
		}
		e.log.add("%s: %d failed, %v", name, failed, err)
	}
}

// panickingError is an error whose text panics.
type panickingError struct{}

func (panickingError) Error() string { panic("no text") }

// batchFixture is a schema with a list of three items, whose fields are resolved
// in batches; contexts are the spans that each call or fetch received.
type batchFixture struct {
	schema   graphql.Schema
	contexts eventLog
}

func newBatchFixture(t *testing.T, maxBatch int, concurrent bool, extensions ...graphql.Extension) *batchFixture {
	t.Helper()
	fixture := &batchFixture{}
	spans := func(ctx context.Context) string {
		return fmt.Sprintf("%v in %v", ctx.Value(fieldSpan{}), ctx.Value(batchSpan{}))
	}
	loader := graphql.NewLoaderWithConfig(func(ctx context.Context, keys []int) []graphql.LoaderResult[int] {
		fixture.contexts.add("%s", spans(ctx))
		results := make([]graphql.LoaderResult[int], len(keys))
		for i, key := range keys {
			results[i].Value = key
		}
		return results
	}, graphql.LoaderConfig{Name: "numbers", MaxBatch: maxBatch})
	batch := func(resolve func(calls []graphql.ResolveParams) []graphql.BatchResult) *graphql.Field {
		return &graphql.Field{Type: graphql.Int, MaxBatch: maxBatch, BatchResolve: resolve}
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"batched": batch(func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i, call := range calls {
				fixture.contexts.add("%s", spans(call.Context))
				results[i].Value = call.Source
			}
			return results
		}),
		"fails": batch(func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i := 1; i < len(calls); i++ {
				results[i].Err = fmt.Errorf("failed %d", i)
			}
			return results
		}),
		"panics":      batch(func([]graphql.ResolveParams) []graphql.BatchResult { panic("batch panicked") }),
		"short":       batch(func([]graphql.ResolveParams) []graphql.BatchResult { return nil }),
		"panicsTwice": batch(func([]graphql.ResolveParams) []graphql.BatchResult { panic(panickingError{}) }),
		"exits": batch(func([]graphql.ResolveParams) []graphql.BatchResult {
			runtime.Goexit()
			return nil
		}),
		// Loads in order; the fetch follows the concurrency of the schema.
		"loaded": &graphql.Field{Type: graphql.Int, Concurrency: graphql.FieldConcurrencyOff, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return loader.Load(p, p.Source.(int))
		}},
	}})
	fixture.schema = mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": &graphql.Field{
				Type:        graphql.NewList(item),
				Concurrency: graphql.FieldConcurrencyOff,
				Resolve:     func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2, 3}, nil },
			},
		}}),
		Extensions:  extensions,
		Concurrency: graphql.ConcurrencyConfig{Resolvers: concurrent},
	})
	return fixture
}

func (f *batchFixture) do(field string) *graphql.Result {
	return graphql.Do(graphql.Params{Schema: f.schema, RequestString: `{ items { ` + field + ` } }`})
}

// An extension observes each batch call and fetch, and the context it returns
// reaches them. With the context it was given, each call keeps its own.
func TestBatchExtension(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		t.Run(fmt.Sprintf("concurrent %v", concurrent), func(t *testing.T) {
			log := &eventLog{}
			ext := batchExtension{quietExtension: quietExtension{"ext"}, log: log, span: true}
			f := newBatchFixture(t, 0, concurrent, ext)
			for _, tt := range []struct {
				field    string
				events   []string
				contexts []string
			}{
				{"batched", []string{
					`ext: field "Item.batched" of 3 from items 0 batched`,
					`ext: field "Item.batched" of 3: 0 failed, <nil>`,
				}, []string{"items 0 batched in Item.batched", "items 1 batched in Item.batched", "items 2 batched in Item.batched"}},
				{"loaded", []string{
					`ext: loader "numbers" of 3 from items 0 loaded`,
					`ext: loader "numbers" of 3: 0 failed, <nil>`,
				}, []string{"items 0 loaded in numbers"}},
				{"fails", []string{
					`ext: field "Item.fails" of 3 from items 0 fails`,
					`ext: field "Item.fails" of 3: 2 failed, failed 1`,
				}, nil},
				{"panics", []string{
					`ext: field "Item.panics" of 3 from items 0 panics`,
					`ext: field "Item.panics" of 3: 3 failed, batch panicked, panic true`,
				}, nil},
				{"panicsTwice", []string{
					`ext: field "Item.panicsTwice" of 3 from items 0 panicsTwice`,
					`ext: field "Item.panicsTwice" of 3: 3 failed, graphql: the resolver panicked with an error that panics, panic true`,
				}, nil},
				{"short", []string{
					`ext: field "Item.short" of 3 from items 0 short`,
					`ext: field "Item.short" of 3: 3 failed, graphql: BatchResolve of Item.short returned 0 results for 3 calls`,
				}, nil},
			} {
				result := f.do(tt.field)
				if len(tt.contexts) > 0 && result.HasErrors() {
					t.Errorf("%s: %v", tt.field, result.Errors)
				}
				log.expect(t, tt.events...)
				f.contexts.expect(t, tt.contexts...)
			}
			if concurrent {
				f.do("exits")
				log.expect(t, `ext: field "Item.exits" of 3 from items 0 exits`,
					`ext: field "Item.exits" of 3: 3 failed, graphql: the resolver ended its goroutine without returning`)
			}

			ext.span = false
			f = newBatchFixture(t, 0, concurrent, ext)
			f.do("batched")
			f.contexts.expect(t, "items 0 batched in <nil>", "items 1 batched in <nil>", "items 2 batched in <nil>")
			f.do("loaded")
			f.contexts.expect(t, "items 0 loaded in <nil>")
		})
	}
}

// Each part of a batch that MaxBatch splits is a call of its own.
func TestBatchExtension_MaxBatch(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		for field, name := range map[string]string{"batched": `field "Item.batched"`, "loaded": `loader "numbers"`} {
			log := &eventLog{}
			f := newBatchFixture(t, 2, concurrent, batchExtension{quietExtension: quietExtension{"ext"}, log: log, span: true})
			if result := f.do(field); result.HasErrors() {
				t.Errorf("%s: %v", field, result.Errors)
			}
			got := log.take()
			// The parts of a concurrent batch run in any order.
			slices.Sort(got)
			var want []string
			for _, size := range []int{1, 2} {
				// A fetch has the context of the first Load of the whole batch.
				first := map[string]string{"batched1": "2", "batched2": "0", "loaded1": "0", "loaded2": "0"}[fmt.Sprint(field, size)]
				want = append(want, fmt.Sprintf("ext: %s of %d from items %s %s", name, size, first, field), fmt.Sprintf("ext: %s of %d: 0 failed, <nil>", name, size))
			}
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("concurrent %v: events %q, want %q", concurrent, got, want)
			}
		}
	}
}

// A hook that fails leaves the data and the other extensions as they are, and
// the errors come in the same order on every run.
func TestBatchExtension_Failures(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		log := &eventLog{}
		f := newBatchFixture(t, 2, concurrent,
			batchExtension{quietExtension: quietExtension{"z"}, fail: "start", log: log},
			batchExtension{quietExtension: quietExtension{"nil"}, fail: "nil", log: log},
			batchExtension{quietExtension: quietExtension{"a"}, fail: "finish", log: log},
			batchExtension{quietExtension: quietExtension{"ok"}, log: log, span: true})
		result := f.do("batched")
		item := func(i int) interface{} { return map[string]interface{}{"batched": i} }
		if want := map[string]interface{}{"items": []interface{}{item(1), item(2), item(3)}}; !reflect.DeepEqual(result.Data, want) {
			t.Errorf("data = %v, want %v", result.Data, want)
		}
		var messages []string
		for _, err := range result.Errors {
			messages = append(messages, err.Message)
		}
		if want := []string{"a.BatchFinishFunc: no finish", "a.BatchFinishFunc: no finish", "z.BatchDidStart: no batch", "z.BatchDidStart: no batch"}; !slices.Equal(messages, want) {
			t.Errorf("errors = %q, want %q", messages, want)
		}
		done := 0
		for _, event := range log.take() {
			if strings.HasPrefix(event, "ok:") && strings.HasSuffix(event, "0 failed, <nil>") {
				done++
			}
		}
		if done != 2 {
			t.Errorf("the extension that works saw %d parts finish, want 2", done)
		}
	}
}

// nestingBatch adds its name to the spans that a context has, or fails to.
type nestingBatch struct {
	quietExtension
	log  *eventLog
	fail string
}

func (e nestingBatch) BatchDidStart(ctx context.Context, _ graphql.BatchInfo) (graphql.BatchContextFunc, graphql.BatchFinishFunc) {
	e.log.add("%s in %v", e.name, ctx.Value(batchSpan{}))
	return func(ctx context.Context) context.Context {
		switch e.fail {
		case "panic":
			panic("no context")
		case "nil":
			return nil
		}
		return context.WithValue(ctx, batchSpan{}, fmt.Sprintf("%v/%s", ctx.Value(batchSpan{}), e.name))
	}, func(int, error) {}
}

// Each extension adds to the contexts after those before it, and one that fails
// to leaves them as they are, with one error for the batch.
func TestBatchExtension_ContextFuncs(t *testing.T) {
	log := &eventLog{}
	spans := batchExtension{quietExtension: quietExtension{"spans"}, log: &eventLog{}}
	nesting := func(name, fail string) graphql.Extension { return nestingBatch{quietExtension{name}, log, fail} }
	f := newBatchFixture(t, 0, false, spans, nesting("a", ""), nesting("panics", "panic"), nesting("nil", "nil"), nesting("b", ""))
	for field, contexts := range map[string][]string{
		"batched": {"items 0 batched in <nil>/a/b", "items 1 batched in <nil>/a/b", "items 2 batched in <nil>/a/b"},
		"loaded":  {"items 0 loaded in <nil>/a/b"},
	} {
		result := f.do(field)
		if len(result.Errors) != 1 || result.Errors[0].Message != "panics.BatchContextFunc: no context" {
			t.Errorf("%s: errors %v, want one of the function that panics", field, result.Errors)
		}
		f.contexts.expect(t, contexts...)
		log.expect(t, "a in <nil>", "panics in <nil>/a", "nil in <nil>/a", "b in <nil>/a")
	}
}

// numberingBatch adds a new number to each context.
type numberingBatch struct {
	quietExtension
	last *int
}

func (e numberingBatch) BatchDidStart(context.Context, graphql.BatchInfo) (graphql.BatchContextFunc, graphql.BatchFinishFunc) {
	return func(ctx context.Context) context.Context {
		*e.last++
		return context.WithValue(ctx, batchSpan{}, *e.last)
	}, func(int, error) {}
}

// The function is called once for each call, and once for a fetch, and the hook
// of the next extension receives the context of the first.
func TestBatchExtension_ContextFuncCalledOnce(t *testing.T) {
	log, last := &eventLog{}, 0
	f := newBatchFixture(t, 0, false, numberingBatch{quietExtension{"numbers"}, &last}, nestingBatch{quietExtension{"next"}, log, "nil"})
	f.do("batched")
	log.expect(t, "next in 1")
	f.contexts.expect(t, "<nil> in 1", "<nil> in 2", "<nil> in 3")
	f.do("loaded")
	log.expect(t, "next in 4")
	f.contexts.expect(t, "<nil> in 4")
}

// releasingExtension closes release when a field is finished as discarded.
type releasingExtension struct {
	batchExtension
	release chan struct{}
}

func (e releasingExtension) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return ctx, func(_ interface{}, err error) {
		if errors.Is(err, graphql.ErrFieldDiscarded) {
			close(e.release)
		}
	}
}

// The errors of the hooks of a batch whose result was discarded are in the result
// with WaitForResolvers, and never without it, whichever ends first.
func TestBatchExtension_DiscardedBatch(t *testing.T) {
	for i := 0; i < 50; i++ {
		testDiscardedBatch(t, false, "required failed")
		testDiscardedBatch(t, true, "required failed", "ext.BatchFinishFunc: no finish")
	}
}

func testDiscardedBatch(t *testing.T, wait bool, want ...string) {
	t.Helper()
	started, release := make(chan struct{}), make(chan struct{})
	ext := batchExtension{quietExtension: quietExtension{"ext"}, log: &eventLog{}, fail: "finish"}
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"required": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			<-started
			return nil, errors.New("required failed")
		}},
		"slow": &graphql.Field{Type: graphql.Int, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			close(started)
			<-release
			return make([]graphql.BatchResult, len(calls))
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"inner": &graphql.Field{Type: inner, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
		}}),
		Extensions:  []graphql.Extension{releasingExtension{ext, release}},
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ inner { required slow } }`, WaitForResolvers: wait})
	var messages []string
	for _, err := range result.Errors {
		messages = append(messages, err.Message)
	}
	if !slices.Equal(messages, want) {
		t.Errorf("errors = %q, want %q", messages, want)
	}
}

// The errors of the hooks of a fetch that a concurrent resolver waits for itself
// are in the result when that of the resolver is, and never when it is discarded.
func TestBatchExtension_ThunkInAConcurrentResolver(t *testing.T) {
	var before, after chan struct{}
	loaded := make(chan struct{}, 1)
	loader := graphql.NewLoader(func(_ context.Context, keys []int) []graphql.LoaderResult[int] {
		return make([]graphql.LoaderResult[int], len(keys))
	})
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"required": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			<-before
			return nil, errors.New("required failed")
		}},
		"waits": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			<-after
			defer func() { loaded <- struct{}{} }()
			return loader.Thunk(p, 1)()
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"inner": &graphql.Field{Type: inner, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
		}}),
		Extensions:  []graphql.Extension{batchExtension{quietExtension: quietExtension{"ext"}, fail: "start"}},
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
		// A path that is not the one of the executor.
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				path := *p.Info.Path
				p.Info.Path = &path
				return next(p)
			}, nil
		}},
	})
	closed, late := make(chan struct{}), make(chan struct{})
	close(closed)
	defer close(late)
	for _, tt := range []struct {
		name, query   string
		before, after chan struct{}
		want          []string
	}{
		{"accepted", `{ inner { waits } }`, closed, closed, []string{"ext.BatchDidStart: no batch"}},
		{"discarded once it has the value", `{ inner { required waits } }`, loaded, closed, []string{"required failed"}},
		{"discarded before it waits", `{ inner { required waits } }`, closed, late, []string{"required failed"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before, after = tt.before, tt.after
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tt.query})
			var messages []string
			for _, err := range result.Errors {
				messages = append(messages, err.Message)
			}
			if !slices.Equal(messages, tt.want) {
				t.Errorf("errors = %q, want %q", messages, tt.want)
			}
			select {
			case <-loaded:
			default:
			}
		})
	}
}

// The errors of a batch that a later request calls, with parameters that field
// middleware kept from an earlier one, are in the result of the later one.
func TestBatchExtension_KeptParamsInALaterRequest(t *testing.T) {
	kept := map[interface{}]graphql.ResolveParams{}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"kept": &graphql.Field{Type: graphql.Int, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			return make([]graphql.BatchResult, len(calls))
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": &graphql.Field{Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2}, nil }},
		}}),
		Extensions: []graphql.Extension{batchExtension{quietExtension: quietExtension{"ext"}, fail: "start"}},
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			if field.Name != "kept" {
				return next, nil
			}
			return func(p graphql.ResolveParams) (interface{}, error) {
				if _, ok := kept[p.Source]; !ok {
					kept[p.Source] = p
				}
				return next(kept[p.Source])
			}, nil
		}},
	})
	// The first request has one batch, and each later one a batch for each call.
	for i, want := range []int{1, 2, 2} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { kept } }`, WaitForResolvers: true})
		if len(result.Errors) != want {
			t.Errorf("request %d: errors %v, want %d", i, result.Errors, want)
		}
	}
}

// A batch gets the hooks of the request that calls it, also when field middleware
// kept its calls from one with other extensions. Without a context of its own, a
// call gives the hook an empty one.
func TestBatchExtension_KeptParamsOfOtherExtensions(t *testing.T) {
	log := &eventLog{}
	var kept *graphql.ResolveParams
	config := graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"kept": &graphql.Field{Type: graphql.Int, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				return make([]graphql.BatchResult, len(calls))
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				if kept == nil {
					p.Context = nil
					kept = &p
				}
				return next(*kept)
			}, nil
		}},
	}
	without := mustSchema(t, config)
	with := mustSchema(t, config)
	with.AddExtensions(batchExtension{quietExtension: quietExtension{"ext"}, log: log})
	do := func(schema graphql.Schema) {
		t.Helper()
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ kept }`}); result.HasErrors() {
			t.Error(result.Errors)
		}
	}
	hooks := []string{`ext: field "Query.kept" of 1 from <nil>`, `ext: field "Query.kept" of 1: 0 failed, <nil>`}
	do(without)
	log.expect(t)
	do(with)
	log.expect(t, hooks...)
	kept = nil
	do(with)
	log.expect(t, hooks...)
	do(without)
	log.expect(t)
}

// A call that field middleware makes late is a batch of its own, whose hooks
// report their errors too.
func TestBatchExtension_LateCall(t *testing.T) {
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"late": &graphql.Field{Type: graphql.Int, BatchResolve: func([]graphql.ResolveParams) []graphql.BatchResult {
				return []graphql.BatchResult{{Value: 1}}
			}},
		}}),
		Extensions: []graphql.Extension{batchExtension{quietExtension: quietExtension{"ext"}, fail: "start"}},
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return next(p) }, nil
			}, nil
		}},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ late }`})
	if want := map[string]interface{}{"late": 1}; !reflect.DeepEqual(result.Data, want) ||
		len(result.Errors) != 1 || result.Errors[0].Message != "ext.BatchDidStart: no batch" {
		t.Errorf("result = %v, %v, want %v and the panic of the hook", result.Data, result.Errors, want)
	}
}

// loaderFailures is an extension whose hook fails for loaders only.
type loaderFailures struct{ quietExtension }

func (loaderFailures) BatchDidStart(_ context.Context, info graphql.BatchInfo) (graphql.BatchContextFunc, graphql.BatchFinishFunc) {
	if info.Kind == graphql.BatchLoader {
		panic("no loader")
	}
	return nil, func(int, error) {}
}

// The errors of the hooks of a fetch that a batch resolver waits for are in the
// result when that of any of its calls is.
func TestBatchExtension_ThunkInABatchResolver(t *testing.T) {
	loader := graphql.NewLoader(func(_ context.Context, keys []int) []graphql.LoaderResult[int] {
		return make([]graphql.LoaderResult[int], len(keys))
	})
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"required": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return nil, errors.New("required failed")
		}},
		"waits": &graphql.Field{Type: graphql.Int, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			value, err := loader.Thunk(calls[0], 1)()
			results := make([]graphql.BatchResult, len(calls))
			for i := range results {
				results[i] = graphql.BatchResult{Value: value, Err: err}
			}
			return results
		}},
	}})
	for _, concurrent := range []bool{false, true} {
		schema := mustSchema(t, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"inner": &graphql.Field{Type: inner, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
			}}),
			Extensions:  []graphql.Extension{loaderFailures{quietExtension{"ext"}}},
			Concurrency: graphql.ConcurrencyConfig{Resolvers: concurrent},
		})
		for query, want := range map[string][]string{
			`{ a: inner { required waits } b: inner { waits } }`: {"required failed", "ext.BatchDidStart: no loader"},
			`{ b: inner { waits } }`:                             {"ext.BatchDidStart: no loader"},
		} {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
			var messages []string
			for _, err := range result.Errors {
				messages = append(messages, err.Message)
			}
			if !slices.Equal(messages, want) {
				t.Errorf("concurrent %v, %s: errors %q, want %q", concurrent, query, messages, want)
			}
		}
	}
}

type belowKey struct{}

// Each call of a batch resolver sets the context of the fields below its own,
// also when an extension observes the batch.
func TestBatchExtension_ChildContext(t *testing.T) {
	below := graphql.NewObject(graphql.ObjectConfig{Name: "Below", Fields: graphql.Fields{
		"set": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Context.Value(belowKey{}), nil
		}},
	}})
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"below": &graphql.Field{Type: below, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i, call := range calls {
				graphql.SetChildContext(call, context.WithValue(call.Context, belowKey{}, call.Source))
				results[i].Value = i
			}
			return results
		}},
	}})
	log := &eventLog{}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": &graphql.Field{Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2}, nil }},
		}}),
		Extensions: []graphql.Extension{batchExtension{quietExtension: quietExtension{"ext"}, log: log, span: true}},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { below { set } } }`})
	set := func(i int) interface{} { return map[string]interface{}{"below": map[string]interface{}{"set": i}} }
	if want := map[string]interface{}{"items": []interface{}{set(1), set(2)}}; result.HasErrors() || !reflect.DeepEqual(result.Data, want) {
		t.Errorf("result = %v, %v, want %v", result.Data, result.Errors, want)
	}
}

// oncePerBatch adds a span to each context but the second, for which it panics,
// and has no finish function.
type oncePerBatch struct{ quietExtension }

func (oncePerBatch) BatchDidStart(context.Context, graphql.BatchInfo) (graphql.BatchContextFunc, graphql.BatchFinishFunc) {
	calls := 0
	return func(ctx context.Context) context.Context {
		if calls++; calls == 2 {
			panic("not this one")
		}
		return context.WithValue(ctx, batchSpan{}, calls)
	}, nil
}

// A function that panics for one call leaves that one its context, here none, and
// is called for the others.
func TestBatchExtension_ContextFuncPanicsForOneCall(t *testing.T) {
	var spans []interface{}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"batched": &graphql.Field{Type: graphql.Int, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			for _, call := range calls {
				spans = append(spans, call.Context.Value(batchSpan{}))
			}
			return make([]graphql.BatchResult, len(calls))
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": &graphql.Field{Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2, 3}, nil }},
		}}),
		Extensions: []graphql.Extension{oncePerBatch{quietExtension{"ext"}}},
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				p.Context = nil
				return next(p)
			}, nil
		}},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { batched } }`})
	if len(result.Errors) != 1 || result.Errors[0].Message != "ext.BatchContextFunc: not this one" {
		t.Errorf("errors = %v, want that of the function alone", result.Errors)
	}
	if want := []interface{}{1, nil, 3}; !reflect.DeepEqual(spans, want) {
		t.Errorf("spans = %v, want %v", spans, want)
	}
}

// The errors of a batch are those of the request that called it, not of a later
// one that receives a result kept by field middleware.
func TestBatchExtension_KeptResultInALaterRequest(t *testing.T) {
	var kept interface{}
	config := graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"required": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nil, errors.New("required failed")
			}},
			"kept": &graphql.Field{Type: graphql.Int, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				return make([]graphql.BatchResult, len(calls))
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			if field.Name != "kept" {
				return next, nil
			}
			return func(p graphql.ResolveParams) (interface{}, error) {
				if kept == nil {
					var err error
					if kept, err = next(p); err != nil {
						return nil, err
					}
				}
				return kept, nil
			}, nil
		}},
	}
	without := mustSchema(t, config)
	with := mustSchema(t, config)
	with.AddExtensions(batchExtension{quietExtension: quietExtension{"ext"}, fail: "start"})
	for i, tt := range []struct {
		schema graphql.Schema
		want   int
	}{{with, 1}, {without, 0}, {with, 0}} {
		result := graphql.Do(graphql.Params{Schema: tt.schema, RequestString: `{ kept }`})
		if len(result.Errors) != tt.want {
			t.Errorf("request %d: errors %v, want %d", i, result.Errors, tt.want)
		}
	}
	// The first request discards the result, so its errors are in none.
	kept = nil
	graphql.Do(graphql.Params{Schema: with, RequestString: `{ kept required }`})
	for _, schema := range []graphql.Schema{without, with} {
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ kept }`}); result.HasErrors() {
			t.Errorf("errors of a discarded batch: %v", result.Errors)
		}
	}
}

type currencyKey struct{}

// The calls of a batch have several parents, and an extension that adds a value
// to the context leaves each call what its own parent set.
func TestBatchExtension_KeepsWhatParentsSet(t *testing.T) {
	var spans []interface{}
	shop := graphql.NewObject(graphql.ObjectConfig{Name: "Shop", Fields: graphql.Fields{
		"price": &graphql.Field{Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i, call := range calls {
				spans = append(spans, call.Context.Value(batchSpan{}))
				results[i].Value = call.Context.Value(currencyKey{})
			}
			return results
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"shop": &graphql.Field{
				Type: shop,
				Args: graphql.FieldConfigArgument{"currency": &graphql.ArgumentConfig{Type: graphql.String}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					graphql.SetChildContext(p, context.WithValue(p.Context, currencyKey{}, p.Args["currency"]))
					return 1, nil
				},
			},
		}}),
		Extensions: []graphql.Extension{batchExtension{quietExtension: quietExtension{"ext"}, log: &eventLog{}, span: true}},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ usd: shop(currency: "USD") { price } eur: shop(currency: "EUR") { price } }`})
	want := map[string]interface{}{"usd": map[string]interface{}{"price": "USD"}, "eur": map[string]interface{}{"price": "EUR"}}
	if result.HasErrors() || !reflect.DeepEqual(result.Data, want) {
		t.Errorf("result = %v, %v, want %v", result.Data, result.Errors, want)
	}
	if want := []interface{}{"Shop.price", "Shop.price"}; !reflect.DeepEqual(spans, want) {
		t.Errorf("spans %v, want %v", spans, want)
	}
}

// endingExtension ends the context of the request in the hook of a field.
type endingExtension struct {
	operationExtension
	cancel context.CancelFunc
}

func (e endingExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.cancel()
	return ctx, func(_ interface{}, err error) {
		e.log.add("%s done, %v", info.FieldName, errors.Is(err, context.Canceled))
	}
}

// The finish function of a field is called when its resolver, or what wraps
// it, does not return.
func TestExtension_FinishAfterPanic(t *testing.T) {
	panicking := func(graphql.ResolveParams) (interface{}, error) { panic("resolver panicked") }
	fields := graphql.Fields{
		"plain":      {Type: graphql.String, Resolve: panicking, Concurrency: graphql.FieldConcurrencyOff},
		"required":   {Type: graphql.NewNonNull(graphql.String), Resolve: panicking},
		"concurrent": {Type: graphql.String, Resolve: panicking, Concurrency: graphql.FieldConcurrencyOn},
		"batch": {Type: graphql.String, BatchResolve: func([]graphql.ResolveParams) []graphql.BatchResult {
			panic("resolver panicked")
		}},
		"middleware": {Type: graphql.String},
		"batchMiddleware": {Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			return make([]graphql.BatchResult, len(calls))
		}},
		"exits": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			runtime.Goexit()
			return nil, nil
		}},
	}
	for _, handled := range []bool{false, true} {
		log := &eventLog{}
		config := graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
			// Two extensions of one name each finish, in their order.
			Extensions: []graphql.Extension{
				&kindExtension{quietExtension{"same"}, "first", log},
				&kindExtension{quietExtension{"same"}, "second", log},
			},
			FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
				if strings.HasSuffix(strings.ToLower(field.Name), "middleware") {
					return panicking, nil
				}
				return next, nil
			}},
		}
		reported := 0
		if handled {
			config.PanicHandler = func(context.Context, graphql.PanicInfo) { reported++ }
		}
		schema := mustSchema(t, config)
		for _, field := range []string{"plain", "required", "concurrent", "batch", "middleware", "batchMiddleware"} {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ` + field + ` }`})
			if len(result.Errors) != 1 || result.Errors[0].Message != "resolver panicked" || result.Errors[0].Kind() != gqlerrors.KindPanic {
				t.Errorf("%s: errors %v, want the panic alone", field, result.Errors)
			}
			log.expect(t, "first: "+field+" <nil>, resolver panicked, panic true", "second: "+field+" <nil>, resolver panicked, panic true")
		}
		if handled && reported != 6 {
			t.Errorf("%d panics reported, want 6", reported)
		}
		// In a goroutine that the resolver may end, which a context that can end gives.
		ctx, cancel := context.WithCancel(context.Background())
		graphql.Do(graphql.Params{Schema: schema, RequestString: `{ exits }`, Context: ctx})
		cancel()
		log.expect(t, "first: exits <nil>, graphql: the resolver ended its goroutine without returning, panic false",
			"second: exits <nil>, graphql: the resolver ended its goroutine without returning, panic false")
	}
}

// The finish function receives a limit that the resolver went past with its kind.
func TestExtension_FinishAfterLimit(t *testing.T) {
	query := `{ node { ...F0 } }`
	for i := range parser.DefaultMaxDepth + 1 {
		query += fmt.Sprintf(" fragment F%d on Node { ...F%d }", i, i+1)
	}
	query += fmt.Sprintf(" fragment F%d on Node { id }", parser.DefaultMaxDepth+1)
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	// The selections below an interface are not planned before its field runs.
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}})
	book := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book", Interfaces: []*graphql.Interface{node},
		Fields:   graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		IsTypeOf: func(graphql.IsTypeOfParams) bool { return true },
	})
	var kinds []gqlerrors.Kind
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"node": &graphql.Field{Type: node, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				p.Selections()
				return nil, nil
			}},
		}}),
		Types: []graphql.Type{book},
		Extensions: []graphql.Extension{finishExtension{quietExtension{"kinds"}, func(err error) {
			var formatted gqlerrors.FormattedError
			if errors.As(err, &formatted) {
				kinds = append(kinds, formatted.Kind())
			}
		}}},
	})
	graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	if want := []gqlerrors.Kind{gqlerrors.KindOperation}; !slices.Equal(kinds, want) {
		t.Errorf("kinds %v, want %v", kinds, want)
	}
}

// finishExtension calls finish with the error of each field.
type finishExtension struct {
	quietExtension
	finish func(error)
}

func (e finishExtension) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return ctx, func(_ interface{}, err error) { e.finish(err) }
}

// A field whose context ends in its start hook is finished with the error of
// the context.
func TestExtension_FinishAfterContextEnds(t *testing.T) {
	log := &eventLog{}
	ctx, cancel := context.WithCancel(context.Background())
	schema := operationSchema(t, endingExtension{operationExtension{quietExtension: quietExtension{"ends"}, log: log, skip: "-"}, cancel})
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`, Context: ctx, WaitForResolvers: true})
	log.expect(t, `ends: query "" true`, `ends: execution of ""`, "a done, true")
}

// kindExtension records how each field finishes.
type kindExtension struct {
	quietExtension
	label string
	log   *eventLog
}

func (e *kindExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return ctx, func(value interface{}, err error) {
		var formatted gqlerrors.FormattedError
		e.log.add("%s: %s %v, %v, panic %v", e.label, info.FieldName, value, err,
			errors.As(err, &formatted) && formatted.Kind() == gqlerrors.KindPanic)
	}
}
