package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/testutil"
)

// A query nested two levels deep: human (depth 1) -> name (depth 2).
const maxDepthQueryTwoDeep = `
  {
    human {
      name
    }
  }
`

// A query nested three levels deep: human (1) -> relatives (2) -> name (3).
const maxDepthQueryThreeDeep = `
  {
    human {
      relatives {
        name
      }
    }
  }
`

func TestValidate_MaxDepthRule_DisabledAllowsDeepQuery(t *testing.T) {
	// maxDepth <= 0 disables the rule, so even a deep query must pass.
	testutil.ExpectPassesRule(t, graphql.MaxDepthRule(0), maxDepthQueryThreeDeep)
}

func TestValidate_MaxDepthRule_WithinBudgetPasses(t *testing.T) {
	// Budget of 3 allows a query whose deepest field is at depth 3.
	testutil.ExpectPassesRule(t, graphql.MaxDepthRule(3), maxDepthQueryThreeDeep)
}

func TestValidate_MaxDepthRule_ExceedsBudgetFails(t *testing.T) {
	// Budget of 2 rejects the field at depth 3 (name under relatives).
	testutil.ExpectFailsRule(t, graphql.MaxDepthRule(2), maxDepthQueryThreeDeep, []gqlerrors.FormattedError{
		testutil.RuleError(`Query exceeds maximum depth of 2 at "name" (depth 3).`, 5, 9),
	})
}

func TestValidate_MaxDepthRule_ExactlyAtBudgetPasses(t *testing.T) {
	// Budget of 2 allows the two-level query (deepest field at depth 2).
	testutil.ExpectPassesRule(t, graphql.MaxDepthRule(2), maxDepthQueryTwoDeep)
}