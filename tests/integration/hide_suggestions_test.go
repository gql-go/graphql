package integration_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// misspelledSchema has a field, name, that an error for nme suggests.
func misspelledSchema(t *testing.T) graphql.Schema {
	t.Helper()
	dog := graphql.NewObject(graphql.ObjectConfig{Name: "Dog", Fields: graphql.Fields{"name": {Type: graphql.String}}})
	fields := graphql.Fields{"dog": {Type: dog}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Every way to run a request passes the option on.
func TestHideSuggestions_EveryPath(t *testing.T) {
	schema := misspelledSchema(t)
	const query, subscription = `{ dog { nme } }`, `subscription { dog { nme } }`
	for _, hide := range []bool{false, true} {
		options := graphql.ValidationOptions{HideSuggestions: hide}
		plans := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		for name, errs := range map[string][]gqlerrors.FormattedError{
			"Do":               graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationOptions: options}).Errors,
			"Do with a cache":  graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationOptions: options, PlanCache: plans}).Errors,
			"Subscribe":        (<-graphql.Subscribe(graphql.Params{Schema: schema, RequestString: subscription, ValidationOptions: options})).Errors,
			"Get":              graphql.NewPlanCache(graphql.PlanCacheOptions{ValidationOptions: options}).Get(&schema, query, "").Errors,
			"Get, normalizing": graphql.NewPlanCache(graphql.PlanCacheOptions{ValidationOptions: options, Normalize: true}).Get(&schema, query, "").Errors,
			"Get, too large":   graphql.NewPlanCache(graphql.PlanCacheOptions{ValidationOptions: options, MaxQueryBytes: 1}).Get(&schema, query, "").Errors,
			"Do with a limit":  graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationOptions: graphql.ValidationOptions{MaxErrors: 1, HideSuggestions: hide}}).Errors,
		} {
			if len(errs) != 1 || strings.Contains(errs[0].Message, "Did you mean") == hide {
				t.Errorf("%s, hiding %v: %v", name, hide, errs)
			}
		}
	}
}

// A cached error is not served to a request with the other setting, and a cached
// plan, which has none, is.
func TestHideSuggestions_PlanCache(t *testing.T) {
	schema := misspelledSchema(t)
	plans := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	do := func(query string, hide bool) *graphql.Result {
		return graphql.Do(graphql.Params{Schema: schema, RequestString: query, PlanCache: plans, ValidationOptions: graphql.ValidationOptions{HideSuggestions: hide}})
	}
	for _, hide := range []bool{true, false, true} {
		if errs := do(`{ dog { nme } }`, hide).Errors; len(errs) != 1 || strings.Contains(errs[0].Message, "Did you mean") == hide {
			t.Errorf("hiding %v: %v", hide, errs)
		}
	}
	hits, _ := plans.HitsMisses()
	for _, hide := range []bool{true, false, true} {
		if errs := do(`{ dog { name } }`, hide).Errors; len(errs) != 0 {
			t.Fatal(errs)
		}
	}
	if after, _ := plans.HitsMisses(); after-hits != 2 {
		t.Errorf("%d hits of a valid query, want 2", after-hits)
	}
}
