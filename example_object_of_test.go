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

type exampleWriter struct {
	Name  string
	Email string
	Posts []exampleArticle
}

type exampleArticle struct {
	Title  string
	Author *exampleWriter
}

// Each type reaches the other, so the configuration of the one derived as a
// field is given first: here, a resolver that hides the e-mail.
func ExampleConfigureType() {
	reg := graphql.NewTypeRegistry()
	err := graphql.ConfigureType[exampleWriter](reg, graphql.ObjectOfConfig{
		Name: "Author",
		Fields: graphql.Fields{
			"email": &graphql.Field{
				Type:    graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "hidden", nil },
			},
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	post := graphql.ObjectOf[exampleArticle](reg, graphql.ObjectOfConfig{Name: "Post"})
	author := &exampleWriter{Name: "Ursula", Email: "ursula@example.com"}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"post": &graphql.Field{
					Type: post,
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return exampleArticle{Title: "Earthsea", Author: author}, nil
					},
				},
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ post { title author { name email } } }`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"post":{"author":{"email":"hidden","name":"Ursula"},"title":"Earthsea"}}}
}

type exampleNewAccount struct {
	Name     string
	Password string `json:"-" gql:"nooutput"`
}

type exampleCreateArgs struct {
	Account exampleNewAccount `gql:"name:account"`
}

// The arguments of createAccount are derived from exampleCreateArgs, whose
// account is an input object derived from exampleNewAccount, and ArgsAs
// decodes them back. The password is an input field only.
func ExampleArgsOf() {
	reg := graphql.NewTypeRegistry()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name: "Mutation",
			Fields: graphql.Fields{
				"createAccount": &graphql.Field{
					Type: graphql.ObjectOf[exampleNewAccount](reg, graphql.ObjectOfConfig{Name: "Account"}),
					Args: graphql.ArgsOf[exampleCreateArgs](reg),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						args, err := graphql.ArgsAs[exampleCreateArgs](p)
						fmt.Println("password:", args.Account.Password)
						return args.Account, err
					},
				},
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation {
		createAccount(account: {name: "Ursula", password: "secret"}) { name }
	}`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// password: secret
	// {"data":{"createAccount":{"name":"Ursula"}}}
}

type exampleListArgs struct {
	OrderBy string `gql:"?;default:\"name\";description:Sort order\\; name by default."`
	Size    int    `gql:"?;default:10"`
}

// The default option of the gql tag gives orderBy and size their default
// values, which a query that leaves them out gets and introspection shows.
func ExampleArgsOf_defaults() {
	reg := graphql.NewTypeRegistry()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"accounts": &graphql.Field{
				Type: graphql.String,
				Args: graphql.ArgsOf[exampleListArgs](reg),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					args, err := graphql.ArgsAs[exampleListArgs](p)
					return fmt.Sprintf("%d by %s", args.Size, args.OrderBy), err
				},
			},
		}}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, query := range []string{
		`{ accounts }`,
		`{ __type(name: "Query") { fields { args { name defaultValue description } } } }`,
	} {
		out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query}))
		fmt.Println(string(out))
	}
	// Output:
	// {"data":{"accounts":"10 by name"}}
	// {"data":{"__type":{"fields":[{"args":[{"defaultValue":"\"name\"","description":"Sort order; name by default.","name":"orderBy"},{"defaultValue":"10","description":"","name":"size"}]}]}}}
}

type exampleCents int64

type exampleState string

type exampleOrder struct {
	Total exampleCents
	State exampleState
}

// A Go type configured as a scalar or enum is that type in every derived
// field: here Total is a Cents scalar instead of Int, and State an enum.
func ExampleConfigureType_scalarsAndEnums() {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[exampleCents](reg, graphql.ScalarOfConfig{Name: "Cents"}); err != nil {
		fmt.Println(err)
		return
	}
	if err := graphql.ConfigureType[exampleState](reg, graphql.EnumOfConfig[exampleState]{
		Name:   "State",
		Values: map[string]exampleState{"PAID": "paid", "SHIPPED": "shipped"},
	}); err != nil {
		fmt.Println(err)
		return
	}
	order := graphql.ObjectOf[exampleOrder](reg, graphql.ObjectOfConfig{Name: "Order"})
	fmt.Println(order.Fields()["total"].Type, order.Fields()["state"].Type)

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"order": &graphql.Field{
					Type:    order,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return exampleOrder{Total: 1999, State: "paid"}, nil },
				},
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ order { total state } }`}))
	fmt.Println(string(out))
	// Output:
	// Cents! State!
	// {"data":{"order":{"state":"PAID","total":1999}}}
}
