package gqlerrors_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/source"
	"github.com/gql-go/graphql/testutil"
)

type codedError struct{ code string }

func (e *codedError) Error() string { return "coded " + e.code }

func (e *codedError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": e.code}
}

// emptyCoded has no extensions of its own and wraps an error that may.
type emptyCoded struct{ err error }

func (e emptyCoded) Error() string { return "empty" }

func (e emptyCoded) Extensions() map[string]interface{} { return nil }

func (e emptyCoded) Unwrap() error { return e.err }

// wrapper wraps an error with a message of its own, so that a nil error
// pointer inside is not asked for its message.
type wrapper struct{ err error }

func (w wrapper) Error() string { return "wrapper" }

func (w wrapper) Unwrap() error { return w.err }

// Extensions are found along the chain of the original error, through the
// application's %w wrapping, joined errors and the located errors of the
// executor, outermost first.
func TestFormatError_WrappedExtensions(t *testing.T) {
	coded := &codedError{code: "NOT_FOUND"}
	want := map[string]interface{}{"code": "NOT_FOUND"}
	for name, err := range map[string]error{
		"wrapped":          fmt.Errorf("loading: %w", coded),
		"twice wrapped":    fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", coded)),
		"joined":           errors.Join(errors.New("first"), coded),
		"located":          gqlerrors.NewError("located", nil, "", nil, nil, fmt.Errorf("w: %w", coded)),
		"located by value": *gqlerrors.NewError("located", nil, "", nil, nil, fmt.Errorf("w: %w", coded)),
		"formatted inside": fmt.Errorf("w: %w", gqlerrors.FormatError(coded)),
		"empty extended":   emptyCoded{fmt.Errorf("w: %w", coded)},
	} {
		if got := gqlerrors.FormatError(err).Extensions; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: extensions %v", name, got)
		}
	}
	// The outermost extensions win.
	outer := gqlerrors.FormattedError{Message: "m", Extensions: map[string]interface{}{"code": "OUTER"}}
	if got := gqlerrors.FormatError(fmt.Errorf("w: %w", outer)).Extensions["code"]; got != "OUTER" {
		t.Errorf("outermost: %v", got)
	}
	var nilFormatted *gqlerrors.FormattedError
	var nilLocated *gqlerrors.Error
	for name, err := range map[string]error{
		"plain":               errors.New("plain"),
		"nil formatted":       wrapper{nilFormatted},
		"nil located":         wrapper{nilLocated},
		"located no original": gqlerrors.NewError("located", nil, "", nil, nil, nil),
		"joined, none":        errors.Join(errors.New("a"), errors.New("b")),
		"empty extended":      emptyCoded{errors.New("plain")},
	} {
		if got := gqlerrors.FormatError(err).Extensions; got != nil {
			t.Errorf("%s: extensions %v", name, got)
		}
	}
}

// Cause returns the error under the located error, which errors.As reaches
// through the application's wrapping; the gqlerrors types themselves do not
// unwrap.
func TestFormattedError_Cause(t *testing.T) {
	coded := &codedError{code: "X"}
	resolverErr := fmt.Errorf("loading: %w", coded)
	located := gqlerrors.NewError("loading", nil, "", nil, nil, resolverErr)
	formatted := gqlerrors.FormatError(gqlerrors.NewError("outer", nil, "", nil, nil, located))
	if formatted.Cause() != resolverErr {
		t.Errorf("cause %v", formatted.Cause())
	}
	var target *codedError
	if !errors.As(formatted.Cause(), &target) || target != coded {
		t.Error("errors.As must reach the application error through Cause")
	}
	if errors.As(formatted, &target) || errors.Is(formatted, coded) {
		t.Error("the formatted error itself must not unwrap")
	}
	byValue := gqlerrors.FormatError(gqlerrors.NewError("outer", nil, "", nil, nil,
		*gqlerrors.NewError("v", nil, "", nil, nil, resolverErr)))
	if byValue.Cause() != resolverErr {
		t.Errorf("by value: %v", byValue.Cause())
	}
	// The executor panics with formatted errors, which it then locates again.
	layered := gqlerrors.NewError("outer", nil, "", nil, nil,
		gqlerrors.FormatError(gqlerrors.NewError("inner", nil, "", nil, nil, resolverErr)))
	if got := gqlerrors.FormatError(layered).Cause(); got != resolverErr {
		t.Errorf("layered: %v", got)
	}
	inner := gqlerrors.FormatError(resolverErr)
	if got := gqlerrors.FormatError(gqlerrors.NewError("outer", nil, "", nil, nil, &inner)).Cause(); got != resolverErr {
		t.Errorf("formatted pointer: %v", got)
	}
	var nilFormatted *gqlerrors.FormattedError
	var nilLocated *gqlerrors.Error
	for _, err := range []error{nilFormatted, nilLocated} {
		if got := gqlerrors.FormatError(gqlerrors.NewError("outer", nil, "", nil, nil, err)).Cause(); got != err {
			t.Errorf("nil %T: %v", err, got)
		}
	}
	noOriginal := gqlerrors.NewError("validation", nil, "", nil, nil, nil)
	if got := gqlerrors.FormatError(noOriginal).Cause(); got != noOriginal {
		t.Errorf("no original: %v", got)
	}
	plain := errors.New("plain")
	if gqlerrors.FormatError(plain).Cause() != plain {
		t.Error("a plain error is its own cause")
	}
	if (gqlerrors.FormattedError{Message: "by hand"}).Cause() != nil {
		t.Error("a FormattedError built by hand has no cause")
	}
}

type sampleExtensionError struct{}

func (sampleExtensionError) Error() string { return "resolver failed" }
func (sampleExtensionError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": "SAMPLE"}
}

func TestResolverErrorExtensionsSurviveFormatting(t *testing.T) {
	formatted := gqlerrors.FormattedError{
		Message:    "resolver failed",
		Extensions: map[string]interface{}{"code": "SAMPLE"},
	}
	cases := []struct {
		name    string
		resolve graphql.FieldResolveFn
	}{
		{"thunk returns extended error", func(graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) { return nil, sampleExtensionError{} }, nil
		}},
		{"resolver returns formatted error", func(graphql.ResolveParams) (interface{}, error) {
			return nil, formatted
		}},
		{"resolver panics with formatted error pointer", func(graphql.ResolveParams) (interface{}, error) {
			panic(&formatted)
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			schema, err := graphql.NewSchema(graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{
					Name: "Root",
					Fields: graphql.Fields{
						"broken": {Type: graphql.String, Resolve: test.resolve},
					},
				}),
			})
			if err != nil {
				t.Fatal(err)
			}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ alias: broken }"})
			if len(result.Errors) != 1 {
				t.Fatalf("errors = %+v, want one", result.Errors)
			}
			got := result.Errors[0]
			if got.Message != formatted.Message || !reflect.DeepEqual(got.Path, []interface{}{"alias"}) || len(got.Locations) != 1 {
				t.Errorf("unexpected located error: %+v", got)
			}
			if !reflect.DeepEqual(got.Extensions, formatted.Extensions) {
				t.Errorf("extensions = %#v, want %#v", got.Extensions, formatted.Extensions)
			}
		})
	}
}

// TestFormatErrorsCostIsLinear locates and formats errors in a document of
// one line per error, at two sizes, and requires the cost to grow linearly.
func TestFormatErrorsCostIsLinear(t *testing.T) {
	testutil.ExpectLinearCost(t, 20000, func(n int) func() {
		body := strings.Repeat("{ a }\n", n)
		src := source.NewSource(&source.Source{Body: []byte(body)})
		cause := errors.New("cause")
		return func() {
			errs := make([]error, n)
			for i := range errs {
				errs[i] = gqlerrors.NewErrorWithPath(fmt.Sprintf("error %d", i), nil, "", src, []int{6*i + 2},
					[]interface{}{"items", i, "a"}, cause)
			}
			formatted := gqlerrors.FormatErrors(errs...)
			if len(formatted) != n {
				t.Fatalf("size %d: %d errors", n, len(formatted))
			}
			if last := formatted[n-1].Locations; len(last) != 1 || last[0].Line != n {
				t.Fatalf("size %d: the last error is at %v", n, last)
			}
		}
	})
}
