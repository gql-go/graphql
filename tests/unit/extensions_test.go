package unit_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/testutil"
)

func tinit(t *testing.T) graphql.Schema {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Type",
			Fields: graphql.Fields{
				"a": &graphql.Field{
					Type: graphql.String,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return "foo", nil
					},
				},
				"erred": &graphql.Field{
					Type: graphql.String,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return "", errors.New("ooops")
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("Error in schema %v", err.Error())
	}
	return schema
}

func TestExtensionInitPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.initFn = func(ctx context.Context, p *graphql.Params) context.Context {
		if true {
			panic(errors.New("test error"))
		}
		return ctx
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.Init: %v", ext.Name(), errors.New("test error"))),
		},
	}
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

// A panic with a value that is not an error is reported like an error panic:
// the message is "<extension>.<hook>: boom", and the effect on the response is
// the one the Extensions guide lists for that hook.
func TestExtensionPanicStringInEachHook(t *testing.T) {
	boom := func() { panic("boom") }
	tests := []struct {
		name     string
		hook     string
		setup    func(ext *testExt)
		wantData interface{}
	}{
		{"Init", "Init", func(ext *testExt) {
			ext.initFn = func(ctx context.Context, p *graphql.Params) context.Context {
				boom()
				return ctx
			}
		}, nil},
		{"ParseDidStart", "ParseDidStart", func(ext *testExt) {
			ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
				boom()
				return ctx, nil
			}
		}, nil},
		{"ParseFinishFunc", "ParseFinishFunc", func(ext *testExt) {
			ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
				return ctx, func(err error) { boom() }
			}
		}, nil},
		{"ValidationDidStart", "ValidationDidStart", func(ext *testExt) {
			ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
				boom()
				return ctx, nil
			}
		}, nil},
		{"ValidationFinishFunc", "ValidationFinishFunc", func(ext *testExt) {
			ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
				return ctx, func([]gqlerrors.FormattedError) { boom() }
			}
		}, nil},
		{"ExecutionDidStart", "ExecutionDidStart", func(ext *testExt) {
			ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
				boom()
				return ctx, nil
			}
		}, nil},
		{"ExecutionFinishFunc", "ExecutionFinishFunc", func(ext *testExt) {
			ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
				return ctx, func(*graphql.Result) { boom() }
			}
		}, map[string]interface{}{"a": "foo"}},
		{"ResolveFieldDidStart", "ResolveFieldDidStart", func(ext *testExt) {
			ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
				boom()
				return ctx, nil
			}
		}, map[string]interface{}{"a": "foo"}},
		{"ResolveFieldFinishFunc", "ResolveFieldFinishFunc", func(ext *testExt) {
			ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
				return ctx, func(interface{}, error) { boom() }
			}
		}, map[string]interface{}{"a": "foo"}},
		{"GetResult", "GetResult", func(ext *testExt) {
			ext.hasResultFn = func() bool { return true }
			ext.getResultFn = func(context.Context) interface{} {
				boom()
				return nil
			}
		}, map[string]interface{}{"a": "foo"}},
		{"HasResult", "GetResult", func(ext *testExt) {
			ext.hasResultFn = func() bool {
				boom()
				return false
			}
		}, map[string]interface{}{"a": "foo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ext := newtestExt("testExt")
			tt.setup(ext)
			schema := tinit(t)
			schema.AddExtensions(ext)

			result := graphql.Do(graphql.Params{
				Schema:        schema,
				RequestString: `query Example { a }`,
			})

			if len(result.Errors) != 1 {
				t.Fatalf("Expected one error, got %v", result.Errors)
			}
			want := fmt.Sprintf("testExt.%s: boom", tt.hook)
			if result.Errors[0].Message != want {
				t.Fatalf("Expected error %q, got %q", want, result.Errors[0].Message)
			}
			if !reflect.DeepEqual(tt.wantData, result.Data) {
				t.Fatalf("Unexpected data, Diff: %v", testutil.Diff(tt.wantData, result.Data))
			}
		})
	}
}

func TestExtensionParseDidStartPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
		if true {
			panic(errors.New("test error"))
		}
		return ctx, func(err error) {

		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ParseDidStart: %v", ext.Name(), errors.New("test error"))),
		},
	}
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionParseFinishFuncPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
		return ctx, func(err error) {
			panic(errors.New("test error"))
		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ParseFinishFunc: %v", ext.Name(), errors.New("test error"))),
		},
	}
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionValidationDidStartPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
		if true {
			panic(errors.New("test error"))
		}
		return ctx, func([]gqlerrors.FormattedError) {

		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ValidationDidStart: %v", ext.Name(), errors.New("test error"))),
		},
	}
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionValidationFinishFuncPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
		return ctx, func([]gqlerrors.FormattedError) {
			panic(errors.New("test error"))
		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ValidationFinishFunc: %v", ext.Name(), errors.New("test error"))),
		},
	}
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionExecutionDidStartPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
		if true {
			panic(errors.New("test error"))
		}
		return ctx, func(r *graphql.Result) {

		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ExecutionDidStart: %v", ext.Name(), errors.New("test error"))),
		},
	}
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionExecutionFinishFuncPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
		return ctx, func(r *graphql.Result) {
			panic(errors.New("test error"))
		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: map[string]interface{}{
			"a": "foo",
		},
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ExecutionFinishFunc: %v", ext.Name(), errors.New("test error"))),
		},
	}

	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionResolveFieldDidStartPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
		if true {
			panic(errors.New("test error"))
		}
		return ctx, func(v interface{}, err error) {

		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: map[string]interface{}{
			"a": "foo",
		},
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ResolveFieldDidStart: %v", ext.Name(), errors.New("test error"))),
		},
	}

	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionResolveFieldFinishFuncPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
		return ctx, func(v interface{}, err error) {
			panic(errors.New("test error"))
		}
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: map[string]interface{}{
			"a": "foo",
		},
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.ResolveFieldFinishFunc: %v", ext.Name(), errors.New("test error"))),
		},
	}

	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestExtensionResolveFieldFinishFuncAfterError(t *testing.T) {
	var fnErrs int
	ext := newtestExt("testExt")
	ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
		return ctx, func(v interface{}, err error) {
			if err != nil {
				fnErrs++
			}
		}
	}

	schema := tinit(t)
	query := `query Example { erred }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	if resErrs := len(result.Errors); resErrs != 1 {
		t.Errorf("Incorrect number of returned result errors: %d", resErrs)
	}

	if fnErrs != 1 {
		t.Errorf("Incorrect number of errors captured: %d", fnErrs)
	}
}

func TestExtensionGetResultPanic(t *testing.T) {
	ext := newtestExt("testExt")
	ext.getResultFn = func(context.Context) interface{} {
		if true {
			panic(errors.New("test error"))
		}
		return nil
	}
	ext.hasResultFn = func() bool {
		return true
	}

	schema := tinit(t)
	query := `query Example { a }`
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})

	expected := &graphql.Result{
		Data: map[string]interface{}{
			"a": "foo",
		},
		Errors: []gqlerrors.FormattedError{
			gqlerrors.FormatError(fmt.Errorf("%s.GetResult: %v", ext.Name(), errors.New("test error"))),
		},
		Extensions: make(map[string]interface{}),
	}

	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func newtestExt(name string) *testExt {
	ext := &testExt{
		name: name,
	}
	if ext.initFn == nil {
		ext.initFn = func(ctx context.Context, p *graphql.Params) context.Context {
			return ctx
		}
	}
	if ext.parseDidStartFn == nil {
		ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
			return ctx, func(err error) {

			}
		}
	}
	if ext.validationDidStartFn == nil {
		ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
			return ctx, func([]gqlerrors.FormattedError) {

			}
		}
	}
	if ext.executionDidStartFn == nil {
		ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
			return ctx, func(r *graphql.Result) {

			}
		}
	}
	if ext.resolveFieldDidStartFn == nil {
		ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
			return ctx, func(v interface{}, err error) {

			}
		}
	}
	if ext.hasResultFn == nil {
		ext.hasResultFn = func() bool {
			return false
		}
	}
	if ext.getResultFn == nil {
		ext.getResultFn = func(context.Context) interface{} {
			return nil
		}
	}
	return ext
}

type testExt struct {
	name                   string
	initFn                 func(ctx context.Context, p *graphql.Params) context.Context
	hasResultFn            func() bool
	getResultFn            func(context.Context) interface{}
	parseDidStartFn        func(ctx context.Context) (context.Context, graphql.ParseFinishFunc)
	validationDidStartFn   func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc)
	executionDidStartFn    func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc)
	resolveFieldDidStartFn func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc)
}

func (t *testExt) Init(ctx context.Context, p *graphql.Params) context.Context {
	return t.initFn(ctx, p)
}

func (t *testExt) Name() string {
	return t.name
}

func (t *testExt) HasResult() bool {
	return t.hasResultFn()
}

func (t *testExt) GetResult(ctx context.Context) interface{} {
	return t.getResultFn(ctx)
}

func (t *testExt) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return t.parseDidStartFn(ctx)
}

func (t *testExt) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return t.validationDidStartFn(ctx)
}

func (t *testExt) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return t.executionDidStartFn(ctx)
}

func (t *testExt) ResolveFieldDidStart(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return t.resolveFieldDidStartFn(ctx, i)
}

func TestExtensionHooksReceiveBackgroundContextWhenUnset(t *testing.T) {
	type ctxKey struct{}
	var seen []string
	record := func(name string, ctx context.Context) context.Context {
		if ctx == nil {
			t.Errorf("%s received nil context", name)
			return context.Background()
		}
		seen = append(seen, name)
		return context.WithValue(ctx, ctxKey{}, name)
	}

	ext := newtestExt("ctxExt")
	ext.initFn = func(ctx context.Context, p *graphql.Params) context.Context {
		return record("Init", ctx)
	}
	ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
		return record("ParseDidStart", ctx), func(error) {}
	}
	ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
		return record("ValidationDidStart", ctx), func([]gqlerrors.FormattedError) {}
	}
	ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
		return record("ExecutionDidStart", ctx), func(*graphql.Result) {}
	}
	ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
		return record("ResolveFieldDidStart", ctx), func(interface{}, error) {}
	}

	schema := tinit(t)
	schema.AddExtensions(ext)

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ a }`,
	})
	if result.HasErrors() {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	expected := []string{
		"Init",
		"ParseDidStart",
		"ValidationDidStart",
		"ExecutionDidStart",
		"ResolveFieldDidStart",
	}
	if !reflect.DeepEqual(seen, expected) {
		t.Fatalf("hooks: got %v, want %v", seen, expected)
	}
}

func TestExtensionExecutionDidStartBackgroundContextWhenUnsetOnExecute(t *testing.T) {
	type ctxKey struct{}
	var got context.Context
	ext := newtestExt("ctxExt")
	ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
		got = ctx
		return context.WithValue(ctx, ctxKey{}, 1), func(*graphql.Result) {}
	}

	schema := tinit(t)
	schema.AddExtensions(ext)

	astDoc := testutil.TestParse(t, `{ a }`)
	result := graphql.Execute(graphql.ExecuteParams{
		Schema: schema,
		AST:    astDoc,
	})
	if result.HasErrors() {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if got == nil {
		t.Fatal("ExecutionDidStart received nil context")
	}
	if got.Value(ctxKey{}) != nil {
		t.Fatalf("ExecutionDidStart received a context that already had ctxKey set")
	}
}

func TestExtensionExecutionDidStartContextReachesResolvers(t *testing.T) {
	type ctxKey struct{}
	var seen []string
	record := func(where string, ctx context.Context) {
		v, _ := ctx.Value(ctxKey{}).(string)
		seen = append(seen, where+"="+v)
	}
	ext := newtestExt("ctxExt")
	ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
		return context.WithValue(ctx, ctxKey{}, "exec"), func(*graphql.Result) {}
	}
	ext.resolveFieldDidStartFn = func(ctx context.Context, i *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
		record("ResolveFieldDidStart", ctx)
		return ctx, func(interface{}, error) {}
	}
	pet := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Pet",
		Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	dog := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Dog",
		Interfaces: []*graphql.Interface{pet},
		Fields:     graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			record("IsTypeOf", p.Context)
			return true
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"pet": &graphql.Field{
					Type: pet,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						record("Resolve", p.Context)
						return map[string]interface{}{"name": "Rex"}, nil
					},
				},
			},
		}),
		Types:      []graphql.Type{dog},
		Extensions: []graphql.Extension{ext},
	})
	if err != nil {
		t.Fatalf("Error in schema %v", err.Error())
	}

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ pet { name } }`,
		Context:       context.Background(),
	})
	if result.HasErrors() {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	expected := []string{
		"ResolveFieldDidStart=exec",
		"Resolve=exec",
		"IsTypeOf=exec",
		"ResolveFieldDidStart=exec",
	}
	if !reflect.DeepEqual(seen, expected) {
		t.Fatalf("context values: got %v, want %v", seen, expected)
	}
}

// The finish functions of every stage run in the order of the extensions, for
// those with the same name too, and so do the errors of the ones that panic.
func TestExtensionFinishFuncsRunInOrder(t *testing.T) {
	const extensions = 8
	var calls []string
	schema := tinit(t)
	for i := range extensions {
		// The last two have the names of the first two.
		ext := newtestExt(fmt.Sprintf("ext%d", i%(extensions-2)))
		finish := func(stage string) { calls = append(calls, fmt.Sprintf("%s %d", stage, i)) }
		ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
			return ctx, func(error) { finish("parse") }
		}
		ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
			return ctx, func([]gqlerrors.FormattedError) { finish("validation") }
		}
		ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
			return ctx, func(*graphql.Result) {
				finish("execution")
				panic(i)
			}
		}
		schema.AddExtensions(ext)
	}
	var wantCalls, wantErrors []string
	for _, stage := range []string{"parse", "validation", "execution"} {
		for i := range extensions {
			wantCalls = append(wantCalls, fmt.Sprintf("%s %d", stage, i))
		}
	}
	for i := range extensions {
		wantErrors = append(wantErrors, fmt.Sprintf("ext%d.ExecutionFinishFunc: %d", i%(extensions-2), i))
	}
	for range 20 {
		calls = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`})
		if !reflect.DeepEqual(calls, wantCalls) {
			t.Fatalf("finish functions called: %v, want %v", calls, wantCalls)
		}
		var messages []string
		for _, err := range result.Errors {
			messages = append(messages, err.Message)
		}
		if !reflect.DeepEqual(messages, wantErrors) {
			t.Fatalf("errors: %v, want %v", messages, wantErrors)
		}
	}
}

// brokenNameExt is an extension whose Name panics once broken is set.
type brokenNameExt struct {
	*testExt
	broken bool
}

func (e *brokenNameExt) Name() string {
	if e.broken {
		panic("no name")
	}
	return e.testExt.Name()
}

// A finish function that panics and leaves the extension without a name is
// reported with the name it had, and the ones after it run.
func TestExtensionFinishFuncPanicBreaksName(t *testing.T) {
	for _, stage := range []string{"Parse", "Validation", "Execution", "ResolveField"} {
		t.Run(stage, func(t *testing.T) {
			broken := &brokenNameExt{testExt: newtestExt("first")}
			next := newtestExt("next")
			finished := 0
			for _, c := range []struct {
				ext    *testExt
				finish func()
			}{
				{broken.testExt, func() { broken.broken = true; panic("finish") }},
				{next, func() { finished++ }},
			} {
				call := func(of string) {
					if of == stage {
						c.finish()
					}
				}
				c.ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
					return ctx, func(error) { call("Parse") }
				}
				c.ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
					return ctx, func([]gqlerrors.FormattedError) { call("Validation") }
				}
				c.ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
					return ctx, func(*graphql.Result) { call("Execution") }
				}
				c.ext.resolveFieldDidStartFn = func(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
					return ctx, func(interface{}, error) { call("ResolveField") }
				}
			}
			// GetResult of an extension without a name is not what is tested.
			broken.hasResultFn = func() bool { return false }
			schema := tinit(t)
			schema.AddExtensions(broken, next)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`})
			want := "first." + stage + "FinishFunc: finish"
			if len(result.Errors) != 1 || result.Errors[0].Message != want || finished != 1 {
				t.Errorf("errors = %v, the next extension finished %d times; want %q and once", result.Errors, finished, want)
			}
		})
	}
}
