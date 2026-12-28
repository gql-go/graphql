package gqlerrors

import (
	"errors"

	"github.com/gql-go/graphql/internal/errlimit"
)

// ErrLimit is the error that every document limit error matches with
// errors.Is: parser.ErrMaxTokens, parser.ErrMaxDepth,
// graphql.ErrMaxMergedFields, graphql.ErrMaxFragmentVisits,
// graphql.ErrMaxErrors, graphql.ErrMaxOperationDepth
// and graphql.ErrMaxAliases all wrap it, so one check tells a document
// rejected for its size or cost from a malformed or invalid one.
var ErrLimit = errors.New("graphql: document limit exceeded")

func init() {
	errlimit.Tag = func(err error, limit error) {
		err.(*Error).limit = limit
	}
}

// Is reports whether g reports the document limit target, or was caused by
// an error that does, when target is ErrLimit or an error that wraps it, such
// as parser.ErrMaxTokens. For any other target it reports false, so that
// errors.Is matches other errors on g as it always has.
func (g *Error) Is(target error) bool {
	if g == nil || !errors.Is(target, ErrLimit) {
		return false
	}
	if g.limit != nil && errors.Is(g.limit, target) {
		return true
	}
	return causedByLimit(g.OriginalError, target)
}

// Is reports whether g was caused by an error that reports the document
// limit target, when target is ErrLimit or an error that wraps it, such as
// parser.ErrMaxTokens. For any other target it reports false, so that
// errors.Is matches other errors on g as it always has.
func (g FormattedError) Is(target error) bool {
	if !errors.Is(target, ErrLimit) {
		return false
	}
	return causedByLimit(g.originalError, target)
}

// causedByLimit reports whether the chain of err, followed through the
// layers of this package to the innermost one, matches the limit target.
func causedByLimit(err, target error) bool {
	if err == nil {
		return false
	}
	cause := FormattedError{originalError: err}.Cause()
	// A nil *FormattedError would panic in its Is method.
	if fe, ok := cause.(*FormattedError); ok && fe == nil {
		return false
	}
	return errors.Is(cause, target)
}
