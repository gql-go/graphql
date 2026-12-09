package graphql

import (
	"context"

	"github.com/gql-go/graphql/gqlerrors"
)

// ErrorPresenter returns the error that a result reports for err, which is
// already formatted: Message, Locations, Path and Extensions are set, and
// err.Cause() is the error a resolver returned or panicked with. It runs once
// for each error of a result, whatever its origin: parsing, validation, the
// coercion of variables, a resolver or the extensions. It may run
// concurrently for different requests. A panic in it leaves the error as it
// came.
type ErrorPresenter func(ctx context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError

func (gq *Schema) errorPresenter() ErrorPresenter {
	if gq == nil || gq.options == nil || gq.options.errorPresenter == nil {
		return nil
	}
	return *gq.options.errorPresenter
}

// presentErrors runs on each error of result the presenter of the call, else
// the schema's, and returns result.
func presentErrors(ctx context.Context, schema *Schema, call ErrorPresenter, result *Result) *Result {
	present := call
	if present == nil {
		present = schema.errorPresenter()
	}
	if present == nil || result == nil {
		return result
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for i, err := range result.Errors {
		result.Errors[i] = presentError(ctx, present, err)
	}
	return result
}

func presentError(ctx context.Context, present ErrorPresenter, err gqlerrors.FormattedError) (presented gqlerrors.FormattedError) {
	defer func() {
		if recover() != nil {
			presented = err
		}
	}()
	return present(ctx, err)
}
