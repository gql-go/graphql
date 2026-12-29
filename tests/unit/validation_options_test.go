package unit_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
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

	// ValidateDocument has the default limit, which this document exceeds.
	doc, err := parser.Parse(parser.ParseParams{Source: aliasesOfOneFragment(1000)})
	if err != nil {
		t.Fatal(err)
	}
	r := graphql.ValidateDocument(&schema, doc, nil)
	tooMany := fmt.Sprintf("Validating the document examines more than %d fields; it is too costly to validate.", graphql.DefaultMaxMergedFields)
	if r.IsValid || len(r.Errors) != 1 || r.Errors[0].Message != tooMany {
		t.Fatalf("default limit: %v", r.Errors)
	}
	if loc := r.Errors[0].Locations; len(loc) != 1 || loc[0].Line != 1 || loc[0].Column != 1 {
		t.Errorf("the error is located at the operation, got %v", loc)
	}
	// A limit above the default lets it through.
	if r := graphql.ValidateDocumentWithOptions(&schema, doc, nil, graphql.ValidationOptions{MaxMergedFields: 10 * graphql.DefaultMaxMergedFields}); !r.IsValid {
		t.Errorf("a limit above the default: %v", r.Errors)
	}

	// A smaller document against a lower limit, raised, defaulted and removed.
	query := aliasesOfOneFragment(20)
	if r := validateWith(t, &schema, query, graphql.ValidationOptions{MaxMergedFields: 100}); r.IsValid || !strings.Contains(r.Errors[0].Message, "more than 100 fields") {
		t.Errorf("a lower limit: %v", r.Errors)
	}
	for _, options := range []graphql.ValidationOptions{{MaxMergedFields: 100000}, {}, graphql.NoValidationLimits()} {
		if r := validateWith(t, &schema, query, options); !r.IsValid {
			t.Errorf("%+v: %v", options, r.Errors)
		}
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

// limited is a limit on merged fields that aliasesOfOneFragment(20) exceeds.
var limited = graphql.ValidationOptions{MaxMergedFields: 100}

func TestParamsValidationOptions(t *testing.T) {
	schema := mergedFieldsSchema(t)
	query := aliasesOfOneFragment(20)
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationOptions: limited}); len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Message, "too costly to validate") {
		t.Errorf("Do with a limit: %v", r.Errors)
	}
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ValidationOptions: graphql.NoValidationLimits()}); len(r.Errors) != 0 {
		t.Errorf("Do without limits: %v", r.Errors)
	}
	subscription := "subscription { dog { a: name b: name } }"
	results := 0
	for result := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: subscription, ValidationOptions: graphql.ValidationOptions{MaxMergedFields: 1}}) {
		results++
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "more than 1 fields") {
			t.Errorf("Subscribe with a limit: %v", result.Errors)
		}
	}
	if results != 1 {
		t.Errorf("Subscribe with a limit: %d results, want 1", results)
	}
}

// TestPlanCacheValidationOptions checks that the cache validates with its
// options and with those of the request, and that an entry validated with
// some options is not reused for others.
func TestPlanCacheValidationOptions(t *testing.T) {
	schema := mergedFieldsSchema(t)
	query := aliasesOfOneFragment(20)

	if pr := graphql.NewPlanCache(graphql.PlanCacheOptions{ValidationOptions: limited}).Get(&schema, query, ""); len(pr.Errors) != 1 {
		t.Errorf("Get with a limit: %v", pr.Errors)
	}
	if pr := graphql.NewPlanCache(graphql.PlanCacheOptions{}).Get(&schema, query, ""); len(pr.Errors) != 0 || pr.Plan == nil {
		t.Errorf("Get with the default limit: %v", pr.Errors)
	}

	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	do := func(options graphql.ValidationOptions) *graphql.Result {
		return graphql.Do(graphql.Params{Schema: schema, RequestString: query, PlanCache: cache, ValidationOptions: options})
	}
	if r := do(graphql.NoValidationLimits()); len(r.Errors) != 0 {
		t.Fatalf("without limits: %v", r.Errors)
	}
	if r := do(limited); len(r.Errors) != 1 {
		t.Errorf("the entry validated without limits answered a request with a limit: %v", r.Errors)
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

// operationsSharingFragments returns a document of operations that all reach
// the same fragments, each with a use of a variable.
func operationsSharingFragments(operations, fragments int) string {
	var b strings.Builder
	for i := range operations {
		fmt.Fprintf(&b, "query Q%d($a: Boolean!) { ...F0 }\n", i)
	}
	for i := range fragments {
		next := ""
		if i+1 < fragments {
			next = fmt.Sprintf(" ...F%d", i+1)
		}
		fmt.Fprintf(&b, "fragment F%d on Query { dog { name @include(if: $a) }%s }\n", i, next)
	}
	return b.String()
}

func TestMaxFragmentVisits(t *testing.T) {
	schema := mergedFieldsSchema(t)
	// Each of the 10 operations visits 10 fragments with a use of a variable
	// each and, but for the last, a spread: 29 for each operation.
	query := operationsSharingFragments(10, 10)
	for _, options := range []graphql.ValidationOptions{{}, {MaxFragmentVisits: 290}, {MaxFragmentVisits: -1}, graphql.NoValidationLimits()} {
		if r := validateWith(t, &schema, query, options); !r.IsValid {
			t.Errorf("%+v: %v", options, r.Errors)
		}
	}
	// Past the limit there is one error, at the operation that went past it,
	// and none about its variables.
	r := validateWith(t, &schema, query, graphql.ValidationOptions{MaxFragmentVisits: 289})
	const message = "Validating the operations of the document visits its fragments more than 289 times; it is too costly to validate."
	if len(r.Errors) != 1 || r.Errors[0].Message != message || !errors.Is(r.Errors[0], graphql.ErrMaxFragmentVisits) || !errors.Is(r.Errors[0], gqlerrors.ErrLimit) {
		t.Fatalf("got %v", r.Errors)
	}
	if loc := r.Errors[0].Locations; len(loc) != 1 || loc[0].Line != 10 {
		t.Errorf("the error is at %v, want line 10", loc)
	}
	// A document of one operation visits each fragment once.
	if r := validateWith(t, &schema, operationsSharingFragments(1, 100), graphql.ValidationOptions{MaxFragmentVisits: 1}); !r.IsValid {
		t.Errorf("one operation: %v", r.Errors)
	}
	// Neither does a document whose fragments use no variable.
	if r := validateWith(t, &schema, "query A { ...F } query B { ...F } fragment F on Query { ...G } fragment G on Query { dog { name } }", graphql.ValidationOptions{MaxFragmentVisits: 1}); !r.IsValid {
		t.Errorf("no variables: %v", r.Errors)
	}
}

// The methods that list the fragments and the variables of an operation count
// for the rules of the application too, and make the document invalid past the
// limit.
func TestMaxFragmentVisits_ApplicationRules(t *testing.T) {
	schema := mergedFieldsSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: operationsSharingFragments(3, 4)})
	if err != nil {
		t.Fatal(err)
	}
	for name, list := range map[string]func(*graphql.ValidationContext, *ast.OperationDefinition) int{
		"fragments": func(ctx *graphql.ValidationContext, op *ast.OperationDefinition) int {
			return len(ctx.RecursivelyReferencedFragments(op))
		},
		"variables": func(ctx *graphql.ValidationContext, op *ast.OperationDefinition) int {
			return len(ctx.RecursiveVariableUsages(op))
		},
	} {
		var got []int
		rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
			return &graphql.ValidationRuleInstance{Name: "Lists", VisitorOpts: &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.OperationDefinition: {Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					got = append(got, list(ctx, p.Node.(*ast.OperationDefinition)))
					return visitor.ActionNoChange, nil
				}},
			}}}
		}
		r := graphql.ValidateDocumentWithOptions(&schema, doc, []graphql.ValidationRuleFn{rule}, graphql.ValidationOptions{})
		if !r.IsValid || !reflect.DeepEqual(got, []int{4, 4, 4}) {
			t.Errorf("%s: got %v, %v", name, got, r.Errors)
		}
		got = nil
		r = graphql.ValidateDocumentWithOptions(&schema, doc, []graphql.ValidationRuleFn{rule}, graphql.ValidationOptions{MaxFragmentVisits: 15})
		if len(r.Errors) != 1 || r.Errors[0].Rule() != "Lists" || !errors.Is(r.Errors[0], graphql.ErrMaxFragmentVisits) || len(got) != 3 || got[0] != 4 {
			t.Errorf("%s past the limit: got %v, %v", name, got, r.Errors)
		}
	}
}

// Only the fragments that lead to a variable are visited again, and the uses
// keep their order, through cycles, repeated spreads and missing fragments.
func TestRecursiveVariableUsages_OrderWithSeveralOperations(t *testing.T) {
	const fragments = `
		fragment A on Query { ...None ...B dog { name @include(if: $a) } ...C ...B ...Missing }
		fragment B on Query { ...None ...D dog { name @include(if: $b) } ...A }
		fragment C on Query { ...D dog { name @include(if: $c) } }
		fragment D on Query { dog { name @include(if: $d) } ...None }
		fragment None on Query { dog { name } ...Other }
		fragment Other on Query { dog { name } }`
	schema := mergedFieldsSchema(t)
	uses := func(source string) []string {
		doc, err := parser.Parse(parser.ParseParams{Source: source})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		ctx := graphql.NewValidationContext(&schema, doc, graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: &schema}))
		for _, use := range ctx.RecursiveVariableUsages(doc.Definitions[0].(*ast.OperationDefinition)) {
			names = append(names, use.Node.Name.Value)
		}
		return names
	}
	operation := "query Q { dog { name @include(if: $q) } ...None ...A ...C }"
	alone, several := uses(operation+fragments), uses(operation+" query R { ...B }"+fragments)
	if len(alone) != 5 || !reflect.DeepEqual(alone, several) {
		t.Errorf("with one operation %v, with several %v", alone, several)
	}
}

// A document built by hand may have nil definitions and selections, which the
// methods on fragments and variables skip, and FragmentSpreads returns.
func TestRecursiveVariableUsages_NilNodes(t *testing.T) {
	document := testutil.TestParse(t, "query A { ...G dog { name @include(if: $a) } } query B { ...G } fragment F on QueryRoot { ...G } fragment G on QueryRoot @include(if: $g) { dog { name } }")
	fragment := document.Definitions[2].(*ast.FragmentDefinition)
	fragment.SelectionSet.Selections = append(fragment.SelectionSet.Selections, (*ast.FragmentSpread)(nil), (*ast.Field)(nil), (*ast.InlineFragment)(nil))
	document.Definitions[3].(*ast.FragmentDefinition).SelectionSet = nil
	document.Definitions = append(document.Definitions, (*ast.FragmentDefinition)(nil), (*ast.OperationDefinition)(nil))
	ctx := graphql.NewValidationContext(testutil.TestSchema, document, graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: testutil.TestSchema}))
	operation := document.Definitions[0].(*ast.OperationDefinition)
	// A rule of the application may have cleared a use.
	ctx.VariableUsages(document.Definitions[3].(*ast.FragmentDefinition))[0].Node = nil
	if uses := ctx.RecursiveVariableUsages(operation); len(uses) != 2 {
		t.Errorf("got %d uses, want that of the operation and that of G", len(uses))
	}
	if fragments := ctx.RecursivelyReferencedFragments(operation); len(fragments) != 1 {
		t.Errorf("got %d fragments, want 1", len(fragments))
	}
	if spreads := ctx.FragmentSpreads(fragment.SelectionSet); len(spreads) != 2 || spreads[1] != nil {
		t.Errorf("got the spreads %v, want one and a nil one", spreads)
	}
}

// A nil operation, which validation skips, does not make a document one of
// several operations.
func TestMaxFragmentVisits_NilOperation(t *testing.T) {
	schema := mergedFieldsSchema(t)
	document := testutil.TestParse(t, operationsSharingFragments(1, 10))
	document.Definitions = append(document.Definitions, (*ast.OperationDefinition)(nil))
	rules := []graphql.ValidationRuleFn{graphql.NoUndefinedVariablesRule}
	if r := graphql.ValidateDocumentWithOptions(&schema, document, rules, graphql.ValidationOptions{MaxFragmentVisits: 1}); !r.IsValid {
		t.Error(r.Errors)
	}
}

// A fragment that shares the selection set of an operation, in a document
// built by hand, counts as any other.
func TestMaxFragmentVisits_SharedSelectionSet(t *testing.T) {
	document := testutil.TestParse(t, "query A { ...F } query B { ...F } fragment F on QueryRoot { ...F }")
	set := document.Definitions[2].(*ast.FragmentDefinition).SelectionSet
	document.Definitions[0].(*ast.OperationDefinition).SelectionSet = set
	rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		ctx.RecursivelyReferencedFragments(document.Definitions[0].(*ast.OperationDefinition))
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{}}
	}
	r := graphql.ValidateDocumentWithOptions(testutil.TestSchema, document, []graphql.ValidationRuleFn{rule}, graphql.ValidationOptions{MaxFragmentVisits: 1})
	if len(r.Errors) != 1 || !errors.Is(r.Errors[0], graphql.ErrMaxFragmentVisits) {
		t.Errorf("got %v", r.Errors)
	}
}

// The names of the variables and fragments that an operation visits again
// count one for each 100 bytes in a fragment.
func TestMaxFragmentVisits_CountsLongNames(t *testing.T) {
	schema := mergedFieldsSchema(t)
	for length, visits := range map[int]int{99: 4, 100: 6} {
		query := "query A { ...F } query B { ...F } fragment F on Query { dog { name @include(if: $" + strings.Repeat("a", length) + ") } }"
		document := testutil.TestParse(t, query)
		rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
			for _, definition := range document.Definitions[:2] {
				ctx.RecursiveVariableUsages(definition.(*ast.OperationDefinition))
			}
			return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{}}
		}
		for _, limit := range []int{visits - 1, visits} {
			r := graphql.ValidateDocumentWithOptions(&schema, document, []graphql.ValidationRuleFn{rule}, graphql.ValidationOptions{MaxFragmentVisits: limit})
			if r.IsValid != (limit == visits) {
				t.Errorf("a name of %d bytes with the limit %d: %v", length, limit, r.Errors)
			}
		}
	}
}

// The names of the fragments that an operation spreads again count toward the
// limit too: 999 for F, with its spread, and one for the fragment it spreads.
func TestRecursivelyReferencedFragments_CountsLongNames(t *testing.T) {
	name := strings.Repeat("G", 99700)
	for _, operations := range []int{1000, 1001} {
		var b strings.Builder
		for i := range operations {
			fmt.Fprintf(&b, "query Q%d { ...F } ", i)
		}
		b.WriteString("fragment F on QueryRoot { ..." + name + " } fragment " + name + " on QueryRoot { dog { name } }")
		rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
			return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.OperationDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					ctx.RecursivelyReferencedFragments(p.Node.(*ast.OperationDefinition))
					return visitor.ActionSkip, nil
				}},
			}}}
		}
		r := graphql.ValidateDocument(testutil.TestSchema, testutil.TestParse(t, b.String()), []graphql.ValidationRuleFn{rule})
		if r.IsValid != (operations == 1000) {
			t.Errorf("%d operations: %v", operations, r.Errors)
		}
	}
}

// suggestionsSchema has names close to those the documents of the tests use.
func suggestionsSchema(t *testing.T) graphql.Schema {
	t.Helper()
	pet := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Pet", Fields: graphql.Fields{"name": {Type: graphql.String}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	dog := graphql.NewObject(graphql.ObjectConfig{Name: "Dog", Interfaces: []*graphql.Interface{pet}, Fields: graphql.Fields{
		"name":  {Type: graphql.String, Args: graphql.FieldConfigArgument{"surname": {Type: graphql.Boolean}}},
		"barks": {Type: graphql.Boolean},
	}})
	fields := graphql.Fields{"dog": {Type: dog}, "pet": {Type: pet}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: fields}),
		Types:        []graphql.Type{dog},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// HideSuggestions takes the suggestion out of the message of every rule that
// makes one, and changes nothing else.
func TestHideSuggestions(t *testing.T) {
	schema := suggestionsSchema(t)
	for _, c := range []struct{ query, message, suggestion string }{
		{`{ dog { nme } }`, `Cannot query field "nme" on type "Dog".`, ` Did you mean "name"?`},
		{`{ pet { barks } }`, `Cannot query field "barks" on type "Pet".`, ` Did you mean to use an inline fragment on "Dog"?`},
		{`{ dog { name(surnam: true) } }`, `Unknown argument "surnam" on field "name" of type "Dog".`, ` Did you mean "surname"?`},
		{`{ dog { name @include(iff: true, if: true) } }`, `Unknown argument "iff" on directive "@include".`, ` Did you mean "if"?`},
		{`{ dog { ... on Dgo { name } } }`, `Unknown type "Dgo".`, ` Did you mean "Dog"?`},
		{`query($d: Dgo) { dog { name(surname: $d) } }`, `Unknown type "Dgo".`, ` Did you mean "Dog"?`},
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: c.query})
		if err != nil {
			t.Fatal(err)
		}
		shown := graphql.ValidateDocumentWithOptions(&schema, doc, nil, graphql.ValidationOptions{}).Errors
		hidden := graphql.ValidateDocumentWithOptions(&schema, doc, nil, graphql.ValidationOptions{HideSuggestions: true}).Errors
		if len(shown) == 0 || len(shown) != len(hidden) {
			t.Fatalf("%s: %d errors, and %d without suggestions", c.query, len(shown), len(hidden))
		}
		if shown[0].Message != c.message+c.suggestion || hidden[0].Message != c.message {
			t.Errorf("%s: got %q and %q, want %q with and without %q", c.query, shown[0].Message, hidden[0].Message, c.message, c.suggestion)
		}
		for i := range hidden {
			if strings.Contains(hidden[i].Message, "Did you mean") {
				t.Errorf("%s: %q", c.query, hidden[i].Message)
			}
			if !reflect.DeepEqual(shown[i].Locations, hidden[i].Locations) || shown[i].Rule() != hidden[i].Rule() {
				t.Errorf("%s: the location or the rule of error %d changed", c.query, i)
			}
		}
	}
}

// Every way to run a request passes the option on.
func TestHideSuggestions_EveryPath(t *testing.T) {
	schema := suggestionsSchema(t)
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
	schema := suggestionsSchema(t)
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
