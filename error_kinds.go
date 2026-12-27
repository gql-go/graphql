package graphql

import (
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/internal/errkind"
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
}

// scalarError is the panic value of a library scalar for a value it cannot
// represent, which is an error and not a panic of the application. input is set
// when the value is one of the request.
type scalarError struct {
	err   error
	input bool
}

func (e scalarError) Error() string { return e.err.Error() }

func (e scalarError) Unwrap() error { return e.err }

// failureOf returns the value and the kind of r, a recovered panic. scalar is
// the kind that a scalarError has at this stage of the request.
func failureOf(r interface{}, scalar gqlerrors.Kind) (interface{}, gqlerrors.Kind) {
	switch r := r.(type) {
	case raised:
		return r.value, r.kind
	case scalarError:
		if scalar == gqlerrors.KindExecution {
			return r, kindOpaque
		}
		if r.input {
			return r, scalar
		}
		// A scalar of the application serialized a value of its own.
	case errPlanTooDeep:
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
