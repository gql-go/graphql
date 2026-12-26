package integration_test

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

// slowWork is a resolver's work that does not watch the context: it ends
// the context of the request and returns once released, or some time later
// without a release.
type slowWork struct {
	cancel   context.CancelFunc
	release  chan struct{}
	finished atomic.Bool
}

// newSlowWork returns work that ends within the request that waits for it,
// and only after a request that does not.
func newSlowWork(t testing.TB, wait bool, cancel context.CancelFunc) *slowWork {
	w := &slowWork{cancel: cancel}
	if !wait {
		w.release = make(chan struct{})
		t.Cleanup(func() { close(w.release) })
	}
	return w
}

func (w *slowWork) run() {
	if w.cancel != nil {
		w.cancel()
	}
	if w.release != nil {
		<-w.release
	} else {
		time.Sleep(50 * time.Millisecond)
	}
	w.finished.Store(true)
}

// slowFields are the ways the executor runs work that waitSchema serves.
func slowFields(w *slowWork) graphql.Fields {
	loader := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		w.run()
		return make([]graphql.LoaderResult[string], len(keys))
	}, graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn})
	resolve := func(graphql.ResolveParams) (interface{}, error) {
		w.run()
		return "done", nil
	}
	fields := graphql.Fields{
		"plain":      {Type: graphql.String, Resolve: resolve},
		"concurrent": {Type: graphql.String, Resolve: resolve, Concurrency: graphql.FieldConcurrencyOn},
		"batch": {Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			w.run()
			return make([]graphql.BatchResult, len(calls))
		}},
		"loader": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return loader.Load(p, "key")
		}},
	}
	for _, field := range fields {
		field.CacheHint = &graphql.CacheHint{MaxAge: time.Minute, Scope: graphql.CacheShared}
	}
	return fields
}

func waitSchema(t testing.TB, fields graphql.Fields) graphql.Schema {
	t.Helper()
	return mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
}

// With WaitForResolvers, a request whose context ends returns the context's
// error once what it started has returned, whichever way the executor runs
// it and the caller executes it; without it, the request returns at once.
func TestWaitForResolvers_ContextEnds(t *testing.T) {
	calls := map[string]func(graphql.Params) *graphql.Result{
		"Do": graphql.Do,
		"Do with a plan cache": func(p graphql.Params) *graphql.Result {
			p.PlanCache = graphql.NewPlanCache(graphql.PlanCacheOptions{})
			return graphql.Do(p)
		},
		"Execute": func(p graphql.Params) *graphql.Result {
			doc, err := parser.Parse(parser.ParseParams{Source: p.RequestString})
			if err != nil {
				t.Fatal(err)
			}
			return graphql.Execute(graphql.ExecuteParams{Schema: p.Schema, AST: doc, Context: p.Context, WaitForResolvers: p.WaitForResolvers})
		},
	}
	calls["ExecutePlan with a response cache"] = func(p graphql.Params) *graphql.Result {
		doc, err := parser.Parse(parser.ParseParams{Source: p.RequestString})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := graphql.PlanQuery(&p.Schema, doc, "")
		if err != nil {
			t.Fatal(err)
		}
		store := &responseCacheStore{values: map[string][]byte{}}
		cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: store})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.ExecutePlan(plan, graphql.ExecuteParams{Context: p.Context, WaitForResolvers: p.WaitForResolvers, ResponseCache: cache})
		if stats := cache.Stats(); stats.Misses != 1 || len(store.values) != 0 {
			t.Errorf("%s: cache stats = %+v, %d stored; want a miss and nothing stored", p.RequestString, stats, len(store.values))
		}
		return result
	}
	for name, call := range calls {
		for _, field := range []string{"plain", "concurrent", "batch", "loader"} {
			for _, wait := range []bool{true, false} {
				t.Run(name+"/"+field+map[bool]string{true: "/waiting", false: "/default"}[wait], func(t *testing.T) {
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					w := newSlowWork(t, wait, cancel)
					result := call(graphql.Params{
						Schema: waitSchema(t, slowFields(w)), RequestString: "{ " + field + " }",
						Context: ctx, WaitForResolvers: wait,
					})
					if got := w.finished.Load(); got != wait {
						t.Errorf("the work had finished = %v, want %v", got, wait)
					}
					if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
						t.Errorf("result = %v, %v; want only the error of the context", result.Data, result.Errors)
					}
				})
			}
		}
	}
}

// Once the context has ended, WaitForResolvers waits for the running
// resolver and starts no other.
func TestWaitForResolvers_StartsNoOther(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var started []string
	field := func(name string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			started = append(started, name)
			cancel()
			return name, nil
		}}
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": field("a")}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{"first": field("first"), "second": field("second")}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { first second }`, Context: ctx, WaitForResolvers: true})
	if want := []string{"first"}; !reflect.DeepEqual(started, want) {
		t.Errorf("resolvers started = %v, want %v", started, want)
	}
	if len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
		t.Errorf("errors = %v, want the error of the context", result.Errors)
	}

	// The context has ended: the next request starts none.
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { second }`, Context: ctx, WaitForResolvers: true})
	if len(started) != 1 || len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
		t.Errorf("after the context ended: started %v, errors = %v", started, result.Errors)
	}
}

// WaitForResolvers also waits for a concurrent resolver whose result the
// failure of a non-null field discarded, and keeps the result as it is.
func TestWaitForResolvers_DiscardedField(t *testing.T) {
	for _, wait := range []bool{true, false} {
		w := newSlowWork(t, wait, nil)
		fields := slowFields(w)
		fields["fails"] = &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return nil, errors.New("failed")
		}}
		result := graphql.Do(graphql.Params{Schema: waitSchema(t, fields), RequestString: `{ concurrent fails }`, WaitForResolvers: wait})
		if got := w.finished.Load(); got != wait {
			t.Errorf("waiting %v: the discarded resolver had finished = %v", wait, got)
		}
		if got, want := errorList(result), []string{"failed at [fails]"}; !reflect.DeepEqual(got, want) {
			t.Errorf("waiting %v: errors = %q, want %q", wait, got, want)
		}
	}
}

// fieldContexts is a hookExtension that gives each field a context that ends
// with its finish hook.
type fieldContexts struct{ hookExtension }

func (e *fieldContexts) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	ctx, cancel := context.WithCancel(ctx)
	return ctx, func(interface{}, error) { cancel() }
}

// The finish hook of a discarded field runs before WaitForResolvers waits
// for its resolver, which may wait for what the hook does.
func TestWaitForResolvers_DiscardedFieldHook(t *testing.T) {
	var finished atomic.Bool
	schema := mustSchema(t, graphql.SchemaConfig{
		Extensions: []graphql.Extension{&fieldContexts{}},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"waits": {Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				select {
				case <-p.Context.Done():
					finished.Store(true)
				case <-time.After(5 * time.Second):
				}
				return nil, nil
			}},
			"fails": {Type: graphql.NewNonNull(graphql.String), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nil, errors.New("failed")
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ waits fails }`, WaitForResolvers: true})
	if !finished.Load() {
		t.Error("the finish hook did not release the discarded resolver before the wait")
	}
	if got, want := errorList(result), []string{"failed at [fails]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
}

// A request runs on the goroutine of its caller when nothing may have to
// leave a resolver behind: its context never ends, or it waits for them.
func TestExecution_Goroutine(t *testing.T) {
	cancellable, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, c := range []struct {
		name   string
		ctx    context.Context
		wait   bool
		caller bool
	}{
		{"no context", nil, false, true},
		{"a context that never ends", context.WithValue(context.Background(), hookKey{}, "v"), false, true},
		{"a context that may end", cancellable, false, false},
		{"a context that may end, waiting", cancellable, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var ran string
			schema := waitSchema(t, graphql.Fields{"a": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				ran = goroutine()
				panic("resolver panicked")
			}}})
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`, Context: c.ctx, WaitForResolvers: c.wait})
			if got := ran == goroutine(); got != c.caller {
				t.Errorf("ran on the caller's goroutine = %v, want %v", got, c.caller)
			}
			if got, want := errorList(result), []string{"resolver panicked at [a]"}; !reflect.DeepEqual(got, want) {
				t.Errorf("errors = %q, want %q", got, want)
			}
		})
	}
}

// A resolver that leaves through runtime.Goexit ends the execution with an
// error, which the hooks of extensions see too. On the caller's goroutine,
// it ends that goroutine, as t.FailNow in a resolver of a test should.
func TestExecution_ResolverExits(t *testing.T) {
	const exited = "graphql: the resolver ended its goroutine without returning"
	for _, inline := range []bool{true, false} {
		finish := &finishResult{}
		schema := mustSchema(t, graphql.SchemaConfig{
			Extensions: []graphql.Extension{finish},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"a": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					runtime.Goexit()
					return nil, nil
				}},
			}}),
		})
		ctx, cancel := context.WithCancel(context.Background())
		if inline {
			ctx = context.Background()
		}
		var returned bool
		done := make(chan struct{})
		go func() {
			defer close(done)
			graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`, Context: ctx})
			returned = true
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the request did not end")
		}
		cancel()
		if returned == inline {
			t.Errorf("inline %v: Do returned = %v", inline, returned)
		}
		if len(finish.errors) != 1 || !strings.Contains(finish.errors[0], exited) {
			t.Errorf("inline %v: errors in the finish hook = %q, want %q", inline, finish.errors, exited)
		}
	}
}

// finishResult is a hookExtension that keeps the errors of the result.
type finishResult struct {
	hookExtension
	errors []string
}

func (e *finishResult) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(result *graphql.Result) { e.errors = errorList(result) }
}

func (e *finishResult) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return ctx, func(interface{}, error) {}
}

// A subscription with WaitForResolvers closes its channel only once the
// resolvers of the event it was executing have returned.
func TestWaitForResolvers_Subscription(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &slowWork{cancel: cancel}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: slowFields(w)}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"events": {
				Type: graphql.String,
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					events := make(chan interface{}, 1)
					events <- "event"
					return events, nil
				},
				Concurrency: graphql.FieldConcurrencyOn,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					w.run()
					return "done", nil
				},
			},
		}}),
	})
	for range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { events }`, Context: ctx, WaitForResolvers: true}) {
	}
	if !w.finished.Load() {
		t.Error("the channel closed while the resolver of the event ran")
	}
}

// A resolver that leaves through runtime.Goexit fails its event alone: the
// subscription goes on with the next.
func TestExecution_SubscriptionResolverExits(t *testing.T) {
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"events": {
				Type: graphql.String,
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					events := make(chan interface{}, 3)
					for _, event := range []string{"one", "exit", "three"} {
						events <- event
					}
					close(events)
					return events, nil
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					if p.Source == "exit" {
						runtime.Goexit()
					}
					return p.Source, nil
				},
			},
		}}),
	})
	for _, wait := range []bool{false, true} {
		var got []string
		for r := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { events }`, WaitForResolvers: wait}) {
			got = append(got, dataJSON(t, r)+strings.Join(errorList(r), ""))
		}
		want := []string{`{"events":"one"}`, "nullgraphql: the resolver ended its goroutine without returning at []", `{"events":"three"}`}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("waiting %v: events = %q, want %q", wait, got, want)
		}
	}
}
