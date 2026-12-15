// Package errlimit lets the packages that enforce the document limits mark
// their errors with the limit's sentinel, which gqlerrors keeps in an
// unexported field so that the exported fields of the error stay as they
// were.
package errlimit

// Tag records limit as the document limit that err, a *gqlerrors.Error,
// reports. Package gqlerrors sets it when it is initialised.
var Tag func(err error, limit error)
