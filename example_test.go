package graphql_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
)

// A generic resolver reads the metadata of the type it returns to find where
// the data comes from, so the type's description stays free for documentation.
func ExampleNewMetadata() {
	tables := map[string][]map[string]interface{}{
		"books":   {{"title": "Dune"}, {"title": "Emma"}},
		"authors": {{"name": "Frank Herbert"}},
	}
	listResolver := func(p graphql.ResolveParams) (interface{}, error) {
		table, ok := graphql.MetadataValue[string](p.Info.ReturnTypeMetadata(), "table")
		if !ok {
			return nil, fmt.Errorf("%s returns a type without a table", p.Info.FieldName)
		}
		return tables[table], nil
	}

	book := graphql.NewObject(graphql.ObjectConfig{
		Name:        "Book",
		Description: "A book in the catalogue.",
		Metadata:    graphql.NewMetadata(map[string]interface{}{"table": "books"}),
		Fields:      graphql.Fields{"title": &graphql.Field{Type: graphql.String}},
	})
	author := graphql.NewObject(graphql.ObjectConfig{
		Name:        "Author",
		Description: "A person who wrote books in the catalogue.",
		Metadata:    graphql.NewMetadata(map[string]interface{}{"table": "authors"}),
		Fields:      graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	schema, _ := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"books":   &graphql.Field{Type: graphql.NewList(book), Resolve: listResolver},
				"authors": &graphql.Field{Type: graphql.NewList(author), Resolve: listResolver},
			},
		}),
	})

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { title } authors { name } }`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"authors":[{"name":"Frank Herbert"}],"books":[{"title":"Dune"},{"title":"Emma"}]}}
}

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

type exampleSearchArgs struct {
	Search string `gql:"?"`
}

// MergeArgs composes a derived group and a hand-written one into a new map,
// whose arguments can change without changing the groups; a name that two
// groups give is an error.
func ExampleMergeArgs() {
	reg := graphql.NewTypeRegistry()
	existing := graphql.FieldConfigArgument{
		"includeArchived": {Type: graphql.Boolean, DefaultValue: false},
	}
	args, err := graphql.MergeArgs(graphql.ArgsOf[exampleSearchArgs](reg), existing)
	if err != nil {
		fmt.Println(err)
		return
	}
	args["includeArchived"].DefaultValue = true
	fmt.Println(slices.Sorted(maps.Keys(args)), args["includeArchived"].DefaultValue, existing["includeArchived"].DefaultValue)

	_, err = graphql.MergeArgs(existing, graphql.FieldConfigArgument{"includeArchived": {Type: graphql.Boolean}})
	fmt.Println(err)
	// Output:
	// [includeArchived search] true false
	// graphql: MergeArgs: arguments given by more than one group: includeArchived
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
	for _, op := range []graphql.Operation{graphql.Create, graphql.Update, graphql.Patch, graphql.Delete} {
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
	// Delete [id: String!]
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

type exampleProduct struct {
	ID   int
	Name string
}

type exampleProductKey struct {
	ID int
}

type exampleProductFilter struct {
	Search string `gql:"?"`
}

// RegisterQueries adds a lookup field and a list field for a model. The
// handlers receive their arguments decoded; a nil result is null.
func ExampleRegisterQueries() {
	products := []exampleProduct{{1, "Lamp"}, {2, "Desk"}}
	fields := graphql.Fields{}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[exampleProduct, exampleProductKey, exampleProductFilter]{
			Get: graphql.OperationConfig[exampleProductKey, *exampleProduct]{
				Name: "product",
				Handle: func(p graphql.OperationParams[exampleProductKey]) (*exampleProduct, error) {
					for i := range products {
						if products[i].ID == p.Input.ID {
							return &products[i], nil
						}
					}
					return nil, nil
				},
			},
			List: graphql.OperationConfig[exampleProductFilter, []exampleProduct]{
				Name: "products",
				Handle: func(p graphql.OperationParams[exampleProductFilter]) ([]exampleProduct, error) {
					var found []exampleProduct
					for _, product := range products {
						if strings.Contains(product.Name, p.Input.Search) {
							found = append(found, product)
						}
					}
					return found, nil
				},
			},
		})
	if err != nil {
		fmt.Println(err)
		return
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		product(id: 2) { name }
		missing: product(id: 9) { name }
		products(search: "a") { id }
	}`}))
	fmt.Println(string(out))
	fmt.Println(fields["product"].Type, fields["products"].Type)
	// Output:
	// {"data":{"missing":null,"product":{"name":"Desk"},"products":[{"id":1}]}}
	// exampleProduct [exampleProduct!]
}

type exampleTask struct {
	ID    int     `gql:"key"`
	Title string  `gql:"input"`
	Note  *string `gql:"input"`
}

// RegisterMutations adds create and patch fields for a model, with the
// arguments of each operation. The patch handler writes only the fields the
// operation gave, so an explicit null clears the note.
func ExampleRegisterMutations() {
	note := "draft"
	tasks := map[int]exampleTask{1: {ID: 1, Title: "Write", Note: &note}}
	fields := graphql.Fields{}
	err := graphql.RegisterMutations(fields, graphql.NewTypeRegistry(), graphql.MutationsConfig[exampleTask]{
		Create: graphql.OperationConfig[exampleTask, exampleTask]{
			Name: "createTask",
			Handle: func(p graphql.OperationParams[exampleTask]) (exampleTask, error) {
				task := p.Input
				task.ID = len(tasks) + 1
				tasks[task.ID] = task
				return task, nil
			},
		},
		Patch: graphql.OperationConfig[exampleTask, exampleTask]{
			Name: "patchTask",
			Handle: func(p graphql.OperationParams[exampleTask]) (exampleTask, error) {
				task, ok := tasks[p.Input.ID]
				if !ok {
					return task, fmt.Errorf("no task %d", p.Input.ID)
				}
				if p.Given.Has("Title") {
					task.Title = p.Input.Title
				}
				if p.Given.Has("Note") {
					task.Note = p.Input.Note
				}
				tasks[task.ID] = task
				return task, nil
			},
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": {Type: graphql.Boolean}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, query := range []string{
		`mutation { createTask(title: "Review") { id title note } }`,
		`mutation { patchTask(id: 1, note: null) { title note } }`,
		`mutation { patchTask(id: 9, title: "x") { id } }`,
	} {
		out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query}))
		fmt.Println(string(out))
	}
	// Output:
	// {"data":{"createTask":{"id":2,"note":null,"title":"Review"}}}
	// {"data":{"patchTask":{"note":null,"title":"Write"}}}
	// {"data":{"patchTask":null},"errors":[{"message":"no task 9","locations":[{"line":1,"column":12}],"path":["patchTask"]}]}
}

type examplePageArgs struct {
	Offset int `gql:"default:0"`
	Limit  int `gql:"default:2"`
}

// The Page operation of RegisterQueries returns a page object type of
// PageOf. The handler fills a Page, whose total is null when nil.
func ExamplePageOf() {
	products := []exampleProduct{{1, "Lamp"}, {2, "Desk"}, {3, "Chair"}}
	fields := graphql.Fields{}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[exampleProduct, graphql.NoArgs, examplePageArgs]{
			Page: graphql.OperationConfig[examplePageArgs, graphql.Page[exampleProduct]]{
				Name: "products",
				Handle: func(p graphql.OperationParams[examplePageArgs]) (graphql.Page[exampleProduct], error) {
					if p.Input.Offset < 0 || p.Input.Limit < 0 {
						return graphql.Page[exampleProduct]{}, errors.New("offset and limit must be non-negative")
					}
					start := min(p.Input.Offset, len(products))
					end := start + min(p.Input.Limit, len(products)-start)
					return graphql.Page[exampleProduct]{
						Items:       products[start:end],
						HasNextPage: end < len(products),
					}, nil
				},
			},
		})
	if err != nil {
		fmt.Println(err)
		return
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, query := range []string{
		`{ products { items { name } hasNextPage totalCount } }`,
		`{ products(offset: 2) { items { name } hasNextPage } }`,
		`{ products(limit: -1) { hasNextPage } }`,
	} {
		out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query}))
		fmt.Println(string(out))
	}
	fmt.Println(fields["products"].Type)
	// Output:
	// {"data":{"products":{"hasNextPage":true,"items":[{"name":"Lamp"},{"name":"Desk"}],"totalCount":null}}}
	// {"data":{"products":{"hasNextPage":false,"items":[{"name":"Chair"}]}}}
	// {"data":{"products":null},"errors":[{"message":"offset and limit must be non-negative","locations":[{"line":1,"column":3}],"path":["products"]}]}
	// exampleProductPage
}

type exampleConnectionArgs struct {
	graphql.ConnectionArgs
}

// The Connection operation of RegisterQueries returns a connection of the
// GraphQL Cursor Connections Specification. ConnectionFromSlice pages a slice
// with the arguments first, after, last and before, and offset cursors that
// graphql-relay-js reads too.
func ExampleConnectionFromSlice() {
	products := []exampleProduct{{1, "Lamp"}, {2, "Desk"}, {3, "Chair"}}
	fields := graphql.Fields{}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[exampleProduct, graphql.NoArgs, exampleConnectionArgs]{
			Connection: graphql.OperationConfig[exampleConnectionArgs, graphql.Connection[exampleProduct]]{
				Name: "products",
				Handle: func(p graphql.OperationParams[exampleConnectionArgs]) (graphql.Connection[exampleProduct], error) {
					return graphql.ConnectionFromSlice(products, p.Input.ConnectionArgs)
				},
			},
		})
	if err != nil {
		fmt.Println(err)
		return
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, query := range []string{
		`{ products(first: 2) { edges { node { name } } pageInfo { hasNextPage endCursor } } }`,
		`{ products(first: 2, after: "YXJyYXljb25uZWN0aW9uOjE=") { edges { node { name } } pageInfo { hasNextPage } } }`,
	} {
		out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query}))
		fmt.Println(string(out))
	}
	// Output:
	// {"data":{"products":{"edges":[{"node":{"name":"Lamp"}},{"node":{"name":"Desk"}}],"pageInfo":{"endCursor":"YXJyYXljb25uZWN0aW9uOjE=","hasNextPage":true}}}}
	// {"data":{"products":{"edges":[{"node":{"name":"Chair"}}],"pageInfo":{"hasNextPage":false}}}}
}

func ExampleParams_parseOptions() {
	schema, _ := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"hello": &graphql.Field{Type: graphql.String}},
		}),
	})
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ hello(a: [[[1]]]) }`,
		ParseOptions:  parser.ParseOptions{MaxTokens: 100, MaxDepth: 3},
	})
	// The message goes on with the line of the document and a caret.
	fmt.Println(strings.SplitN(result.Errors[0].Message, "\n", 2)[0])
	// Output:
	// Syntax Error GraphQL request (1:14) Document contains more than 3 levels of nesting. Parsing aborted.
}

func ExampleMaxDepthRule() {
	var person *graphql.Object
	person = graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"name":    &graphql.Field{Type: graphql.String},
				"friends": &graphql.Field{Type: graphql.NewList(person)},
			}
		}),
	})
	schema, _ := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"me": &graphql.Field{Type: person}},
		}),
	})

	// The specified rules, copied so that appending does not change them,
	// plus the limits.
	rules := append(append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...),
		graphql.MaxDepthRule(3),
		graphql.MaxAliasesRule(5),
		graphql.NoSchemaIntrospectionRule,
	)
	for _, query := range []string{
		`{ me { friends { name } } }`,
		`{ me { friends { friends { name } } } }`,
		`{ __schema { types { name } } }`,
	} {
		doc, _ := parser.Parse(parser.ParseParams{Source: query})
		result := graphql.ValidateDocument(&schema, doc, rules)
		fmt.Println(result.IsValid)
		for _, err := range result.Errors {
			fmt.Println(" ", err.Message)
		}
	}
	// Output:
	// true
	// false
	//   Operation is nested more than 3 levels deep.
	// false
	//   GraphQL introspection has been disabled, but the requested query contained the field "__schema".
	//   GraphQL introspection has been disabled, but the requested query contained the field "types".
}

type exampleAuthor struct {
	Name  string
	Books []string
}

type exampleBooksArgs struct {
	First int `gql:"name:first"`
}

// The resolver receives the parent as an *exampleAuthor and the arguments as
// an exampleBooksArgs, and returns a []string.
func ExampleTypedField() {
	authorType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Author",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
			"books": graphql.TypedField(graphql.TypedFieldConfig[*exampleAuthor, exampleBooksArgs, []string]{
				Type: graphql.NewList(graphql.String),
				Args: graphql.FieldConfigArgument{
					"first": &graphql.ArgumentConfig{Type: graphql.Int, DefaultValue: 10},
				},
				Resolve: func(p graphql.TypedParams[*exampleAuthor, exampleBooksArgs]) ([]string, error) {
					return p.Source.Books[:min(p.Args.First, len(p.Source.Books))], nil
				},
			}),
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"author": graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, *exampleAuthor]{
					Type: authorType,
					Resolve: func(graphql.TypedParams[any, graphql.NoArgs]) (*exampleAuthor, error) {
						return &exampleAuthor{Name: "Ursula K. Le Guin", Books: []string{"A Wizard of Earthsea", "The Dispossessed"}}, nil
					},
				}),
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ author { name books(first: 1) } }`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"author":{"books":["A Wizard of Earthsea"],"name":"Ursula K. Le Guin"}}}
}

// A struct that does not match the arguments is reported when the schema is
// built, not by the first request.
func ExampleTypedField_check() {
	type args struct {
		First string `gql:"name:first"`
	}
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"books": graphql.TypedField(graphql.TypedFieldConfig[any, args, []string]{
					Type: graphql.NewList(graphql.String),
					Args: graphql.FieldConfigArgument{"first": &graphql.ArgumentConfig{Type: graphql.Int}},
				}),
			},
		}),
	})
	fmt.Println(err)
	// Output:
	// Query.books: field First of graphql_test.args has type string, which cannot hold argument "first" of type Int
}

type exampleBook struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Subtitle *string `json:"subtitle"`
	Pages    int     `json:"pages"`
}

// exampleUpdateArgs mirrors the arguments of updateBook. The Optional fields
// tell a field the client left out from one it set to null.
type exampleUpdateArgs struct {
	ID    string `gql:"name:id"`
	Patch struct {
		Title    graphql.Optional[string] `gql:"name:title"`
		Subtitle graphql.Optional[string] `gql:"name:subtitle"`
		Pages    graphql.Optional[int]    `gql:"name:pages"`
	} `gql:"name:patch"`
}

// A partial update changes only the fields the client sent: title is set,
// subtitle is cleared with an explicit null, and pages is left out.
func ExampleArgsAs() {
	subtitle := "A Novel"
	books := map[string]*exampleBook{
		"1": {ID: "1", Title: "Dune", Subtitle: &subtitle, Pages: 412},
	}

	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id":       &graphql.Field{Type: graphql.ID},
			"title":    &graphql.Field{Type: graphql.String},
			"subtitle": &graphql.Field{Type: graphql.String},
			"pages":    &graphql.Field{Type: graphql.Int},
		},
	})
	patchType := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "BookPatch",
		Fields: graphql.InputObjectConfigFieldMap{
			"title":    &graphql.InputObjectFieldConfig{Type: graphql.String},
			"subtitle": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"pages":    &graphql.InputObjectFieldConfig{Type: graphql.Int},
		},
	})
	updateBook := &graphql.Field{
		Type: bookType,
		Args: graphql.FieldConfigArgument{
			"id":    &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
			"patch": &graphql.ArgumentConfig{Type: graphql.NewNonNull(patchType)},
		},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			args, err := graphql.ArgsAs[exampleUpdateArgs](p)
			if err != nil {
				return nil, err
			}
			book, ok := books[args.ID]
			if !ok {
				return nil, nil
			}
			if title, ok := args.Patch.Title.Get(); ok {
				book.Title = title
			}
			switch args.Patch.Subtitle.State() {
			case graphql.ArgumentNull:
				book.Subtitle = nil
			case graphql.ArgumentSet:
				value := args.Patch.Subtitle.Value()
				book.Subtitle = &value
			}
			if pages, ok := args.Patch.Pages.Get(); ok {
				book.Pages = pages
			}
			return book, nil
		},
	}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}},
		}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Mutation",
			Fields: graphql.Fields{"updateBook": updateBook},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	result := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `mutation {
			updateBook(id: "1", patch: {title: "Dune Messiah", subtitle: null}) {
				title
				subtitle
				pages
			}
		}`,
	})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"updateBook":{"pages":412,"subtitle":null,"title":"Dune Messiah"}}}
}

// The handler is told about a panic in a resolver, which is still an error of the
// result.
func ExamplePanicHandler() {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"stock": {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				rows := []int{}
				return rows[len(rows)-1], nil
			}},
		}}),
		PanicHandler: func(_ context.Context, p graphql.PanicInfo) {
			fmt.Println("panic at", p.Path, "with a stack:", len(p.Stack) > 0)
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ stock }`})
	fmt.Println(result.Errors[0].Message)
	// Output:
	// panic at [stock] with a stack: true
	// runtime error: index out of range [-1]
}

// Clients see the message of a ClientError, and a fixed one for any other error
// of a resolver, which goes to the log.
func ExampleMaskErrors() {
	errNoRows := errors.New("sql: no rows in result set")
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"order": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nil, graphql.WrapClientError(errNoRows, "order not found")
			}},
			"report": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nil, errors.New("dial tcp 10.0.0.7:5432: connection refused")
			}},
		}}),
		ErrorPresenter: graphql.MaskErrors(graphql.MaskErrorsConfig{
			Hidden: func(_ context.Context, err gqlerrors.FormattedError) {
				fmt.Println("log:", err.Path, err.Cause())
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, query := range []string{`{ order }`, `{ report }`} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		fmt.Println(result.Errors[0].Message)
	}
	// Output:
	// order not found
	// log: [report] dial tcp 10.0.0.7:5432: connection refused
	// Internal server error
}

// A resolver gives its error a code. ErrorCodes adds one to the errors that have
// none, such as those of the library.
func ExampleWithExtensions() {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"order": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nil, graphql.WithExtensions(errors.New("order not found"), map[string]interface{}{"code": "NOT_FOUND"})
			}},
		}}),
		ErrorPresenter: graphql.ErrorCodes,
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, query := range []string{`{ order }`, `{ orders }`} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		fmt.Println(result.Errors[0].Extensions["code"])
	}
	// Output:
	// NOT_FOUND
	// GRAPHQL_VALIDATION_FAILED
}

type exampleEvent struct {
	ID      int64                  `json:"id"`
	Payload map[string]interface{} `json:"payload"`
}

// Configured with ready scalars, every int64 field keeps its 64 bits, where
// Int has 32, and a map field, which has no type of its own, is a JSON object.
func ExampleJSONObject() {
	reg := graphql.NewTypeRegistry()
	for _, err := range []error{
		graphql.ConfigureType[int64](reg, graphql.ScalarOfConfig{Scalar: graphql.Int64}),
		graphql.ConfigureType[map[string]interface{}](reg, graphql.ScalarOfConfig{Scalar: graphql.JSONObject}),
	} {
		if err != nil {
			fmt.Println(err)
			return
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"event": &graphql.Field{
				Type: graphql.ObjectOf[exampleEvent](reg, graphql.ObjectOfConfig{Name: "Event"}),
				Args: graphql.ArgsOf[exampleEvent](reg),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return graphql.ArgsAs[exampleEvent](p)
				},
			},
		}}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		event(id: "9007199254740993", payload: {tags: ["new"]}) { id payload }
	}`}))
	fmt.Println(string(out))
	// Output:
	// {"data":{"event":{"id":9007199254740993,"payload":{"tags":["new"]}}}}
}

type exampleAddress struct {
	ID   string `json:"id"`
	City string `json:"city"`
}

type exampleCustomer struct {
	Name    string         `json:"name"`
	Address exampleAddress `json:"address"`
}

// An address with an empty ID is the application's way of saying there is
// none: NullIf turns it into null, and keeps an address with an ID.
func ExampleNullIf() {
	address := graphql.NewObject(graphql.ObjectConfig{Name: "Address", Fields: graphql.Fields{
		"id":   &graphql.Field{Type: graphql.String},
		"city": &graphql.Field{Type: graphql.String},
	}})
	customer := graphql.NewObject(graphql.ObjectConfig{Name: "Customer", Fields: graphql.Fields{
		"name": &graphql.Field{Type: graphql.String},
		"address": &graphql.Field{
			Type: address,
			Resolve: graphql.NullIf(graphql.DefaultResolveFn, func(a exampleAddress) bool {
				return a.ID == ""
			}),
		},
	}})
	customers := []exampleCustomer{{Name: "Ann", Address: exampleAddress{ID: "a1"}}, {Name: "Bob"}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"customers": &graphql.Field{
				Type:    graphql.NewList(customer),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return customers, nil },
			},
		}}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ customers { name address { id city } } }`}))
	fmt.Println(string(out))
	// Output:
	// {"data":{"customers":[{"address":{"city":"","id":"a1"},"name":"Ann"},{"address":null,"name":"Bob"}]}}
}

// A resolver of a Book field reads its parent without a type assertion.
func ExampleSourceAs() {
	resolveTitle := func(p graphql.ResolveParams) (interface{}, error) {
		book, err := graphql.SourceAs[*exampleBook](p)
		if err != nil {
			return nil, err
		}
		return book.Title, nil
	}

	title, err := resolveTitle(graphql.ResolveParams{Source: &exampleBook{Title: "Dune"}})
	fmt.Println(title, err)

	_, err = resolveTitle(graphql.ResolveParams{Source: "not a book"})
	fmt.Println(err)
	// Output:
	// Dune <nil>
	// graphql: source is string, want *graphql_test.exampleBook
}

func ExampleDo_root() {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query", Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: "{ name }",
		Root: struct {
			Name string `json:"name"`
		}{Name: "Synthetic library"},
	})
	fmt.Println(result.Data.(map[string]interface{})["name"])
	// Output: Synthetic library
}

// A resolver computes the formatted address from the same data used by the
// street and number fields.
func ExampleObject() {
	address := graphql.NewObject(graphql.ObjectConfig{
		Name: "Address",
		Fields: graphql.Fields{
			"street": &graphql.Field{Type: graphql.String},
			"number": &graphql.Field{Type: graphql.Int},
			"formatted": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (any, error) {
					value := p.Source.(map[string]any)
					return fmt.Sprintf("%d %s", value["number"], value["street"]), nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"address": &graphql.Field{Type: address}},
		}),
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ address { street number formatted } }`,
		RootObject:    map[string]any{"address": map[string]any{"street": "Oak Street", "number": 42}},
	})
	out, err := json.Marshal(result)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	// Output:
	// {"data":{"address":{"formatted":"42 Oak Street","number":42,"street":"Oak Street"}}}
}

// A FieldsThunk defers the field definitions until person has been assigned.
func ExampleObject_fieldsThunk() {
	var person *graphql.Object
	person = graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"name":       &graphql.Field{Type: graphql.String},
				"bestFriend": &graphql.Field{Type: person},
			}
		}),
	})
	fmt.Println(person.Fields()["bestFriend"].Type.Name())
	// Output: Person
}

// ResolveType selects a union member from the Go value; inline fragments
// select fields that belong to that member.
func ExampleUnion() {
	type dogValue struct{ Barks bool }
	type catValue struct{ Meows bool }
	dog := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Dog",
		Fields: graphql.Fields{"barks": &graphql.Field{Type: graphql.Boolean}},
	})
	cat := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Cat",
		Fields: graphql.Fields{"meows": &graphql.Field{Type: graphql.Boolean}},
	})
	pet := graphql.NewUnion(graphql.UnionConfig{
		Name:  "Pet",
		Types: []*graphql.Object{dog, cat},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			switch p.Value.(type) {
			case dogValue:
				return dog
			case catValue:
				return cat
			default:
				return nil
			}
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"pets": &graphql.Field{Type: graphql.NewList(pet)}},
		}),
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ pets { __typename ... on Dog { barks } ... on Cat { meows } } }`,
		RootObject:    map[string]any{"pets": []any{dogValue{Barks: true}, catValue{Meows: true}}},
	})
	out, err := json.Marshal(result)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	// Output:
	// {"data":{"pets":[{"__typename":"Dog","barks":true},{"__typename":"Cat","meows":true}]}}
}

// With ConcurrencyConfig.Resolvers, the executor calls the resolvers of a
// request in goroutines, so fields that wait do so together.
func ExampleConcurrencyConfig() {
	var waiting sync.WaitGroup
	waiting.Add(2)
	// Each resolver returns once the other one has started.
	together := func(p graphql.ResolveParams) (interface{}, error) {
		waiting.Done()
		waiting.Wait()
		return p.Info.FieldName, nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"book":   &graphql.Field{Type: graphql.String, Resolve: together},
			"author": &graphql.Field{Type: graphql.String, Resolve: together},
		}}),
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ book author }"})
	out, _ := json.Marshal(result.Data)
	fmt.Println(string(out))
	// Output: {"author":"author","book":"book"}
}

// A batch resolver receives every call of its field at one level of the
// result, here the author of each book, and loads them together.
func ExampleField_batchResolve() {
	authors := map[string]string{"Dune": "Frank Herbert", "Emma": "Jane Austen"}
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"author": &graphql.Field{
			Type: graphql.String,
			BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				fmt.Println("loading", len(calls), "authors")
				results := make([]graphql.BatchResult, len(calls))
				for i, call := range calls {
					results[i].Value = authors[call.Source.(string)]
				}
				return results
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{
				Type:    graphql.NewList(book),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return []string{"Dune", "Emma"}, nil },
			},
		}}),
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ books { author } }"})
	out, _ := json.Marshal(result.Data)
	fmt.Println(string(out))
	// Output:
	// loading 2 authors
	// {"books":[{"author":"Frank Herbert"},{"author":"Jane Austen"}]}
}

// A loader fetches the keys that the resolvers of one level of the result
// load, from any field, together: here the author and the editor of each
// book, with each person fetched once.
func ExampleLoader() {
	names := map[string]string{"herbert": "Frank Herbert", "austen": "Jane Austen", "campbell": "John W. Campbell"}
	people := graphql.NewLoader(func(ctx context.Context, keys []string) []graphql.LoaderResult[string] {
		fmt.Println("loading", keys)
		results := make([]graphql.LoaderResult[string], len(keys))
		for i, key := range keys {
			results[i].Value = names[key]
		}
		return results
	})
	type book struct{ author, editor string }
	bookType := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"author": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return people.Load(p, p.Source.(book).author)
		}},
		"editor": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return people.Load(p, p.Source.(book).editor)
		}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(bookType), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []book{{"herbert", "campbell"}, {"austen", "campbell"}}, nil
			}},
		}}),
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ books { author editor } }"})
	out, _ := json.Marshal(result.Data)
	fmt.Println(string(out))
	// Output:
	// loading [herbert campbell austen]
	// {"books":[{"author":"Frank Herbert","editor":"John W. Campbell"},{"author":"Jane Austen","editor":"John W. Campbell"}]}
}

// Thunk lets a resolver use the values it loads, here the names of the
// author and the editor of a book, still fetched in one call for every book.
func ExampleLoader_Thunk() {
	names := map[string]string{"herbert": "Frank Herbert", "austen": "Jane Austen", "campbell": "John W. Campbell"}
	people := graphql.NewLoader(func(ctx context.Context, keys []string) []graphql.LoaderResult[string] {
		fmt.Println("loading", keys)
		results := make([]graphql.LoaderResult[string], len(keys))
		for i, key := range keys {
			results[i].Value = names[key]
		}
		return results
	})
	type book struct{ author, editor string }
	bookType := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"credits": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			b := p.Source.(book)
			author, editor := people.Thunk(p, b.author), people.Thunk(p, b.editor)
			return func() (interface{}, error) {
				a, err := author()
				if err != nil {
					return nil, err
				}
				e, err := editor()
				return a + ", edited by " + e, err
			}, nil
		}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(bookType), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []book{{"herbert", "campbell"}, {"austen", "campbell"}}, nil
			}},
		}}),
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ books { credits } }"})
	out, _ := json.Marshal(result.Data)
	fmt.Println(string(out))
	// Output:
	// loading [herbert campbell austen]
	// {"books":[{"credits":"Frank Herbert, edited by John W. Campbell"},{"credits":"Jane Austen, edited by John W. Campbell"}]}
}

// A resolver loads only the columns that the operation needs. Each field states
// in its Metadata the columns it reads, which for a computed field are not its
// name.
func ExampleResolveParams_Selections() {
	columns := func(names ...string) graphql.Metadata {
		return graphql.NewMetadata(map[string]interface{}{"columns": names})
	}
	authorType := graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{
		"id":        &graphql.Field{Type: graphql.ID},
		"biography": &graphql.Field{Type: graphql.String, Metadata: columns("biography")},
		"fullName": &graphql.Field{
			Type:     graphql.String,
			Metadata: columns("first_name", "last_name"),
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				row := p.Source.(map[string]interface{})
				return fmt.Sprint(row["first_name"], " ", row["last_name"]), nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"authors": &graphql.Field{
				Type: graphql.NewList(authorType),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					selected := []string{"id"}
					for _, s := range p.Selections() {
						read, _ := graphql.MetadataValue[[]string](s.Definition().Metadata, "columns")
						selected = append(selected, read...)
					}
					fmt.Println("SELECT", strings.Join(selected, ", "), "FROM authors")
					return []map[string]interface{}{{"first_name": "Jane", "last_name": "Austen"}}, nil
				},
			},
		}}),
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `
			query($bio: Boolean!) { authors { ...Names biography @include(if: $bio) } }
			fragment Names on Author { name: fullName }`,
		VariableValues: map[string]interface{}{"bio": false},
	})
	out, _ := json.Marshal(result.Data)
	fmt.Println(string(out))
	// Output:
	// SELECT id, first_name, last_name FROM authors
	// {"authors":[{"name":"Jane Austen"}]}
}

type exampleCurrencyKey struct{}

// A field passes its argument to the fields below it, at any depth. Each alias
// passes its own.
func ExampleSetChildContext() {
	price := graphql.NewObject(graphql.ObjectConfig{Name: "Price", Fields: graphql.Fields{
		"text": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return fmt.Sprint(p.Source, " ", p.Context.Value(exampleCurrencyKey{})), nil
		}},
	}})
	product := graphql.NewObject(graphql.ObjectConfig{Name: "Product", Fields: graphql.Fields{
		"price": &graphql.Field{Type: price, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 10, nil }},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"product": &graphql.Field{
				Type: product,
				Args: graphql.FieldConfigArgument{"currency": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					graphql.SetChildContext(p, context.WithValue(p.Context, exampleCurrencyKey{}, p.Args["currency"]))
					return struct{}{}, nil
				},
			},
		}}),
	})
	if err != nil {
		panic(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		a: product(currency: "EUR") { price { text } }
		b: product(currency: "BRL") { price { text } }
	}`})
	out, _ := json.Marshal(result.Data)
	fmt.Println(string(out))
	// Output:
	// {"a":{"price":{"text":"10 EUR"}},"b":{"price":{"text":"10 BRL"}}}
}

// Each field that has something to report adds it to a list, which the response
// carries next to the data.
func ExampleAppendResponseExtension() {
	price := func(name string, stale bool) *graphql.Field {
		return &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			if stale {
				graphql.AppendResponseExtension(p, "warnings", "the price of "+name+" may be out of date")
			}
			return 10, nil
		}}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"tea": price("tea", true), "milk": price("milk", false),
		}}),
	})
	if err != nil {
		panic(err)
	}
	for _, query := range []string{`{ milk }`, `{ milk tea }`} {
		out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query}))
		fmt.Println(string(out))
	}
	// Output:
	// {"data":{"milk":10}}
	// {"data":{"milk":10,"tea":10},"extensions":{"warnings":["the price of tea may be out of date"]}}
}
