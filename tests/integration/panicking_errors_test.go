package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
)

type nilPointerError struct{ message string }

func (e *nilPointerError) Error() string { return e.message }

type panickingExtensionsError struct{}

func (panickingExtensionsError) Error() string { return "failed" }

func (panickingExtensionsError) Extensions() map[string]interface{} { panic("no extensions") }

type panickingUnwrapError struct{}

func (panickingUnwrapError) Error() string { return "failed" }

func (panickingUnwrapError) Unwrap() error { panic("no cause") }

// panickingChainError panics in Extensions with an error that does too.
type panickingChainError struct{}

func (panickingChainError) Error() string { return "failed" }

func (e panickingChainError) Extensions() map[string]interface{} { panic(e) }

// selfPanickingError panics with itself, so its message can never be read.
type selfPanickingError struct{}

func (e selfPanickingError) Error() string { panic(e) }

var panickingErrors = []struct {
	name string
	err  error
	want string
}{
	{"nil pointer", (*nilPointerError)(nil), "runtime error: invalid memory address or nil pointer dereference"},
	{"extensions", panickingExtensionsError{}, "no extensions"},
	{"unwrap", panickingUnwrapError{}, "no cause"},
	{"nil pointer of the library", (*gqlerrors.Error)(nil), "nil pointer dereference"},
	{"extensions that panic again", panickingChainError{}, "graphql: an error panicked with an error that panics"},
	{"itself", selfPanickingError{}, "graphql: an error panicked with an error that panics"},
}

// panickingErrorFields returns a field for each way a resolver has to fail with
// err.
func panickingErrorFields(typ graphql.Output, err error) graphql.Fields {
	fail := func(graphql.ResolveParams) (interface{}, error) { return nil, err }
	loader := graphql.NewLoader(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		results := make([]graphql.LoaderResult[string], len(keys))
		for i := range results {
			results[i].Err = err
		}
		return results
	})
	return graphql.Fields{
		"returned": {Type: typ, Resolve: fail},
		"panicked": {Type: typ, Resolve: func(graphql.ResolveParams) (interface{}, error) { panic(err) }},
		"function": {Type: typ, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) { return nil, err }, nil
		}},
		"concurrent": {Type: typ, Resolve: fail, Concurrency: graphql.FieldConcurrencyOn},
		"batch": {Type: typ, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i := range results {
				results[i].Err = err
			}
			return results
		}},
		"loader": {Type: typ, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return loader.Load(p, "key") }},
	}
}

// An error whose methods panic is the error of the field that failed with it:
// the fields around it keep their values.
func TestErrorsThatPanic(t *testing.T) {
	ok := &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "x", nil }}
	for _, c := range panickingErrors {
		nullable, nonNull := panickingErrorFields(graphql.String, c.err), panickingErrorFields(graphql.NewNonNull(graphql.String), c.err)
		for name := range nullable {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				var mu sync.Mutex
				var reported []string
				item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"ok": ok, "bad": nonNull[name]}})
				schema := mustSchema(t, graphql.SchemaConfig{
					Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
						"ok": ok, "bad": nullable[name], "required": nonNull[name],
						"item": {Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
					}}),
					PanicHandler: func(_ context.Context, p graphql.PanicInfo) {
						mu.Lock()
						defer mu.Unlock()
						reported = append(reported, fmt.Sprint(p.Path))
					},
				})
				ending, cancel := context.WithCancel(context.Background())
				defer cancel()
				for _, ctx := range []context.Context{context.Background(), ending} {
					for _, q := range []struct{ query, data, path string }{
						{`{ ok bad }`, `{"bad":null,"ok":"x"}`, "[bad]"},
						{`{ ok item { ok bad } }`, `{"item":null,"ok":"x"}`, "[item bad]"},
						{`{ ok required }`, `null`, "[required]"},
					} {
						reported = nil
						result := graphql.Do(graphql.Params{Schema: schema, RequestString: q.query, Context: ctx})
						data, err := json.Marshal(result.Data)
						if err != nil || string(data) != q.data {
							t.Errorf("%s: data = %s, %v, want %s", q.query, data, err, q.data)
						}
						if len(result.Errors) != 1 {
							t.Fatalf("%s: errors = %v, want one", q.query, result.Errors)
						}
						got := result.Errors[0]
						if !strings.Contains(got.Message, c.want) || fmt.Sprint(got.Path) != q.path || len(got.Locations) != 1 || got.Kind() != gqlerrors.KindPanic {
							t.Errorf("%s: error %q at %v %v of kind %v; want %q at %s of KindPanic", q.query, got.Message, got.Path, got.Locations, got.Kind(), c.want, q.path)
						}
						if len(reported) == 0 || slices.ContainsFunc(reported, func(path string) bool { return path != q.path }) {
							t.Errorf("%s: panics reported at %v, want %s only", q.query, reported, q.path)
						}
					}
				}
			})
		}
	}
}

type fieldContextKey struct{}

// fieldContextExtension gives each field a context of its own.
type fieldContextExtension struct{ startFailureExtension }

func (e *fieldContextExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return context.WithValue(ctx, fieldContextKey{}, info.FieldName), func(interface{}, error) {}
}

// The PanicHandler receives the context of the field whose error panicked, also
// when the error is formatted for an object above it.
func TestErrorsThatPanic_ContextOfTheField(t *testing.T) {
	for _, c := range panickingErrors {
		nonNull := panickingErrorFields(graphql.NewNonNull(graphql.String), c.err)
		for name, nullable := range panickingErrorFields(graphql.String, c.err) {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				var mu sync.Mutex
				var log []string
				var got []interface{}
				item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"bad": nonNull[name]}})
				schema := mustSchema(t, graphql.SchemaConfig{
					Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
						"bad": nullable, "required": nonNull[name],
						"item": {Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
					}}),
					Extensions: []graphql.Extension{&fieldContextExtension{startFailureExtension{name: "context", log: &log}}},
					PanicHandler: func(ctx context.Context, _ graphql.PanicInfo) {
						mu.Lock()
						defer mu.Unlock()
						got = append(got, ctx.Value(fieldContextKey{}))
					},
				})
				for query, want := range map[string]string{"{ bad }": "bad", "{ required }": "required", "{ item { bad } }": "bad"} {
					got = nil
					graphql.Do(graphql.Params{Schema: schema, RequestString: query})
					if len(got) == 0 || slices.ContainsFunc(got, func(value interface{}) bool { return value != want }) {
						t.Errorf("%s: contexts of the fields %v, want that of %s", query, got, want)
					}
				}
			})
		}
	}
}

// The PanicHandler receives the path of the field that failed also when its
// error has a path of its own.
func TestErrorsThatPanic_PathOfTheField(t *testing.T) {
	for _, err := range []error{panickingExtensionsError{}, panickingUnwrapError{}, panickingChainError{}} {
		located := &gqlerrors.Error{Message: "located", Path: []interface{}{"other"}, OriginalError: err}
		for name, field := range panickingErrorFields(graphql.NewNonNull(graphql.String), located) {
			t.Run(fmt.Sprintf("%T/%s", err, name), func(t *testing.T) {
				var mu sync.Mutex
				var reported []string
				item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"bad": field}})
				schema := mustSchema(t, graphql.SchemaConfig{
					Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
						"item": {Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
					}}),
					PanicHandler: func(_ context.Context, p graphql.PanicInfo) {
						mu.Lock()
						defer mu.Unlock()
						reported = append(reported, fmt.Sprint(p.Path))
					},
				})
				graphql.Do(graphql.Params{Schema: schema, RequestString: "{ item { bad } }"})
				if len(reported) == 0 || slices.ContainsFunc(reported, func(path string) bool { return path != "[item bad]" }) {
					t.Errorf("panics reported at %v, want [item bad] only", reported)
				}
			})
		}
	}
}

// An error of the library without a place gets that of the field when it panics.
func TestErrorsThatPanic_WithoutAPlace(t *testing.T) {
	for _, err := range []error{panickingExtensionsError{}, panickingUnwrapError{}, panickingChainError{}} {
		unplaced := &gqlerrors.Error{Message: "unplaced", OriginalError: err}
		check := func(t *testing.T, result *graphql.Result, want string) {
			t.Helper()
			if len(result.Errors) != 1 || fmt.Sprint(result.Errors[0].Path) != want || len(result.Errors[0].Locations) != 1 {
				t.Errorf("errors = %#v, want one at %s with its location", result.Errors, want)
			}
		}
		nonNull := panickingErrorFields(graphql.NewNonNull(graphql.String), unplaced)
		for name, nullable := range panickingErrorFields(graphql.String, unplaced) {
			t.Run(fmt.Sprintf("%T/%s", err, name), func(t *testing.T) {
				item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"bad": nullable, "required": nonNull[name]}})
				schema := mustSchema(t, graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"item": {Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
				}})})
				check(t, graphql.Do(graphql.Params{Schema: schema, RequestString: "{ item { bad } }"}), "[item bad]")
				check(t, graphql.Do(graphql.Params{Schema: schema, RequestString: "{ item { required } }"}), "[item required]")
			})
		}
		for _, name := range []string{"returned", "panicked"} {
			t.Run(fmt.Sprintf("%T/Subscribe %s", err, name), func(t *testing.T) {
				schema := mustSchema(t, graphql.SchemaConfig{
					Query:        graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.Int}}}),
					Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"event": {Type: graphql.Int, Subscribe: panickingErrorFields(graphql.Int, unplaced)[name].Resolve}}}),
				})
				results := 0
				for result := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: "subscription { event }"}) {
					results++
					check(t, result, "[event]")
				}
				if results != 1 {
					t.Errorf("%d results, want one", results)
				}
			})
		}
	}
}

// panickingTwiceError panics in Extensions with the error next.
type panickingTwiceError struct{ next error }

func (panickingTwiceError) Error() string { return "failed" }

func (e panickingTwiceError) Extensions() map[string]interface{} { panic(e.next) }

// No method of the last panic is called once the error has its fixed message.
func TestErrorsThatPanic_LastPanic(t *testing.T) {
	var reported []interface{}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query", Fields: panickingErrorFields(graphql.String, panickingTwiceError{panickingTwiceError{selfPanickingError{}}}),
		}),
		PanicHandler: func(_ context.Context, p graphql.PanicInfo) { reported = append(reported, p.Value) },
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ returned }"})
	if len(result.Errors) != 1 || result.Errors[0].Message != "graphql: an error panicked with an error that panics" {
		t.Errorf("errors = %v, want the fixed message", result.Errors)
	}
	if want := []interface{}{panickingTwiceError{selfPanickingError{}}, selfPanickingError{}}; !reflect.DeepEqual(reported, want) {
		t.Errorf("reported %v, want %v", reported, want)
	}
}

// The error of a Subscribe function is reported like that of a field.
func TestErrorsThatPanic_Subscribe(t *testing.T) {
	for _, c := range panickingErrors {
		for name, subscribe := range map[string]graphql.FieldResolveFn{
			"returned": func(graphql.ResolveParams) (interface{}, error) { return nil, c.err },
			"panicked": func(graphql.ResolveParams) (interface{}, error) { panic(c.err) },
		} {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				schema := mustSchema(t, graphql.SchemaConfig{
					Query:        graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.Int}}}),
					Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"event": {Type: graphql.Int, Subscribe: subscribe}}}),
				})
				doc, err := parser.Parse(parser.ParseParams{Source: "subscription { event }"})
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				var results []*graphql.Result
				for result := range graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: doc, Context: ctx}) {
					results = append(results, result)
				}
				if len(results) != 1 || len(results[0].Errors) != 1 || !strings.Contains(results[0].Errors[0].Message, c.want) || results[0].Errors[0].Kind() != gqlerrors.KindPanic {
					t.Errorf("results = %v, want one with the error %q", results, c.want)
					return
				}
				if err := results[0].Errors[0]; !reflect.DeepEqual(err.Path, []interface{}{"event"}) || len(err.Locations) != 1 {
					t.Errorf("path = %v, locations = %v, want those of the field", err.Path, err.Locations)
				}
			})
		}
	}
}

// An error that does not panic is reported as it was.
func TestErrorsThatPanic_OtherErrors(t *testing.T) {
	cause := errors.New("cause")
	schema := mustSchema(t, graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query", Fields: panickingErrorFields(graphql.String, fmt.Errorf("failed: %w", cause)),
	})})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ returned function concurrent batch }`})
	if len(result.Errors) != 4 {
		t.Fatalf("errors = %v, want four", result.Errors)
	}
	for _, err := range result.Errors {
		if err.Message != "failed: cause" || err.Kind() != gqlerrors.KindResolver {
			t.Errorf("error %q of kind %v, want the one of the resolver", err.Message, err.Kind())
		}
	}
}
