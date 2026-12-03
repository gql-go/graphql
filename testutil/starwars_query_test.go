package testutil_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/testutil"
)

func TestStarWarsDroidQueryWithStringID(t *testing.T) {
	result := graphql.Do(graphql.Params{
		Schema:        testutil.StarWarsSchema,
		RequestString: `query { droid(id: "2001") { name } }`,
	})
	if len(result.Errors) != 0 {
		t.Fatalf("droid query errors: %v", result.Errors)
	}
	want := map[string]interface{}{"droid": map[string]interface{}{"name": "R2-D2"}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("droid query data = %#v, want %#v", result.Data, want)
	}
}
