package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/gql-go/graphql"
)

// A repeatable directive validates twice on a field, the resolver sees both
// uses in document order, and introspection reports isRepeatable.
func TestDirective_IsRepeatable(t *testing.T) {
	tag := graphql.NewDirective(graphql.DirectiveConfig{
		Name:         "tag",
		Locations:    []string{graphql.DirectiveLocationField},
		Args:         graphql.FieldConfigArgument{"name": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)}},
		IsRepeatable: true,
	})
	if !tag.IsRepeatable {
		t.Fatal("IsRepeatable not set")
	}
	var seen []string
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"title": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				for _, directive := range p.Info.FieldASTs[0].Directives {
					seen = append(seen, directive.Arguments[0].Value.GetValue().(string))
				}
				return "t", nil
			}},
		}}),
		Directives: append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), tag),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ title @tag(name: "a") @tag(name: "b") }`})
	if len(result.Errors) > 0 || len(seen) != 2 || seen[0] != "a" || seen[1] != "b" {
		t.Fatalf("errors %v, seen %v", result.Errors, seen)
	}
	got, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __schema { directives { name isRepeatable } } }`}))
	if want := `{"data":{"__schema":{"directives":[{"isRepeatable":false,"name":"include"},{"isRepeatable":false,"name":"skip"},{"isRepeatable":false,"name":"deprecated"},{"isRepeatable":false,"name":"specifiedBy"},{"isRepeatable":false,"name":"oneOf"},{"isRepeatable":true,"name":"tag"}]}}}`; string(got) != want {
		t.Errorf("got %s", got)
	}
}
