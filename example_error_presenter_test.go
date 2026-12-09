package graphql_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// exampleNotFound is an error of the application that clients may see.
type exampleNotFound struct{ what string }

func (e *exampleNotFound) Error() string { return e.what + " not found" }

// Clients see the message and code of the application's own errors; any
// other error is masked.
func ExampleErrorPresenter() {
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"order": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return nil, fmt.Errorf("loading order 42: %w", &exampleNotFound{what: "order"})
		}},
		"report": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return nil, errors.New("pq: connection refused")
		}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
		ErrorPresenter: func(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
			if err.Path == nil {
				return err // parsing and validation errors are for the client
			}
			var notFound *exampleNotFound
			if errors.As(err.Cause(), &notFound) {
				err.Message = notFound.Error()
				err.Extensions = map[string]interface{}{"code": "NOT_FOUND"}
				return err
			}
			err.Message = "internal error"
			err.Extensions = map[string]interface{}{"code": "INTERNAL"}
			return err
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ order report }`})
	for _, err := range result.Errors {
		fmt.Println(err.Path, err.Message, err.Extensions["code"])
	}
	// Unordered output:
	// [order] order not found NOT_FOUND
	// [report] internal error INTERNAL
}
