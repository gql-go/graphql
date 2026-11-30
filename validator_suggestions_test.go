package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/source"
	"github.com/gql-go/graphql/testutil"
)

// validateWithOptions parses and validates queryString against schema using the
// supplied validation options.
func validateWithOptions(t *testing.T, schema *graphql.Schema, queryString string, opts *graphql.ValidationOptions) graphql.ValidationResult {
	src := source.NewSource(&source.Source{
		Body: []byte(queryString),
		Name: "GraphQL request",
	})
	AST, err := parser.Parse(parser.ParseParams{Source: src})
	if err != nil {
		t.Fatalf("Unexpected parse error: %v", err)
	}
	return graphql.ValidateDocumentWithOptions(schema, AST, nil, opts)
}

// With suggestions enabled (the default), the unknown-field error leaks schema
// field names via the "Did you mean ...?" hint.
func TestValidateDocumentWithOptions_SuggestionsEnabledByDefault(t *testing.T) {
	result := validateWithOptions(t, testutil.TestSchema, `
      { huma }
    `, nil)
	if result.IsValid {
		t.Fatalf("Expected document to be invalid")
	}
	found := false
	for _, e := range result.Errors {
		if e.Message == `Cannot query field "huma" on type "QueryRoot". Did you mean "human"?` {
			found = true
		}
	}
	if !found {
		t.Fatalf("Expected suggestion in message, got: %v", result.Errors)
	}
}

// With DisableSuggestions set, the unknown-field error must not leak schema
// field names.
func TestValidateDocumentWithOptions_DisableSuggestionsOnField(t *testing.T) {
	opts := &graphql.ValidationOptions{DisableSuggestions: true}
	result := validateWithOptions(t, testutil.TestSchema, `
      { huma }
    `, opts)
	if result.IsValid {
		t.Fatalf("Expected document to be invalid")
	}
	for _, e := range result.Errors {
		if e.Message != `Cannot query field "huma" on type "QueryRoot".` {
			t.Fatalf("Expected suggestion-free message, got: %q", e.Message)
		}
	}
}

// The suggestion-free variant must still report the field/type correctly when
// there would have been a type suggestion (inline fragment hint).
func TestValidateDocumentWithOptions_DisableSuggestionsStillReportsError(t *testing.T) {
	opts := &graphql.ValidationOptions{DisableSuggestions: true}
	result := validateWithOptions(t, testutil.TestSchema, `
      fragment fieldOnCorrectType on Pet {
        unknownField
      }
    `, opts)
	if result.IsValid {
		t.Fatalf("Expected document to be invalid")
	}
	if len(result.Errors) == 0 {
		t.Fatalf("Expected at least one error")
	}
	for _, e := range result.Errors {
		if len(e.Message) == 0 {
			t.Fatalf("Expected non-empty error message")
		}
	}
}

var _ = gqlerrors.FormattedError{}