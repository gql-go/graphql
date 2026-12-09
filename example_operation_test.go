package graphql_test

import (
	"fmt"
	"maps"
	"slices"

	"github.com/gql-go/graphql"
)

// ShopOrder is a model whose create, update and patch inputs are derived.
type ShopOrder struct {
	ID       string  `gql:"key"`
	Customer string  `gql:"create"`
	Email    string  `gql:"create!;update?"`
	Note     *string `gql:"input"`
	Created  string
}

// Each operation takes the fields its tokens put in it, with the
// nullability they give.
func ExampleArgsOf_operations() {
	reg := graphql.NewTypeRegistry()
	for _, op := range []graphql.Operation{graphql.Create, graphql.Update, graphql.Patch} {
		args := graphql.ArgsOf[ShopOrder](reg, op)
		var list []string
		for _, name := range slices.Sorted(maps.Keys(args)) {
			list = append(list, name+": "+args[name].Type.String())
		}
		fmt.Println(op, list)
	}
	fmt.Println(graphql.InputOf[ShopOrder](reg, graphql.InputOfConfig{Operation: graphql.Patch}).Name())
	// Output:
	// Create [customer: String! email: String! note: String]
	// Update [email: String id: String! note: String]
	// Patch [email: String id: String! note: String]
	// PatchShopOrderInput
}

// A patch resolver writes the fields given, an explicit null included, and
// keeps the others. The schema keeps the null with CoercionSpec.
func ExampleArgsAsGiven() {
	reg := graphql.NewTypeRegistry()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": {Type: graphql.Boolean}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"patchOrder": &graphql.Field{
				Type: graphql.String,
				Args: graphql.ArgsOf[ShopOrder](reg, graphql.Patch),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					order, given, err := graphql.ArgsAsGiven[ShopOrder](p)
					if err != nil {
						return nil, err
					}
					fmt.Println(order.ID, given.Leaves(), given.Has("Email"))
					return "ok", nil
				},
			},
		}}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { patchOrder(id: "42", note: null) }`})
	// Output: 42 [ID Note] false
}
