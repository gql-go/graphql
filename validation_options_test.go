package graphql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

func mergedFieldsSchema(t *testing.T) graphql.Schema {
	t.Helper()
	dog := graphql.NewObject(graphql.ObjectConfig{Name: "Dog", Fields: graphql.Fields{
		"name": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "Rex", nil }},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"dog": &graphql.Field{Type: dog, Resolve: func(graphql.ResolveParams) (interface{}, error) { return struct{}{}, nil }},
		}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"dog": &graphql.Field{Type: dog},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// aliasesOfOneFragment spreads a fragment of n fields under n aliases, which
// the overlapping fields check examines n times n fields for.
func aliasesOfOneFragment(n int) string {
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, " a%d: dog { ...F }", i)
	}
	b.WriteString(" } fragment F on Dog {")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, " x%d: name", i)
	}
	b.WriteString(" }")
	return b.String()
}

func validateWith(t *testing.T, schema *graphql.Schema, query string, options graphql.ValidationOptions) graphql.ValidationResult {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	return graphql.ValidateDocumentWithOptions(schema, doc, nil, options)
}

func TestMaxMergedFields(t *testing.T) {
	schema := mergedFieldsSchema(t)
	costly := aliasesOfOneFragment(1000)
	tooMany := fmt.Sprintf("Validating the document examines more than %d fields; it is too costly to validate.", graphql.DefaultMaxMergedFields)

	r := validateWith(t, &schema, costly, graphql.ValidationOptions{})
	if r.IsValid || len(r.Errors) != 1 || r.Errors[0].Message != tooMany {
		t.Fatalf("default limit: %v", r.Errors)
	}
	if loc := r.Errors[0].Locations; len(loc) != 1 || loc[0].Line != 1 || loc[0].Column != 1 {
		t.Errorf("the error is located at the operation, got %v", loc)
	}
	// ValidateDocument has the default limit.
	doc, _ := parser.Parse(parser.ParseParams{Source: costly})
	if r := graphql.ValidateDocument(&schema, doc, nil); r.IsValid {
		t.Errorf("ValidateDocument accepted the document")
	}
	if r := validateWith(t, &schema, costly, graphql.NoValidationLimits()); !r.IsValid {
		t.Errorf("NoValidationLimits: %v", r.Errors)
	}
	if r := validateWith(t, &schema, costly, graphql.ValidationOptions{MaxMergedFields: 10000000}); !r.IsValid {
		t.Errorf("a higher limit: %v", r.Errors)
	}
	small := "{ a: dog { name } b: dog { name } }"
	if r := validateWith(t, &schema, small, graphql.ValidationOptions{MaxMergedFields: 2}); r.IsValid || !strings.Contains(r.Errors[0].Message, "more than 2 fields") {
		t.Errorf("a lower limit: %v", r.Errors)
	}
	if r := validateWith(t, &schema, small, graphql.ValidationOptions{}); !r.IsValid {
		t.Errorf("a small document: %v", r.Errors)
	}
}

// TestMaxMergedFieldsReportsOnce expects one error for a document whose
// operations and fragments all go past the limit.
func TestMaxMergedFieldsReportsOnce(t *testing.T) {
	schema := mergedFieldsSchema(t)
	query := "query A { a: dog { name } b: dog { name } } query B { a: dog { name } b: dog { name } } fragment F on Dog { name }"
	r := validateWith(t, &schema, query, graphql.ValidationOptions{MaxMergedFields: 1})
	var tooMany int
	for _, e := range r.Errors {
		if strings.Contains(e.Message, "too costly to validate") {
			tooMany++
		}
	}
	if tooMany != 1 {
		t.Fatalf("got %v", r.Errors)
	}
}

func TestParamsValidationOptions(t *testing.T) {
	schema := mergedFieldsSchema(t)
	costly := aliasesOfOneFragment(1000)
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: costly}); len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Message, "too costly to validate") {
		t.Errorf("Do with the default limit: %v", r.Errors)
	}
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: costly, ValidationOptions: graphql.NoValidationLimits()}); len(r.Errors) != 0 {
		t.Errorf("Do without limits: %v", r.Errors)
	}
	subscription := "subscription { a: dog { name } b: dog { name } }"
	for result := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: subscription, ValidationOptions: graphql.ValidationOptions{MaxMergedFields: 1}}) {
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "more than 1 fields") {
			t.Errorf("Subscribe with a limit: %v", result.Errors)
		}
	}
}

// TestPlanCacheValidationOptions checks that the cache validates with its
// options and with those of the request, and that an entry validated with
// some options is not reused for others.
func TestPlanCacheValidationOptions(t *testing.T) {
	schema := mergedFieldsSchema(t)
	costly := aliasesOfOneFragment(1000)

	limited := graphql.NewPlanCache(graphql.PlanCacheOptions{MaxQueryBytes: 1 << 20})
	if pr := limited.Get(&schema, costly, ""); len(pr.Errors) != 1 {
		t.Errorf("Get with the default limit: %v", pr.Errors)
	}
	unlimited := graphql.NewPlanCache(graphql.PlanCacheOptions{MaxQueryBytes: 1 << 20, ValidationOptions: graphql.NoValidationLimits()})
	if pr := unlimited.Get(&schema, costly, ""); len(pr.Errors) != 0 || pr.Plan == nil {
		t.Errorf("Get without limits: %v", pr.Errors)
	}

	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{MaxQueryBytes: 1 << 20})
	do := func(options graphql.ValidationOptions) *graphql.Result {
		return graphql.Do(graphql.Params{Schema: schema, RequestString: costly, PlanCache: cache, ValidationOptions: options})
	}
	if r := do(graphql.NoValidationLimits()); len(r.Errors) != 0 {
		t.Fatalf("without limits: %v", r.Errors)
	}
	if r := do(graphql.ValidationOptions{}); len(r.Errors) != 1 {
		t.Errorf("the entry validated without limits answered a request with the default limit: %v", r.Errors)
	}
	if r := do(graphql.NoValidationLimits()); len(r.Errors) != 0 {
		t.Errorf("without limits again: %v", r.Errors)
	}
}

func unknownFields(n int) string {
	var b strings.Builder
	b.WriteString("{ dog {")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, " u%d", i)
	}
	b.WriteString(" } }")
	return b.String()
}

const tooManyErrors = "Too many validation errors, error limit reached. Validation aborted."

func TestMaxErrors(t *testing.T) {
	schema := mergedFieldsSchema(t)
	query := unknownFields(150)

	r := validateWith(t, &schema, query, graphql.ValidationOptions{})
	if len(r.Errors) != graphql.DefaultMaxErrors+1 || r.Errors[graphql.DefaultMaxErrors].Message != tooManyErrors {
		t.Fatalf("default limit: %d errors, last %v", len(r.Errors), r.Errors[len(r.Errors)-1])
	}
	if !strings.Contains(r.Errors[graphql.DefaultMaxErrors-1].Message, `"u99"`) {
		t.Errorf("the errors before the limit are the first ones, got %v", r.Errors[graphql.DefaultMaxErrors-1])
	}
	if r := validateWith(t, &schema, query, graphql.ValidationOptions{MaxErrors: 5}); len(r.Errors) != 6 || r.Errors[5].Message != tooManyErrors {
		t.Errorf("a lower limit: %v", r.Errors)
	}
	if r := validateWith(t, &schema, query, graphql.NoValidationLimits()); len(r.Errors) != 150 {
		t.Errorf("NoValidationLimits: %d errors", len(r.Errors))
	}
	if r := validateWith(t, &schema, unknownFields(100), graphql.ValidationOptions{}); len(r.Errors) != 100 {
		t.Errorf("at the limit: %d errors", len(r.Errors))
	}
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: query}); len(r.Errors) != graphql.DefaultMaxErrors+1 {
		t.Errorf("Do: %d errors", len(r.Errors))
	}
}
