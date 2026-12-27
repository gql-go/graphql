// Package errkind lets the root package record the kind of an error, its
// validation rule and what a client may see of it, which gqlerrors keeps in
// unexported fields. The functions take a *gqlerrors.FormattedError, and package
// gqlerrors sets them when it is initialised.
package errkind

// Mask is what graphql.MaskErrors needs to know about the message of an error
// that the library raised.
type Mask struct {
	// Opaque is set when the message may carry a value from a resolver.
	Opaque bool

	// Message is the message without the text of the panics in it, when it
	// has any.
	Message string

	// Panicked is set when Message leaves out the text of a panic that was not
	// meant for clients.
	Panicked bool
}

var (
	// Set records kind, a gqlerrors.Kind, and rule on err, and clears its mask.
	Set func(err error, kind int, rule string)

	// SetMask records mask on err.
	SetMask func(err error, mask Mask)

	// MaskOf returns the mask of err.
	MaskOf func(err error) Mask
)
