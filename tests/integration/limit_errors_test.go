package integration_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
)

var limitSentinels = []error{parser.ErrMaxTokens, parser.ErrMaxDepth, graphql.ErrMaxMergedFields, graphql.ErrMaxFragmentVisits, graphql.ErrMaxErrors}

// limitCase is a request that goes past one limit, the sentinel it must match
// and the message of its error.
type limitCase struct {
	name       string
	query      string
	parse      parser.ParseOptions
	validation graphql.ValidationOptions
	sentinel   error
	message    string
}

var limitCases = []limitCase{
	{"MaxTokens", "{ dog { name } }", parser.ParseOptions{MaxTokens: 3}, graphql.ValidationOptions{}, parser.ErrMaxTokens, "Document contains more than 3 tokens. Parsing aborted."},
	{"MaxDepth", "{ dog { name } }", parser.ParseOptions{MaxDepth: 1}, graphql.ValidationOptions{}, parser.ErrMaxDepth, "Document contains more than 1 levels of nesting. Parsing aborted."},
	{"MaxMergedFields", aliasesOfOneFragment(20), parser.ParseOptions{}, limited, graphql.ErrMaxMergedFields, "Validating the document examines more than 100 fields; it is too costly to validate."},
	{
		"MaxFragmentVisits", "query A($a: Boolean!) { ...F } query B($a: Boolean!) { ...F } fragment F on Query { dog { name @include(if: $a) } }",
		parser.ParseOptions{}, graphql.ValidationOptions{MaxFragmentVisits: 3}, graphql.ErrMaxFragmentVisits,
		"Validating the operations of the document visits its fragments more than 3 times; it is too costly to validate.",
	},
	{"MaxErrors", unknownFields(3), parser.ParseOptions{}, graphql.ValidationOptions{MaxErrors: 2}, graphql.ErrMaxErrors, tooManyErrors},
}

// checkLimitErrors checks that exactly one of errs matches the sentinel of c,
// with its message, through FormatError, FormatErrors and ErrorsJoined too,
// and that the others match no limit.
func checkLimitErrors(t *testing.T, path string, c limitCase, errs []gqlerrors.FormattedError) {
	t.Helper()
	var matched int
	for _, err := range errs {
		if !errors.Is(err, c.sentinel) {
			for _, sentinel := range append(limitSentinels, gqlerrors.ErrLimit) {
				if errors.Is(err, sentinel) {
					t.Errorf("%s: %q matches %v", path, err.Message, sentinel)
				}
			}
			continue
		}
		matched++
		if !strings.Contains(err.Message, c.message) {
			t.Errorf("%s: the error matching %v reads %q", path, c.sentinel, err.Message)
		}
		if !errors.Is(err, gqlerrors.ErrLimit) {
			t.Errorf("%s: %q does not match ErrLimit", path, err.Message)
		}
		for _, other := range limitSentinels {
			if other != c.sentinel && errors.Is(err, other) {
				t.Errorf("%s: %q also matches %v", path, err.Message, other)
			}
		}
		if again := gqlerrors.FormatError(err); !errors.Is(again, c.sentinel) {
			t.Errorf("%s: FormatError loses %v", path, c.sentinel)
		}
		if again := gqlerrors.FormatErrors(err); !errors.Is(again[0], c.sentinel) {
			t.Errorf("%s: FormatErrors loses %v", path, c.sentinel)
		}
	}
	if matched != 1 {
		t.Errorf("%s: %d errors match %v, want 1: %v", path, matched, c.sentinel, errs)
	}
	if joined := (&graphql.Result{Errors: errs}).ErrorsJoined(); !errors.Is(joined, c.sentinel) {
		t.Errorf("%s: ErrorsJoined loses %v", path, c.sentinel)
	}
}

func TestLimitErrors(t *testing.T) {
	schema := mergedFieldsSchema(t)
	for _, c := range limitCases {
		t.Run(c.name, func(t *testing.T) {
			r := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, ParseOptions: c.parse, ValidationOptions: c.validation})
			checkLimitErrors(t, "Do", c, r.Errors)

			cache := graphql.NewPlanCache(graphql.PlanCacheOptions{ParseOptions: c.parse, ValidationOptions: c.validation})
			checkLimitErrors(t, "PlanCache.Get", c, cache.Get(&schema, c.query, "").Errors)
			checkLimitErrors(t, "PlanCache.Get cached", c, cache.Get(&schema, c.query, "").Errors)

			shared := graphql.NewPlanCache(graphql.PlanCacheOptions{})
			for _, path := range []string{"Params.PlanCache", "Params.PlanCache cached"} {
				r := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, ParseOptions: c.parse, ValidationOptions: c.validation, PlanCache: shared})
				checkLimitErrors(t, path, c, r.Errors)
			}
		})
	}
}

// TestLimitErrorsCause checks that the limit errors keep the cause they had
// before they matched a sentinel, which the error presenter of the errors
// guide uses to tell document errors from internal ones: no OriginalError on
// the located error, and Cause returning it.
func TestLimitErrorsCause(t *testing.T) {
	schema := mergedFieldsSchema(t)
	for _, c := range limitCases {
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, ParseOptions: c.parse, ValidationOptions: c.validation})
		err := r.Errors[len(r.Errors)-1]
		if c.sentinel == graphql.ErrMaxErrors {
			if _, ok := err.Cause().(*gqlerrors.Error); ok || err.Cause().Error() != tooManyErrors || err.OriginalError() != err.Cause() {
				t.Errorf("%s: cause %#v", c.name, err.Cause())
			}
			continue
		}
		located, ok := err.OriginalError().(*gqlerrors.Error)
		if !ok || located.OriginalError != nil || err.Cause() != error(located) {
			t.Errorf("%s: original error %#v, cause %#v", c.name, err.OriginalError(), err.Cause())
		}
	}
}

// TestLimitErrorsFirstErrors checks that the errors before the one about
// MaxErrors keep their own identity.
func TestLimitErrorsFirstErrors(t *testing.T) {
	schema := mergedFieldsSchema(t)
	r := validateWith(t, &schema, unknownFields(3), graphql.ValidationOptions{MaxErrors: 2})
	if len(r.Errors) != 3 {
		t.Fatalf("got %v", r.Errors)
	}
	for _, err := range r.Errors[:2] {
		if errors.Is(err, gqlerrors.ErrLimit) {
			t.Errorf("%q matches ErrLimit", err.Message)
		}
	}
	if err := r.Errors[2]; err.Message != tooManyErrors || len(err.Locations) != 0 || err.Locations == nil || err.Path != nil || err.Extensions != nil {
		t.Errorf("the last error changed: %#v", err)
	}
}

// TestLimitErrorsNotOtherErrors checks that a syntax error and a validation
// error that no limit caused match none of the sentinels.
func TestLimitErrorsNotOtherErrors(t *testing.T) {
	schema := mergedFieldsSchema(t)
	for _, query := range []string{"{ dog { name }", "{ dog { unknown } }"} {
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ParseOptions: parser.ParseOptions{MaxTokens: 100, MaxDepth: 10}})
		if len(r.Errors) != 1 {
			t.Fatalf("%s: %v", query, r.Errors)
		}
		for _, sentinel := range append(limitSentinels, gqlerrors.ErrLimit) {
			if errors.Is(r.Errors[0], sentinel) || errors.Is(r.ErrorsJoined(), sentinel) {
				t.Errorf("%s: %q matches %v", query, r.Errors[0].Message, sentinel)
			}
		}
	}
}

func TestLimitSentinelsMatchErrLimit(t *testing.T) {
	for _, sentinel := range limitSentinels {
		if !errors.Is(sentinel, gqlerrors.ErrLimit) {
			t.Errorf("%v does not match ErrLimit", sentinel)
		}
	}
}

// TestLimitErrorsFromResolver checks what the parser limits guide says of a
// resolver that returns a limit error of its own call to parser.Parse: it
// matches, with the field's path when the resolver wraps it, and without one
// when it returns the *gqlerrors.Error as it is.
func TestLimitErrorsFromResolver(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"filter": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				_, err := parser.Parse(parser.ParseParams{Source: "{ a b c }", Options: parser.ParseOptions{MaxTokens: 2}})
				if wrap {
					return nil, fmt.Errorf("parsing the filter: %w", err)
				}
				return nil, err
			}},
		}})})
		if err != nil {
			t.Fatal(err)
		}
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ filter }"})
		if len(r.Errors) != 1 || !errors.Is(r.Errors[0], parser.ErrMaxTokens) {
			t.Fatalf("wrapped %v: %v", wrap, r.Errors)
		}
		if hasPath := len(r.Errors[0].Path) > 0; hasPath != wrap {
			t.Errorf("wrapped %v: path %v", wrap, r.Errors[0].Path)
		}
	}
}

// TestLimitErrorsNilFormattedError checks that a nil *FormattedError in the
// chain of an error does not make errors.Is panic, through ErrorsJoined or
// through the Is method of the FormattedError around it.
func TestLimitErrorsNilFormattedError(t *testing.T) {
	var nilFormatted *gqlerrors.FormattedError
	r := graphql.Result{Errors: gqlerrors.FormatErrors(&gqlerrors.Error{Message: "outer", OriginalError: nilFormatted})}
	for _, target := range []error{io.EOF, gqlerrors.ErrLimit, parser.ErrMaxTokens} {
		if errors.Is(r.ErrorsJoined(), target) || errors.Is(r.Errors[0], target) {
			t.Errorf("matches %v", target)
		}
	}
}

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

// limited is a limit on merged fields that aliasesOfOneFragment(20) exceeds.
var limited = graphql.ValidationOptions{MaxMergedFields: 100}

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
