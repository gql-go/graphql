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
)

type presenterKey struct{}

type presenterCodedError struct{ code string }

func (e *presenterCodedError) Error() string { return "coded " + e.code }

func (e *presenterCodedError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": e.code}
}

// presenterSchema has fields that fail in each of the ways a field can.
func presenterSchema(t *testing.T, presenter graphql.ErrorPresenter) graphql.Schema {
	t.Helper()
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"ok": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return "ok", nil
		}},
		"fails": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return nil, fmt.Errorf("loading: %w", &presenterCodedError{code: "NOT_FOUND"})
		}},
		"thunk": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) {
				return nil, fmt.Errorf("later: %w", &presenterCodedError{code: "LATER"})
			}, nil
		}},
		"panics": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			panic("boom")
		}},
		"required": {Type: graphql.NewNonNull(graphql.String), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return nil, nil
		}},
		"echo": {
			Type: graphql.Int,
			Args: graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Args["n"], nil
			},
		},
	}})
	subscription := graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
		"events": {
			Type: graphql.String,
			Subscribe: func(graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 2)
				c <- "first"
				c <- "second"
				close(c)
				return c, nil
			},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return nil, errors.New("event " + p.Source.(string))
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:          query,
		Subscription:   subscription,
		ErrorPresenter: presenter,
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// mask hides every message and keeps the code of the cause, as an
// application would for its clients.
func mask(prefix string) graphql.ErrorPresenter {
	return func(ctx context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
		code := "INTERNAL"
		var coded *presenterCodedError
		if errors.As(err.Cause(), &coded) {
			code = coded.code
		}
		err.Message = prefix + ": " + code
		if v, ok := ctx.Value(presenterKey{}).(string); ok {
			err.Message += " " + v
		}
		err.Extensions = map[string]interface{}{"code": code}
		return err
	}
}

func messages(result *graphql.Result) []string {
	var out []string
	for _, err := range result.Errors {
		out = append(out, err.Message)
	}
	return out
}

func TestErrorPresenter_EntryPoints(t *testing.T) {
	schema := presenterSchema(t, mask("schema"))
	request := `{ ok fails }`
	ast, err := parser.Parse(parser.ParseParams{Source: request})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, ast, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), presenterKey{}, "ctx")
	want := []string{"schema: NOT_FOUND ctx"}
	for name, result := range map[string]*graphql.Result{
		"Do":          graphql.Do(graphql.Params{Schema: schema, RequestString: request, Context: ctx}),
		"Execute":     graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: ast, Context: ctx}),
		"ExecutePlan": graphql.ExecutePlan(plan, graphql.ExecuteParams{Context: ctx}),
	} {
		if got := messages(result); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", name, got)
		}
		if result.Errors[0].Extensions["code"] != "NOT_FOUND" || len(result.Errors[0].Path) != 1 {
			t.Errorf("%s: %+v", name, result.Errors[0])
		}
		if !reflect.DeepEqual(result.Data, map[string]interface{}{"ok": "ok", "fails": nil}) {
			t.Errorf("%s: data %v", name, result.Data)
		}
	}
	// Without a context, the presenter receives Background.
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: ast})
	if got := messages(result); !reflect.DeepEqual(got, []string{"schema: NOT_FOUND"}) {
		t.Errorf("no context: %v", got)
	}
}

func TestErrorPresenter_Subscription(t *testing.T) {
	schema := presenterSchema(t, mask("schema"))
	collect := func(c chan *graphql.Result) []string {
		var out []string
		for result := range c {
			out = append(out, messages(result)...)
		}
		return out
	}
	for name, c := range map[string]chan *graphql.Result{
		"events": graphql.Subscribe(graphql.Params{
			Schema: schema, RequestString: `subscription { events }`,
		}),
		"parse": graphql.Subscribe(graphql.Params{
			Schema: schema, RequestString: `subscription {`,
		}),
		"validation": graphql.Subscribe(graphql.Params{
			Schema: schema, RequestString: `subscription { unknown }`,
		}),
	} {
		got := collect(c)
		want := []string{"schema: INTERNAL"}
		if name == "events" {
			want = []string{"schema: INTERNAL", "schema: INTERNAL"}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	ast, err := parser.Parse(parser.ParseParams{Source: `subscription { events }`})
	if err != nil {
		t.Fatal(err)
	}
	got := collect(graphql.ExecuteSubscription(graphql.ExecuteParams{
		Schema: schema, AST: ast, ErrorPresenter: mask("call"),
	}))
	if !reflect.DeepEqual(got, []string{"call: INTERNAL", "call: INTERNAL"}) {
		t.Errorf("ExecuteSubscription: %v", got)
	}
}

// Every error of a result goes through the presenter, whatever its origin.
func TestErrorPresenter_Origins(t *testing.T) {
	var causes []error
	schema := presenterSchema(t, func(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
		causes = append(causes, err.Cause())
		err.Message = "presented"
		return err
	})
	for name, request := range map[string]struct {
		query     string
		variables map[string]interface{}
	}{
		"parse":      {query: `{`},
		"validation": {query: `{ unknown }`},
		"variables":  {query: `query ($n: Int) { echo(n: $n) }`, variables: map[string]interface{}{"n": "x"}},
		"resolver":   {query: `{ fails }`},
		"thunk":      {query: `{ thunk }`},
		"panic":      {query: `{ panics }`},
		"non-null":   {query: `{ required }`},
	} {
		causes = nil
		result := graphql.Do(graphql.Params{
			Schema: schema, RequestString: request.query, VariableValues: request.variables,
		})
		if got := messages(result); !reflect.DeepEqual(got, []string{"presented"}) {
			t.Errorf("%s: %v", name, got)
		}
		if len(causes) != 1 || causes[0] == nil {
			t.Errorf("%s: causes %v", name, causes)
		}
	}
}

func TestErrorPresenter_CallReplacesSchema(t *testing.T) {
	request := `{ fails }`
	ast, err := parser.Parse(parser.ParseParams{Source: request})
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range []graphql.Schema{presenterSchema(t, mask("schema")), presenterSchema(t, nil)} {
		plan, err := graphql.PlanQuery(&schema, ast, "")
		if err != nil {
			t.Fatal(err)
		}
		for name, result := range map[string]*graphql.Result{
			"Do":          graphql.Do(graphql.Params{Schema: schema, RequestString: request, ErrorPresenter: mask("call")}),
			"Execute":     graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: ast, ErrorPresenter: mask("call")}),
			"ExecutePlan": graphql.ExecutePlan(plan, graphql.ExecuteParams{ErrorPresenter: mask("call")}),
		} {
			if got := messages(result); !reflect.DeepEqual(got, []string{"call: NOT_FOUND"}) {
				t.Errorf("%s: %v", name, got)
			}
		}
	}
	// A nil plan has no schema; the presenter of the call still applies.
	result := graphql.ExecutePlan(nil, graphql.ExecuteParams{ErrorPresenter: mask("call")})
	if got := messages(result); !reflect.DeepEqual(got, []string{"call: INTERNAL"}) {
		t.Errorf("nil plan: %v", got)
	}
}

func TestErrorPresenter_None(t *testing.T) {
	schema := presenterSchema(t, nil)
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ fails }`})
	if got := messages(result); !reflect.DeepEqual(got, []string{"loading: coded NOT_FOUND"}) {
		t.Errorf("messages %v", got)
	}
	// The extensions of an error the resolver wrapped with %w reach the
	// response.
	if !reflect.DeepEqual(result.Errors[0].Extensions, map[string]interface{}{"code": "NOT_FOUND"}) {
		t.Errorf("extensions %v", result.Errors[0].Extensions)
	}
	var coded *presenterCodedError
	if !errors.As(result.Errors[0].Cause(), &coded) {
		t.Errorf("cause %v", result.Errors[0].Cause())
	}
	// The function of a concurrent resolver fails under more layers.
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ thunk }`})
	if !errors.As(result.Errors[0].Cause(), &coded) || coded.code != "LATER" {
		t.Errorf("thunk cause %v", result.Errors[0].Cause())
	}
	if !reflect.DeepEqual(result.Errors[0].Extensions, map[string]interface{}{"code": "LATER"}) {
		t.Errorf("thunk extensions %v", result.Errors[0].Extensions)
	}
}

func TestErrorPresenter_Panic(t *testing.T) {
	schema := presenterSchema(t, func(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
		if err.Path != nil {
			// Changes made before the panic are not reported.
			err.Extensions["code"] = "CHANGED"
			err.Path[0] = "changed"
			err.Locations[0].Line = 99
			panic("presenter")
		}
		err.Message = "presented"
		return err
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ fails }`})
	if got := messages(result); !reflect.DeepEqual(got, []string{"loading: coded NOT_FOUND"}) {
		t.Errorf("panic: %v", got)
	}
	got := result.Errors[0]
	if got.Extensions["code"] != "NOT_FOUND" || got.Path[0] != "fails" || got.Locations[0].Line != 1 {
		t.Errorf("panic changed the error: %+v", got)
	}
	// The other errors of the result are still presented.
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ unknown }`})
	if got := messages(result); !reflect.DeepEqual(got, []string{"presented"}) {
		t.Errorf("no panic: %v", got)
	}
}

func TestErrorPresenters(t *testing.T) {
	add := func(text string) graphql.ErrorPresenter {
		return func(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
			err.Message += text
			return err
		}
	}
	presenters := []graphql.ErrorPresenter{add(" one"), nil, add(" two")}
	present := graphql.ErrorPresenters(presenters...)
	presenters[0] = add(" changed")
	err := gqlerrors.NewFormattedError("error")
	if got := present(context.Background(), err).Message; got != "error one two" {
		t.Errorf("got %q", got)
	}
	if got := graphql.ErrorPresenters()(context.Background(), err).Message; got != "error" {
		t.Errorf("without presenters: got %q", got)
	}
}
