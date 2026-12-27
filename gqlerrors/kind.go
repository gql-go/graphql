package gqlerrors

import "github.com/gql-go/graphql/internal/errkind"

// Kind tells where an error of a result comes from.
type Kind int

const (
	// KindUnknown is the kind of an error built by hand or reported by an
	// extension hook.
	KindUnknown Kind = iota

	// KindSyntax is the kind of a document that does not parse.
	KindSyntax

	// KindValidation is the kind of an error that a validation rule reports.
	KindValidation

	// KindOperation is the kind of a document whose operation cannot be
	// selected or planned: none, an unknown or ambiguous name, or a root type
	// that the schema does not have.
	KindOperation

	// KindVariables is the kind of variable values that do not fit their
	// types.
	KindVariables

	// KindResolver is the kind of an error that a resolver, a batch resolver,
	// a Subscribe function or the fetch function of a loader returned.
	KindResolver

	// KindPanic is the kind of a panic in the application's code, such as a
	// resolver or a scalar.
	KindPanic

	// KindExecution is the kind of an error that the library raises while it
	// executes a field, such as a null in a non-null field.
	KindExecution

	// KindContext is the kind of the error of the caller's context, once it
	// ends.
	KindContext
)

// IsRequestError reports whether errors of kind k are raised before execution
// starts: syntax, validation, operation and variables.
func (k Kind) IsRequestError() bool {
	switch k {
	case KindSyntax, KindValidation, KindOperation, KindVariables:
		return true
	}
	return false
}

// Kind returns where g comes from. An error that the library did not put in a
// result, such as one built by hand, is KindUnknown.
func (g FormattedError) Kind() Kind {
	return g.kind
}

// Rule returns the name of the validation rule that reported g, such as
// "FieldsOnCorrectTypeRule". It is empty for other errors, and for a rule
// without a name.
func (g FormattedError) Rule() string {
	return g.rule
}

func init() {
	errkind.Set = func(err error, kind int, rule string) {
		formatted := err.(*FormattedError)
		formatted.kind, formatted.rule, formatted.mask = Kind(kind), rule, errkind.Mask{}
	}
	errkind.SetMask = func(err error, mask errkind.Mask) { err.(*FormattedError).mask = mask }
	errkind.MaskOf = func(err error) errkind.Mask { return err.(*FormattedError).mask }
}
