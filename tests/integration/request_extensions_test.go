package integration_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

// The extensions of a request reach every function that receives a ResolveInfo,
// on each path from a request to its execution.
func TestRequestExtensions_EveryPath(t *testing.T) {
	seen := map[string]interface{}{}
	see := func(who string, info graphql.ResolveInfo) { seen[who] = info.RequestExtensions["trace"] }
	var child *graphql.Object
	named := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Named",
		Fields: graphql.Fields{"name": {Type: graphql.String}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			see("ResolveType", p.Info)
			return child
		},
	})
	child = graphql.NewObject(graphql.ObjectConfig{Name: "Child", Interfaces: []*graphql.Interface{named}, Fields: graphql.Fields{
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
	})
	if err != nil {
		t.Fatal(err)
	}
	const query, subscription = `{ child { name } }`, `subscription { child { name } }`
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
		want := map[string]interface{}{"Resolve": "on", "ResolveType": "on", "BatchResolve": "on"}
		if name == "Subscribe" || name == "ExecuteSubscription" {
			want["Subscribe"] = "on"
		}
		if !reflect.DeepEqual(seen, want) {
			t.Errorf("%s: seen %v, want %v", name, seen, want)
		}
	}
}
