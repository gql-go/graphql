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

// ErrorsJoined returns the errors in r.Errors combined with errors.Join, or
// nil when r is nil or has no errors. errors.Is and errors.As on the returned
// error reach each FormattedError and the errors it was built from, down to the
// error returned by the resolver, at any nesting depth.
func (r *Result) ErrorsJoined() error {
	if r == nil || len(r.Errors) == 0 {
		return nil
	}
	errs := make([]error, len(r.Errors))
	for i, err := range r.Errors {
		errs[i] = errorChain{err: err}
	}
	return errors.Join(errs...)
}

// errorChain exposes the original error of the gqlerrors types to errors.Is
// and errors.As. The types themselves do not implement Unwrap, so adding it
// there would change how existing callers match them.
type errorChain struct {
	err error
}

func (e errorChain) Error() string {
	return e.err.Error()
}

func (e errorChain) Unwrap() []error {
	var orig error
	switch err := e.err.(type) {
	case gqlerrors.FormattedError:
		orig = err.OriginalError()
	case *gqlerrors.Error:
		if err != nil {
			orig = err.OriginalError
		}
	case gqlerrors.Error:
		orig = err.OriginalError
	}
	// A nil *FormattedError would panic in its Is method.
	if fe, ok := orig.(*gqlerrors.FormattedError); orig == nil || ok && fe == nil {
		return []error{e.err}
	}
	return []error{e.err, errorChain{err: orig}}
}
