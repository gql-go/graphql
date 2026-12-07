package graphql_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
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
	for _, query := range []string{`{ a b c }`, `mutation { a b c }`, `{ nested }`} {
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
