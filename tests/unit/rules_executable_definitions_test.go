package unit_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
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
