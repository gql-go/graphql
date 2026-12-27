package unit_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

// Each error gets the code of its kind, and one that has a code keeps it.
func TestErrorCodes(t *testing.T) {
	own := graphql.WithExtensions(errors.New("own"), map[string]interface{}{"code": "NOT_FOUND"})
	field := func(err error) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, err }}
	}
	fields := graphql.Fields{
		"plain":  field(errors.New("plain")),
		"extra":  field(graphql.WithExtensions(errors.New("extra"), map[string]interface{}{"retry": true})),
		"own":    field(own),
		"limit":  field(parser.ErrMaxTokens),
		"panics": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { panic("panics") }},
		"null":   {Type: graphql.NewNonNull(graphql.String)},
		"takes":  {Type: graphql.String, Args: graphql.FieldConfigArgument{"i": {Type: graphql.Int}}},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:          graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		ErrorPresenter: graphql.ErrorCodes,
	})
	if err != nil {
		t.Fatal(err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	code := func(code string) map[string]interface{} { return map[string]interface{}{"code": code} }
	for _, c := range []struct {
		params graphql.Params
		want   map[string]interface{}
	}{
		{graphql.Params{RequestString: `{`}, code("GRAPHQL_PARSE_FAILED")},
		{graphql.Params{RequestString: `{ missing }`}, code("GRAPHQL_VALIDATION_FAILED")},
		{graphql.Params{RequestString: `query A { plain }`, OperationName: "B"}, code("OPERATION_RESOLUTION_FAILURE")},
		{graphql.Params{RequestString: `query($i: Int!) { takes(i: $i) }`}, code("BAD_USER_INPUT")},
		{graphql.Params{RequestString: `{ plain }`, Context: ended}, code("REQUEST_CANCELLED")},
		{graphql.Params{RequestString: `{ plain }`}, code("INTERNAL_SERVER_ERROR")},
		{graphql.Params{RequestString: `{ panics }`}, code("INTERNAL_SERVER_ERROR")},
		{graphql.Params{RequestString: `{ null }`}, code("INTERNAL_SERVER_ERROR")},
		{graphql.Params{RequestString: `{ extra }`}, map[string]interface{}{"code": "INTERNAL_SERVER_ERROR", "retry": true}},
		{graphql.Params{RequestString: `{ own }`}, code("NOT_FOUND")},
		// The limit of another document, returned by a resolver.
		{graphql.Params{RequestString: `{ limit }`}, code("INTERNAL_SERVER_ERROR")},
		{graphql.Params{RequestString: `{ plain }`, ParseOptions: parser.ParseOptions{MaxTokens: 1}}, code("DOCUMENT_LIMIT_EXCEEDED")},
		{graphql.Params{RequestString: `{ plain }`, ValidationRules: []graphql.ValidationRuleFn{graphql.MaxDepthRule(0)}}, code("DOCUMENT_LIMIT_EXCEEDED")},
	} {
		c.params.Schema = schema
		result := graphql.Do(c.params)
		if len(result.Errors) != 1 || !reflect.DeepEqual(result.Errors[0].Extensions, c.want) {
			t.Errorf("%s: %+v, want one error with extensions %v", c.params.RequestString, result.Errors, c.want)
		}
	}
	unknown := gqlerrors.FormattedError{Message: "by hand", Extensions: map[string]interface{}{"a": 1}}
	if got := graphql.ErrorCodes(context.Background(), unknown).Extensions; !reflect.DeepEqual(got, map[string]interface{}{"a": 1, "code": "INTERNAL_SERVER_ERROR"}) {
		t.Errorf("an error built by hand got %v", got)
	}
	if len(unknown.Extensions) != 1 {
		t.Errorf("ErrorCodes changed the map it was given: %v", unknown.Extensions)
	}
}

type extendedTestError struct{}

func (extendedTestError) Error() string { return "extended" }

func (extendedTestError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": "INNER", "inner": true}
}

func TestWithExtensions(t *testing.T) {
	cause := errors.New("cause")
	if graphql.WithExtensions(nil, map[string]interface{}{"code": "A"}) != nil {
		t.Error("a nil error got extensions")
	}
	outer := map[string]interface{}{"code": "OUTER"}
	merged := map[string]interface{}{"code": "OUTER", "inner": true}
	for name, c := range map[string]struct {
		err  error
		want map[string]interface{}
	}{
		"plain":         {graphql.WithExtensions(cause, outer), outer},
		"extended":      {graphql.WithExtensions(extendedTestError{}, outer), merged},
		"wrapped":       {graphql.WithExtensions(fmt.Errorf("wrapping: %w", extendedTestError{}), outer), merged},
		"formatted":     {graphql.WithExtensions(gqlerrors.FormatError(extendedTestError{}), outer), merged},
		"twice":         {graphql.WithExtensions(graphql.WithExtensions(cause, map[string]interface{}{"code": "INNER", "inner": true}), outer), merged},
		"wrapped again": {fmt.Errorf("outside: %w", graphql.WithExtensions(cause, outer)), outer},
		"no extensions": {graphql.WithExtensions(cause, nil), nil},
	} {
		if got := gqlerrors.FormatError(c.err).Extensions; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: extensions %v, want %v", name, got, c.want)
		}
	}
	err := graphql.WithExtensions(fmt.Errorf("loading: %w", cause), outer)
	if err.Error() != "loading: cause" || !errors.Is(err, cause) {
		t.Errorf("%v does not stand for the error it wraps", err)
	}
	if len(outer) != 1 {
		t.Errorf("WithExtensions changed the map it was given: %v", outer)
	}
}

// A resolver may add the extensions of each item of a list to one error.
func TestWithExtensions_CostOfManyLayers(t *testing.T) {
	testutil.ExpectLinearCost(t, 1000, func(n int) func() {
		err := errors.New("cause")
		for i := range n {
			err = graphql.WithExtensions(err, map[string]interface{}{fmt.Sprint(i): i})
		}
		return func() {
			if got := len(gqlerrors.FormatError(err).Extensions); got != n {
				t.Fatalf("%d extensions, want %d", got, n)
			}
		}
	})
}
