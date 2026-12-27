package integration_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

func validationRulesSchema(t *testing.T) graphql.Schema {
	t.Helper()
	var person *graphql.Object
	person = graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"name":   &graphql.Field{Type: graphql.String},
				"friend": &graphql.Field{Type: person},
			}
		}),
	})
	me := map[string]interface{}{"name": "Ged"}
	me["friend"] = me
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"me": &graphql.Field{
					Type:    person,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return me, nil },
				},
				"people": &graphql.Field{
					Type: graphql.NewList(person),
					Args: graphql.FieldConfigArgument{"limit": &graphql.ArgumentConfig{Type: graphql.Int}},
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return []interface{}{me}, nil
					},
				},
			},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{"me": &graphql.Field{
				Type:    person,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil },
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					c := make(chan interface{}, 1)
					c <- me
					close(c)
					return c, nil
				},
			}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

const deepQuery = `{ me { friend { friend { name } } } }`

var depthTwo = []graphql.ValidationRuleFn{graphql.MaxDepthRule(2)}

func TestDoValidationRules(t *testing.T) {
	schema := validationRulesSchema(t)
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: deepQuery}); len(r.Errors) != 0 ||
		fmt.Sprint(r.Data) != "map[me:map[friend:map[friend:map[name:Ged]]]]" {
		t.Fatalf("without rules: %+v", r)
	}
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: deepQuery, ValidationRules: depthTwo})
	if len(r.Errors) != 1 || r.Errors[0].Message != "Operation is nested more than 2 levels deep." || r.Data != nil {
		t.Fatalf("with rules: %+v", r)
	}
}

func TestDoValidationRulesWithSpecifiedRules(t *testing.T) {
	schema := validationRulesSchema(t)
	r := graphql.Do(graphql.Params{
		Schema:          schema,
		RequestString:   `{ me { friend { friend { nme } } } }`,
		ValidationRules: depthTwo,
	})
	// The rules walk the document together, so their errors come in the
	// order of the document.
	messages := map[string]bool{}
	for _, err := range r.Errors {
		messages[err.Message] = true
	}
	if len(r.Errors) != 2 ||
		!messages[`Cannot query field "nme" on type "Person". Did you mean "name"?`] ||
		!messages["Operation is nested more than 2 levels deep."] {
		t.Fatalf("expected the errors of the specified rule and of the added one: %v", r.Errors)
	}
}

func TestSubscribeValidationRules(t *testing.T) {
	schema := validationRulesSchema(t)
	results := 0
	for r := range graphql.Subscribe(graphql.Params{
		Schema:          schema,
		RequestString:   `subscription { me { friend { friend { name } } } }`,
		ValidationRules: depthTwo,
	}) {
		results++
		if len(r.Errors) != 1 || r.Errors[0].Message != "Operation is nested more than 2 levels deep." {
			t.Errorf("unexpected result: %+v", r)
		}
	}
	if results != 1 {
		t.Errorf("got %d results, want 1", results)
	}
}

func TestDoValidationRulesWithPlanCache(t *testing.T) {
	schema := validationRulesSchema(t)
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		do := func(rules []graphql.ValidationRuleFn) *graphql.Result {
			return graphql.Do(graphql.Params{Schema: schema, RequestString: deepQuery, PlanCache: cache, ValidationRules: rules})
		}
		valid := func(r *graphql.Result) bool { return len(r.Errors) == 0 && r.Data != nil }

		// An entry validated without rules does not answer a call with them,
		// and the other way around.
		if r := do(nil); !valid(r) {
			t.Fatalf("normalize %v, without rules: %v", normalize, r.Errors)
		}
		if r := do(depthTwo); valid(r) {
			t.Fatalf("normalize %v: the entry made without rules was reused with them", normalize)
		}
		if r := do(nil); !valid(r) {
			t.Fatalf("normalize %v: the entry made with rules was reused without them: %v", normalize, r.Errors)
		}
		// The same slice reuses the entry it made.
		do(depthTwo)
		hits, _ := cache.HitsMisses()
		if r := do(depthTwo); valid(r) {
			t.Fatalf("normalize %v: the cached rejection was lost", normalize)
		}
		if after, _ := cache.HitsMisses(); after != hits+1 {
			t.Errorf("normalize %v: hits = %d, want %d", normalize, after, hits+1)
		}
		// Another slice with the same rules is validated again, and stays
		// correct.
		_, misses := cache.HitsMisses()
		if r := do([]graphql.ValidationRuleFn{graphql.MaxDepthRule(2)}); valid(r) {
			t.Fatalf("normalize %v: another slice of the same rules passed", normalize)
		}
		if _, after := cache.HitsMisses(); after != misses+1 {
			t.Errorf("normalize %v: misses = %d, want %d: another slice reused the entry", normalize, after, misses+1)
		}
		if r := do([]graphql.ValidationRuleFn{graphql.MaxDepthRule(5)}); !valid(r) {
			t.Fatalf("normalize %v: a looser rule reused a stricter entry: %v", normalize, r.Errors)
		}
		// A prefix of the same array is another slice of rules.
		all := []graphql.ValidationRuleFn{graphql.MaxDepthRule(5), graphql.MaxDepthRule(2)}
		if r := do(all[:1]); !valid(r) {
			t.Fatalf("normalize %v, prefix: %v", normalize, r.Errors)
		}
		if r := do(all); valid(r) {
			t.Fatalf("normalize %v: the whole slice reused the entry of its prefix", normalize)
		}
	}
}

// maxLimit rejects a literal limit argument above 100, as a rule on the cost
// of a query may.
func maxLimit(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
	return &graphql.ValidationRuleInstance{
		VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Argument: {
					Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
						arg := p.Node.(*ast.Argument)
						v, ok := arg.Value.(*ast.IntValue)
						if !ok || arg.Name.Value != "limit" {
							return visitor.ActionNoChange, nil
						}
						if n, err := strconv.Atoi(v.Value); err == nil && n > 100 {
							context.ReportError(graphql.NewLocatedError("limit too large", []ast.Node{arg}))
						}
						return visitor.ActionNoChange, nil
					},
				},
			},
		},
	}
}

var limitRule = []graphql.ValidationRuleFn{maxLimit}

// Normalization would turn the literals into variables, so requests that
// come with rules are cached as they are, and the rules see the literals.
func TestDoValidationRulesSeeLiterals(t *testing.T) {
	schema := validationRulesSchema(t)
	for _, normalize := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: normalize})
		for i, test := range []struct {
			limit    int
			rejected bool
		}{{1000, true}, {10, false}, {1000, true}, {10, false}} {
			r := graphql.Do(graphql.Params{
				Schema:          schema,
				RequestString:   fmt.Sprintf(`{ people(limit: %d) { name } }`, test.limit),
				PlanCache:       cache,
				ValidationRules: limitRule,
			})
			rejected := len(r.Errors) == 1 && r.Errors[0].Message == "limit too large"
			if rejected != test.rejected || (!rejected && len(r.Errors) != 0) {
				t.Errorf("normalize %v, request %d (limit %d): %v", normalize, i, test.limit, r.Errors)
			}
		}
	}
}

// An entry stored by PlanCache.Get, validated with the specified rules only,
// does not answer a call with rules.
func TestDoValidationRulesAfterGet(t *testing.T) {
	schema := validationRulesSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	if pr := cache.Get(&schema, deepQuery, ""); len(pr.Errors) != 0 {
		t.Fatalf("Get: %v", pr.Errors)
	}
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: deepQuery, PlanCache: cache, ValidationRules: depthTwo})
	if len(r.Errors) != 1 || r.Data != nil {
		t.Fatalf("the entry stored by Get was reused with rules: %+v", r)
	}
}

// extensionResult is a hookExtension that adds a result.
type extensionResult struct{ hookExtension }

func (e *extensionResult) HasResult() bool                       { return true }
func (e *extensionResult) GetResult(context.Context) interface{} { return "added" }

// A rule that changes the schema it validates against changes the one the
// request runs with, with a plan cache or without.
func TestDo_ValidationRuleChangesTheSchema(t *testing.T) {
	for name, cache := range map[string]*graphql.PlanCache{
		"no cache": nil,
		"cache":    graphql.NewPlanCache(graphql.PlanCacheOptions{}),
	} {
		schema := mustSchema(t, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}}),
		})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`, PlanCache: cache, ValidationRules: []graphql.ValidationRuleFn{
			func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
				ctx.Schema().AddExtensions(&extensionResult{hookExtension{where: map[string]bool{}}})
				return &graphql.ValidationRuleInstance{}
			},
		}})
		if got := result.Extensions["hooks"]; got != "added" {
			t.Errorf("%s: extension result = %v, want added", name, got)
		}
	}
}

// finishHook is a keptParams that calls finish when validation finishes.
type finishHook struct {
	keptParams
	finish func()
}

func (e *finishHook) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}

func (e *finishHook) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) { e.finish() }
}

// With an extension that keeps the parameters, a rule receives their schema,
// not a copy: what changes one of them changes the other.
func TestDo_ValidationRuleSharesTheSchemaWithExtensions(t *testing.T) {
	added := &extensionResult{hookExtension{where: map[string]bool{}}}
	for _, tt := range []struct {
		name         string
		cached       bool
		rule, finish func(kept, given *graphql.Schema)
	}{
		{name: "rule changes the kept parameters", rule: func(kept, _ *graphql.Schema) { kept.AddExtensions(added) }},
		{name: "rule changes the kept parameters, cached", cached: true, rule: func(kept, _ *graphql.Schema) { kept.AddExtensions(added) }},
		{name: "finish hook changes the schema of the rule", finish: func(_, given *graphql.Schema) { given.AddExtensions(added) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var given *graphql.Schema
			ext := &finishHook{keptParams: keptParams{hookExtension: hookExtension{where: map[string]bool{}}}}
			ext.finish = func() {
				if tt.finish != nil {
					tt.finish(&ext.params.Schema, given)
				}
			}
			params := graphql.Params{
				Schema: mustSchema(t, graphql.SchemaConfig{
					Extensions: []graphql.Extension{ext},
					Query:      graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}}),
				}),
				RequestString: `{ a }`,
				ValidationRules: []graphql.ValidationRuleFn{func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
					given = ctx.Schema()
					if tt.rule != nil {
						tt.rule(&ext.params.Schema, given)
					}
					return &graphql.ValidationRuleInstance{}
				}},
			}
			if tt.cached {
				params.PlanCache = graphql.NewPlanCache(graphql.PlanCacheOptions{})
			}
			result := graphql.Do(params)
			if got := result.Extensions["hooks"]; got != "added" || len(result.Errors) > 0 {
				t.Errorf("extension result = %v, want added; errors %v", got, result.Errors)
			}
		})
	}
}

// Requests are limited to two nested lists of introspection without any
// configuration, with a plan cache too, and tools read the schema as before.
func TestDo_LimitsIntrospectionDepth(t *testing.T) {
	const deep = `{ __schema { types { fields { type { fields { type { fields { name } } } } } } } }`
	for _, cache := range []*graphql.PlanCache{nil, graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})} {
		for range 2 {
			result := graphql.Do(graphql.Params{Schema: *testutil.TestSchema, RequestString: deep, PlanCache: cache})
			if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != "Maximum introspection depth exceeded" {
				t.Errorf("deep query: got %v, %v", result.Data, result.Errors)
			}
			result = graphql.Do(graphql.Params{Schema: *testutil.TestSchema, RequestString: testutil.IntrospectionQuery, PlanCache: cache})
			if result.Data == nil || len(result.Errors) != 0 {
				t.Errorf("introspection query: got %v", result.Errors)
			}
		}
	}
}

// An application may build a document itself and validate it with
// SpecifiedRules, more than once and between requests that use rules of its
// own.
func TestValidateDocument_DocumentBuiltByTheApplication(t *testing.T) {
	schema := validationRulesSchema(t)
	doc := ast.NewDocument(&ast.Document{Definitions: []ast.Node{
		ast.NewOperationDefinition(&ast.OperationDefinition{
			Operation: ast.OperationTypeQuery,
			SelectionSet: ast.NewSelectionSet(&ast.SelectionSet{Selections: []ast.Selection{
				ast.NewField(&ast.Field{Name: ast.NewName(&ast.Name{Value: "unknown"})}),
				ast.NewFragmentSpread(&ast.FragmentSpread{Name: ast.NewName(&ast.Name{Value: "Missing"})}),
			}}),
		}),
	}})
	for i := range 3 {
		result := graphql.ValidateDocument(&schema, doc, graphql.SpecifiedRules)
		if len(result.Errors) != 2 || result.Errors[0].Message != `Cannot query field "unknown" on type "Query".` ||
			result.Errors[1].Message != `Unknown fragment "Missing".` {
			t.Errorf("validation %d: errors = %v, want the ones of the field and the fragment, in this order", i, result.Errors)
		}
		if i == 1 {
			deep := graphql.Do(graphql.Params{
				Schema: schema, RequestString: `{ __schema { queryType { name } } }`,
				ValidationRules: []graphql.ValidationRuleFn{graphql.MaxDepthRule(1)},
			})
			if len(deep.Errors) != 1 {
				t.Errorf("errors with MaxDepthRule = %v, want the one of the depth", deep.Errors)
			}
			if some := graphql.ValidateDocument(&schema, doc, graphql.SpecifiedRules[:3]); !some.IsValid {
				t.Errorf("errors of the first three rules = %v, want none", some.Errors)
			}
		}
	}
}
