package graphql_test

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// cancelSchema has fields that count their calls, a field a that ends the
// request's context from its resolver, and a field nested whose concurrent
// function ends it before returning another function, on both the query and
// the mutation root. Ending the context from a resolver makes the order of
// events independent of timing.
func cancelSchema(t *testing.T, calls *int32, cancel context.CancelFunc) graphql.Schema {
	t.Helper()
	count := func(graphql.ResolveParams) (interface{}, error) {
		atomic.AddInt32(calls, 1)
		return "ran", nil
	}
	fields := func() graphql.Fields {
		return graphql.Fields{
			"a": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				cancel()
				return "a", nil
			}},
			"b": &graphql.Field{Type: graphql.String, Resolve: count},
			"c": &graphql.Field{Type: graphql.String, Resolve: count},
			"nested": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) {
					cancel()
					return func() (interface{}, error) { return count(graphql.ResolveParams{}) }, nil
				}, nil
			}},
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields()}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields()}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// checkCancelledResult accepts the two results ExecutePlan can return once the
// context is done: the context's error alone, or, when the execution result
// wins the race, the fields that ran and the context's error on each field it
// skipped.
func checkCancelledResult(t *testing.T, query string, result *graphql.Result, skipped ...string) {
	t.Helper()
	if result.Data == nil {
		if len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
			t.Errorf("%s: errors = %v, want the context's error", query, result.Errors)
		}
		return
	}
	want := map[string]interface{}{"a": "a"}
	for _, name := range skipped {
		want[name] = nil
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("%s: data = %v, want %v", query, result.Data, want)
	}
	if len(result.Errors) != len(skipped) {
		t.Errorf("%s: errors = %v, want one per skipped field %v", query, result.Errors, skipped)
		return
	}
	for i, e := range result.Errors {
		if e.Message != context.Canceled.Error() || len(e.Path) != 1 || e.Path[0] != skipped[i] {
			t.Errorf("%s: error %d = %+v, want the context's error at %s", query, i, e, skipped[i])
		}
	}
}

func TestExecution_ContextDoneBeforeTheCallRunsNoResolver(t *testing.T) {
	var calls int32
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	schema := cancelSchema(t, &calls, cancel)
	for i := 0; i < 20; i++ {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ b c }`, Context: ctx})
		if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
			t.Fatalf("result = %+v, want no data and the context's error", result)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := atomic.LoadInt32(&calls); n != 0 {
		t.Errorf("resolvers ran %d times, want 0", n)
	}
}

func TestExecution_StopsCallingResolversOnceTheContextIsDone(t *testing.T) {
	for _, query := range []string{`{ a b c }`, `mutation { a b c }`} {
		var calls int32
		ctx, cancel := context.WithCancel(context.Background())
		schema := cancelSchema(t, &calls, cancel)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx})
		checkCancelledResult(t, query, result, "b", "c")
		// Fields are skipped right after a returns; give a field that would
		// still run the time to do it.
		time.Sleep(50 * time.Millisecond)
		if n := atomic.LoadInt32(&calls); n != 0 {
			t.Errorf("%s: %d resolvers ran after the context was done, want 0", query, n)
		}
	}
}

func TestExecution_RunsEveryResolverWhileTheContextIsLive(t *testing.T) {
	var calls int32
	schema := cancelSchema(t, &calls, func() {})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a b c nested }`, Context: context.Background()})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	if n := atomic.LoadInt32(&calls); n != 3 {
		t.Errorf("counted resolvers ran %d times, want 3", n)
	}
}

// A function a concurrent resolver returned continues work its resolver
// started, such as receiving from its goroutine, so it runs even after the
// context is done; only new resolvers are skipped.
func TestExecution_CallsReturnedFunctionsAfterTheContextIsDone(t *testing.T) {
	var calls int32
	ctx, cancel := context.WithCancel(context.Background())
	schema := cancelSchema(t, &calls, cancel)
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ nested }`, Context: ctx})
	deadline := time.Now().Add(5 * time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Errorf("the inner function ran %d times, want 1", n)
	}
}

type cancellingExtension struct {
	cancel context.CancelFunc
}

func (e *cancellingExtension) Init(ctx context.Context, _ *graphql.Params) context.Context {
	return ctx
}
func (e *cancellingExtension) Name() string { return "cancelling" }
func (e *cancellingExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (e *cancellingExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (e *cancellingExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}
func (e *cancellingExtension) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.cancel()
	return ctx, func(interface{}, error) {}
}
func (e *cancellingExtension) HasResult() bool                       { return false }
func (e *cancellingExtension) GetResult(context.Context) interface{} { return nil }

// A context that ends while ResolveFieldDidStart runs stops the resolver it
// precedes.
func TestExecution_ContextEndingInResolveFieldDidStartSkipsTheResolver(t *testing.T) {
	var calls int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Extensions: []graphql.Extension{&cancellingExtension{cancel: cancel}},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"b": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				atomic.AddInt32(&calls, 1)
				return "ran", nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ b }`, Context: ctx})
	time.Sleep(50 * time.Millisecond)
	if n := atomic.LoadInt32(&calls); n != 0 {
		t.Errorf("the resolver ran %d times after the hook ended the context, want 0", n)
	}
}
