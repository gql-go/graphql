package graphql_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

type sampleExtensionError struct{}

func (sampleExtensionError) Error() string { return "resolver failed" }
func (sampleExtensionError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": "SAMPLE"}
}

func TestResolverErrorExtensionsSurviveFormatting(t *testing.T) {
	formatted := gqlerrors.FormattedError{
		Message:    "resolver failed",
		Extensions: map[string]interface{}{"code": "SAMPLE"},
	}
	cases := []struct {
		name    string
		resolve graphql.FieldResolveFn
	}{
		{"thunk returns extended error", func(graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) { return nil, sampleExtensionError{} }, nil
		}},
		{"resolver returns formatted error", func(graphql.ResolveParams) (interface{}, error) {
			return nil, formatted
		}},
		{"resolver panics with formatted error pointer", func(graphql.ResolveParams) (interface{}, error) {
			panic(&formatted)
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			schema, err := graphql.NewSchema(graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{
					Name: "Root",
					Fields: graphql.Fields{
						"broken": {Type: graphql.String, Resolve: test.resolve},
					},
				}),
			})
			if err != nil {
				t.Fatal(err)
			}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ alias: broken }"})
			if len(result.Errors) != 1 {
				t.Fatalf("errors = %+v, want one", result.Errors)
			}
			got := result.Errors[0]
			if got.Message != formatted.Message || !reflect.DeepEqual(got.Path, []interface{}{"alias"}) || len(got.Locations) != 1 {
				t.Errorf("unexpected located error: %+v", got)
			}
			if !reflect.DeepEqual(got.Extensions, formatted.Extensions) {
				t.Errorf("extensions = %#v, want %#v", got.Extensions, formatted.Extensions)
			}
		})
	}
}
