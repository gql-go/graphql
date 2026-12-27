package integration_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// panicLog is a PanicHandler that keeps what it is told.
type panicLog struct {
	mu     sync.Mutex
	panics []graphql.PanicInfo
	ctxs   []context.Context
}

func (l *panicLog) handle(ctx context.Context, p graphql.PanicInfo) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ctx == nil {
		p.Value = "no context"
	}
	l.panics = append(l.panics, p)
	l.ctxs = append(l.ctxs, ctx)
}

// take returns the panics logged and forgets them.
func (l *panicLog) take() []graphql.PanicInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	panics := l.panics
	l.panics, l.ctxs = nil, nil
	return panics
}

// The functions that panic have names of their own, to be found in the stack.

func panickingResolver(graphql.ResolveParams) (interface{}, error) { panic("resolver") }

func panickingFunc() (interface{}, error) { panic("func") }

// It also clears its calls, which are its own to change.
func panickingBatch(calls []graphql.ResolveParams) []graphql.BatchResult {
	clear(calls)
	panic("batch")
}

// raiseAgain has the name of a function of the library.
func raiseAgain() { panic("same name") }

func panickingFetch(context.Context, []string) []graphql.LoaderResult[string] { panic("fetch") }

func panickingSerialize(interface{}) interface{} { panic("serialize") }

func panickingParse(interface{}) interface{} { panic("parse value") }

func panickingLiteral(v ast.Value) interface{} { panic("parse literal") }

func panickingTypeOf(graphql.IsTypeOfParams) bool { panic("is type of") }

func panickingResolveType(graphql.ResolveTypeParams) *graphql.Object { panic("resolve type") }

func panickingMiddleware(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
	switch field.Name {
	case "noContext":
		return func(p graphql.ResolveParams) (interface{}, error) {
			p.Context = nil
			return next(p)
		}, nil
	case "middleware":
	default:
		return next, nil
	}
	return func(graphql.ResolveParams) (interface{}, error) { panic("middleware") }, nil
}

func panicSchema(t *testing.T, config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	value := func(v interface{}) graphql.FieldResolveFn {
		return func(graphql.ResolveParams) (interface{}, error) { return v, nil }
	}
	scalar := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Broken", Serialize: panickingSerialize, ParseValue: panickingParse, ParseLiteral: panickingLiteral,
	})
	typed := graphql.NewObject(graphql.ObjectConfig{
		Name: "Typed", Fields: graphql.Fields{"name": {Type: graphql.String}}, IsTypeOf: panickingTypeOf,
	})
	union := graphql.NewUnion(graphql.UnionConfig{Name: "Union", Types: []*graphql.Object{typed}, ResolveType: panickingResolveType})
	loader := graphql.NewLoader(panickingFetch)
	small := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		if keys[0] == "b" {
			panic("fetch of b")
		}
		return []graphql.LoaderResult[string]{{Value: keys[0]}}
	}, graphql.LoaderConfig{MaxBatch: 1})
	thunk := func(p graphql.ResolveParams) (interface{}, error) {
		get := loader.Thunk(p, "a")
		return func() (interface{}, error) { return get() }, nil
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"batched": {Type: graphql.String, BatchResolve: panickingBatch},
		"loaded":  {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return loader.Load(p, "a") }},
		"thunk":   {Type: graphql.String, Resolve: thunk},
		"nonNull": {Type: graphql.NewNonNull(graphql.String), Resolve: panickingResolver},
	}})
	args := graphql.FieldConfigArgument{"b": {Type: scalar}}
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"ok":         {Type: graphql.String, Resolve: value("ok")},
		"resolver":   {Type: graphql.String, Resolve: panickingResolver},
		"nonNull":    {Type: graphql.NewNonNull(graphql.String), Resolve: panickingResolver},
		"nil":        {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return *(p.Source.(*string)), nil }},
		"func":       {Type: graphql.String, Resolve: value(panickingFunc)},
		"middleware": {Type: graphql.String, Resolve: value("ok")},
		"serialize":  {Type: scalar, Resolve: value(1)},
		"typed":      {Type: typed, Resolve: value(1)},
		"union":      {Type: union, Resolve: value(1)},
		"takes":      {Type: graphql.String, Args: args, Resolve: value("ok")},
		"items":      {Type: graphql.NewList(item), Resolve: value([]int{1, 2})},
		"small": {Type: graphql.String, Args: graphql.FieldConfigArgument{"key": {Type: graphql.String}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return small.Load(p, p.Args["key"].(string))
		}},
		"noContext": {Type: graphql.String, BatchResolve: panickingBatch},
		"sameName": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			raiseAgain()
			return nil, nil
		}},
		"recovers": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			get := loader.Thunk(p, "a")
			return func() (_ interface{}, err error) {
				defer func() { err = fmt.Errorf("recovered %v", recover()) }()
				return get()
			}, nil
		}},
		"again": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			get := loader.Thunk(p, "a")
			return func() (interface{}, error) {
				defer func() {
					_ = recover()
					panic("another")
				}()
				return get()
			}, nil
		}},
		"returned": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errors.New("returned") }},
		"null":     {Type: graphql.NewNonNull(graphql.String)},
		"int64":    {Type: graphql.Int64, Resolve: value("x")},
	}})
	config.FieldMiddleware = []graphql.FieldMiddleware{panickingMiddleware}
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Each panic of the application's code reaches the handler once, with its value,
// its stack and the path of its field, and still is the error it was.
func TestPanicHandler(t *testing.T) {
	type report struct {
		value string
		path  []interface{}
		frame string // a function in the stack
	}
	cases := []struct {
		query     string
		variables map[string]interface{}
		want      []report
	}{
		{query: `{ resolver }`, want: []report{{"resolver", []interface{}{"resolver"}, "panickingResolver"}}},
		{query: `{ nonNull }`, want: []report{{"resolver", []interface{}{"nonNull"}, "panickingResolver"}}},
		{query: `{ items { nonNull } }`, want: []report{
			{"resolver", []interface{}{"items", 0, "nonNull"}, "panickingResolver"},
			{"resolver", []interface{}{"items", 1, "nonNull"}, "panickingResolver"},
		}},
		{query: `{ nil }`, want: []report{{"interface conversion", []interface{}{"nil"}, "panicSchema"}}},
		{query: `{ func }`, want: []report{{"func", []interface{}{"func"}, "panickingFunc"}}},
		{query: `{ middleware }`, want: []report{{"middleware", []interface{}{"middleware"}, "panickingMiddleware"}}},
		{query: `{ serialize }`, want: []report{{"serialize", []interface{}{"serialize"}, "panickingSerialize"}}},
		{query: `{ typed { name } }`, want: []report{{"is type of", []interface{}{"typed"}, "panickingTypeOf"}}},
		{query: `{ union { ... on Typed { name } } }`, want: []report{{"resolve type", []interface{}{"union"}, "panickingResolveType"}}},
		{query: `query($b: Broken) { takes(b: $b) }`, variables: map[string]interface{}{"b": 1}, want: []report{{"parse value", nil, "panickingParse"}}},
		{query: `{ items { batched } }`, want: []report{{"batch", []interface{}{"items", 0, "batched"}, "panickingBatch"}}},
		{query: `{ items { loaded } }`, want: []report{{"fetch", []interface{}{"items", 0, "loaded"}, "panickingFetch"}}},
		{query: `{ items { thunk } }`, want: []report{{"fetch", []interface{}{"items", 0, "thunk"}, "panickingFetch"}}},
		{query: `{ a: small(key: "a") b: small(key: "b") }`, want: []report{{"fetch of b", []interface{}{"b"}, "panicSchema"}}},
		{query: `{ noContext }`, want: []report{{"batch", []interface{}{"noContext"}, "panickingBatch"}}},
		{query: `{ sameName }`, want: []report{{"same name", []interface{}{"sameName"}, "raiseAgain"}}},
		{query: `{ recovers }`, want: []report{{"fetch", []interface{}{"recovers"}, "panickingFetch"}}},
		{query: `{ again }`, want: []report{{"fetch", []interface{}{"again"}, "panickingFetch"}, {"another", []interface{}{"again"}, "panicSchema"}}},

		{query: `{ ok }`},
		{query: `{ returned }`},
		{query: `{ null }`},
		{query: `{ int64 }`},
		{query: `{ takes(b: 1) }`},
		{query: `{ missing }`},
	}
	for name, concurrency := range map[string]graphql.ConcurrencyConfig{"serial": {}, "concurrent": {Resolvers: true}} {
		log := &panicLog{}
		schema := panicSchema(t, graphql.SchemaConfig{PanicHandler: log.handle, Concurrency: concurrency})
		silent := panicSchema(t, graphql.SchemaConfig{Concurrency: concurrency})
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		for _, c := range cases {
			params := graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables}
			cached := params
			cached.PlanCache = cache
			for way, p := range map[string]graphql.Params{"alone": params, "cached": cached} {
				result := graphql.Do(p)
				got := log.take()
				if len(got) != len(c.want) {
					t.Errorf("%s, %s, %s: %d panics, want %d: %v", name, way, c.query, len(got), len(c.want), got)
					continue
				}
				// Concurrent resolvers may panic, and load a key, in any order.
				for _, want := range c.want {
					found := false
					for _, p := range got {
						samePath := reflect.DeepEqual(p.Path, want.path)
						if want.value == "fetch" && concurrency.Resolvers && len(want.path) == 3 {
							samePath = samePath || reflect.DeepEqual(p.Path, []interface{}{want.path[0], 1, want.path[2]})
						}
						found = found || strings.Contains(fmt.Sprint(p.Value), want.value) && samePath && strings.Contains(string(p.Stack), want.frame)
					}
					if !found {
						t.Errorf("%s, %s, %s: no report of %q at %v from %s: %v at %v\n%s", name, way, c.query, want.value, want.path, want.frame, got[0].Value, got[0].Path, got[0].Stack)
					}
				}
				p.Schema, p.PlanCache = silent, nil
				if plain := graphql.Do(p); !reflect.DeepEqual(result.Data, plain.Data) || !sameErrors(result.Errors, plain.Errors) {
					t.Errorf("%s, %s, %s: got %v and %v, without the handler %v and %v", name, way, c.query, result.Data, result.Errors, plain.Data, plain.Errors)
				}
			}
		}
	}
}

func sameErrors(a, b []gqlerrors.FormattedError) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Message != b[i].Message || a[i].Kind() != b[i].Kind() || !reflect.DeepEqual(a[i].Path, b[i].Path) {
			return false
		}
	}
	return true
}

// A literal that panics during execution, in a document that was not validated.
func TestPanicHandler_ExecuteUnvalidated(t *testing.T) {
	for name, coercion := range map[string]graphql.CoercionConfig{"legacy": {}, "spec": {Mode: graphql.CoercionSpec}} {
		log := &panicLog{}
		schema := panicSchema(t, graphql.SchemaConfig{Coercion: coercion})
		document, err := parser.Parse(parser.ParseParams{Source: `{ takes(b: 1) a: takes(b: 1) }`})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, PanicHandler: log.handle})
		got := log.take()
		if len(result.Errors) != 2 || len(got) != 2 {
			t.Fatalf("%s: %d errors and %d panics, want 2: %v", name, len(result.Errors), len(got), got)
		}
		for i, path := range []interface{}{"takes", "a"} {
			if got[i].Value != "parse literal" || !reflect.DeepEqual(got[i].Path, []interface{}{path}) || !strings.Contains(string(got[i].Stack), "panickingLiteral") {
				t.Errorf("%s: got %v at %v, want the panic of the literal at %v", name, got[i].Value, got[i].Path, path)
			}
			if result.Errors[i].Kind() != gqlerrors.KindPanic {
				t.Errorf("%s: kind %d", name, result.Errors[i].Kind())
			}
		}
	}
}

// The arguments that the fields of a list share are coerced once, and a panic in
// them is reported once, whichever of their coercions it happens in.
func TestPanicHandler_SharedArguments(t *testing.T) {
	calls, last := 0, 0
	mixed := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Mixed",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} {
			if _, ok := v.(*ast.StringValue); ok {
				if calls++; calls > last {
					panic("parse literal")
				}
			}
			return v.GetValue()
		},
	})
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"f": {
		Type:    graphql.String,
		Args:    graphql.FieldConfigArgument{"list": {Type: graphql.NewList(mixed)}},
		Resolve: func(graphql.ResolveParams) (interface{}, error) { return "ok", nil },
	}}})
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"items": {
		Type:    graphql.NewList(item),
		Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]int, 3), nil },
	}}})
	document, err := parser.Parse(parser.ParseParams{Source: `{ items { f(list: [` + strings.Repeat("1 ", 100) + `"x"]) } }`})
	if err != nil {
		t.Fatal(err)
	}
	// The literal is coerced for the plan, then with each set of rules.
	for name, c := range map[string]struct {
		coercion graphql.CoercionConfig
		calls    int
	}{"legacy": {calls: 2}, "spec": {graphql.CoercionConfig{Mode: graphql.CoercionSpec}, 3}} {
		log := &panicLog{}
		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Coercion: c.coercion, PanicHandler: log.handle})
		if err != nil {
			t.Fatal(err)
		}
		for last = 0; last <= c.calls; last++ {
			calls = 0
			result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
			got := log.take()
			if last == c.calls {
				if len(result.Errors) != 0 || len(got) != 0 {
					t.Errorf("%s: %d errors and %d panics after %d calls, want none", name, len(result.Errors), len(got), calls)
				}
				continue
			}
			if len(got) != 1 || got[0].Value != "parse literal" || !reflect.DeepEqual(got[0].Path, []interface{}{"items", 0, "f"}) {
				t.Errorf("%s, %d calls: %d panics, want one at the first item", name, last, len(got))
			}
			if len(result.Errors) != 3 {
				t.Errorf("%s, %d calls: %d errors, want 3", name, last, len(result.Errors))
			}
		}
	}
}

type panicContextKey struct{}

// The handler of a call replaces that of the schema and gets the context of the
// resolver. One that panics changes nothing.
func TestPanicHandler_OfTheCall(t *testing.T) {
	ofSchema, ofCall := &panicLog{}, &panicLog{}
	schema := panicSchema(t, graphql.SchemaConfig{PanicHandler: ofSchema.handle})
	ctx := context.WithValue(context.Background(), panicContextKey{}, "request")
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ resolver }`, PanicHandler: ofCall.handle, Context: ctx})
	if len(ofCall.ctxs) != 1 || ofCall.ctxs[0].Value(panicContextKey{}) != "request" {
		t.Errorf("the handler of the call got the contexts %v", ofCall.ctxs)
	}
	if n := len(ofSchema.take()); n != 0 {
		t.Errorf("the handler of the schema got %d panics", n)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ok resolver }`, PanicHandler: func(context.Context, graphql.PanicInfo) { panic("handler") }})
	want := map[string]interface{}{"ok": "ok", "resolver": nil}
	if !reflect.DeepEqual(result.Data, want) || len(result.Errors) != 1 || result.Errors[0].Message != "resolver" {
		t.Errorf("got %v and %v, want the panic of the resolver", result.Data, result.Errors)
	}
}

func TestPanicHandler_Subscribe(t *testing.T) {
	events := func(graphql.ResolveParams) (interface{}, error) {
		c := make(chan interface{}, 2)
		c <- 1
		c <- 2
		close(c)
		return c, nil
	}
	broken := graphql.NewScalar(graphql.ScalarConfig{Name: "BrokenInput", Serialize: panickingSerialize, ParseValue: panickingParse, ParseLiteral: panickingLiteral})
	loader := graphql.NewLoader(panickingFetch)
	subscription := graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
		"subscribe": {Type: graphql.String, Subscribe: panickingResolver, Args: graphql.FieldConfigArgument{"b": {Type: broken}}},
		"event":     {Type: graphql.String, Subscribe: events, Resolve: panickingResolver},
		"load":      {Type: graphql.String, Subscribe: func(p graphql.ResolveParams) (interface{}, error) { return loader.Load(p, "a") }},
		"thunk":     {Type: graphql.String, Subscribe: func(p graphql.ResolveParams) (interface{}, error) { return loader.Thunk(p, "a")() }},
	}})
	for _, c := range []struct {
		query     string
		variables map[string]interface{}
		value     string
		path      []interface{}
		panics    int
		frame     string
	}{
		{`subscription { a: subscribe }`, nil, "resolver", []interface{}{"a"}, 1, "panickingResolver"},
		{`subscription { event }`, nil, "resolver", []interface{}{"event"}, 2, "panickingResolver"},
		{`subscription { load }`, nil, "fetch", []interface{}{"load"}, 1, "panickingFetch"},
		{`subscription { thunk }`, nil, "fetch", []interface{}{"thunk"}, 1, "panickingFetch"},
		{`subscription($b: BrokenInput) { subscribe(b: $b) }`, map[string]interface{}{"b": 1}, "parse value", nil, 1, "panickingParse"},
	} {
		ofSchema, ofCall := &panicLog{}, &panicLog{}
		schema := panicSchema(t, graphql.SchemaConfig{Subscription: subscription, PanicHandler: ofSchema.handle})
		for _, log := range []*panicLog{ofSchema, ofCall} {
			params := graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables}
			if log == ofCall {
				params.PanicHandler = ofCall.handle
			}
			for range graphql.Subscribe(params) {
			}
			got := log.take()
			if len(got) != c.panics {
				t.Fatalf("%s: %d panics, want %d", c.query, len(got), c.panics)
			}
			for _, p := range got {
				if p.Value != c.value || !reflect.DeepEqual(p.Path, c.path) || !strings.Contains(string(p.Stack), c.frame) {
					t.Errorf("%s: got %v at %v, want %q at %v", c.query, p.Value, p.Path, c.value, c.path)
				}
			}
		}
		if n := len(ofSchema.take()); n != 0 {
			t.Errorf("%s: the handler of the schema got %d panics of a call with its own", c.query, n)
		}
	}
}

// The hooks of extensions are not reported.
func TestPanicHandler_ExtensionHook(t *testing.T) {
	log := &panicLog{}
	schema := panicSchema(t, graphql.SchemaConfig{PanicHandler: log.handle, Extensions: []graphql.Extension{failingExtension{}}})
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ok }`})
	if got := log.take(); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// tracingExtension gives each field a context of its own.
type tracingExtension struct{ graphql.Extension }

func (tracingExtension) Name() string { return "tracing" }

func (tracingExtension) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }

func (tracingExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}

func (tracingExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}

func (tracingExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}

func (tracingExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return context.WithValue(ctx, panicContextKey{}, info.Path.Key), func(interface{}, error) {}
}

func (tracingExtension) HasResult() bool { return false }

func (tracingExtension) GetResult(context.Context) interface{} { return nil }

// The handler gets the context that extensions gave to the field.
func TestPanicHandler_ContextOfTheField(t *testing.T) {
	for name, concurrency := range map[string]graphql.ConcurrencyConfig{"serial": {}, "concurrent": {Resolvers: true}} {
		for _, field := range []string{"resolver", "func", "serialize", "noContext"} {
			log := &panicLog{}
			schema := panicSchema(t, graphql.SchemaConfig{PanicHandler: log.handle, Concurrency: concurrency, Extensions: []graphql.Extension{tracingExtension{}}})
			graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ` + field + ` }`})
			want := interface{}(field)
			if field == "noContext" {
				want = nil
			}
			if len(log.ctxs) != 1 || log.ctxs[0].Value(panicContextKey{}) != want {
				t.Errorf("%s, %s: the handler did not get the context of the field, once: %v", name, field, log.ctxs)
			}
		}
		// The second part of a loader's batch is that of the second field.
		log := &panicLog{}
		schema := panicSchema(t, graphql.SchemaConfig{PanicHandler: log.handle, Concurrency: concurrency, Extensions: []graphql.Extension{tracingExtension{}}})
		graphql.Do(graphql.Params{Schema: schema, RequestString: `{ first: small(key: "a") second: small(key: "b") }`})
		if len(log.ctxs) != 1 || log.ctxs[0].Value(panicContextKey{}) != "second" || !reflect.DeepEqual(log.panics[0].Path, []interface{}{"second"}) {
			t.Errorf("%s: the panic of the second part was reported at %v with the context %v", name, log.panics, log.ctxs)
		}
	}
}

// A handler that ends its goroutine, as one that calls t.Fatal does, leaves the
// execution as it is.
func TestPanicHandler_Goexit(t *testing.T) {
	var calls atomic.Int32
	exit := func(context.Context, graphql.PanicInfo) {
		calls.Add(1)
		runtime.Goexit()
	}
	for name, concurrency := range map[string]graphql.ConcurrencyConfig{"serial": {}, "concurrent": {Resolvers: true, MaxPerRequest: 1}} {
		schema := panicSchema(t, graphql.SchemaConfig{PanicHandler: exit, Concurrency: concurrency})
		for _, c := range []struct {
			query     string
			variables map[string]interface{}
			want      string
			calls     int32
		}{
			{`{ ok a: resolver b: resolver }`, nil, "resolver", 2},
			{`{ items { loaded batched } }`, nil, "", 2},
			{`query($b: Broken) { takes(b: $b) }`, map[string]interface{}{"b": 1}, "parse value", 1},
		} {
			calls.Store(0)
			done := make(chan *graphql.Result, 1)
			go func() {
				done <- graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables})
			}()
			select {
			case result := <-done:
				if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, c.want) {
					t.Errorf("%s, %s: got %v", name, c.query, result.Errors)
				}
				if got := calls.Load(); got != c.calls {
					t.Errorf("%s, %s: the handler was called %d times, want %d", name, c.query, got, c.calls)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s, %s: the execution did not end", name, c.query)
			}
		}
	}
}

// A batch call that middleware kept from another request is run by, and
// reported to, the request that waits for it.
func TestPanicHandler_CallOfAnotherRequest(t *testing.T) {
	var kept *graphql.ResolveParams
	fail := false
	keep := func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		return func(p graphql.ResolveParams) (interface{}, error) {
			if kept == nil {
				kept = &p
			}
			return next(*kept)
		}, nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				if fail {
					panic("batch")
				}
				return make([]graphql.BatchResult, len(calls))
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{keep},
	})
	if err != nil {
		t.Fatal(err)
	}
	first, second := &panicLog{}, &panicLog{}
	request := func(name string, log *panicLog) *graphql.Result {
		ctx := context.WithValue(context.Background(), panicContextKey{}, name)
		return graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f }`, PanicHandler: log.handle, Context: ctx})
	}
	request("first", first)
	fail = true
	result := request("second", second)
	if len(second.ctxs) != 1 || second.ctxs[0].Value(panicContextKey{}) != "second" {
		t.Errorf("the handler of the second request got the contexts %v, want its own once", second.ctxs)
	}
	if len(result.Errors) != 1 || len(first.take()) != 0 {
		t.Errorf("errors %v; want one, reported to the second request alone", result.Errors)
	}
}

func TestPanicHandler_KeptCallReleasesTheContext(t *testing.T) {
	loader := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		return make([]graphql.LoaderResult[string], len(keys))
	}, graphql.LoaderConfig{NoCache: true})
	var kept *graphql.ResolveParams
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if kept == nil {
					kept = &p
				}
				return loader.Load(*kept, "a")
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := func() weak.Pointer[[64]byte] {
		value := new([64]byte)
		ctx := context.WithValue(context.Background(), panicContextKey{}, value)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f }`, Context: ctx,
			PanicHandler: func(context.Context, graphql.PanicInfo) {}})
		if len(result.Errors) != 0 {
			t.Fatalf("errors: %v", result.Errors)
		}
		return weak.Make(value)
	}
	request()
	second := request()
	for i := 0; i < 10 && second.Value() != nil; i++ {
		runtime.GC()
	}
	if second.Value() != nil {
		t.Error("the call kept from the first request keeps the context of the second")
	}
	runtime.KeepAlive(kept)
}

func TestPanicHandler_KeptThunkReleasesTheOtherContexts(t *testing.T) {
	loader := graphql.NewLoader(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		return make([]graphql.LoaderResult[string], len(keys))
	})
	var kept func() (string, error)
	var other weak.Pointer[[64]byte]
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"first": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				kept = loader.Thunk(p, "first")
				return func() (interface{}, error) { return kept() }, nil
			}},
			"second": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				value := new([64]byte)
				other = weak.Make(value)
				p.Context = context.WithValue(p.Context, panicContextKey{}, value)
				return loader.Load(p, "second")
			}},
		}}),
		PanicHandler: func(context.Context, graphql.PanicInfo) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ first second }`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	for i := 0; i < 10 && other.Value() != nil; i++ {
		runtime.GC()
	}
	if other.Value() != nil {
		t.Error("the function kept from the first field keeps the context of the second")
	}
	runtime.KeepAlive(kept)
}
