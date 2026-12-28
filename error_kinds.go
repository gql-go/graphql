package graphql

import (
	"slices"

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
		if err, ok := r.value.(error); ok && r.kind == gqlerrors.KindResolver {
			return err, resolverErrorKind(err)
		}
		return r.value, r.kind
	case errPlanTooDeep, errTooManySelections:
		return r, gqlerrors.KindOperation
	}
	return r, gqlerrors.KindPanic
}

// resolverErrorKind returns the kind of an error that a resolver returned, which
// is a panic when it is that of Selection.Args.
func resolverErrorKind(err error) gqlerrors.Kind {
	if holdsArgumentsPanic(err) {
		return gqlerrors.KindPanic
	}
	return gqlerrors.KindResolver
}

// holdsArgumentsPanic is errors.As for an argumentsPanic that also follows the
// errors of gqlerrors, which do not unwrap.
func holdsArgumentsPanic(err error) bool {
	var panicked *argumentsPanic
	if e, ok := err.(interface{ As(interface{}) bool }); ok && e.As(&panicked) {
		return true
	}
	switch e := err.(type) {
	case *argumentsPanic:
		return true
	case *gqlerrors.Error:
		return e != nil && holdsArgumentsPanic(e.OriginalError)
	case gqlerrors.Error:
		return holdsArgumentsPanic(e.OriginalError)
	case *gqlerrors.FormattedError:
		return e != nil && holdsArgumentsPanic(e.OriginalError())
	case gqlerrors.FormattedError:
		return holdsArgumentsPanic(e.OriginalError())
	case interface{ Unwrap() error }:
		return holdsArgumentsPanic(e.Unwrap())
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(e.Unwrap(), holdsArgumentsPanic)
	}
	return false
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
