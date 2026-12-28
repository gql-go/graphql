package integration_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

// seeingExtension passes the ResolveInfo of each field to see.
type seeingExtension struct {
	trailExtension
	see func(who string, info graphql.ResolveInfo)
}

func (e *seeingExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.see("ResolveFieldDidStart", *info)
	return ctx, func(interface{}, error) {}
}

// The extensions of a request reach every function that receives a ResolveInfo,
// on each path from a request to its execution.
func TestRequestExtensions_EveryPath(t *testing.T) {
	seen := map[string]interface{}{}
	see := func(who string, info graphql.ResolveInfo) {
		seen[who] = info.RequestExtensions["trace"]
		if seen[who] != "on" {
			t.Errorf("%s of %s got the extensions %v", who, info.FieldName, info.RequestExtensions)
		}
	}
	var child *graphql.Object
	named := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Named",
		Fields: graphql.Fields{"name": {Type: graphql.String}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			see("ResolveType", p.Info)
			return child
		},
	})
	typed := graphql.NewObject(graphql.ObjectConfig{Name: "Typed", Fields: graphql.Fields{"name": {Type: graphql.String}},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			see("IsTypeOf", p.Info)
			return true
		},
	})
	child = graphql.NewObject(graphql.ObjectConfig{Name: "Child", Interfaces: []*graphql.Interface{named}, Fields: graphql.Fields{
		"typed": {Type: typed, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
		"name": {Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			see("BatchResolve", calls[0].Info)
			return make([]graphql.BatchResult, len(calls))
		}},
	}})
	fields := graphql.Fields{"child": {
		Type: named,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			see("Resolve", p.Info)
			return 1, nil
		},
		Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
			see("Subscribe", p.Info)
			events := make(chan interface{}, 1)
			events <- 1
			close(events)
			return events, nil
		},
	}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: fields}),
		Types:        []graphql.Type{child},
		Extensions:   []graphql.Extension{&seeingExtension{trailExtension{seen: map[string]string{}}, see}},
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				see("middleware", p.Info)
				return next(p)
			}, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	const query, subscription = `{ child { name ... on Child { typed { name } } } }`, `subscription { child { name ... on Child { typed { name } } } }`
	extensions := map[string]interface{}{"trace": "on"}
	parse := func(source string) graphql.ExecuteParams {
		document, err := parser.Parse(parser.ParseParams{Source: source})
		if err != nil {
			t.Fatal(err)
		}
		return graphql.ExecuteParams{Schema: schema, AST: document, RequestExtensions: extensions, Context: context.Background()}
	}
	plan, err := graphql.PlanQuery(&schema, parse(query).AST, "")
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	ctx := context.Background()
	for name, run := range map[string]func() *graphql.Result{
		"Do": func() *graphql.Result {
			return graphql.Do(graphql.Params{Schema: schema, RequestString: query, RequestExtensions: extensions})
		},
		"Do with a plan cache": func() *graphql.Result {
			return graphql.Do(graphql.Params{Schema: schema, RequestString: query, RequestExtensions: extensions, PlanCache: cache})
		},
		"Execute":     func() *graphql.Result { return graphql.Execute(parse(query)) },
		"ExecutePlan": func() *graphql.Result { return graphql.ExecutePlan(plan, parse(query)) },
		"Subscribe": func() *graphql.Result {
			return <-graphql.Subscribe(graphql.Params{Schema: schema, RequestString: subscription, RequestExtensions: extensions, Context: ctx})
		},
		"ExecuteSubscription": func() *graphql.Result { return <-graphql.ExecuteSubscription(parse(subscription)) },
	} {
		clear(seen)
		if result := run(); len(result.Errors) != 0 {
			t.Fatalf("%s: %v", name, result.Errors)
		}
		want := map[string]interface{}{
			"Resolve": "on", "ResolveType": "on", "BatchResolve": "on", "IsTypeOf": "on", "middleware": "on", "ResolveFieldDidStart": "on",
		}
		if name == "Subscribe" || name == "ExecuteSubscription" {
			want["Subscribe"] = "on"
		}
		if !reflect.DeepEqual(seen, want) {
			t.Errorf("%s: seen %v, want %v", name, seen, want)
		}
	}
}

// A plan that the cache keeps runs with the extensions of each request, and not
// with those of the one that planned it.
func TestRequestExtensions_PlanCacheHit(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"trace": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Info.RequestExtensions["trace"], nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for _, c := range []struct {
		extensions map[string]interface{}
		want       interface{}
	}{{map[string]interface{}{"trace": "first"}, "first"}, {map[string]interface{}{"trace": "second"}, "second"}, {nil, nil}} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ trace }`, PlanCache: cache, RequestExtensions: c.extensions})
		if want := map[string]interface{}{"trace": c.want}; !reflect.DeepEqual(result.Data, want) || len(result.Errors) != 0 {
			t.Errorf("%v: got %v, %v, want %v", c.extensions, result.Data, result.Errors, want)
		}
	}
	if hits, _ := cache.HitsMisses(); hits != 2 {
		t.Errorf("%d hits, want 2", hits)
	}
}
