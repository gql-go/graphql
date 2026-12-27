package integration_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

const internalError = "Internal server error"

var errSecret = errors.New("secret")

type delegatingMarshaler struct{}

func (delegatingMarshaler) MarshalJSON() ([]byte, error) {
	return nil, graphql.Int64.Serialize("secret").(error)
}

type panickingMarshaler struct{}

func (panickingMarshaler) MarshalJSON() ([]byte, error) { panic("secret") }

// maskedSchema has a field for each way in which an error may carry a secret.
func maskedSchema(t *testing.T, config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	// The input of the scalar chooses how it fails.
	fail := func(v interface{}) interface{} {
		switch v {
		case "marked":
			panic(graphql.WrapClientError(errSecret, "not a date"))
		case "delegated":
			graphql.Int64.ParseValue(float64(1 << 60))
		case "same":
			panic(graphql.NewClientError("not a date"))
		}
		panic(errSecret)
	}
	date := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Date",
		Serialize:    fail,
		ParseValue:   fail,
		ParseLiteral: func(v ast.Value) interface{} { return fail(v.GetValue()) },
	})
	returns := func(value interface{}, err error) graphql.FieldResolveFn {
		return func(graphql.ResolveParams) (interface{}, error) { return value, err }
	}
	panics := func(value interface{}) graphql.FieldResolveFn {
		return func(graphql.ResolveParams) (interface{}, error) { panic(value) }
	}
	extended := graphql.WithExtensions(errSecret, map[string]interface{}{"host": "secret"})
	marked := graphql.WrapClientError(errSecret, "not found")
	loader := graphql.NewLoader(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		if keys[0] == "count" {
			return nil
		}
		return []graphql.LoaderResult[string]{{Err: map[string]error{"plain": errSecret, "marked": marked}[keys[0]]}}
	})
	load := func(key string) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) { return loader.Load(p, key) }
	}
	batch := func(results ...graphql.BatchResult) graphql.BatchResolveFn {
		return func([]graphql.ResolveParams) []graphql.BatchResult { return results }
	}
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
	other := graphql.NewObject(graphql.ObjectConfig{Name: "Secret", Fields: graphql.Fields{"name": {Type: graphql.String}}})
	impossible := graphql.NewUnion(graphql.UnionConfig{
		Name:        "Impossible",
		Types:       []*graphql.Object{typed},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return other },
	})
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"ok":           {Type: graphql.String, Resolve: returns("ok", nil)},
		"plain":        {Type: graphql.String, Resolve: returns(nil, extended)},
		"marked":       {Type: graphql.String, Resolve: returns(nil, graphql.WithExtensions(marked, map[string]interface{}{"code": "NOT_FOUND"}))},
		"wrapped":      {Type: graphql.String, Resolve: returns(nil, fmt.Errorf("secret: %w", marked))},
		"joined":       {Type: graphql.String, Resolve: returns(nil, errors.Join(errSecret, marked))},
		"panics":       {Type: graphql.String, Resolve: panics("secret")},
		"panicsMarked": {Type: graphql.String, Resolve: panics(marked)},
		"delegates": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return graphql.Int64.Serialize("secret"), nil
		}},
		"marshals":       {Type: graphql.JSON, Resolve: returns(panickingMarshaler{}, nil)},
		"marshalsScalar": {Type: graphql.JSON, Resolve: returns(delegatingMarshaler{}, nil)},
		"int64Marshals":  {Type: graphql.Int64, Resolve: returns(delegatingMarshaler{}, nil)},
		"serialize":      {Type: date, Resolve: returns("secret", nil)},
		"serializeKnown": {Type: date, Resolve: returns("marked", nil)},
		"loaded":         {Type: graphql.String, Resolve: load("plain")},
		"loadedMarked":   {Type: graphql.String, Resolve: load("marked")},
		"loadedCount":    {Type: graphql.String, Resolve: load("count")},
		"batched":        {Type: graphql.String, BatchResolve: batch(graphql.BatchResult{Err: errSecret})},
		"batchedMarked":  {Type: graphql.String, BatchResolve: batch(graphql.BatchResult{Err: marked})},
		"batchedCount":   {Type: graphql.String, BatchResolve: batch()},
		"null":           {Type: graphql.NewNonNull(graphql.String), Resolve: returns(nil, nil)},
		"notList":        {Type: graphql.NewList(graphql.String), Resolve: returns("secret", nil)},
		"abstract":       {Type: named, Resolve: returns("secret", nil)},
		"impossible":     {Type: impossible, Resolve: returns("secret", nil)},
		"typed":          {Type: typed, Resolve: returns("secret", nil)},
		"int64":          {Type: graphql.Int64, Resolve: returns("secret", nil)},
		"int":            {Type: graphql.Int, Resolve: returns("secret", nil)},
		"takes": {Type: graphql.String, Resolve: returns("ok", nil), Args: graphql.FieldConfigArgument{
			"i": {Type: graphql.Int64}, "d": {Type: date}, "ds": {Type: graphql.NewList(date)}, "j": {Type: graphql.JSON},
		}},
	}})
	config.Serialization = graphql.SerializationConfig{Mode: graphql.SerializationStrict}
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// What clients see of each error, with everything hidden and with panics only.
func TestMaskErrors(t *testing.T) {
	keep := "\x00" // the message of the request without a presenter
	literal := func(value, rest string) string {
		return fmt.Sprintf("Argument \"d\" has invalid value %[1]s.\nExpected type \"Date\", found %[1]s%[2]s", value, rest)
	}
	date := func(value string) map[string]interface{} { return map[string]interface{}{"d": value} }
	cases := []struct {
		query         string
		variables     map[string]interface{}
		want          string
		wantPanicOnly string
		hidden        bool
	}{
		{query: `{`, want: keep, wantPanicOnly: keep},
		{query: `{ missing }`, want: keep, wantPanicOnly: keep},
		{query: `query A { ok } query B { ok }`, want: keep, wantPanicOnly: keep},
		{query: `query($i: Int64) { takes(i: $i) }`, variables: map[string]interface{}{"i": "x"}, want: keep, wantPanicOnly: keep},
		{query: `query($i: Int64) { takes(i: $i) }`, variables: map[string]interface{}{"i": float64(1 << 60)}, want: keep, wantPanicOnly: keep},
		{query: `query($x: Int) { takes(j: {a: $x}) }`, variables: map[string]interface{}{"x": 1}, want: keep, wantPanicOnly: keep},
		{query: `{ null }`, want: keep, wantPanicOnly: keep},
		{query: `{ notList }`, want: keep, wantPanicOnly: keep},

		{query: `{ plain }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ loaded }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ loadedCount }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ batched }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ batchedCount }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ abstract { name } }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ impossible { ... on Typed { name } } }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ typed { name } }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ int64 }`, want: internalError, wantPanicOnly: keep, hidden: true},
		{query: `{ int }`, want: internalError, wantPanicOnly: keep, hidden: true},

		{query: `{ marked }`, want: "not found", wantPanicOnly: keep},
		{query: `{ wrapped }`, want: "not found", wantPanicOnly: keep},
		{query: `{ joined }`, want: "not found", wantPanicOnly: keep},
		{query: `{ loadedMarked }`, want: "not found", wantPanicOnly: keep},
		{query: `{ batchedMarked }`, want: "not found", wantPanicOnly: keep},

		{query: `{ panics }`, want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `{ panicsMarked }`, want: "not found", wantPanicOnly: "not found"},
		{query: `{ delegates }`, want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `{ marshalsScalar }`, want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `{ int64Marshals }`, want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `{ marshals }`, want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `{ serialize }`, want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `{ serializeKnown }`, want: "not a date", wantPanicOnly: "not a date"},
		{query: `query($d: Date) { takes(d: $d) }`, variables: date("x"), want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `query($d: Date) { takes(d: $d) }`, variables: date("marked"), want: "not a date", wantPanicOnly: "not a date"},
		{query: `query($d: Date) { takes(d: $d) }`, variables: date("delegated"), want: internalError, wantPanicOnly: internalError, hidden: true},
		{query: `{ takes(d: "delegated") }`, want: literal(`"delegated"`, "."), wantPanicOnly: literal(`"delegated"`, "."), hidden: true},
		{query: `{ takes(d: "x") }`, want: literal(`"x"`, "."), wantPanicOnly: literal(`"x"`, "."), hidden: true},
		{query: `{ takes(d: "marked") }`, want: literal(`"marked"`, "; not a date"), wantPanicOnly: literal(`"marked"`, "; not a date")},
		{query: `{ takes(d: "same") }`, want: literal(`"same"`, "; not a date"), wantPanicOnly: literal(`"same"`, "; not a date")},
		{
			query:         `{ takes(ds: ["x", "marked"]) }`,
			want:          "Argument \"ds\" has invalid value [\"x\", \"marked\"].\nIn element #0: Expected type \"Date\", found \"x\".\nIn element #1: Expected type \"Date\", found \"marked\"; not a date",
			wantPanicOnly: "Argument \"ds\" has invalid value [\"x\", \"marked\"].\nIn element #0: Expected type \"Date\", found \"x\".\nIn element #1: Expected type \"Date\", found \"marked\"; not a date",
			hidden:        true,
		},
		{
			query:         `query($d: Date = "x") { takes(d: $d) }`,
			want:          "Variable \"$d\" has invalid default value: \"x\".\nExpected type \"Date\", found \"x\".",
			wantPanicOnly: "Variable \"$d\" has invalid default value: \"x\".\nExpected type \"Date\", found \"x\".",
			hidden:        true,
		},
	}
	schema := maskedSchema(t, graphql.SchemaConfig{})
	for _, panicsOnly := range []bool{false, true} {
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		for _, c := range cases {
			params := graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables}
			plain := graphql.Do(params)
			if len(plain.Errors) != 1 {
				t.Fatalf("%s: errors %v, want one", c.query, plain.Errors)
			}
			original := plain.Errors[0]
			want := c.want
			if panicsOnly {
				want = c.wantPanicOnly
			}
			hides := c.hidden && want != keep
			if want == keep {
				want = original.Message
			}
			var logged []gqlerrors.FormattedError
			params.ErrorPresenter = graphql.MaskErrors(graphql.MaskErrorsConfig{
				PanicsOnly: panicsOnly,
				Hidden:     func(_ context.Context, err gqlerrors.FormattedError) { logged = append(logged, err) },
			})
			cached := params
			cached.PlanCache = cache
			for way, p := range map[string]graphql.Params{"alone": params, "cache": cached, "cache again": cached} {
				logged = nil
				result := graphql.Do(p)
				if len(result.Errors) != 1 {
					t.Fatalf("%s: errors %v, want one", c.query, result.Errors)
				}
				got := result.Errors[0]
				if got.Message != want {
					t.Errorf("panics only %v, %s, %s: got %q, want %q", panicsOnly, way, c.query, got.Message, want)
				}
				if !reflect.DeepEqual(got.Path, original.Path) || !reflect.DeepEqual(got.Locations, original.Locations) || got.Kind() != original.Kind() {
					t.Errorf("panics only %v, %s, %s: got %+v, want the place and kind of %+v", panicsOnly, way, c.query, got, original)
				}
				wantLogged := 0
				if hides {
					wantLogged = 1
				}
				if len(logged) != wantLogged || hides && logged[0].Message != original.Message {
					t.Errorf("panics only %v, %s, %s: Hidden received %v, want %d calls", panicsOnly, way, c.query, logged, wantLogged)
				}
				if want == internalError && got.Extensions != nil {
					t.Errorf("%s: a hidden error kept the extensions %v", c.query, got.Extensions)
				}
				if !panicsOnly && (strings.Contains(strings.ToLower(got.Message), "secret") || c.hidden && strings.Contains(got.Message, "115292150")) {
					t.Errorf("%s: the message %q leaks", c.query, got.Message)
				}
			}
		}
	}
}

// The presenter keeps the extensions of a marked error, and ErrorCodes after it
// gives a code to a hidden one.
func TestMaskErrors_WithErrorCodes(t *testing.T) {
	present := graphql.ErrorPresenters(graphql.MaskErrors(graphql.MaskErrorsConfig{}), graphql.ErrorCodes)
	schema := maskedSchema(t, graphql.SchemaConfig{ErrorPresenter: present})
	for query, code := range map[string]string{`{ marked }`: "NOT_FOUND", `{ plain }`: "INTERNAL_SERVER_ERROR", `{ missing }`: "GRAPHQL_VALIDATION_FAILED"} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		if want := map[string]interface{}{"code": code}; len(result.Errors) != 1 || !reflect.DeepEqual(result.Errors[0].Extensions, want) {
			t.Errorf("%s: %+v, want the extensions %v", query, result.Errors, want)
		}
	}
	before := graphql.ErrorPresenters(func(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
		err.Extensions = map[string]interface{}{"original": err.Message}
		return err
	}, graphql.MaskErrors(graphql.MaskErrorsConfig{}))
	for _, query := range []string{`{ plain }`, `{ takes(d: "x") }`, `{ takes(d: "marked") }`} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, ErrorPresenter: before})
		if len(result.Errors) != 1 || result.Errors[0].Extensions != nil {
			t.Errorf("%s: %+v, want no extensions", query, result.Errors)
		}
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ plain }`})
	if !errors.Is(result.ErrorsJoined(), errSecret) {
		t.Error("the cause of a hidden error is lost")
	}
}

func TestMaskErrors_Subscribe(t *testing.T) {
	fail := func(err error) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Subscribe: func(graphql.ResolveParams) (interface{}, error) { return nil, err }}
	}
	schema := maskedSchema(t, graphql.SchemaConfig{
		ErrorPresenter: graphql.MaskErrors(graphql.MaskErrorsConfig{}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"plain":  fail(errSecret),
			"marked": fail(graphql.WrapClientError(errSecret, "not found")),
			"panics": {Type: graphql.String, Subscribe: func(graphql.ResolveParams) (interface{}, error) { panic("secret") }},
			"event": {
				Type: graphql.String,
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					events := make(chan interface{}, 1)
					events <- 1
					close(events)
					return events, nil
				},
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errSecret },
			},
		}}),
	})
	for field, want := range map[string]string{"plain": internalError, "marked": "not found", "panics": internalError, "event": internalError} {
		result := <-graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { ` + field + ` }`})
		if len(result.Errors) != 1 || result.Errors[0].Message != want {
			t.Errorf("%s: %v, want %q", field, result.Errors, want)
		}
	}
}

func TestMaskErrors_ExtensionHookAndContext(t *testing.T) {
	present := graphql.MaskErrors(graphql.MaskErrorsConfig{})
	for _, present := range []graphql.ErrorPresenter{present, graphql.MaskErrors(graphql.MaskErrorsConfig{PanicsOnly: true})} {
		hooked := maskedSchema(t, graphql.SchemaConfig{Extensions: []graphql.Extension{failingExtension{}}, ErrorPresenter: present})
		if result := graphql.Do(graphql.Params{Schema: hooked, RequestString: `{ ok }`}); len(result.Errors) != 1 || result.Errors[0].Message != internalError {
			t.Errorf("a hook that panics: %v, want it hidden", result.Errors)
		}
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	schema := maskedSchema(t, graphql.SchemaConfig{ErrorPresenter: present})
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ok }`, Context: ended}); len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
		t.Errorf("a context that ended: %v, want its error", result.Errors)
	}
}

// A document that was not validated reaches the scalar during execution, and its
// panic is a field error.
func TestMaskErrors_ExecuteUnvalidated(t *testing.T) {
	schema := maskedSchema(t, graphql.SchemaConfig{ErrorPresenter: graphql.MaskErrors(graphql.MaskErrorsConfig{PanicsOnly: true})})
	for value, want := range map[string]string{"x": internalError, "marked": "not a date"} {
		document, err := parser.Parse(parser.ParseParams{Source: `{ ok takes(d: "` + value + `") }`})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
		if len(result.Errors) != 1 {
			t.Fatalf("%s: errors %v, want one", value, result.Errors)
		}
		got := result.Errors[0]
		if got.Message != want || !reflect.DeepEqual(got.Path, []interface{}{"takes"}) || len(got.Locations) != 1 || got.Locations[0].Column != 6 {
			t.Errorf("%s: got %+v, want %q at the field", value, got, want)
		}
		if wantData := map[string]interface{}{"ok": "ok", "takes": nil}; !reflect.DeepEqual(result.Data, wantData) {
			t.Errorf("%s: data %v, want %v", value, result.Data, wantData)
		}
	}
}

type countedClientError struct{ asked *int }

func (countedClientError) Error() string { return "secret" }

func (e countedClientError) ClientMessage() string { *e.asked++; return "not a date" }

// Without the presenter, validation does not ask an error for its message.
func TestMaskErrors_AsksOnlyWhenInstalled(t *testing.T) {
	asked := 0
	date := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Date",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { panic(countedClientError{&asked}) },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"d": {Type: date}}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	params := graphql.Params{Schema: schema, RequestString: `{ f(d: "x") }`}
	graphql.Do(params)
	if asked != 0 {
		t.Errorf("asked %d times without a presenter", asked)
	}
	params.ErrorPresenter = graphql.MaskErrors(graphql.MaskErrorsConfig{})
	if result := graphql.Do(params); asked != 1 || !strings.HasSuffix(result.Errors[0].Message, "; not a date") {
		t.Errorf("asked %d times, got %v", asked, result.Errors)
	}
}

// Past the limit of messages for one value, the last one is not of a scalar.
func TestMaskErrors_ManyLiterals(t *testing.T) {
	schema := maskedSchema(t, graphql.SchemaConfig{ErrorPresenter: graphql.MaskErrors(graphql.MaskErrorsConfig{})})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ takes(ds: [` + strings.Repeat(`"x" `, 60) + `]) }`})
	if len(result.Errors) != 1 {
		t.Fatalf("got %v, want one error", result.Errors)
	}
	lines := strings.Split(result.Errors[0].Message, "\n")
	if len(lines) != 52 || lines[50] != `In element #49: Expected type "Date", found "x".` || !strings.HasPrefix(lines[51], "Too many errors") {
		t.Errorf("got %d lines, want 52 that end with the limit: %q", len(lines), result.Errors[0].Message)
	}
}
