package unit_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

func TestExecutableDefinitionsRule(t *testing.T) {
	for _, tt := range []struct {
		name     string
		document string
		errors   []gqlerrors.FormattedError
	}{
		{
			name:     "operation only",
			document: `query Foo { dog { name } }`,
		},
		{
			name: "operation and fragment",
			document: `query Foo { dog { ...Frag } }
fragment Frag on Dog { name }`,
		},
		{
			name: "type definitions",
			document: `query Foo { dog { name } }
type Cow { name: String }
extend type Dog { color: String }`,
			errors: []gqlerrors.FormattedError{
				testutil.RuleError(`The "Cow" definition is not executable.`, 2, 1),
				testutil.RuleError(`The "Dog" definition is not executable.`, 3, 1),
			},
		},
		{
			name: "schema and directive definitions",
			document: `schema { query: Query }
type Query { test: String }
directive @example on FIELD`,
			errors: []gqlerrors.FormattedError{
				testutil.RuleError(`The schema definition is not executable.`, 1, 1),
				testutil.RuleError(`The "Query" definition is not executable.`, 2, 1),
				testutil.RuleError(`The "example" definition is not executable.`, 3, 1),
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.errors == nil {
				testutil.ExpectPassesRule(t, graphql.ExecutableDefinitionsRule, tt.document)
				return
			}
			testutil.ExpectFailsRule(t, graphql.ExecutableDefinitionsRule, tt.document, tt.errors)
		})
	}
}

// The rule stops at the error limit of ValidationOptions.MaxErrors, which
// reports one more error and aborts validation.
func TestExecutableDefinitionsRule_ErrorLimit(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: "{ dog { name } } " + strings.Repeat("scalar A ", 5)})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateDocumentWithOptions(testutil.TestSchema, doc, []graphql.ValidationRuleFn{graphql.ExecutableDefinitionsRule}, graphql.ValidationOptions{MaxErrors: 2})
	if len(result.Errors) != 3 || result.Errors[0].Message != `The "A" definition is not executable.` ||
		!strings.Contains(result.Errors[2].Message, "Validation aborted") {
		t.Errorf("expected two errors and the limit error, got %v", result.Errors)
	}
}

// A named definition built without its name, which the parser never gives,
// is named by its kind.
func TestExecutableDefinitionsRule_DefinitionWithoutName(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: "{ dog { name } } type Cow { name: String }"})
	if err != nil {
		t.Fatal(err)
	}
	doc.Definitions[1].(*ast.ObjectDefinition).Name = nil
	result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{graphql.ExecutableDefinitionsRule})
	if len(result.Errors) != 1 || result.Errors[0].Message != "The ObjectDefinition definition is not executable." {
		t.Errorf("expected the error named by kind, got %v", result.Errors)
	}
}

func TestExecutableDefinitionsRule_TypeSystemExtension(t *testing.T) {
	doc, err := parser.ParseSDL(parser.ParseParams{Source: "{ dog { name } } extend enum DogCommand { ROLL } extend schema { mutation: Query }"})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{graphql.ExecutableDefinitionsRule})
	if len(result.Errors) != 2 ||
		result.Errors[0].Message != `The "DogCommand" definition is not executable.` ||
		result.Errors[1].Message != `The schema definition is not executable.` {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
}
