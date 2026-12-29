package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
)

// ValidationOptions bound the work validation does on a document, so that a
// document written to be costly cannot keep a server busy, and tell what its
// errors reveal. The zero value has the default limits. The error of each limit
// matches its sentinel, ErrMaxMergedFields, ErrMaxFragmentVisits or
// ErrMaxErrors, and gqlerrors.ErrLimit with errors.Is.
type ValidationOptions struct {
	// MaxMergedFields is the largest number of fields and fragment spreads
	// that the check that fields of the same response name can be merged,
	// OverlappingFieldsCanBeMergedRule, may examine in a document. The check
	// examines each selection twice, for the shapes of the fields and for
	// their names and arguments, and again each time it is merged with
	// others, such as a fragment spread under many different aliases. Zero
	// means DefaultMaxMergedFields and a negative value means no limit. A
	// document that needs more is invalid, with an error that errors.Is
	// matches with ErrMaxMergedFields.
	MaxMergedFields int

	// MaxFragmentVisits is the largest amount of work that the rules on
	// variables may do again on the same fragments for the operations of a
	// document: for each operation, the fragments it reaches that lead to a
	// variable, with the fragments they spread and the variables they use, and
	// one more for each 100 bytes of the names of these variables. A document
	// of one operation is not limited. Zero means
	// DefaultMaxFragmentVisits and a negative value means no limit. A document
	// that needs more is invalid, with an error that errors.Is matches with
	// ErrMaxFragmentVisits.
	MaxFragmentVisits int

	// MaxErrors is the largest number of errors validation reports. Past it,
	// validation stops and reports one more error, "Too many validation
	// errors, error limit reached. Validation aborted.", as graphql-js does;
	// errors.Is matches that error, and no other, with ErrMaxErrors. Zero
	// means DefaultMaxErrors and a negative value means no limit.
	MaxErrors int

	// HideSuggestions leaves the names of the schema that are close to an
	// unknown one, as in 'Did you mean "name"?', out of the errors of the
	// library's rules. A server that hides its schema sets it together with
	// NoSchemaIntrospectionRule.
	HideSuggestions bool
}

// DefaultMaxErrors is the number of errors ValidationOptions allows
// validation to report when MaxErrors is zero, the default of graphql-js.
const DefaultMaxErrors = 100

// tooManyErrors is the error validation ends with past MaxErrors.
const tooManyErrors = "Too many validation errors, error limit reached. Validation aborted."

// ErrMaxMergedFields is the sentinel that errors.Is matches, as well as
// gqlerrors.ErrLimit, on the validation error for a document whose
// overlapping fields check examines more fields than
// ValidationOptions.MaxMergedFields.
var ErrMaxMergedFields = fmt.Errorf("%w: more merged fields than ValidationOptions.MaxMergedFields", gqlerrors.ErrLimit)

// ErrMaxFragmentVisits is the sentinel that errors.Is matches, as well as
// gqlerrors.ErrLimit, on the validation error for a document whose operations
// visit fragments more than ValidationOptions.MaxFragmentVisits.
var ErrMaxFragmentVisits = fmt.Errorf("%w: more fragment visits than ValidationOptions.MaxFragmentVisits", gqlerrors.ErrLimit)

// ErrMaxErrors is the cause of the last validation error of a document with
// more errors than ValidationOptions.MaxErrors, the one that says validation
// was aborted: errors.Is matches it, and gqlerrors.ErrLimit, on that
// gqlerrors.FormattedError only.
var ErrMaxErrors = fmt.Errorf("%w: more errors than ValidationOptions.MaxErrors", gqlerrors.ErrLimit)

// ErrMaxOperationDepth is the sentinel that errors.Is matches, as well as
// gqlerrors.ErrLimit, on the validation errors of MaxDepthRule.
var ErrMaxOperationDepth = fmt.Errorf("%w: deeper than MaxDepthRule allows", gqlerrors.ErrLimit)

// ErrMaxAliases is the sentinel that errors.Is matches, as well as
// gqlerrors.ErrLimit, on the validation errors of MaxAliasesRule.
var ErrMaxAliases = fmt.Errorf("%w: more aliases than MaxAliasesRule allows", gqlerrors.ErrLimit)

// tooManyErrorsError is the error validation ends with past MaxErrors.
type tooManyErrorsError struct{}

func (tooManyErrorsError) Error() string { return tooManyErrors }

func (tooManyErrorsError) Unwrap() error { return ErrMaxErrors }

// DefaultMaxMergedFields is the number of fields ValidationOptions allows the
// overlapping fields check to examine when MaxMergedFields is zero. It is far
// beyond what real documents use.
const DefaultMaxMergedFields = 1000000

// DefaultMaxFragmentVisits is the limit of ValidationOptions.MaxFragmentVisits
// when it is zero. It is far beyond what real documents use.
const DefaultMaxFragmentVisits = 1000000

// NoValidationLimits returns options that remove every limit of
// ValidationOptions, for documents from trusted sources only. The rule on
// overlapping fields still stops comparing pairs of fields after a fixed
// number of comparisons.
func NoValidationLimits() ValidationOptions {
	return ValidationOptions{MaxMergedFields: -1, MaxFragmentVisits: -1, MaxErrors: -1}
}

// maxErrors returns the limit options set, or -1 for none.
func (options ValidationOptions) maxErrors() int {
	switch {
	case options.MaxErrors == 0:
		return DefaultMaxErrors
	case options.MaxErrors < 0:
		return -1
	}
	return options.MaxErrors
}

// maxMergedFields returns the limit options set, or -1 for none.
func (options ValidationOptions) maxMergedFields() int {
	switch {
	case options.MaxMergedFields == 0:
		return DefaultMaxMergedFields
	case options.MaxMergedFields < 0:
		return -1
	}
	return options.MaxMergedFields
}

// maxFragmentVisits returns the limit options set, or -1 for none.
func (options ValidationOptions) maxFragmentVisits() int {
	switch {
	case options.MaxFragmentVisits == 0:
		return DefaultMaxFragmentVisits
	case options.MaxFragmentVisits < 0:
		return -1
	}
	return options.MaxFragmentVisits
}

// ValidateDocumentWithOptions is ValidateDocument with the limits of
// options; ValidateDocument uses the zero ValidationOptions.
func ValidateDocumentWithOptions(schema *Schema, astDoc *ast.Document, rules []ValidationRuleFn, options ValidationOptions) ValidationResult {
	return validateDocument(schema, astDoc, rules, options)
}

func comparedFieldsMessage() string {
	return "Document has too many fields of the same response name to compare; it is too costly to validate."
}

func fragmentVisitsMessage(limit int) string {
	return fmt.Sprintf("Validating the operations of the document visits its fragments more than %d times; it is too costly to validate.", limit)
}

func mergedFieldsMessage(limit int) string {
	return fmt.Sprintf("Validating the document examines more than %d fields; it is too costly to validate.", limit)
}
