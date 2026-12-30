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
	stages := []string{"Parse", "Validation", "Execution"}
	for last, panicking := range stages {
		t.Run(panicking, func(t *testing.T) {
			var calls, wantCalls, wantErrors []string
			schema := tinit(t)
			for i := range extensions {
				// The last two have the names of the first two.
				ext := newtestExt(fmt.Sprintf("ext%d", i%(extensions-2)))
				wantErrors = append(wantErrors, fmt.Sprintf("%s.%sFinishFunc: %d", ext.name, panicking, i))
				finish := func(stage string) {
					calls = append(calls, fmt.Sprintf("%s %d", stage, i))
					if stage == panicking {
						panic(i)
					}
				}
				ext.parseDidStartFn = func(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
					return ctx, func(error) { finish("Parse") }
				}
				ext.validationDidStartFn = func(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
					return ctx, func([]gqlerrors.FormattedError) { finish("Validation") }
				}
				ext.executionDidStartFn = func(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
					return ctx, func(*graphql.Result) { finish("Execution") }
				}
				schema.AddExtensions(ext)
			}
			// The errors of a stage stop the request.
			for _, stage := range stages[:last+1] {
				for i := range extensions {
					wantCalls = append(wantCalls, fmt.Sprintf("%s %d", stage, i))
				}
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
		})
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
	for _, stage := range []string{"Parse", "Validation", "Execution"} {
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

// namePanics is an extension whose hook named in fail panics, and whose Name
// panics from then on, as when the hook left its state broken.
type namePanics struct {
	fail   string
	broken *bool
}

func (e namePanics) hook(name string) {
	if e.fail == name {
		*e.broken = true
		panic("boom")
	}
}

func (e namePanics) Name() string {
	if *e.broken {
		panic("no name")
	}
	return "named"
}

func (e namePanics) Init(ctx context.Context, _ *graphql.Params) context.Context {
	e.hook("Init")
	return ctx
}

func (e namePanics) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	e.hook("ParseDidStart")
	return ctx, func(error) { e.hook("ParseFinishFunc") }
}

func (e namePanics) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	e.hook("ValidationDidStart")
	return ctx, func([]gqlerrors.FormattedError) { e.hook("ValidationFinishFunc") }
}

func (e namePanics) OperationDidStart(ctx context.Context, _ graphql.OperationInfo) (context.Context, graphql.OperationHooks) {
	e.hook("OperationDidStart")
	return ctx, graphql.OperationHooks{}
}

func (e namePanics) OperationRejected(context.Context, []gqlerrors.FormattedError) {
	e.hook("OperationRejected")
}

func (e namePanics) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	e.hook("ExecutionDidStart")
	return ctx, func(*graphql.Result) { e.hook("ExecutionFinishFunc") }
}

func (e namePanics) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.hook("ResolveFieldDidStart")
	return ctx, func(interface{}, error) { e.hook("ResolveFieldFinishFunc") }
}

func (e namePanics) BatchDidStart(context.Context, graphql.BatchInfo) (graphql.BatchContextFunc, graphql.BatchFinishFunc) {
	e.hook("BatchDidStart")
	return func(ctx context.Context) context.Context {
			e.hook("BatchContextFunc")
			return ctx
		}, func(int, error) {
			e.hook("BatchFinishFunc")
		}
}

func (namePanics) HasResult() bool { return true }

func (e namePanics) GetResult(context.Context) interface{} {
	e.hook("GetResult")
	return nil
}

// hookCounter counts the fields it sees start and end, and the operations it
// sees rejected.
type hookCounter struct {
	namePanics
	started, finished, rejected *int
}

func (hookCounter) Name() string { return "counter" }

func (hookCounter) GetResult(context.Context) interface{} { return "seen" }

func (c hookCounter) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	*c.started++
	return ctx, func(interface{}, error) { *c.finished++ }
}

func (c hookCounter) OperationRejected(context.Context, []gqlerrors.FormattedError) { *c.rejected++ }

// The failure of a hook is reported, under the type of the extension, when its
// Name panics too, and the extensions after it are called as usual.
func TestExtensionNamePanics(t *testing.T) {
	// The finish functions of a stage are reported under the name read when it
	// started.
	const fallback, named = "unit_test.namePanics.", "named."
	for hook, name := range map[string]string{
		"Init": fallback, "ParseDidStart": fallback, "ParseFinishFunc": named,
		"ValidationDidStart": fallback, "ValidationFinishFunc": named,
		"OperationDidStart": fallback, "OperationRejected": fallback,
		"ExecutionDidStart": fallback, "ExecutionFinishFunc": named,
		"ResolveFieldDidStart": fallback, "ResolveFieldFinishFunc": fallback,
		"BatchDidStart": fallback, "BatchContextFunc": fallback, "BatchFinishFunc": fallback,
		"GetResult": fallback,
	} {
		t.Run(hook, func(t *testing.T) {
			var started, finished, rejected int
			broken := false
			schema, err := graphql.NewSchema(graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"a": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "a", nil }},
					"b": {Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
						return make([]graphql.BatchResult, len(calls))
					}},
				}}),
				Extensions: []graphql.Extension{
					namePanics{fail: hook, broken: &broken},
					hookCounter{namePanics: namePanics{broken: new(bool)}, started: &started, finished: &finished, rejected: &rejected},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			params := graphql.Params{Schema: schema, RequestString: `query Q { a b }`}
			if hook == "OperationRejected" {
				params.OperationName = "Missing"
			}
			result := graphql.Do(params)
			want := name + hook + ": boom"
			found := false
			for _, err := range result.Errors {
				found = found || err.Message == want
			}
			if !found || !broken {
				t.Errorf("errors %v, want one with %q", result.Errors, want)
			}
			// The next extension saw whole the fields that ran, and the
			// rejection.
			if started != finished {
				t.Errorf("%d fields started and %d finished", started, finished)
			}
			if hook == "GetResult" && result.Extensions["counter"] != "seen" {
				t.Errorf("extensions %v, want the result of the next extension", result.Extensions)
			}
			switch hook {
			case "OperationRejected":
				if rejected != 1 {
					t.Errorf("the next extension saw %d rejections, want 1", rejected)
				}
			case "ExecutionFinishFunc", "ResolveFieldDidStart", "ResolveFieldFinishFunc", "BatchDidStart", "BatchContextFunc", "BatchFinishFunc", "GetResult":
				if started != 2 {
					t.Errorf("%d fields started, want 2", started)
				}
			}
		})
	}
}

// An extension whose Name panics from the start stops the request at the first
// stage that reads it, with an error.
func TestExtensionNameAlwaysPanics(t *testing.T) {
	broken := true
	schema := tinit(t)
	schema.AddExtensions(namePanics{broken: &broken})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`})
	if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != "unit_test.namePanics.ParseDidStart: no name" {
		t.Errorf("data %v, errors %v", result.Data, result.Errors)
	}
}
