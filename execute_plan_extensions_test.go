package graphql_test

import (
	"context"
	"reflect"
	"sort"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
)

// hookRecorder records the hooks that run, and adds its name to the result.
type hookRecorder struct {
	name  string
	mu    sync.Mutex
	hooks []string
}

func (r *hookRecorder) record(hook string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hooks = append(r.hooks, hook)
}

func (r *hookRecorder) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (r *hookRecorder) Name() string                                                { return r.name }
func (r *hookRecorder) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (r *hookRecorder) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (r *hookRecorder) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	r.record("ExecutionDidStart")
	return ctx, func(*graphql.Result) { r.record("ExecutionFinishFunc") }
}
func (r *hookRecorder) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	r.record("ResolveFieldDidStart")
	return ctx, func(interface{}, error) {}
}
func (r *hookRecorder) HasResult() bool { return true }
func (r *hookRecorder) GetResult(context.Context) interface{} {
	r.record("GetResult")
	return r.name
}

func TestExecutePlan_RunsTheHooksOfThePlanSchema(t *testing.T) {
	newSchema := func(ext graphql.Extension) graphql.Schema {
		s, err := graphql.NewSchema(graphql.SchemaConfig{
			Extensions: []graphql.Extension{ext},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"x": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return "x", nil
				}},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ x }`})
	if err != nil {
		t.Fatal(err)
	}
	all := []string{"ExecutionDidStart", "ExecutionFinishFunc", "GetResult", "ResolveFieldDidStart"}

	for _, tc := range []struct {
		name  string
		other bool
	}{{"no schema", false}, {"another schema", true}} {
		planExt := &hookRecorder{name: "plan"}
		otherExt := &hookRecorder{name: "other"}
		schema := newSchema(planExt)
		plan, err := graphql.PlanQuery(&schema, doc, "")
		if err != nil {
			t.Fatal(err)
		}
		params := graphql.ExecuteParams{Context: context.Background()}
		if tc.other {
			params.Schema = newSchema(otherExt)
		}
		result := graphql.ExecutePlan(plan, params)
		if len(result.Errors) != 0 {
			t.Fatalf("%s: errors %v", tc.name, result.Errors)
		}
		if want := map[string]interface{}{"plan": "plan"}; !reflect.DeepEqual(result.Extensions, want) {
			t.Errorf("%s: extensions = %v, want %v", tc.name, result.Extensions, want)
		}
		sort.Strings(planExt.hooks)
		if !reflect.DeepEqual(planExt.hooks, all) {
			t.Errorf("%s: hooks of the plan's schema = %v, want %v", tc.name, planExt.hooks, all)
		}
		if len(otherExt.hooks) != 0 {
			t.Errorf("%s: hooks of ExecuteParams.Schema ran: %v", tc.name, otherExt.hooks)
		}
	}
}
