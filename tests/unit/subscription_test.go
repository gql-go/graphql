package unit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

func TestSchemaSubscribe(t *testing.T) {

	testutil.RunSubscribes(t, []*testutil.TestSubscription{
		{
			Name: "subscribe without resolver",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"sub_without_resolver": &graphql.Field{
						Type: graphql.String,
						Subscribe: makeSubscribeToMapFunction([]map[string]interface{}{
							{
								"sub_without_resolver": "a",
							},
							{
								"sub_without_resolver": "b",
							},
							{
								"sub_without_resolver": "c",
							},
						}),
					},
				},
			}),
			Query: `
				subscription {
					sub_without_resolver
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Data: `{ "sub_without_resolver": "a" }`},
				{Data: `{ "sub_without_resolver": "b" }`},
				{Data: `{ "sub_without_resolver": "c" }`},
			},
		},
		{
			Name: "subscribe with resolver",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"sub_with_resolver": &graphql.Field{
						Type: graphql.String,
						Resolve: func(p graphql.ResolveParams) (interface{}, error) {
							return p.Source, nil
						},
						Subscribe: makeSubscribeToStringFunction([]string{"a", "b", "c"}),
					},
				},
			}),
			Query: `
				subscription {
					sub_with_resolver
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Data: `{ "sub_with_resolver": "a" }`},
				{Data: `{ "sub_with_resolver": "b" }`},
				{Data: `{ "sub_with_resolver": "c" }`},
			},
		},
		{
			Name: "receive query validation error",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"sub_without_resolver": &graphql.Field{
						Type:      graphql.String,
						Subscribe: makeSubscribeToStringFunction([]string{"a", "b", "c"}),
					},
				},
			}),
			Query: `
				subscription {
					sub_without_resolver
					xxx
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Errors: []string{"Anonymous Subscription must select only one top level field.", "Cannot query field \"xxx\" on type \"Subscription\"."}},
			},
		},
		{
			Name: "panic inside subscribe is recovered",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"should_error": &graphql.Field{
						Type: graphql.String,
						Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
							panic(errors.New("got a panic error"))
						},
					},
				},
			}),
			Query: `
				subscription {
					should_error
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Errors: []string{"got a panic error"}},
			},
		},
		{
			Name: "non-error panic inside subscribe is recovered",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"should_error": &graphql.Field{
						Type: graphql.String,
						Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
							panic("got a panic string")
						},
					},
				},
			}),
			Query: `
				subscription {
					should_error
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Errors: []string{"got a panic string"}},
			},
		},
		{
			Name: "nil panic inside subscribe is recovered",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"should_error": &graphql.Field{
						Type: graphql.String,
						Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
							panic(nil)
						},
					},
				},
			}),
			Query: `
				subscription {
					should_error
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Errors: []string{(&runtime.PanicNilError{}).Error()}},
			},
		},
		{
			Name: "subscribe with resolver changes output",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"sub_with_resolver": &graphql.Field{
						Type:      graphql.String,
						Subscribe: makeSubscribeToStringFunction([]string{"a", "b", "c", "d"}),
						Resolve: func(p graphql.ResolveParams) (interface{}, error) {
							return fmt.Sprintf("result=%v", p.Source), nil
						},
					},
				},
			}),
			Query: `
				subscription {
					sub_with_resolver
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Data: `{ "sub_with_resolver": "result=a" }`},
				{Data: `{ "sub_with_resolver": "result=b" }`},
				{Data: `{ "sub_with_resolver": "result=c" }`},
				{Data: `{ "sub_with_resolver": "result=d" }`},
			},
		},
		{
			Name: "subscribe to a nested object",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"sub_with_object": &graphql.Field{
						Type: graphql.NewObject(graphql.ObjectConfig{
							Name: "Obj",
							Fields: graphql.Fields{
								"field": &graphql.Field{
									Type: graphql.String,
								},
							},
						}),
						Resolve: func(p graphql.ResolveParams) (interface{}, error) {
							return p.Source, nil
						},
						Subscribe: makeSubscribeToMapFunction([]map[string]interface{}{
							{
								"field": "hello",
							},
							{
								"field": "bye",
							},
							{
								"field": nil,
							},
						}),
					},
				},
			}),
			Query: `
				subscription {
					sub_with_object {
						field
					}
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{Data: `{ "sub_with_object": { "field": "hello" } }`},
				{Data: `{ "sub_with_object": { "field": "bye" } }`},
				{Data: `{ "sub_with_object": { "field": null } }`},
			},
		},

		{
			Name: "subscription_resolver_can_error",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"should_error": &graphql.Field{
						Type: graphql.String,
						Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
							return nil, errors.New("got a subscribe error")
						},
					},
				},
			}),
			Query: `
				subscription {
					should_error
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{
					Errors: []string{"got a subscribe error"},
				},
			},
		},
		{
			Name: "schema_without_subscribe_errors",
			Schema: makeSubscriptionSchema(t, graphql.ObjectConfig{
				Name: "Subscription",
				Fields: graphql.Fields{
					"should_error": &graphql.Field{
						Type: graphql.String,
					},
				},
			}),
			Query: `
				subscription {
					should_error
				}
			`,
			ExpectedResults: []testutil.TestResponse{
				{
					Errors: []string{"the subscription function \"should_error\" is not defined"},
				},
			},
		},
	})
}

func TestSubscribeInvalidRootFieldCount(t *testing.T) {
	schema := makeSubscriptionSchema(t, graphql.ObjectConfig{
		Name: "Subscription",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
			"age":  &graphql.Field{Type: graphql.Int},
		},
	})

	// Validation reports @skip and @include on a root field, at the
	// directive, and more than one root field, at the fields past the first.
	// Execution, which runs without validation in ExecuteSubscription,
	// reports a number of root fields other than one at the selection set.
	const skipOrInclude = "Anonymous Subscription must not use `@skip` or `@include` directives in the top level selection."
	const executionError = "Subscription must select exactly one top level field."
	for _, test := range []struct {
		query     string
		validated bool
		want      string
		column    int
	}{
		{`subscription { name @skip(if: true) }`, true, skipOrInclude, 21},
		{`subscription { name @include(if: false) }`, true, skipOrInclude, 21},
		{`subscription { name age }`, true, "Anonymous Subscription must select only one top level field.", 21},
		{`subscription { first: name second: name }`, true, "Anonymous Subscription must select only one top level field.", 28},
		{`subscription { name @skip(if: true) }`, false, executionError, 14},
		{`subscription { name @include(if: false) }`, false, executionError, 14},
		{`subscription { name age }`, false, executionError, 14},
	} {
		name := test.query
		if !test.validated {
			name = "not validated " + name
		}
		t.Run(name, func(t *testing.T) {
			var results chan *graphql.Result
			if test.validated {
				results = graphql.Subscribe(graphql.Params{Schema: schema, RequestString: test.query})
			} else {
				document, err := parser.Parse(parser.ParseParams{Source: test.query})
				if err != nil {
					t.Fatal(err)
				}
				results = graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: document})
			}
			result := <-results
			if result == nil || len(result.Errors) != 1 || result.Errors[0].Message != test.want {
				t.Fatalf("expected one error %q, got %+v", test.want, result)
			}
			loc := result.Errors[0].Locations
			if len(loc) != 1 || loc[0].Line != 1 || loc[0].Column != test.column {
				t.Errorf("expected the error at 1:%d, got %v", test.column, loc)
			}
			if _, ok := <-results; ok {
				t.Error("expected the result channel to be closed")
			}
		})
	}
}

func TestSubscribeRepeatedRootField(t *testing.T) {
	schema := makeSubscriptionSchema(t, graphql.ObjectConfig{
		Name: "Subscription",
		Fields: graphql.Fields{
			"name": &graphql.Field{
				Type:      graphql.String,
				Subscribe: makeSubscribeToMapFunction([]map[string]interface{}{{"name": "Ada"}}),
			},
		},
	})
	// Repeated selections with the same response name form one root field,
	// so the stream carries exactly one result per event.
	var results []*graphql.Result
	for result := range graphql.Subscribe(graphql.Params{
		Schema:        schema,
		RequestString: `subscription { name ... on Subscription { name } }`,
	}) {
		results = append(results, result)
	}
	want := map[string]interface{}{"name": "Ada"}
	if len(results) != 1 || len(results[0].Errors) != 0 || !reflect.DeepEqual(results[0].Data, want) {
		t.Fatalf("results = %+v, want one result with data %v", results, want)
	}
}

func makeSubscribeToStringFunction(elements []string) func(p graphql.ResolveParams) (interface{}, error) {
	return func(p graphql.ResolveParams) (interface{}, error) {
		c := make(chan interface{})
		go func() {
			for _, r := range elements {
				select {
				case <-p.Context.Done():
					close(c)
					return
				case c <- r:
				}
			}
			close(c)
		}()
		return c, nil
	}
}

func makeSubscribeToMapFunction(elements []map[string]interface{}) func(p graphql.ResolveParams) (interface{}, error) {
	return func(p graphql.ResolveParams) (interface{}, error) {
		c := make(chan interface{})
		go func() {
			for _, r := range elements {
				select {
				case <-p.Context.Done():
					close(c)
					return
				case c <- r:
				}
			}
			close(c)
		}()
		return c, nil
	}
}

func makeSubscriptionSchema(t *testing.T, c graphql.ObjectConfig) graphql.Schema {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        dummyQuery,
		Subscription: graphql.NewObject(c),
	})
	if err != nil {
		t.Errorf("failed to create schema: %v", err)
	}
	return schema
}

var dummyQuery = graphql.NewObject(graphql.ObjectConfig{
	Name: "Query",
	Fields: graphql.Fields{

		"hello": &graphql.Field{Type: graphql.String},
	},
})

// subscriptionProducers counts the goroutines running ExecuteSubscription's
// producer, without reading from any result channel.
func subscriptionProducers() int {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	count := 0
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "graphql.ExecuteSubscription.func") {
			count++
		}
	}
	return count
}

// waitForProducers waits until no more than want producers are running.
func waitForProducers(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for subscriptionProducers() > want {
		if time.Now().After(deadline) {
			t.Fatalf("%d subscription producers still running, want at most %d", subscriptionProducers(), want)
		}
		runtime.Gosched()
	}
}

// A caller that cancels the context and stops reading must not leave the
// producer blocked on a send, whichever result it was sending.
func TestExecuteSubscription_CancelWithoutReading(t *testing.T) {
	errBoom := errors.New("boom")
	cases := []struct {
		name      string
		subscribe graphql.FieldResolveFn
		query     string
		// event, when set, is sent to the subscription's source channel
		// before the context is canceled.
		event bool
		// noSubscriptionType leaves the schema without a subscription root.
		noSubscriptionType bool
		// spec turns on spec coercion; args are the request's variables.
		spec bool
		args map[string]interface{}
	}{
		{name: "subscribe error", subscribe: func(p graphql.ResolveParams) (interface{}, error) { return nil, errBoom }},
		{name: "nil result", subscribe: func(p graphql.ResolveParams) (interface{}, error) { return nil, nil }},
		{name: "single value", subscribe: func(p graphql.ResolveParams) (interface{}, error) { return "value", nil }},
		{name: "panic", subscribe: func(p graphql.ResolveParams) (interface{}, error) { panic(errBoom) }},
		{name: "unknown field", query: `subscription { missing }`},
		{name: "event", event: true},
		{name: "no subscription type", noSubscriptionType: true},
		{
			name:  "argument coercion error",
			query: `subscription($v: String = "d") { required(req: $v) }`,
			spec:  true,
			args:  map[string]interface{}{"v": nil},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			source := make(chan interface{})
			subscribe := c.subscribe
			if subscribe == nil {
				subscribe = func(p graphql.ResolveParams) (interface{}, error) { return source, nil }
			}
			config := graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{
					Name:   "Query",
					Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.String}},
				}),
				Subscription: graphql.NewObject(graphql.ObjectConfig{
					Name: "Subscription",
					Fields: graphql.Fields{
						"events": &graphql.Field{
							Type:      graphql.String,
							Subscribe: subscribe,
							Resolve:   func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil },
						},
						"required": &graphql.Field{
							Type:      graphql.String,
							Args:      graphql.FieldConfigArgument{"req": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)}},
							Subscribe: subscribe,
						},
					},
				}),
			}
			if c.noSubscriptionType {
				config.Subscription = nil
			}
			if c.spec {
				config.Coercion = graphql.CoercionConfig{Mode: graphql.CoercionSpec}
			}
			schema, err := graphql.NewSchema(config)
			if err != nil {
				t.Fatal(err)
			}
			query := c.query
			if query == "" {
				query = `subscription { events }`
			}
			doc, err := parser.Parse(parser.ParseParams{Source: query})
			if err != nil {
				t.Fatal(err)
			}

			before := subscriptionProducers()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if !c.event {
				// Canceled before the producer starts: its only send must
				// not block, since nobody reads.
				cancel()
			}
			results := graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: doc, Args: c.args, Context: ctx})
			if c.event {
				// The producer takes the event and blocks sending its result,
				// since nobody reads; canceling must release it.
				source <- "event"
				cancel()
			}
			waitForProducers(t, before)

			// The producer has returned, so the channel is closed.
			if _, ok := <-results; ok {
				t.Error("the result channel delivered a result after the producer returned")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Subscription tests for subscription-only executor functions
// ---------------------------------------------------------------------------

func subscriptionSchema(t *testing.T, subFields graphql.Fields) graphql.Schema {
	t.Helper()
	s, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"_": &graphql.Field{Type: graphql.String}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Subscription",
			Fields: subFields,
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSubscription_BuildExecutionContext_MultipleOperations(t *testing.T) {
	// Multiple operations without operation name exercises
	// line 68-70 in buildExecutionContext.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { sub } query { _ }`,
	})
	res := <-c
	if len(res.Errors) == 0 {
		t.Fatal("expected error for multiple operations")
	}
}

func TestSubscription_BuildExecutionContext_UnknownOperationName(t *testing.T) {
	// Non-existent operation name exercises line 85-88 in buildExecutionContext.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription sub1 { sub }`,
		OperationName: "bogus",
	})
	res := <-c
	if len(res.Errors) == 0 {
		t.Fatal("expected error for unknown operation")
	}
}

func TestSubscription_BuildExecutionContext_NoOperation(t *testing.T) {
	// Document with no operation exercises line 89 in buildExecutionContext.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `fragment F on Subscription { sub }`,
	})
	res := <-c
	if len(res.Errors) == 0 {
		t.Fatal("expected error for no operation")
	}
}

func TestSubscription_BuildExecutionContext_VariableCoercionError(t *testing.T) {
	// Variable coercion failure exercises line 92-94 in buildExecutionContext.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{
				"x": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
			},
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription ($x: String!) { sub }`,
		// missing variable $x
	})
	res := <-c
	if len(res.Errors) == 0 {
		t.Fatal("expected error for missing variable")
	}
}

func TestSubscription_CollectFields_InlineFragment(t *testing.T) {
	// Inline fragment inside subscription exercises lines 277-290.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { ... on Subscription { sub } }`,
	})
	res := <-c
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
}

func TestSubscription_CollectFields_FragmentSpread(t *testing.T) {
	// Named fragment spread exercises lines 291-317.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { ...F } fragment F on Subscription { sub }`,
	})
	res := <-c
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
}

func TestSubscription_ShouldIncludeNode_SkipTrue(t *testing.T) {
	// Field with @skip(if: true) exercises shouldIncludeNode skip path.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { sub @skip(if: true) }`,
	})
	res := <-c
	// When skip is true and only one field, collectFields returns empty
	// map, so subscription can't find the field — expects error.
	if len(res.Errors) == 0 {
		t.Fatal("expected error for skipped field")
	}
}

func TestSubscription_ShouldIncludeNode_IncludeFalse(t *testing.T) {
	// Field with @include(if: false) exercises shouldIncludeNode include path.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { sub @include(if: false) }`,
	})
	res := <-c
	if len(res.Errors) == 0 {
		t.Fatal("expected error for excluded field")
	}
}

func TestSubscription_DoesFragmentConditionMatch_Interface(t *testing.T) {
	// A fragment on an interface inside the subscription field, matched
	// against the runtime type when each event is executed.
	// Each event is the root of an execution, so it carries the sub field.
	charInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Character",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	human := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Human",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			_, ok := p.Value.(map[string]interface{})
			return ok
		},
	})
	s, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"_": &graphql.Field{Type: graphql.String}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{
				"sub": &graphql.Field{
					Type: charInterface,
					Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
						c := make(chan interface{}, 1)
						c <- map[string]interface{}{"sub": map[string]interface{}{"name": "Luke"}}
						close(c)
						return c, nil
					},
				},
			},
		}),
		Types: []graphql.Type{human},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { sub { ... on Character { name } } }`,
	})
	res := <-c
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	want := map[string]interface{}{"sub": map[string]interface{}{"name": "Luke"}}
	if !reflect.DeepEqual(res.Data, want) {
		t.Fatalf("unexpected data: %#v", res.Data)
	}
}

func TestSubscription_DoesFragmentConditionMatch_Union(t *testing.T) {
	// A fragment on a union inside the subscription field, matched against
	// the runtime type when each event is executed.
	// Each event is the root of an execution, so it carries the sub field.
	resultType := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Result",
		Fields: graphql.Fields{"_": &graphql.Field{Type: graphql.String}},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			_, ok := p.Value.(map[string]interface{})
			return ok
		},
	})
	searchUnion := graphql.NewUnion(graphql.UnionConfig{
		Name:  "Search",
		Types: []*graphql.Object{resultType},
	})
	s, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"_": &graphql.Field{Type: graphql.String}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{
				"sub": &graphql.Field{
					Type: searchUnion,
					Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
						c := make(chan interface{}, 1)
						c <- map[string]interface{}{"sub": map[string]interface{}{"_": "found"}}
						close(c)
						return c, nil
					},
				},
			},
		}),
		Types: []graphql.Type{resultType},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { sub { ... on Search { ... on Result { _ } } } }`,
	})
	res := <-c
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	want := map[string]interface{}{"sub": map[string]interface{}{"_": "found"}}
	if !reflect.DeepEqual(res.Data, want) {
		t.Fatalf("unexpected data: %#v", res.Data)
	}
}

// ---------------------------------------------------------------------------
// doesFragmentConditionMatch – root-level fragments on Interface/Union
// ---------------------------------------------------------------------------

// rootFragmentSchema returns a schema whose Subscription root implements
// Character and is a member of Search, so that fragments on either can be
// spread at the root. Its name field yields one event, Luke. NewSchema
// requires the ResolveType functions, which the root never calls.
func rootFragmentSchema(t *testing.T) graphql.Schema {
	t.Helper()
	charInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Character",
		Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	subscriptionType := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Subscription",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"name": &graphql.Field{
				Type: graphql.String,
				Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
					c := make(chan interface{}, 1)
					c <- map[string]interface{}{"name": "Luke"}
					close(c)
					return c, nil
				},
			},
		},
	})
	charInterface.ResolveType = func(p graphql.ResolveTypeParams) *graphql.Object {
		return subscriptionType
	}
	searchUnion := graphql.NewUnion(graphql.UnionConfig{
		Name:  "Search",
		Types: []*graphql.Object{subscriptionType},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return subscriptionType
		},
	})
	s, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"_": &graphql.Field{Type: graphql.String}},
		}),
		Subscription: subscriptionType,
		Types:        []graphql.Type{searchUnion},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// expectRootFragmentResult subscribes with query and checks the only event.
func expectRootFragmentResult(t *testing.T, query string) {
	t.Helper()
	c := graphql.Subscribe(graphql.Params{
		Schema:        rootFragmentSchema(t),
		RequestString: query,
	})
	res := <-c
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if !reflect.DeepEqual(res.Data, map[string]interface{}{"name": "Luke"}) {
		t.Fatalf("unexpected data: %#v", res.Data)
	}
}

func TestSubscription_DoesFragmentConditionMatch_InlineFragmentInterfaceAtRoot(t *testing.T) {
	// Root-level inline fragment with Interface type condition exercises
	// InlineFragment Interface branch (lines 398-400).
	expectRootFragmentResult(t, `subscription { ... on Character { name } }`)
}

func TestSubscription_DoesFragmentConditionMatch_InlineFragmentUnionAtRoot(t *testing.T) {
	// Root-level inline fragment with Union type condition exercises
	// InlineFragment Union branch (lines 401-403).
	expectRootFragmentResult(t, `subscription { ... on Search { ... on Subscription { name } } }`)
}

func TestSubscription_DoesFragmentConditionMatch_FragmentSpreadInterfaceAtRoot(t *testing.T) {
	// Root-level fragment spread with Interface type condition exercises
	// FragmentDefinition Interface branch (lines 377-379).
	expectRootFragmentResult(t, `subscription { ...F } fragment F on Character { name }`)
}

// ---------------------------------------------------------------------------
// collectFields – missing fragment (line 302-303)
// ---------------------------------------------------------------------------

func TestSubscription_CollectFields_MissingFragment(t *testing.T) {
	// Fragment spread referring to undefined fragment exercises
	// the `!hasFragment` skip in collectFields (line 302-303).
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { ...Missing }`,
	})
	res := <-c
	// Expect error: no field found because ...Missing is not defined
	if len(res.Errors) == 0 {
		t.Fatal("expected error")
	}
}

func TestSubscription_UnknownDefinitionType(t *testing.T) {
	// Document with type definition exercises the default branch
	// (line 80-81) in buildExecutionContext.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema: s,
		RequestString: `subscription { sub }
type Foo { bar: String }`,
	})
	res := <-c
	if len(res.Errors) == 0 {
		t.Fatal("expected error for unknown definition type")
	}
}

func TestSubscription_CollectFields_VisitedFragment(t *testing.T) {
	// Same fragment used twice exercises the visited-fragment skip
	// (line 297-298) in collectFields.
	s := subscriptionSchema(t, graphql.Fields{
		"sub": &graphql.Field{
			Type: graphql.String,
			Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
				c := make(chan interface{}, 1)
				c <- "val"
				close(c)
				return c, nil
			},
		},
	})
	c := graphql.Subscribe(graphql.Params{
		Schema:        s,
		RequestString: `subscription { ...F ...F } fragment F on Subscription { sub }`,
	})
	res := <-c
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
}

func TestSubscribeRootValue(t *testing.T) {
	type root struct{ Name string }
	want := &root{"root"}
	var source interface{}
	schema := makeSubscriptionSchema(t, graphql.ObjectConfig{
		Name: "Subscription",
		Fields: graphql.Fields{
			"name": &graphql.Field{
				Type: graphql.String,
				Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
					source = p.Source
					return makeSubscribeToMapFunction([]map[string]interface{}{{"name": "Ada"}})(p)
				},
			},
		},
	})
	results := graphql.Subscribe(graphql.Params{
		Schema:        schema,
		RequestString: "subscription { name }",
		Root:          want,
		RootObject:    map[string]interface{}{"name": "legacy"},
	})
	for result := range results {
		if len(result.Errors) != 0 {
			t.Fatalf("errors: %v", result.Errors)
		}
	}
	if source != want {
		t.Fatalf("Subscribe received Source = %#v, want the Root %#v", source, want)
	}
}

// forbiddenSubscribeError is an error with extensions, as an application returns.
type forbiddenSubscribeError struct{}

func (forbiddenSubscribeError) Error() string { return "not allowed" }
func (forbiddenSubscribeError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": "FORBIDDEN"}
}

func TestSubscribe_ErrorsCarryFieldLocationAndPath(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"a": {Type: graphql.String}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{
				"denied": {
					Type: graphql.String,
					Subscribe: func(graphql.ResolveParams) (interface{}, error) {
						return nil, forbiddenSubscribeError{}
					},
				},
				"empty": {
					Type: graphql.String,
					Subscribe: func(graphql.ResolveParams) (interface{}, error) {
						return nil, nil
					},
				},
				"located": {
					Type: graphql.String,
					Subscribe: func(graphql.ResolveParams) (interface{}, error) {
						return nil, gqlerrors.NewError("already located", nil, "", nil, []int{}, nil)
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		query string
		want  string
	}{
		{
			query: `subscription { denied }`,
			want:  `{"data":null,"errors":[{"message":"not allowed","locations":[{"line":1,"column":16}],"path":["denied"],"extensions":{"code":"FORBIDDEN"}}]}`,
		},
		{
			query: `subscription { alias: denied }`,
			want:  `{"data":null,"errors":[{"message":"not allowed","locations":[{"line":1,"column":16}],"path":["alias"],"extensions":{"code":"FORBIDDEN"}}]}`,
		},
		{
			query: `subscription { empty }`,
			want:  `{"data":null,"errors":[{"message":"no field result","locations":[{"line":1,"column":16}],"path":["empty"]}]}`,
		},
		{
			// A *gqlerrors.Error is kept as it is, as for field resolvers.
			query: `subscription { located }`,
			want:  `{"data":null,"errors":[{"message":"already located","locations":[]}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			result := <-graphql.Subscribe(graphql.Params{Schema: schema, RequestString: tt.query})
			got, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestSubscribe_ArgumentErrorCarriesFieldLocationAndPath(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"a": {Type: graphql.String}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{"onEvent": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"id": {Type: graphql.NewNonNull(graphql.String)}},
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					// Closed, so that a regression that lets the argument
					// through ends the stream instead of hanging the test.
					events := make(chan interface{})
					close(events)
					return events, nil
				},
			}},
		}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := parser.Parse(parser.ParseParams{Source: `subscription { onEvent(id: null) }`})
	if err != nil {
		t.Fatal(err)
	}
	result := <-graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: document})
	if result == nil || len(result.Errors) != 1 {
		t.Fatalf("result = %+v, want one error", result)
	}
	got := result.Errors[0]
	if len(got.Locations) != 1 || got.Locations[0].Line != 1 || got.Locations[0].Column != 16 {
		t.Errorf("locations = %v, want 1:16", got.Locations)
	}
	if !reflect.DeepEqual(got.Path, []interface{}{"onEvent"}) {
		t.Errorf("path = %v, want [onEvent]", got.Path)
	}
}

func TestSubscribe_ErrorCauseIsTheSubscribeError(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"a": {Type: graphql.String}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{"denied": {
				Type: graphql.String,
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					return nil, forbiddenSubscribeError{}
				},
			}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := <-graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { denied }`})
	if result == nil || len(result.Errors) != 1 {
		t.Fatalf("result = %+v, want one error", result)
	}
	var denied forbiddenSubscribeError
	if !errors.As(result.Errors[0].Cause(), &denied) {
		t.Errorf("Cause() = %#v, want the error Subscribe returned", result.Errors[0].Cause())
	}
}

// startSubscription runs a subscription whose source stream is events, and
// returns a function that sends an event to it and waits for the result.
func startSubscription(t *testing.T, schema graphql.Schema, events chan interface{}, query string) func(event interface{}) *graphql.Result {
	t.Helper()
	document, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	results := graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: document, Context: ctx})
	return func(event interface{}) *graphql.Result {
		events <- event
		return <-results
	}
}

// tickSchema has a subscription field "tick" of the type Tick, with fields.
func tickSchema(t *testing.T, fields graphql.Fields) (graphql.Schema, *graphql.Object, chan interface{}) {
	t.Helper()
	events := make(chan interface{})
	tick := graphql.NewObject(graphql.ObjectConfig{Name: "Tick", Fields: fields})
	return subscriptionSchema(t, graphql.Fields{"tick": &graphql.Field{
		Type:      tick,
		Subscribe: func(graphql.ResolveParams) (interface{}, error) { return events, nil },
		Resolve:   func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil },
	}}), tick, events
}

// Planning is what grows with the fields that a directive leaves out, and it
// is done once.
func TestExecuteSubscription_AllocationsOfAnEvent(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates")
	}
	allocations := func(skipped int) float64 {
		schema, _, events := tickSchema(t, graphql.Fields{"a": &graphql.Field{Type: graphql.String}})
		var query strings.Builder
		query.WriteString("subscription { tick { a ")
		for i := 0; i < skipped; i++ {
			fmt.Fprintf(&query, "s%d: a @skip(if: true) ", i)
		}
		query.WriteString("} }")
		send := startSubscription(t, schema, events, query.String())
		event := map[string]interface{}{"a": "x"}
		return testing.AllocsPerRun(50, func() {
			if result := send(event); result.HasErrors() {
				t.Fatal(result.Errors)
			}
		})
	}
	few, many := allocations(0), allocations(400)
	if many > few+5 {
		t.Errorf("an event takes %v allocations with 400 skipped fields and %v without them", many, few)
	}
}

func TestExecuteSubscription_AppendTypeWhileRunning(t *testing.T) {
	value := func(value string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return value, nil }}
	}
	schema, tick, events := tickSchema(t, graphql.Fields{"a": value("old")})
	send := startSubscription(t, schema, events, "subscription { tick { a } }")
	expect := func(when, want string) {
		t.Helper()
		result := send(1)
		if got := result.Data; result.HasErrors() || !reflect.DeepEqual(got, map[string]interface{}{"tick": map[string]interface{}{"a": want}}) {
			t.Errorf("%s: got %v, %v, want %q", when, got, result.Errors, want)
		}
	}
	expect("first event", "old")
	tick.AddFieldConfig("a", value("new"))
	expect("after AddFieldConfig", "old")
	if err := schema.AppendType(graphql.NewObject(graphql.ObjectConfig{Name: "Other", Fields: graphql.Fields{"b": value("b")}})); err != nil {
		t.Fatal(err)
	}
	expect("after AppendType", "new")
}

// An operation that cannot be planned gives each event the error, of its own.
func TestExecuteSubscription_PlanErrorOfEachEvent(t *testing.T) {
	events := make(chan interface{})
	node := graphql.NewObject(graphql.ObjectConfig{Name: "Node", Fields: graphql.Fields{"a": &graphql.Field{Type: graphql.String}}})
	node.AddFieldConfig("node", &graphql.Field{Type: node})
	schema := subscriptionSchema(t, graphql.Fields{"tick": &graphql.Field{
		Type:      node,
		Subscribe: func(graphql.ResolveParams) (interface{}, error) { return events, nil },
	}})
	// Each fragment nests the next, past the depth that planning allows.
	var query strings.Builder
	query.WriteString("subscription { tick { ...F0 } }")
	const fragments = parser.DefaultMaxDepth
	for i := 0; i < fragments; i++ {
		fmt.Fprintf(&query, " fragment F%d on Node { node { ...F%d } }", i, i+1)
	}
	fmt.Fprintf(&query, " fragment F%d on Node { a }", fragments)
	send := startSubscription(t, schema, events, query.String())
	var first string
	for i := 0; i < 2; i++ {
		result := send(1)
		if len(result.Errors) != 1 || result.Data != nil || len(result.Errors[0].Locations) == 0 {
			t.Fatalf("event %d: got %v, %v, want one error with its location", i, result.Data, result.Errors)
		}
		got := fmt.Sprint(result.Errors[0].Message, result.Errors[0].Locations)
		if i == 0 {
			first = got
		} else if got != first {
			t.Errorf("event %d: got %s, want %s", i, got, first)
		}
		// What the caller changes is of this event only.
		result.Errors[0].Message = "changed"
		result.Errors[0].Locations[0].Line = -1
	}
}
