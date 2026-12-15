package graphql_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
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
				{Errors: []string{"Cannot query field \"xxx\" on type \"Subscription\"."}},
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

func TestSubscribeInvalidRootFieldCount(t *testing.T) {
	schema := makeSubscriptionSchema(t, graphql.ObjectConfig{
		Name: "Subscription",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
			"age":  &graphql.Field{Type: graphql.Int},
		},
	})

	for _, query := range []string{
		`subscription { name @skip(if: true) }`,
		`subscription { name @include(if: false) }`,
		`subscription { name age }`,
		`subscription { first: name second: name }`,
	} {
		t.Run(query, func(t *testing.T) {
			results := graphql.Subscribe(graphql.Params{Schema: schema, RequestString: query})
			result := <-results
			const want = "Subscription must select exactly one top level field."
			if result == nil || len(result.Errors) != 1 || result.Errors[0].Message != want {
				t.Fatalf("expected one error %q, got %+v", want, result)
			}
			loc := result.Errors[0].Locations
			if len(loc) != 1 || loc[0].Line != 1 || loc[0].Column != 14 {
				t.Errorf("expected the selection set at 1:14, got %v", loc)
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
	testutil.RunSubscribes(t, []*testutil.TestSubscription{{
		Name:            "repeated selections with the same response name form one root field",
		Schema:          schema,
		Query:           `subscription { name ... on Subscription { name } }`,
		ExpectedResults: []testutil.TestResponse{{Data: `{"name":"Ada"}`}},
	}})
}
