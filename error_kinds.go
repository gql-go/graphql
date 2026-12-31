package graphql

import (
	"errors"
	"fmt"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/internal/errkind"
	"github.com/gql-go/graphql/language/ast"
)

// kindOpaque is gqlerrors.KindExecution for an error whose message may carry a
// value from a resolver, or a detail of the application's code, so that
// MaskErrors hides it. The other errors of that kind name only the schema and
// the request.
const kindOpaque gqlerrors.Kind = -1

// raised is a panic value of the executor: value is what the field fails with,
// which may belong to the application, so its kind goes beside it. A panic with
// any other value is one of the application's code.
type raised struct {
	value interface{}
	kind  gqlerrors.Kind
	// at is the non-null field that failed, for a panic of the error when it is
	// formatted above that field; nil when not known.
	at *panicReport
}

// scalarError is the panic value of a library scalar for a value it cannot
// represent. It is an error of the library only when the library called the
// scalar, which callLibraryScalar tells; from the application's code it is a
// panic as any other.
type scalarError struct{ err error }

func (e scalarError) Error() string { return e.err.Error() }

func (e scalarError) Unwrap() error { return e.err }

// isLibraryScalar reports whether t is one of the scalars that panic with a
// scalarError.
func isLibraryScalar(t Leaf) bool {
	return t == Int64 || t == Uint64 || t == JSON || t == JSONObject
}

// callLibraryScalar calls a function of a library scalar for value, and raises
// its scalarError as an error of kind.
func callLibraryScalar(function func(interface{}) interface{}, value interface{}, kind gqlerrors.Kind) interface{} {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(scalarError); ok {
				panic(raised{value: err, kind: kind})
			}
			panic(r)
		}
	}()
	return function(value)
}

// failureOf returns the value and the kind of r, a recovered panic.
func failureOf(r interface{}) (interface{}, gqlerrors.Kind) {
	switch r := r.(type) {
	case raised:
		return r.value, r.kind
	case errPlanTooDeep, errTooManySelections:
		return r, gqlerrors.KindOperation
	}
	return r, gqlerrors.KindPanic
}

// formatKind is gqlerrors.FormatError with a kind.
func formatKind(err error, kind gqlerrors.Kind) gqlerrors.FormattedError {
	formatted := gqlerrors.FormatError(err)
	if kind == kindOpaque {
		errkind.Set(&formatted, int(gqlerrors.KindExecution), "")
		errkind.SetMask(&formatted, errkind.Mask{Opaque: true})
		return formatted
	}
	errkind.Set(&formatted, int(kind), "")
	return formatted
}

// errPanickingError stands for an error whose methods panic again with what
// they panicked with.
var errPanickingError = errors.New("graphql: an error panicked with an error that panics")

// locateFailure is NewLocatedErrorWithPath for value, what a field failed with.
// Its methods are the application's code: when one panics, the panic, which
// report is told about, is what the field failed with.
func locateFailure(value interface{}, kind gqlerrors.Kind, nodes []ast.Node, path []interface{}, report panicReport) (*gqlerrors.Error, gqlerrors.Kind) {
	for range 2 {
		var located *gqlerrors.Error
		r := catchReported(report, func() {
			if err, ok := value.(*gqlerrors.Error); ok && err == nil {
				_ = err.Error() // Panics, as for a nil pointer of another type.
			}
			located = NewLocatedErrorWithPath(value, nodes, path)
		})
		if r == nil {
			return located, kind
		}
		value, kind = failureOf(r)
	}
	return NewLocatedErrorWithPath(errPanickingError, nodes, path), gqlerrors.KindPanic
}

// formatFailure is formatKind for value, what a field or the execution failed
// with. As in locateFailure, a panic of its methods is the error instead, at the
// place of value when that is located, and at that of report for what it lacks.
// An error without a path gets its place in the same way, and is not changed.
func formatFailure(value interface{}, kind gqlerrors.Kind, report panicReport) gqlerrors.FormattedError {
	var nodes []ast.Node
	var path []interface{}
	if located, ok := value.(*gqlerrors.Error); ok && located != nil {
		nodes, path = located.Nodes, located.Path
	}
	if len(nodes) == 0 {
		nodes = report.nodes
	}
	if len(path) == 0 {
		path = report.path.AsArray()
	}
	for attempt := range 2 {
		var formatted gqlerrors.FormattedError
		r := catchReported(report, func() {
			err, ok := value.(error)
			if !ok {
				err = fmt.Errorf("%v", value)
			}
			formatted = formatKind(err, kind)
		})
		if r == nil {
			if len(formatted.Path) == 0 && len(path) > 0 {
				formatted.Path = path
				if len(formatted.Locations) == 0 {
					formatted.Locations = gqlerrors.NewError("", nodes, "", nil, nil, nil).Locations
				}
			}
			return formatted
		}
		if attempt == 0 {
			value, kind = failureOf(r)
			value, kind = locateFailure(value, kind, nodes, path, report)
		}
	}
	return formatKind(NewLocatedErrorWithPath(errPanickingError, nodes, path), gqlerrors.KindPanic)
}

// catchReported calls f and returns what it panicked with, told to report, or
// nil.
func catchReported(report panicReport, f func()) (r interface{}) {
	defer func() {
		if r = recover(); r != nil {
			r = report.of(r)
		}
	}()
	f()
	return nil
}

// failedWith returns a result with err alone.
func failedWith(err error, kind gqlerrors.Kind) *Result {
	return &Result{Errors: []gqlerrors.FormattedError{formatKind(err, kind)}}
}

// waitErrorKind returns the kind of an error of waiting for a batch: that of
// the caller's context, unless the value waits for itself.
func waitErrorKind(err error) gqlerrors.Kind {
	if err == errLoadCycle {
		return gqlerrors.KindExecution
	}
	return gqlerrors.KindContext
}
