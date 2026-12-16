package integration_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/testutil"
)

func TestLiteralListErrorsUseItemIndices(t *testing.T) {
	testutil.ExpectFailsRule(t, graphql.ArgumentsOfCorrectTypeRule, `
        {
          complicatedArgs {
            stringListArgField(stringListArg: ["x", 1, "y", 2])
          }
        }
        `,
		[]gqlerrors.FormattedError{
			testutil.RuleError(
				"Argument \"stringListArg\" has invalid value [\"x\", 1, \"y\", 2]."+
					"\nIn element #1: Expected type \"String\", found 1."+
					"\nIn element #3: Expected type \"String\", found 2.",
				4, 47,
			),
		})
}

func TestVariableListErrorsUseItemIndices(t *testing.T) {
	result := graphql.Do(graphql.Params{
		Schema:        variablesTestSchema,
		RequestString: `query q($input: [String!]) { listNN(input: $input) }`,
		VariableValues: map[string]interface{}{
			"input": []interface{}{nil, "x", "y", nil},
		},
	})
	if len(result.Errors) != 1 {
		t.Fatalf("expected one validation error, got %v", result.Errors)
	}
	const want = "\nIn element #0: Expected \"String!\", found null." +
		"\nIn element #3: Expected \"String!\", found null."
	if got := result.Errors[0].Message; !strings.HasSuffix(got, want) {
		t.Fatalf("expected suffix %q, got %q", want, got)
	}
}
