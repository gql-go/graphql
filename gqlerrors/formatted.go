package gqlerrors

import (
	"errors"

	"github.com/gql-go/graphql/internal/errkind"
	"github.com/gql-go/graphql/language/location"
)

type ExtendedError interface {
	error
	Extensions() map[string]interface{}
}

type FormattedError struct {
	Message       string                    `json:"message"`
	Locations     []location.SourceLocation `json:"locations"`
	Path          []interface{}             `json:"path,omitempty"`
	Extensions    map[string]interface{}    `json:"extensions,omitempty"`
	originalError error
	kind          Kind
	rule          string
	mask          errkind.Mask
}

func (g FormattedError) OriginalError() error {
	return g.originalError
}

// Cause returns the error that g comes from without the layers of this
// package around it, the located and formatted errors the executor adds: for
// a field, the error its resolver returned or panicked with, which errors.Is
// and errors.As reach through the application's own wrapping. For an error
// with no such cause, such as a validation error, it returns the innermost
// layer; for a FormattedError built by hand, nil. The gqlerrors types do not
// unwrap, so that errors.Is and errors.As on them match as they always have;
// Cause is the way to their cause.
func (g FormattedError) Cause() error {
	err := g.originalError
	for {
		var inner error
		switch e := err.(type) {
		case *Error:
			if e != nil {
				inner = e.OriginalError
			}
		case Error:
			inner = e.OriginalError
		case FormattedError:
			inner = e.originalError
		case *FormattedError:
			if e != nil {
				inner = e.originalError
			}
		}
		if inner == nil {
			return err
		}
		err = inner
	}
}

func (g FormattedError) Error() string {
	return g.Message
}

func NewFormattedError(message string) FormattedError {
	err := errors.New(message)
	return FormatError(err)
}

func FormatError(err error) FormattedError {
	switch err := err.(type) {
	case FormattedError:
		return err
	case *Error:
		ret := FormattedError{
			Message:       err.Error(),
			Locations:     err.Locations,
			Path:          err.Path,
			originalError: err,
		}
		ret.Extensions = errorExtensions(err.OriginalError)
		return ret
	case Error:
		return FormatError(&err)
	default:
		return FormattedError{
			Message:       err.Error(),
			Locations:     []location.SourceLocation{},
			Extensions:    errorExtensions(err),
			originalError: err,
		}
	}
}

// errorExtensions returns the extensions of the first error along the chain
// of err, outermost first, that has some: an ExtendedError with non-nil
// Extensions, or a FormattedError with Extensions. It follows the located
// errors and formatted errors of this package, which do not unwrap, and the
// Unwrap of other errors, such as the application's %w wrapping.
func errorExtensions(err error) map[string]interface{} {
	switch e := err.(type) {
	case nil:
		return nil
	case ExtendedError:
		if extensions := e.Extensions(); extensions != nil {
			return extensions
		}
		return unwrappedExtensions(err)
	case FormattedError:
		if e.Extensions != nil {
			return e.Extensions
		}
		return errorExtensions(e.originalError)
	case *FormattedError:
		if e == nil {
			return nil
		}
		return errorExtensions(*e)
	case *Error:
		if e == nil {
			return nil
		}
		return errorExtensions(e.OriginalError)
	case Error:
		return errorExtensions(e.OriginalError)
	}
	return unwrappedExtensions(err)
}

// unwrappedExtensions returns errorExtensions of the errors err wraps.
func unwrappedExtensions(err error) map[string]interface{} {
	switch e := err.(type) {
	case interface{ Unwrap() error }:
		return errorExtensions(e.Unwrap())
	case interface{ Unwrap() []error }:
		for _, wrapped := range e.Unwrap() {
			if extensions := errorExtensions(wrapped); extensions != nil {
				return extensions
			}
		}
	}
	return nil
}

func FormatErrors(errs ...error) []FormattedError {
	formattedErrors := []FormattedError{}
	for _, err := range errs {
		formattedErrors = append(formattedErrors, FormatError(err))
	}
	return formattedErrors
}
