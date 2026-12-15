package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
)

func TestValidate_FieldsOnCorrectTypeErrorMessage_WorksWithNoSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{}, []string{})
	expected := `Cannot query field "f" on type "T".`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_WorksWithNoSmallNumbersOfTypeSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{"A", "B"}, []string{})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean to use an inline fragment on "A" or "B"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_WorksWithNoSmallNumbersOfFieldSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{}, []string{"z", "y"})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean "z" or "y"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}
func TestValidate_FieldsOnCorrectTypeErrorMessage_OnlyShowsOneSetOfSuggestionsAtATimePreferringTypes(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{"A", "B"}, []string{"z", "y"})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean to use an inline fragment on "A" or "B"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_LimitLotsOfTypeSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{"A", "B", "C", "D", "E", "F"}, []string{})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean to use an inline fragment on "A", "B", "C", "D", or "E"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_LimitLotsOfFieldSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage(
		"f", "T", []string{}, []string{"z", "y", "x", "w", "v", "u"},
	)
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean "z", "y", "x", "w", or "v"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}
