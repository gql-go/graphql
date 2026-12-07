package graphql_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// cancelSchema has a slow field that ignores its context, followed by fields
// that count their calls, on both the query and the mutation root.
func cancelSchema(t *testing.T, calls *int32, slow time.Duration) graphql.Schema {
	t.Helper()
	count := func(graphql.ResolveParams) (interface{}, error) {
		atomic.AddInt32(calls, 1)
		return "ran", nil
	}
	fields := func() graphql.Fields {
		return graphql.Fields{
			"a": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				time.Sleep(slow)
				return "a", nil
			}},
			"b": &graphql.Field{Type: graphql.String, Resolve: count},
			"c": &graphql.Field{Type: graphql.String, Resolve: count},
			"nested": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) {
					time.Sleep(slow)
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

func TestExecution_ContextDoneBeforeTheCallRunsNoResolver(t *testing.T) {
	var calls int32
	schema := cancelSchema(t, &calls, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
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
		schema := cancelSchema(t, &calls, 150*time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx})
		cancel()
		if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != context.DeadlineExceeded.Error() {
			t.Errorf("%s: result = %+v, want no data and the deadline error", query, result)
		}
		// Let the running resolver finish, and anything after it run if it
		// were going to.
		time.Sleep(400 * time.Millisecond)
		if n := atomic.LoadInt32(&calls); n != 0 {
			t.Errorf("%s: %d resolvers ran after the context was done, want 0", query, n)
		}
	}
}

func TestExecution_RunsEveryResolverWhileTheContextIsLive(t *testing.T) {
	var calls int32
	schema := cancelSchema(t, &calls, time.Millisecond)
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
	schema := cancelSchema(t, &calls, 150*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ nested }`, Context: ctx})
	time.Sleep(400 * time.Millisecond)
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
