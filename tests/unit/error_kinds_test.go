package unit_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
)

// failingFields returns a field for each way a resolver has to fail with err as
// it is. The error of a function that a resolver returns is wrapped.
func failingFields(typ graphql.Output, err error) graphql.Fields {
	loader := graphql.NewLoader(func(_ context.Context, keys []int) []graphql.LoaderResult[string] {
		results := make([]graphql.LoaderResult[string], len(keys))
		for i := range results {
			results[i].Err = err
		}
		return results
	})
	fail := func(graphql.ResolveParams) (interface{}, error) { return nil, err }
	return graphql.Fields{
		"returned":   {Type: typ, Resolve: fail},
		"panicked":   {Type: typ, Resolve: func(graphql.ResolveParams) (interface{}, error) { panic(err) }},
		"concurrent": {Type: typ, Resolve: fail, Concurrency: graphql.FieldConcurrencyOn},
		"batch": {Type: typ, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i := range results {
				results[i].Err = err
			}
			return results
		}},
		"loader": {Type: typ, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return loader.Load(p, 1)
		}},
	}
}

func TestErrorPlace(t *testing.T) {
	_, syntaxError := parser.Parse(parser.ParseParams{Source: "\n  }"})
	for _, tt := range []struct {
		name string
		err  *gqlerrors.Error
		// path and locations are those of the error, nil for those of the field.
		path      []interface{}
		locations []location.SourceLocation
	}{
		{name: "NewError", err: gqlerrors.NewError("failed", nil, "", nil, nil, nil)},
		{name: "NewLocatedError", err: graphql.NewLocatedError(errors.New("failed"), nil)},
		{name: "literal", err: &gqlerrors.Error{Message: "failed"}},
		{name: "with locations", err: syntaxError.(*gqlerrors.Error), locations: []location.SourceLocation{{Line: 2, Column: 3}}},
		{name: "with a path", err: &gqlerrors.Error{Message: "failed", Path: []interface{}{"other"}}, path: []interface{}{"other"}, locations: []location.SourceLocation{}},
	} {
		before := *tt.err
		before.Path, before.Locations = slices.Clone(before.Path), slices.Clone(before.Locations)
		nonNull := failingFields(graphql.NewNonNull(graphql.String), tt.err)
		for field, nullable := range failingFields(graphql.String, tt.err) {
			t.Run(tt.name+"/"+field, func(t *testing.T) {
				item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"bad": nullable, "required": nonNull[field]}})
				schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2}, nil }},
				}})})
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"bad", "required"} {
					result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ items { " + name + " } }"})
					if len(result.Errors) != 2 {
						t.Fatalf("errors = %v, want two", result.Errors)
					}
					for i, got := range result.Errors {
						path, locations := tt.path, tt.locations
						if path == nil {
							path = []interface{}{"items", i, name}
						}
						if locations == nil {
							locations = []location.SourceLocation{{Line: 1, Column: 11}}
						}
						if !reflect.DeepEqual(got.Path, path) || len(got.Locations) != len(locations) || len(locations) > 0 && !reflect.DeepEqual(got.Locations, locations) {
							t.Errorf("%s: error at %v %v, want %v %v", name, got.Path, got.Locations, path, locations)
						}
						if got.OriginalError() != error(tt.err) {
							t.Errorf("%s: the original error is %#v, want that of the resolver", name, got.OriginalError())
						}
					}
				}
				if !reflect.DeepEqual(*tt.err, before) {
					t.Errorf("the error of the resolver changed to %#v", tt.err)
				}
			})
		}
	}
}

func TestErrorPlace_Subscribe(t *testing.T) {
	for _, failure := range []error{gqlerrors.NewError("failed", nil, "", nil, nil, nil), errors.New("failed")} {
		for _, name := range []string{"returned", "panicked"} {
			t.Run(fmt.Sprintf("%T/%s", failure, name), func(t *testing.T) {
				schema, err := graphql.NewSchema(graphql.SchemaConfig{
					Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}}),
					Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
						"event": {Type: graphql.String, Subscribe: failingFields(graphql.String, failure)[name].Resolve},
					}}),
				})
				if err != nil {
					t.Fatal(err)
				}
				var results []*graphql.Result
				for result := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: "subscription { alias: event }"}) {
					results = append(results, result)
				}
				if len(results) != 1 || len(results[0].Errors) != 1 {
					t.Fatalf("results = %v, want one with one error", results)
				}
				got := results[0].Errors[0]
				if !reflect.DeepEqual(got.Path, []interface{}{"alias"}) || !reflect.DeepEqual(got.Locations, []location.SourceLocation{{Line: 1, Column: 16}}) || got.Cause() != failure {
					t.Errorf("error = %#v, want one at the field caused by %v", got, failure)
				}
			})
		}
	}
}
