// Package errkind lets the root package record the kind and the validation
// rule of an error, which gqlerrors keeps in unexported fields.
package errkind

// Set records kind, a gqlerrors.Kind, and rule on err, a
// *gqlerrors.FormattedError. Package gqlerrors sets it when it is initialised.
var Set func(err error, kind int, rule string)
