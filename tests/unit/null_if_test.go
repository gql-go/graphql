package unit_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/gql-go/graphql"
)

type nullIfAddress struct {
	ID   string `json:"id"`
	City string `json:"city"`
}

type nullIfCustomer struct {
	Address nullIfAddress `json:"address"`
}

// nullIfDo runs query against a customer whose address field resolves with
// resolve, returning the response and how many times the city resolver ran.
func nullIfDo(t *testing.T, addressType graphql.Output, resolve graphql.FieldResolveFn, query string) (string, int) {
	t.Helper()
	cities := 0
	address := graphql.NewObject(graphql.ObjectConfig{Name: "Address", Fields: graphql.Fields{
		"id": &graphql.Field{Type: graphql.String},
		"city": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			cities++
			return graphql.DefaultResolveFn(p)
		}},
	}})
	if addressType == nil {
		addressType = address
	} else {
		addressType = graphql.NewNonNull(address)
	}
	customer := graphql.NewObject(graphql.ObjectConfig{Name: "Customer", Fields: graphql.Fields{
		"address": &graphql.Field{Type: addressType, Resolve: resolve},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"customer": &graphql.Field{Type: customer, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nullIfCustomer{}, nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query}))
	if err != nil {
		t.Fatal(err)
	}
	return string(out), cities
}

func emptyID(a nullIfAddress) bool { return a.ID == "" }

func returning(v interface{}, err error) graphql.FieldResolveFn {
	return func(graphql.ResolveParams) (interface{}, error) { return v, err }
}

func TestNullIf(t *testing.T) {
	const query = `{ customer { address { id city } } }`
	called := 0
	countEmptyID := func(a nullIfAddress) bool {
		called++
		return a.ID == ""
	}
	countPtr := func(a *nullIfAddress) bool {
		called++
		return a.ID == ""
	}
	cases := []struct {
		name    string
		resolve graphql.FieldResolveFn
		want    string
		cities  int
		called  int
	}{
		{
			"absent with the default resolver",
			graphql.NullIf(graphql.DefaultResolveFn, countEmptyID),
			`{"data":{"customer":{"address":null}}}`, 0, 1,
		},
		{
			"present with a zero property",
			graphql.NullIf(returning(nullIfAddress{ID: "a1"}, nil), countEmptyID),
			`{"data":{"customer":{"address":{"city":"","id":"a1"}}}}`, 1, 1,
		},
		{
			"error",
			graphql.NullIf(returning(nil, errors.New("lookup failed")), countEmptyID),
			`{"data":{"customer":{"address":null}},"errors":[{"message":"lookup failed","locations":[{"line":1,"column":14}],"path":["customer","address"]}]}`, 0, 0,
		},
		{
			"nil pointer",
			graphql.NullIf(returning((*nullIfAddress)(nil), nil), countPtr),
			`{"data":{"customer":{"address":null}}}`, 0, 0,
		},
		{
			"pointer for a value predicate",
			graphql.NullIf(returning(&nullIfAddress{}, nil), countEmptyID),
			`{"data":{"customer":{"address":{"city":"","id":""}}}}`, 1, 0,
		},
		{
			"pointer predicate",
			graphql.NullIf(returning(&nullIfAddress{}, nil), countPtr),
			`{"data":{"customer":{"address":null}}}`, 0, 1,
		},
		{
			"deferred function",
			graphql.NullIf(returning(func() (interface{}, error) { return nullIfAddress{ID: "a2"}, nil }, nil), countEmptyID),
			`{"data":{"customer":{"address":{"city":"","id":"a2"}}}}`, 1, 0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called = 0
			got, cities := nullIfDo(t, nil, c.resolve, query)
			if got != c.want || cities != c.cities || called != c.called {
				t.Errorf("got %s, cities %d, predicate %d\nwant %s, cities %d, predicate %d", got, cities, called, c.want, c.cities, c.called)
			}
		})
	}
}

// On a non-null field, the null is an error that nulls the parent.
func TestNullIf_NonNull(t *testing.T) {
	got, _ := nullIfDo(t, graphql.String, graphql.NullIf(graphql.DefaultResolveFn, emptyID), `{ customer { address { id } } }`)
	want := `{"data":{"customer":null},"errors":[{"message":"Cannot return null for non-nullable field Customer.address.","locations":[{"line":1,"column":14}],"path":["customer","address"]}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A value returned with an error is passed on as it is, without the
// predicate.
func TestNullIf_ValueAndError(t *testing.T) {
	failed := errors.New("lookup failed")
	called := false
	resolve := graphql.NullIf(returning(nullIfAddress{}, failed), func(nullIfAddress) bool {
		called = true
		return true
	})
	got, err := resolve(graphql.ResolveParams{})
	if got != (nullIfAddress{}) || !errors.Is(err, failed) || called {
		t.Errorf("got %v, %v, predicate called %v; want the value and the error as returned", got, err, called)
	}
}

// The executor's own values, a function to call later and a batched call,
// pass through even when T is an interface every value satisfies.
func TestNullIf_AnyLeavesExecutorValues(t *testing.T) {
	called := 0
	anything := func(any) bool {
		called++
		return true
	}
	// An ordinary value satisfies the interface, so the predicate runs.
	got, cities := nullIfDo(t, nil, graphql.NullIf(returning(nullIfAddress{ID: "a4"}, nil), anything), `{ customer { address { id city } } }`)
	if want := `{"data":{"customer":{"address":null}}}`; got != want || cities != 0 || called != 1 {
		t.Errorf("value: got %s, cities %d, predicate %d", got, cities, called)
	}
	called = 0
	got, cities = nullIfDo(t, nil, graphql.NullIf(returning(func() (interface{}, error) { return nullIfAddress{ID: "a3"}, nil }, nil), anything), `{ customer { address { id city } } }`)
	if want := `{"data":{"customer":{"address":{"city":"","id":"a3"}}}}`; got != want || cities != 1 || called != 0 {
		t.Errorf("deferred: got %s, cities %d, predicate %d", got, cities, called)
	}

	address := graphql.NewObject(graphql.ObjectConfig{Name: "Address", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.String}}})
	customer := graphql.NewObject(graphql.ObjectConfig{Name: "Customer", Fields: graphql.Fields{
		"address": &graphql.Field{Type: address, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i := range calls {
				results[i] = graphql.BatchResult{Value: nullIfAddress{ID: "b"}}
			}
			return results
		}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"customers": &graphql.Field{Type: graphql.NewList(customer), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []nullIfCustomer{{}, {}}, nil
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			if parent.Name() == "Customer" {
				return graphql.NullIf(next, anything), nil
			}
			return next, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	called = 0
	out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ customers { address { id } } }`}))
	if want := `{"data":{"customers":[{"address":{"id":"b"}},{"address":{"id":"b"}}]}}`; string(out) != want || called != 0 {
		t.Errorf("batched: got %s, predicate %d", out, called)
	}
}

// NullIf wraps the resolver that field middleware receives, here the
// default resolver, and a panic in the predicate is a field error.
func TestNullIf_Middleware(t *testing.T) {
	run := func(absent func(nullIfAddress) bool) string {
		address := graphql.NewObject(graphql.ObjectConfig{Name: "Address", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.String}}})
		customer := graphql.NewObject(graphql.ObjectConfig{Name: "Customer", Fields: graphql.Fields{"address": &graphql.Field{Type: address}}})
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"customer": &graphql.Field{Type: customer, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nullIfCustomer{}, nil
				}},
			}}),
			FieldMiddleware: []graphql.FieldMiddleware{func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
				if field.Name == "address" {
					return graphql.NullIf(next, absent), nil
				}
				return next, nil
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ customer { address { id } } }`}))
		return string(out)
	}
	if got, want := run(emptyID), `{"data":{"customer":{"address":null}}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	got := run(func(nullIfAddress) bool { panic("boom") })
	if want := `{"data":{"customer":{"address":null}},"errors":[{"message":"boom","locations":[{"line":1,"column":14}],"path":["customer","address"]}]}`; got != want {
		t.Errorf("panic: got %s, want %s", got, want)
	}
}
