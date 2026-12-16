package testutil_test

import (
	"reflect"
	"strings"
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

func TestStarWarsDroidQueryWithInvalidID(t *testing.T) {
	result := graphql.Do(graphql.Params{
		Schema:        testutil.StarWarsSchema,
		RequestString: `query { droid(id: "abc") { name } }`,
	})
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "invalid syntax") {
		t.Fatalf("droid query errors = %v, want one id parse error", result.Errors)
	}
	want := map[string]interface{}{"droid": nil}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("droid query data = %#v, want %#v", result.Data, want)
	}
}
