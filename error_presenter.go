package graphql

import (
	"context"
	"maps"
	"slices"

	"github.com/gql-go/graphql/gqlerrors"
)

// ErrorPresenter returns the error that a result reports for err, which is
// already formatted: Message, Locations, Path and Extensions are set, and
// err.Cause() is the error a resolver returned or panicked with. It runs once
// for each error of a result, whatever its origin: parsing, validation, the
// coercion of variables, a resolver or the extensions. It may run
// concurrently for different requests. Its Extensions map, Path and
// Locations are copies the presenter may change; the values inside
// Extensions are shared, so replace a nested value instead of changing it.
// A panic in it leaves the error as it came.
type ErrorPresenter func(ctx context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError

// ErrorPresenters returns a presenter that applies presenters in order, each
// to the error that the one before it returned. A nil presenter is skipped.
func ErrorPresenters(presenters ...ErrorPresenter) ErrorPresenter {
	presenters = slices.Clone(presenters)
	return func(ctx context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
		for _, present := range presenters {
			if present != nil {
				err = present(ctx, err)
			}
		}
		return err
	}
}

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
	// Copies, so that a presenter that panics leaves err as it came, and one
	// that changes them does not change a map an error shares with others.
	own := err
	own.Extensions = maps.Clone(err.Extensions)
	own.Path = slices.Clone(err.Path)
	own.Locations = slices.Clone(err.Locations)
	return present(ctx, own)
}
