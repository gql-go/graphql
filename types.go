package graphql

import (
	"errors"

	"github.com/gql-go/graphql/gqlerrors"
)

// type Schema interface{}

// Result has the response, errors and extensions from the resolved schema
type Result struct {
	Data       interface{}                `json:"data"`
	Errors     []gqlerrors.FormattedError `json:"errors,omitempty"`
	Extensions map[string]interface{}     `json:"extensions,omitempty"`
}

// HasErrors just a simple function to help you decide if the result has errors or not
func (r *Result) HasErrors() bool {
	return len(r.Errors) > 0
}

// ErrorsJoined returns all errors in r.Errors combined with errors.Join, or
// nil when r is nil or has no errors.
func (r *Result) ErrorsJoined() error {
	if r == nil || len(r.Errors) == 0 {
		return nil
	}
	errs := make([]error, len(r.Errors))
	for i, err := range r.Errors {
		errs[i] = joinedFormattedError{err: err}
	}
	return errors.Join(errs...)
}

type joinedFormattedError struct {
	err gqlerrors.FormattedError
}

func (e joinedFormattedError) Error() string {
	return e.err.Error()
}

func (e joinedFormattedError) Unwrap() []error {
	orig := e.err.OriginalError()
	if orig == nil {
		return []error{e.err}
	}
	if gqlErr, ok := orig.(*gqlerrors.Error); ok && gqlErr.OriginalError != nil {
		return []error{e.err, orig, gqlErr.OriginalError}
	}
	return []error{e.err, orig}
}
