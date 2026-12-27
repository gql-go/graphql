package graphql

import (
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
)

// SpecifiedSDLRules holds the validation rules for type system documents.
var SpecifiedSDLRules = []ValidationRuleFn{
	sdlDefinitionsRule,
	sdlDefinitionNamesRule,
	UniqueDirectiveNamesRule,
	sdlKnownTypesRule,
	sdlDirectiveUsesRule,
	sdlInputLiteralsRule,
	UniqueDirectivesPerLocationRule,
	UniqueArgumentNamesRule,
	UniqueInputFieldNamesRule,
}

// ValidateSDL validates a type system document. Pass a nil schema to validate
// a standalone document or an existing schema to validate additions to it.
// A nil or empty rule list selects SpecifiedSDLRules. Custom rules receive the
// document and optional schema, with executable type information unset.
func ValidateSDL(schema *Schema, document *ast.Document, rules []ValidationRuleFn) ValidationResult {
	if document == nil {
		return ValidationResult{Errors: []gqlerrors.FormattedError{formatKind(gqlerrors.NewFormattedError("Must provide document"), gqlerrors.KindValidation)}}
	}
	if len(rules) == 0 {
		rules = SpecifiedSDLRules
	}
	errs := visitUsingRules(schema, nil, document, rules, ValidationOptions{})
	return ValidationResult{IsValid: len(errs) == 0, Errors: errs}
}
