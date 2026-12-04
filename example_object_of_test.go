package graphql_test

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/gql-go/graphql"
)

type exampleAccount struct {
	ID       uint   `gql:"description:Database identifier."`
	Name     string `gql:"description:Full name, as shown in the profile."`
	Nickname sql.NullString
	Password string `json:"-"`
}

// The object type has id: Int!, name: String! and nickname: String, read from
// the struct; the password is left out.
func ExampleObjectOf() {
	account := graphql.ObjectOf[exampleAccount](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{Name: "Account"})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"me": &graphql.Field{
					Type: account,
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return &exampleAccount{ID: 1, Name: "Ursula", Password: "secret"}, nil
					},
				},
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ me { id name nickname } }`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"me":{"id":1,"name":"Ursula","nickname":null}}}
}
