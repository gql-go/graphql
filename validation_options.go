package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
)

// ValidationOptions bound the work validation does on a document, so that a
// document written to be costly cannot keep a server busy. The zero value
// has the default limits.
type ValidationOptions struct {
	// MaxMergedFields is the largest number of fields and fragment spreads
	// that the check that fields of the same response name can be merged,
	// OverlappingFieldsCanBeMergedRule, may examine in a document. The check
	// examines each selection twice, for the shapes of the fields and for
	// their names and arguments, and again each time it is merged with
	// others, such as a fragment spread under many different aliases. Zero
	// means DefaultMaxMergedFields and a negative value means no limit. A
	// document that needs more is invalid.
	MaxMergedFields int

	// MaxErrors is the largest number of errors validation reports. Past it,
	// validation stops and reports one more error, "Too many validation
	// errors, error limit reached. Validation aborted.", as graphql-js does.
	// Zero means DefaultMaxErrors and a negative value means no limit.
	MaxErrors int
}

// DefaultMaxErrors is the number of errors ValidationOptions allows
// validation to report when MaxErrors is zero, the default of graphql-js.
const DefaultMaxErrors = 100

// tooManyErrors is the error validation ends with past MaxErrors.
const tooManyErrors = "Too many validation errors, error limit reached. Validation aborted."

// DefaultMaxMergedFields is the number of fields ValidationOptions allows the
// overlapping fields check to examine when MaxMergedFields is zero. It is far
// beyond what real documents use.
const DefaultMaxMergedFields = 1000000

// NoValidationLimits returns options that remove every limit of
// ValidationOptions, for documents from trusted sources only. The rule on
// overlapping fields still stops comparing pairs of fields after a fixed
// number of comparisons.
func NoValidationLimits() ValidationOptions {
	return ValidationOptions{MaxMergedFields: -1, MaxErrors: -1}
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

// ValidateDocumentWithOptions is ValidateDocument with the limits of
// options; ValidateDocument uses the zero ValidationOptions.
func ValidateDocumentWithOptions(schema *Schema, astDoc *ast.Document, rules []ValidationRuleFn, options ValidationOptions) ValidationResult {
	return validateDocument(schema, astDoc, rules, options)
}

func comparedFieldsMessage() string {
	return "Document has too many fields of the same response name to compare; it is too costly to validate."
}

func mergedFieldsMessage(limit int) string {
	return fmt.Sprintf("Validating the document examines more than %d fields; it is too costly to validate.", limit)
}
