package graphql

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/gql-go/graphql/gqlerrors"
)

// The codes that ErrorCodes sets in the "code" extension of an error.
const (
	// ErrorCodeParseFailed is the code of gqlerrors.KindSyntax.
	ErrorCodeParseFailed = "GRAPHQL_PARSE_FAILED"

	// ErrorCodeValidationFailed is the code of gqlerrors.KindValidation.
	ErrorCodeValidationFailed = "GRAPHQL_VALIDATION_FAILED"

	// ErrorCodeOperationResolutionFailure is the code of
	// gqlerrors.KindOperation.
	ErrorCodeOperationResolutionFailure = "OPERATION_RESOLUTION_FAILURE"

	// ErrorCodeBadUserInput is the code of gqlerrors.KindVariables.
	ErrorCodeBadUserInput = "BAD_USER_INPUT"

	// ErrorCodeDocumentLimitExceeded is the code of a request error that
	// matches gqlerrors.ErrLimit, whatever its kind.
	ErrorCodeDocumentLimitExceeded = "DOCUMENT_LIMIT_EXCEEDED"

	// ErrorCodeRequestCancelled is the code of gqlerrors.KindContext: the
	// context was cancelled or its deadline passed.
	ErrorCodeRequestCancelled = "REQUEST_CANCELLED"

	// ErrorCodeInternalServerError is the code of every other kind.
	ErrorCodeInternalServerError = "INTERNAL_SERVER_ERROR"
)

// ErrorCodes is an ErrorPresenter that sets the "code" extension of an error
// from its kind. An error that has a code keeps it.
func ErrorCodes(_ context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
	if _, ok := err.Extensions["code"]; ok {
		return err
	}
	extensions := make(map[string]interface{}, len(err.Extensions)+1)
	maps.Copy(extensions, err.Extensions)
	extensions["code"] = errorCode(err)
	err.Extensions = extensions
	return err
}

func errorCode(err gqlerrors.FormattedError) string {
	kind := err.Kind()
	// A resolver may return the limit error of another request.
	if kind.IsRequestError() && errors.Is(err, gqlerrors.ErrLimit) {
		return ErrorCodeDocumentLimitExceeded
	}
	switch kind {
	case gqlerrors.KindSyntax:
		return ErrorCodeParseFailed
	case gqlerrors.KindValidation:
		return ErrorCodeValidationFailed
	case gqlerrors.KindOperation:
		return ErrorCodeOperationResolutionFailure
	case gqlerrors.KindVariables:
		return ErrorCodeBadUserInput
	case gqlerrors.KindContext:
		return ErrorCodeRequestCancelled
	}
	return ErrorCodeInternalServerError
}

// WithExtensions returns an error that wraps err and adds extensions to those
// that err already reports in the "extensions" entry of its response error;
// for a key in both, extensions wins. It returns err itself when it is nil or
// extensions is empty. The map must not be changed afterwards.
func WithExtensions(err error, extensions map[string]interface{}) error {
	if err == nil || len(extensions) == 0 {
		return err
	}
	return &extendedError{err: err, extensions: extensions}
}

type extendedError struct {
	err        error
	extensions map[string]interface{}
}

func (e *extendedError) Error() string { return e.err.Error() }

func (e *extendedError) Unwrap() error { return e.err }

// Extensions merges the layers in one pass, since a resolver may add one for
// each item of a list.
func (e *extendedError) Extensions() map[string]interface{} {
	layers := []*extendedError{e}
	for {
		inner, ok := layers[len(layers)-1].err.(*extendedError)
		if !ok {
			break
		}
		layers = append(layers, inner)
	}
	merged := map[string]interface{}{}
	maps.Copy(merged, gqlerrors.FormatError(layers[len(layers)-1].err).Extensions)
	for _, layer := range slices.Backward(layers) {
		maps.Copy(merged, layer.extensions)
	}
	return merged
}
