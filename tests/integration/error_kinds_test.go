package integration_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

var errKindResolver = errors.New("returned")

// sharedLocated is an error that an application may return in many requests.
var sharedLocated = gqlerrors.NewError("shared", nil, "", nil, nil, nil)

// kindsSchema has a field for each way in which a field may fail.
func kindsSchema(t *testing.T, config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	broken := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Broken",
		Serialize:    func(interface{}) interface{} { panic("serialize") },
		ParseValue:   func(interface{}) interface{} { panic("parse value") },
		ParseLiteral: func(v ast.Value) interface{} { return v.GetValue() },
	})
	named := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Named",
		Fields:      graphql.Fields{"name": {Type: graphql.String}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	typed := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Typed",
		Fields:     graphql.Fields{"name": {Type: graphql.String}},
		Interfaces: []*graphql.Interface{named},
		IsTypeOf:   func(graphql.IsTypeOfParams) bool { return false },
	})
	other := graphql.NewObject(graphql.ObjectConfig{Name: "Other", Fields: graphql.Fields{"name": {Type: graphql.String}}})
	impossible := graphql.NewUnion(graphql.UnionConfig{
		Name:        "Impossible",
		Types:       []*graphql.Object{typed},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return other },
	})
	value := func(v interface{}) graphql.FieldResolveFn {
		return func(graphql.ResolveParams) (interface{}, error) { return v, nil }
	}
	fail := func(err error) graphql.FieldResolveFn {
		return func(graphql.ResolveParams) (interface{}, error) { return nil, err }
	}
	loader := graphql.NewLoader(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		if keys[0] == "count" {
			return nil
		}
		if keys[0] == "panic" {
			panic("fetch")
		}
		return []graphql.LoaderResult[string]{{Err: errKindResolver}}
	})
	load := func(key string) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) { return loader.Load(p, key) }
	}
	batch := func(results func(n int) []graphql.BatchResult) func([]graphql.ResolveParams) []graphql.BatchResult {
		return func(calls []graphql.ResolveParams) []graphql.BatchResult { return results(len(calls)) }
	}
	fields := graphql.Fields{
		"ok":         {Type: graphql.String, Resolve: value("ok")},
		"returned":   {Type: graphql.String, Resolve: fail(errKindResolver)},
		"nonNull":    {Type: graphql.NewNonNull(graphql.String), Resolve: fail(errKindResolver)},
		"shared":     {Type: graphql.String, Resolve: fail(sharedLocated)},
		"panics":     {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { panic("resolver") }},
		"panicsErr":  {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { panic(errKindResolver) }},
		"null":       {Type: graphql.NewNonNull(graphql.String), Resolve: value(nil)},
		"notList":    {Type: graphql.NewList(graphql.String), Resolve: value(1)},
		"items":      {Type: graphql.NewList(graphql.NewNonNull(graphql.String)), Resolve: value([]interface{}{"a", nil})},
		"serialize":  {Type: broken, Resolve: value(1)},
		"int64":      {Type: graphql.Int64, Resolve: value("x")},
		"json":       {Type: graphql.JSONObject, Resolve: value(1)},
		"abstract":   {Type: named, Resolve: value(1)},
		"impossible": {Type: impossible, Resolve: value(1)},
		"typed":      {Type: typed, Resolve: value(1)},
		"func": {Type: graphql.String, Resolve: value(func() (interface{}, error) {
			return nil, errKindResolver
		})},
		"funcPanics":    {Type: graphql.String, Resolve: value(func() (interface{}, error) { panic("func") })},
		"funcNull":      {Type: graphql.NewNonNull(graphql.String), Resolve: value(func() (interface{}, error) { return nil, nil })},
		"funcSignature": {Type: graphql.String, Resolve: value(func() string { return "" })},
		"loaded":        {Type: graphql.String, Resolve: load("a")},
		"loadedPanics":  {Type: graphql.String, Resolve: load("panic")},
		"loadedCount":   {Type: graphql.String, Resolve: load("count")},
		"batched": {Type: graphql.String, BatchResolve: batch(func(int) []graphql.BatchResult {
			return []graphql.BatchResult{{Err: errKindResolver}}
		})},
		"batchPanics": {Type: graphql.String, BatchResolve: batch(func(int) []graphql.BatchResult { panic("batch") })},
		"batchCount":  {Type: graphql.String, BatchResolve: batch(func(int) []graphql.BatchResult { return nil })},
		"exits": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			runtime.Goexit()
			return nil, nil
		}},
		"takes": {
			Type:    graphql.String,
			Args:    graphql.FieldConfigArgument{"i": {Type: graphql.Int64}, "b": {Type: broken}, "n": {Type: graphql.NewNonNull(graphql.Int), DefaultValue: 1}},
			Resolve: value("ok"),
		},
	}
	fields["nested"] = &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		inner := graphql.Do(graphql.Params{Schema: p.Info.Schema, RequestString: `{ missing }`})
		return nil, inner.Errors[0]
	}}
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Every error of a result says where it comes from, whichever way the request
// runs, with the resolvers on the caller's goroutine or in their own.
func TestErrorKinds(t *testing.T) {
	cases := []struct {
		query     string
		variables map[string]interface{}
		operation string
		want      gqlerrors.Kind
	}{
		{query: `{`, want: gqlerrors.KindSyntax},
		{query: `{ missing }`, want: gqlerrors.KindValidation},
		{query: `query A { ok }`, operation: "B", want: gqlerrors.KindOperation},
		{query: `query A { ok } query B { ok }`, want: gqlerrors.KindOperation},
		{query: `mutation { ok }`, want: gqlerrors.KindOperation},
		{query: `query($i: Int64) { takes(i: $i) }`, variables: map[string]interface{}{"i": "x"}, want: gqlerrors.KindVariables},
		{query: `query($i: Int64!) { takes(i: $i) }`, want: gqlerrors.KindVariables},
		{query: `query($i: Int64) { takes(i: $i) }`, variables: map[string]interface{}{"i": float64(1 << 60)}, want: gqlerrors.KindVariables},
		{query: `query($b: Broken) { takes(b: $b) }`, variables: map[string]interface{}{"b": 1}, want: gqlerrors.KindPanic},
		{query: `{ returned }`, want: gqlerrors.KindResolver},
		{query: `{ nonNull }`, want: gqlerrors.KindResolver},
		{query: `{ shared }`, want: gqlerrors.KindResolver},
		{query: `{ nested }`, want: gqlerrors.KindResolver},
		{query: `{ func }`, want: gqlerrors.KindResolver},
		{query: `{ loaded }`, want: gqlerrors.KindResolver},
		{query: `{ batched }`, want: gqlerrors.KindResolver},
		{query: `{ panics }`, want: gqlerrors.KindPanic},
		{query: `{ panicsErr }`, want: gqlerrors.KindPanic},
		{query: `{ serialize }`, want: gqlerrors.KindPanic},
		{query: `{ funcPanics }`, want: gqlerrors.KindPanic},
		{query: `{ loadedPanics }`, want: gqlerrors.KindPanic},
		{query: `{ batchPanics }`, want: gqlerrors.KindPanic},
		{query: `{ null }`, want: gqlerrors.KindExecution},
		{query: `{ funcNull }`, want: gqlerrors.KindExecution},
		{query: `{ funcSignature }`, want: gqlerrors.KindExecution},
		{query: `{ notList }`, want: gqlerrors.KindExecution},
		{query: `{ items }`, want: gqlerrors.KindExecution},
		{query: `{ int64 }`, want: gqlerrors.KindExecution},
		{query: `{ json }`, want: gqlerrors.KindExecution},
		{query: `{ abstract { name } }`, want: gqlerrors.KindExecution},
		{query: `{ impossible { ... on Typed { name } } }`, want: gqlerrors.KindExecution},
		{query: `{ typed { name } }`, want: gqlerrors.KindExecution},
		{query: `{ loadedCount }`, want: gqlerrors.KindExecution},
		{query: `{ batchCount }`, want: gqlerrors.KindExecution},
	}
	schemas := map[string]graphql.Schema{
		"serial":     kindsSchema(t, graphql.SchemaConfig{}),
		"concurrent": kindsSchema(t, graphql.SchemaConfig{Concurrency: graphql.ConcurrencyConfig{Resolvers: true}}),
	}
	for name, schema := range schemas {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		normalized := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
		for _, c := range cases {
			params := graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables, OperationName: c.operation}
			cached, alike := params, params
			cached.PlanCache, alike.PlanCache = cache, normalized
			results := map[string]*graphql.Result{
				"Do":               graphql.Do(params),
				"cache miss":       graphql.Do(cached),
				"cache hit":        graphql.Do(cached),
				"normalized miss":  graphql.Do(alike),
				"normalized hit":   graphql.Do(alike),
				"plan cache's Get": planned(&schema, graphql.NewPlanCache(graphql.PlanCacheOptions{}), params),
				"normalized Get":   planned(&schema, graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true}), params),
			}
			if document, err := parser.Parse(parser.ParseParams{Source: c.query}); err == nil && c.want != gqlerrors.KindValidation {
				results["Execute"] = graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: c.variables, OperationName: c.operation})
			}
			for way, result := range results {
				if len(result.Errors) != 1 {
					t.Errorf("%s, %s, %s: errors %v, want one", name, way, c.query, result.Errors)
					continue
				}
				if got := result.Errors[0].Kind(); got != c.want {
					t.Errorf("%s, %s, %s: kind %d of %q, want %d", name, way, c.query, got, result.Errors[0].Message, c.want)
				}
				if rule := result.Errors[0].Rule(); (rule != "") != (c.want == gqlerrors.KindValidation) {
					t.Errorf("%s, %s, %s: rule %q", name, way, c.query, rule)
				}
			}
		}
	}
	if again := gqlerrors.FormatError(sharedLocated); again.Kind() != gqlerrors.KindUnknown {
		t.Errorf("the error that a resolver returned has kind %d, want it left as it was", again.Kind())
	}
}

func planned(schema *graphql.Schema, cache *graphql.PlanCache, p graphql.Params) *graphql.Result {
	pr := cache.Get(schema, p.RequestString, p.OperationName)
	if len(pr.Errors) != 0 {
		return &graphql.Result{Errors: pr.Errors}
	}
	return graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: *schema, Args: p.VariableValues})
}

// The errors that end a request at its caller, or that no document causes.
func TestErrorKinds_OutsideAField(t *testing.T) {
	schema := kindsSchema(t, graphql.SchemaConfig{})
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	running, stop := context.WithCancel(context.Background())
	defer stop()
	for name, c := range map[string]struct {
		result *graphql.Result
		want   gqlerrors.Kind
	}{
		"context ended":      {graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ok }`, Context: ended}), gqlerrors.KindContext},
		"waiting, ended":     {graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ok }`, Context: ended, WaitForResolvers: true}), gqlerrors.KindContext},
		"goroutine exited":   {graphql.Do(graphql.Params{Schema: schema, RequestString: `{ exits }`, Context: running}), gqlerrors.KindExecution},
		"no plan":            {graphql.ExecutePlan(nil, graphql.ExecuteParams{Schema: schema}), gqlerrors.KindOperation},
		"no schema":          {&graphql.Result{Errors: graphql.ValidateDocument(nil, &ast.Document{}, nil).Errors}, gqlerrors.KindValidation},
		"no document":        {&graphql.Result{Errors: graphql.ValidateDocument(&schema, nil, nil).Errors}, gqlerrors.KindValidation},
		"no type definition": {&graphql.Result{Errors: graphql.ValidateSDL(nil, nil, nil).Errors}, gqlerrors.KindValidation},
	} {
		if len(c.result.Errors) != 1 || c.result.Errors[0].Kind() != c.want {
			t.Errorf("%s: %v, want one error of kind %d", name, c.result.Errors, c.want)
		}
	}
}

// quietContext ends without closing a Done channel, so that the errors of the
// fields that find it ended are in the result.
type quietContext struct {
	context.Context
	err error
}

func (c *quietContext) Err() error { return c.err }

// A field that is not started because the caller's context ended.
func TestErrorKinds_ContextEndsDuringExecution(t *testing.T) {
	ctx := &quietContext{Context: context.Background()}
	end := func(graphql.ResolveParams) (interface{}, error) {
		ctx.err = context.Canceled
		return "ok", nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"ends":  {Type: graphql.String, Resolve: end},
		"after": {Type: graphql.String, Resolve: end},
		"batch": {Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			return make([]graphql.BatchResult, len(calls))
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`{ ends after }`, `{ batch ends }`} {
		ctx.err = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx})
		if len(result.Errors) != 1 || result.Errors[0].Kind() != gqlerrors.KindContext || len(result.Errors[0].Path) != 1 {
			t.Errorf("%s: %v, want one field error of kind %d", query, result.Errors, gqlerrors.KindContext)
		}
	}
}

func TestErrorKinds_Subscribe(t *testing.T) {
	event := func(subscribe graphql.FieldResolveFn, resolve graphql.FieldResolveFn) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Subscribe: subscribe, Resolve: resolve, Args: graphql.FieldConfigArgument{"i": {Type: graphql.Int64}}}
	}
	schema := kindsSchema(t, graphql.SchemaConfig{Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
		"returned":    event(func(graphql.ResolveParams) (interface{}, error) { return nil, errKindResolver }, nil),
		"panics":      event(func(graphql.ResolveParams) (interface{}, error) { panic("subscribe") }, nil),
		"nothing":     event(func(graphql.ResolveParams) (interface{}, error) { return nil, nil }, nil),
		"unsupported": event(nil, nil),
		"eventFails": event(func(graphql.ResolveParams) (interface{}, error) {
			events := make(chan interface{}, 1)
			events <- 1
			close(events)
			return events, nil
		}, func(graphql.ResolveParams) (interface{}, error) { return nil, errKindResolver }),
	}})})
	subscribe := func(query, operation string, variables map[string]interface{}) *graphql.Result {
		return <-graphql.Subscribe(graphql.Params{Schema: schema, RequestString: query, OperationName: operation, VariableValues: variables})
	}
	for _, c := range []struct {
		query     string
		operation string
		variables map[string]interface{}
		want      gqlerrors.Kind
	}{
		{query: `subscription {`, want: gqlerrors.KindSyntax},
		{query: `subscription { missing }`, want: gqlerrors.KindValidation},
		{query: `subscription A { returned }`, operation: "B", want: gqlerrors.KindOperation},
		{query: `mutation { ok }`, want: gqlerrors.KindOperation},
		{query: `subscription { unsupported }`, want: gqlerrors.KindOperation},
		{query: `subscription($i: Int64) { returned(i: $i) }`, variables: map[string]interface{}{"i": "x"}, want: gqlerrors.KindVariables},
		{query: `subscription($i: Int64) { returned(i: $i) }`, variables: map[string]interface{}{"i": float64(1 << 60)}, want: gqlerrors.KindVariables},
		{query: `subscription { returned }`, want: gqlerrors.KindResolver},
		{query: `subscription { eventFails }`, want: gqlerrors.KindResolver},
		{query: `subscription { panics }`, want: gqlerrors.KindPanic},
		{query: `subscription { nothing }`, want: gqlerrors.KindExecution},
	} {
		result := subscribe(c.query, c.operation, c.variables)
		if len(result.Errors) != 1 || result.Errors[0].Kind() != c.want {
			t.Errorf("%s: %v, want one error of kind %d", c.query, result.Errors, c.want)
		}
	}
	for _, source := range []string{`subscription { a: nothing b: nothing }`, `subscription { missing }`} {
		document, err := parser.Parse(parser.ParseParams{Source: source})
		if err != nil {
			t.Fatal(err)
		}
		result := <-graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: document})
		if len(result.Errors) != 1 || result.Errors[0].Kind() != gqlerrors.KindOperation {
			t.Errorf("%s: %v, want one error of kind %d", source, result.Errors, gqlerrors.KindOperation)
		}
	}
}

// An operation nested too deep through its fragments is refused before it runs.
func TestErrorKinds_TooDeep(t *testing.T) {
	name := &graphql.Field{Type: graphql.String, Subscribe: func(graphql.ResolveParams) (interface{}, error) { return nil, nil }}
	schema := kindsSchema(t, graphql.SchemaConfig{Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"ok": name}})})
	document := func(operation, typ string) *ast.Document {
		var b strings.Builder
		b.WriteString(operation + " { ...F0 }")
		for i := range parser.DefaultMaxDepth + 1 {
			fmt.Fprintf(&b, " fragment F%d on %s { ...F%d }", i, typ, i+1)
		}
		fmt.Fprintf(&b, " fragment F%d on %s { ok }", parser.DefaultMaxDepth+1, typ)
		doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	for name, result := range map[string]*graphql.Result{
		"query":        graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document("query", "Query")}),
		"subscription": <-graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: document("subscription", "Subscription")}),
	} {
		if len(result.Errors) != 1 || result.Errors[0].Kind() != gqlerrors.KindOperation {
			t.Errorf("%s: %v, want one error of kind %d", name, result.Errors, gqlerrors.KindOperation)
		}
	}
}

// The errors of extension hooks have no kind.
func TestErrorKinds_ExtensionHook(t *testing.T) {
	schema := kindsSchema(t, graphql.SchemaConfig{Extensions: []graphql.Extension{failingExtension{}}})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ok }`})
	if len(result.Errors) != 1 || result.Errors[0].Kind() != gqlerrors.KindUnknown {
		t.Errorf("%v, want one error without a kind", result.Errors)
	}
}

type failingExtension struct{ graphql.Extension }

func (failingExtension) Name() string { return "failing" }

func (failingExtension) Init(context.Context, *graphql.Params) context.Context { panic("init") }

// Each of the specified rules gives its name to the errors it reports.
func TestErrorRules(t *testing.T) {
	object := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"name": {Type: graphql.String}}})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.Int}}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"item": {Type: object},
			"f":    {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int}, "in": {Type: input}}},
			"need": {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": {Type: graphql.NewNonNull(graphql.Int)}}},
		}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"e": {Type: graphql.String}}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	documents := map[string]string{
		"ArgumentsOfCorrectTypeRule":       `{ f(a: "x") }`,
		"DefaultValuesOfCorrectTypeRule":   `query($a: Int = "x") { f(a: $a) }`,
		"ExecutableDefinitionsRule":        `{ f } type T { a: Int }`,
		"FieldsOnCorrectTypeRule":          `{ missing }`,
		"FragmentsOnCompositeTypesRule":    `{ ... on Int { f } }`,
		"KnownArgumentNamesRule":           `{ f(b: 1) }`,
		"KnownDirectivesRule":              `{ f @missing }`,
		"KnownFragmentNamesRule":           `{ ...F }`,
		"KnownTypeNamesRule":               `{ ... on Missing { f } }`,
		"LoneAnonymousOperationRule":       `{ f } query A { f }`,
		"NoFragmentCyclesRule":             `{ ...F } fragment F on Query { ...F }`,
		"NoUndefinedVariablesRule":         `{ f(a: $a) }`,
		"NoUnusedFragmentsRule":            `{ f } fragment F on Query { f }`,
		"NoUnusedVariablesRule":            `query($a: Int) { f }`,
		"OverlappingFieldsCanBeMergedRule": `{ f(a: 1) f(a: 2) }`,
		"PossibleFragmentSpreadsRule":      `{ item { ... on Query { f } } }`,
		"ProvidedNonNullArgumentsRule":     `{ need }`,
		"ScalarLeafsRule":                  `{ item }`,
		"SingleFieldSubscriptionsRule":     `subscription { a: e b: e }`,
		"UniqueArgumentNamesRule":          `{ f(a: 1, a: 1) }`,
		"UniqueDirectivesPerLocationRule":  `{ f @skip(if: true) @skip(if: true) }`,
		"UniqueFragmentNamesRule":          `{ ...F } fragment F on Query { f } fragment F on Query { f }`,
		"UniqueInputFieldNamesRule":        `{ f(in: {a: 1, a: 1}) }`,
		"UniqueOperationNamesRule":         `query A { f } query A { f }`,
		"UniqueVariableNamesRule":          `query($a: Int, $a: Int) { f(a: $a) }`,
		"VariablesAreInputTypesRule":       `query($a: Item) { f(a: $a) }`,
		"VariablesInAllowedPositionRule":   `query($a: String) { f(a: $a) }`,
		"MaxIntrospectionDepthRule":        `{ __schema { types { fields { type { fields { type { fields { name } } } } } } } }`,
	}
	rules := map[string]graphql.ValidationRuleFn{}
	for _, rule := range graphql.SpecifiedRules {
		name := runtime.FuncForPC(reflect.ValueOf(rule).Pointer()).Name()
		rules[name[strings.LastIndex(name, ".")+1:]] = rule
	}
	if len(rules) != len(documents) {
		t.Errorf("%d documents for %d rules", len(documents), len(rules))
	}
	rules["MaxDepthRule"], documents["MaxDepthRule"] = graphql.MaxDepthRule(1), `{ item { name } }`
	rules["MaxAliasesRule"], documents["MaxAliasesRule"] = graphql.MaxAliasesRule(1), `{ a: f b: f }`
	rules["NoSchemaIntrospectionRule"], documents["NoSchemaIntrospectionRule"] = graphql.NoSchemaIntrospectionRule, `{ __schema { __typename } }`
	for name, rule := range rules {
		document, err := parser.Parse(parser.ParseParams{Source: documents[name]})
		if err != nil {
			t.Fatal(err)
		}
		errs := graphql.ValidateDocument(&schema, document, []graphql.ValidationRuleFn{rule}).Errors
		if len(errs) == 0 {
			t.Errorf("%s reports no error for %s", name, documents[name])
		}
		for _, e := range errs {
			if e.Rule() != name || e.Kind() != gqlerrors.KindValidation {
				t.Errorf("%s: rule %q and kind %d of %q", name, e.Rule(), e.Kind(), e.Message)
			}
		}
	}
}

// A directive where a document built by hand puts it, outside every location.
func TestErrorRules_DirectiveWithoutALocation(t *testing.T) {
	schema := kindsSchema(t, graphql.SchemaConfig{})
	document, err := parser.Parse(parser.ParseParams{Source: `query @skip(if: true) { ok }`})
	if err != nil {
		t.Fatal(err)
	}
	document.Definitions[0].(*ast.OperationDefinition).Operation = "other"
	errs := graphql.ValidateDocument(&schema, document, []graphql.ValidationRuleFn{graphql.KnownDirectivesRule}).Errors
	if len(errs) != 1 || errs[0].Rule() != "KnownDirectivesRule" {
		t.Errorf("got %v, want one error of KnownDirectivesRule", errs)
	}
}

// A rule of the application declares its name. The errors of the rules around
// it keep theirs, and a rule without a name reports errors without one.
func TestErrorRules_Custom(t *testing.T) {
	schema := kindsSchema(t, graphql.SchemaConfig{})
	noField := func(name, field string, atOnce, share bool) graphql.ValidationRuleFn {
		return func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
			if atOnce {
				ctx.ReportError(fmt.Errorf("%s at once", field))
				return &graphql.ValidationRuleInstance{Name: name}
			}
			return &graphql.ValidationRuleInstance{Name: name, VisitorOpts: &visitor.VisitorOptions{
				ShareAncestors: share,
				KindFuncMap: map[string]visitor.NamedVisitFuncs{kinds.Field: {Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					if node := p.Node.(*ast.Field); node.Name.Value == field && len(p.Ancestors) > 0 {
						ctx.ReportError(fmt.Errorf("no %s", field))
					}
					return visitor.ActionNoChange, nil
				}}},
			}}
		}
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ok null returned missing }`, ValidationRules: []graphql.ValidationRuleFn{
		noField("NoOk", "ok", false, false),
		noField("NoNull", "null", false, true),
		noField("", "returned", false, false),
		noField("AtOnce", "document", true, false),
	}})
	got := map[string]string{}
	for _, e := range result.Errors {
		got[e.Message] = e.Rule()
		if e.Kind() != gqlerrors.KindValidation {
			t.Errorf("%q has kind %d", e.Message, e.Kind())
		}
	}
	want := map[string]string{
		"no ok": "NoOk", "no null": "NoNull", "no returned": "", "document at once": "AtOnce",
		`Cannot query field "missing" on type "Query".`: "FieldsOnCorrectTypeRule",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rules %v, want %v", got, want)
	}
}

// The error that ends validation is of no rule, also when a rule with a name
// causes it while it is created.
func TestErrorRules_TooManyErrors(t *testing.T) {
	schema := kindsSchema(t, graphql.SchemaConfig{})
	atOnce := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		// The limit of another validation, which this one did not reach.
		ctx.ReportError(fmt.Errorf("first: %w", graphql.ErrMaxErrors))
		ctx.ReportError(errors.New("second"))
		return &graphql.ValidationRuleInstance{Name: "AtOnce"}
	}
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: `{ ok }`,
		ValidationRules:   []graphql.ValidationRuleFn{atOnce},
		ValidationOptions: graphql.ValidationOptions{MaxErrors: 1},
	})
	if len(result.Errors) != 2 || result.Errors[0].Rule() != "AtOnce" || result.Errors[1].Rule() != "" || !errors.Is(result.Errors[1], graphql.ErrMaxErrors) {
		t.Errorf("got %v, want the error of the rule and then the limit, of no rule", result.Errors)
	}
}

// The rules for SDL that the package exports have a name, and the others none.
func TestErrorRules_SDL(t *testing.T) {
	schema := kindsSchema(t, graphql.SchemaConfig{})
	for _, c := range []struct {
		schema *graphql.Schema
		source string
		want   string
	}{
		{nil, `directive @a on FIELD directive @a on FIELD`, "UniqueDirectiveNamesRule"},
		{&schema, `directive @skip on FIELD`, "UniqueDirectiveNamesRule"},
		{nil, `type T { a: Missing }`, ""},
	} {
		document, err := parser.ParseSDL(parser.ParseParams{Source: c.source})
		if err != nil {
			t.Fatal(err)
		}
		errs := graphql.ValidateSDL(c.schema, document, nil).Errors
		if len(errs) != 1 || errs[0].Kind() != gqlerrors.KindValidation || errs[0].Rule() != c.want {
			t.Errorf("%s: %v, want one validation error of the rule %q", c.source, errs, c.want)
		}
	}
}
