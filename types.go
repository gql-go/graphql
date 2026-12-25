package graphql

import (
	"errors"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
)

// type Schema interface{}

// Result has the response, errors and extensions from the resolved schema
type Result struct {
	Data       interface{}                `json:"data"`
	Errors     []gqlerrors.FormattedError `json:"errors,omitempty"`
	Extensions map[string]interface{}     `json:"extensions,omitempty"`

	// fromCache tells that a ResponseCache gave Data.
	fromCache bool
}

// FromCache reports whether a ResponseCache gave the data of r, from its
// store or from an identical request that ran at the same time, instead of
// an execution of this request.
func (r *Result) FromCache() bool {
	return r != nil && r.fromCache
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

// ResultJSON returns a value that encoding/json encodes as result, except
// that an error without locations has no "locations" key, as in the
// specification and graphql-js, instead of an empty list or null. Pass it
// to json.Marshal, json.MarshalIndent or a json.Encoder in place of result;
// result is not changed. A nil result encodes as null.
func ResultJSON(result *Result) interface{} {
	if result == nil {
		return nil
	}
	out := resultJSON{Data: result.Data, Extensions: result.Extensions}
	if result.Errors != nil {
		out.Errors = make([]formattedErrorJSON, len(result.Errors))
		for i, err := range result.Errors {
			out.Errors[i] = formattedErrorJSON{
				Message:    err.Message,
				Locations:  err.Locations,
				Path:       err.Path,
				Extensions: err.Extensions,
			}
		}
	}
	return out
}

// resultJSON encodes as Result, with errors encoded by formattedErrorJSON.
type resultJSON struct {
	Data       interface{}            `json:"data"`
	Errors     []formattedErrorJSON   `json:"errors,omitempty"`
	Extensions map[string]interface{} `json:"extensions,omitempty"`
}

// formattedErrorJSON encodes as gqlerrors.FormattedError, without the
// "locations" key when there are none.
type formattedErrorJSON struct {
	Message    string                    `json:"message"`
	Locations  []location.SourceLocation `json:"locations,omitempty"`
	Path       []interface{}             `json:"path,omitempty"`
	Extensions map[string]interface{}    `json:"extensions,omitempty"`
}
