package integration_test

import (
	"testing"

	"github.com/gql-go/graphql"
)

func g(t *testing.T, p graphql.Params) *graphql.Result {
	return graphql.Do(p)
}
