---
title: Queries and mutations from Go types
description: "Register the lookup, list, page, connection, create, update, patch and delete fields of a model with RegisterQueries and RegisterMutations: arguments derived from structs, decoded for typed handlers, or generic resolvers shared by every model."
url: /docs/schema/queries-and-mutations/
weight: 3
---

`graphql.RegisterQueries` and `graphql.RegisterMutations` (`v0.20.0`) add the
root fields of a model to a `graphql.Fields` map in one call, those its
configuration names: any of a lookup, a list, a page and a cursor connection
for queries, and any of create, update, patch and delete for mutations. They derive
the object type with [`ObjectOf`]({{< relref "objects-from-structs" >}}), derive
the arguments of each field from a struct with
[`ArgsOf`]({{< relref "inputs-from-structs#arguments" >}}), and connect the
resolver. Both take the same `OperationConfig` for each field. The
[complete program](#complete-program) is at the end.

```go
type Product struct {
	ID   int    `gql:"key"`
	Name string `gql:"input"`
}

type GetProductArgs struct {
	ID int
}

type ListProductArgs struct {
	Search *string
	Limit  int `gql:"default:20"`
}

queryFields := graphql.Fields{}
reg := graphql.NewTypeRegistry()

err := graphql.RegisterQueries(queryFields, reg,
	graphql.QueriesConfig[Product, GetProductArgs, ListProductArgs]{
		Get: graphql.OperationConfig[GetProductArgs, *Product]{
			Name:   "product",
			Handle: products.Get,
		},
		List: graphql.OperationConfig[ListProductArgs, []Product]{
			Name:   "products",
			Handle: products.List,
		},
	},
)
```

`queryFields` then holds two fields, to use as the fields of the root query
object:

```graphql
product(id: Int!): Product
products(limit: Int! = 20, search: String): [Product!]
```

The three type parameters of `QueriesConfig` are the model, the arguments of
the lookup and the arguments of the list and the page, so a lookup can require
a key while a list takes filters and pagination. The application owns data access,
authorization, filtering, ordering and pagination; the registrars only build
the fields.

## Output types

`Get` returns the model's object type, nullable, so that a record not found
is `null`. `List` returns a nullable list of non-null objects, `[Product!]`,
since the items of a `[]Product` are values; a nil slice that `Handle`
returns is `null`. The model is therefore a struct type, not a pointer. Every
field uses the object type that the registry derives for the model, the same
one any other field of the model gets.

To use an object type you built yourself, give it to the registry before the
fields are registered, with `ConfigureType` and `ObjectOfConfig.Object`. To
change the type of one field, such as a non-null lookup or a page envelope,
set `Type` on its `OperationConfig`.

## Typed handlers

`Handle` receives an `OperationParams` with the arguments decoded into its
struct, as [`ArgsAs`]({{< relref "../resolvers/resolve-functions#typed-arguments-and-sources" >}})
decodes them, and the original `ResolveParams` in `Params`, for the request
context and anything else the resolver needs:

```go
func (s *ProductStore) Get(p graphql.OperationParams[GetProductArgs]) (*Product, error) {
	return s.find(p.Params.Context, p.Input.ID)
}
```

Arguments that do not fit the struct are a field error before `Handle` runs.
When `Handle` returns an error, the field is `null` and the error is reported,
whatever value it returns with it.

## Resolvers

`Resolve` takes an ordinary `graphql.FieldResolveFn` instead, attached as the
field's resolver as it is, and its results complete as for any other field:
a nil slice it returns is an empty list, so return `nil` for `null`. It suits
a schema that already has resolvers, and one resolver shared by many fields.
On this path, `Args` replaces the derived arguments: a nil map keeps those
derived from the struct, an empty map declares none, and any other map is
used as given, to keep an existing argument contract.

A field sets exactly one of `Handle` and `Resolve`. With `Handle`, the
arguments are always the ones derived from the struct it decodes, so setting
`Args` too is an error.

## Paged queries

`Page` adds a field that returns one page of records, as an object that says
whether more follow (`v0.20.0`). It takes the arguments of the list, `L`, and
its handler returns a `graphql.Page[T]`:

```go
type PageArgs struct {
	Offset int `gql:"default:0"`
	Limit  int `gql:"default:20"`
}

err := graphql.RegisterQueries(queryFields, reg,
	graphql.QueriesConfig[Product, graphql.NoArgs, PageArgs]{
		Page: graphql.OperationConfig[PageArgs, graphql.Page[Product]]{
			Name:   "productPage",
			Handle: products.Page,
		},
	},
)

func (s *ProductStore) Page(p graphql.OperationParams[PageArgs]) (graphql.Page[Product], error) {
	items, more, err := s.read(p.Params.Context, p.Input.Offset, p.Input.Limit)
	return graphql.Page[Product]{Items: items, HasNextPage: more}, err
}
```

The field returns the page object type that `graphql.PageOf` derives for
the model, nullable, as `Get` returns its object:

```graphql
productPage(limit: Int! = 20, offset: Int! = 0): ProductPage

type ProductPage {
  items: [Product!]!
  hasNextPage: Boolean!
  totalCount: Int
}
```

- `items` is never `null`: a nil `Items` is an empty list.
- `hasNextPage` is what the handler says: whether more records match after
  this page.
- `totalCount` counts the records that match before pagination. A nil
  `TotalCount` is `null`, for a total the application does not compute; a
  zero stays `0`. It is an `Int`, serialized as every `Int` of the schema:
  a total above 2147483647 is `null`, or a field error with
  [strict serialization]({{< relref "../execution/serialization" >}}).

The arguments, the ordering, the filters and how to tell that another page
exists are the application's. A model can have a `List` and a `Page`, which
share the argument struct.

The page type is named after the object type of the model, with a `Page`
suffix. `PageOf` returns it on its own, for a field built by hand, and its
`PageOfConfig.Name` gives it another name, before `RegisterQueries` derives
it; the registry has one page type per model, so naming it twice with
different names makes it invalid. The page fields read a `Page[T]`, or any
value with those fields, such as a map.

A resolver shared by the page fields of several models cannot find the model
in the type it returns, which is the page; give each field the model in its
`Metadata`, as for [an envelope](#one-resolver-for-every-model).

## Cursor connections

`Connection` adds a field that returns a connection of the
[GraphQL Cursor Connections Specification](https://relay.dev/graphql/connections.htm),
the shape Relay and many other clients page with (`v0.20.0`). Its argument
struct embeds `graphql.ConnectionArgs`, which gives the field the arguments
`first`, `after`, `last` and `before`, next to the struct's own; registration
refuses a struct that does not embed it. The handler returns a
`graphql.Connection[T]`, and `graphql.ConnectionFromSlice` builds one from a
slice:

```go
type ProductConnectionArgs struct {
	graphql.ConnectionArgs
	Search *string
}

err := graphql.RegisterQueries(queryFields, reg,
	graphql.QueriesConfig[Product, graphql.NoArgs, ProductConnectionArgs]{
		Connection: graphql.OperationConfig[ProductConnectionArgs, graphql.Connection[Product]]{
			Name: "products",
			Handle: func(p graphql.OperationParams[ProductConnectionArgs]) (graphql.Connection[Product], error) {
				return graphql.ConnectionFromSlice(products.Search(p.Input.Search), p.Input.ConnectionArgs)
			},
		},
	},
)
```

The field returns the connection type that `graphql.ConnectionOf` derives
for the model, nullable:

```graphql
products(after: String, before: String, first: Int, last: Int, search: String): ProductConnection

type ProductConnection {
  edges: [ProductEdge]
  pageInfo: PageInfo!
  totalCount: Int
}

type ProductEdge {
  cursor: String!
  node: Product
}

type PageInfo {
  endCursor: String
  hasNextPage: Boolean!
  hasPreviousPage: Boolean!
  startCursor: String
}
```

The nullability of `edges` and `node` follows `graphql-relay-js`, which Relay
tooling is tested against. `totalCount` is not part of the specification: it
is `null` unless the handler sets `TotalCount`. Every connection of a
registry shares one `PageInfo` type. The edge type is named after the
connection, so `ConnectionOfConfig.Name`, given before `RegisterQueries`
derives the type, renames both: `ProductList` and `ProductListEdge`. A type
of the registry already named `PageInfo` makes the connection invalid; one
built by hand, outside the registry, makes `graphql.NewSchema` fail on the
two types of the same name.

`ConnectionFromSlice` applies the arguments as `connectionFromArray` of
`graphql-relay-js` does, cursors included: `graphql.OffsetCursor` encodes an
offset as that library does, and `graphql.CursorOffset` decodes one. A
negative `first` or `last`, or a cursor that `CursorOffset` rejects, is an
error, which the field reports.

A handler that pages in the database builds the `Connection[T]` itself, with
offset cursors or cursors of its own, such as the key of the last record.
This one pages forward only, which the specification allows, and refuses
`last` and `before` rather than ignore them; paging backward works the same
way:

```go
func (s *ProductStore) Connection(p graphql.OperationParams[ProductConnectionArgs]) (graphql.Connection[Product], error) {
	if p.Input.Last != nil || p.Input.Before != nil {
		return graphql.Connection[Product]{}, errors.New(`this connection pages forward only: use "first" and "after"`)
	}
	limit := 20
	if p.Input.First != nil {
		limit = *p.Input.First
	}
	const maxPageSize = 100
	if limit < 0 || limit > maxPageSize {
		return graphql.Connection[Product]{}, errors.New(`argument "first" must be between 0 and 100`)
	}
	// One more than asked tells whether another page follows.
	rows, err := s.after(p.Params.Context, p.Input.Search, p.Input.After, limit+1)
	if err != nil {
		return graphql.Connection[Product]{}, err
	}
	var c graphql.Connection[Product]
	for i, row := range rows {
		if i == limit {
			c.PageInfo.HasNextPage = true
			break
		}
		c.Edges = append(c.Edges, graphql.Edge[Product]{Node: row, Cursor: s.cursor(row)})
	}
	if n := len(c.Edges); n > 0 {
		c.PageInfo.StartCursor, c.PageInfo.EndCursor = &c.Edges[0].Cursor, &c.Edges[n-1].Cursor
	}
	return c, nil
}
```

## Mutations

`RegisterMutations` adds the `Create`, `Update`, `Patch` and `Delete` fields
of a model.
Their arguments are those `ArgsOf` derives from the model for each
[operation]({{< relref "inputs-from-structs#create-update-and-patch-inputs" >}}),
so the tags of the model decide which fields each one takes: with the
`Product` above, `key` puts `id` in the update, the patch and the delete, and
`input` puts `name` in the create, the update and the patch.

```go
mutationFields := graphql.Fields{}
err := graphql.RegisterMutations(mutationFields, reg,
	graphql.MutationsConfig[Product]{
		Create: graphql.OperationConfig[Product, Product]{Name: "createProduct", Handle: products.Create},
		Update: graphql.OperationConfig[Product, Product]{Name: "updateProduct", Handle: products.Update},
		Patch:  graphql.OperationConfig[Product, Product]{Name: "patchProduct", Handle: products.Patch},
		Delete: graphql.OperationConfig[Product, *Product]{Name: "deleteProduct", Handle: products.Delete},
	},
)
```

```graphql
createProduct(name: String!): Product
updateProduct(id: Int!, name: String!): Product
patchProduct(id: Int!, name: String): Product
deleteProduct(id: Int!): Product
```

Each field returns the object, nullable, so that a mutation that fails nulls
only its own field, with its error, and the other mutations of the request
keep their results. `Type` overrides it, as for queries.

`Delete` (`v0.20.0`) takes the keys of the model, all required, decoded by
`ArgsAs`, and returns the record it deleted. Its handler returns a `*T`, so
that `nil` says that nothing matched the key; the field is then `null`
without an error, and deleting a record twice is not a failure:

```go
func (s *ProductStore) Delete(p graphql.OperationParams[Product]) (*Product, error) {
	return s.remove(p.Params.Context, p.Input.ID) // nil when no product has that id
}
```

The handlers of `Create` and `Update` receive the model decoded by `ArgsAs`.
The handler of `Patch` receives it decoded by
[`ArgsAsGiven`]({{< relref "inputs-from-structs#fields-a-patch-gave" >}}),
and `OperationParams.Given` tells which fields the operation gave, so that
it writes only those:

```go
func (s *ProductStore) Patch(p graphql.OperationParams[Product]) (Product, error) {
	product, err := s.find(p.Params.Context, p.Input.ID)
	if err != nil {
		return Product{}, err
	}
	if p.Given.Has("Name") {
		product.Name = p.Input.Name
	}
	return product, s.save(p.Params.Context, product)
}
```

With [`CoercionSpec`]({{< relref "../schema/objects-and-fields#null-and-omitted-arguments" >}}),
an explicit `null` is given too, so a patch can clear a nullable field. The
default coercion drops the `null`, so there it is not given and clears
nothing; enable `CoercionSpec`, or use an `Optional[T]` field and check its
`State`, as
[Fields a patch gave]({{< relref "inputs-from-structs#fields-a-patch-gave" >}})
explains.

Every field of a patch but the key is optional, so its argument accepts
`null` whatever the Go type of the field. A `null` clears only a field that
can hold one: a type whose zero value is nil, such as a pointer, a slice, a
map or an interface, an `Optional[T]`, or a database null type such as
`sql.NullString`. For any other field, such as `Name string`,
the `Handle` path refuses it with a field error before the handler runs,
rather than writing the zero value into a field the object type declares
non-null. The same holds for the fields of nested inputs, in list items too,
but not inside the value of a custom scalar, which the scalar defines:

```text
graphql: argument name cannot be null: field Name of type string has no null
```

To let clients clear a field, give it a type that holds a null. On the
`Resolve` path the resolver reads the arguments as usual, and `ArgsAsGiven`
there decodes a `null` to the zero value, as everywhere else.

Where the argument is optional, `Create` and `Update` accept such a `null`
and decode it to the zero value: with `Note string` tagged `input?`,
`createProduct(note: null)` gives `Note` the value `""`. There a `null`
means the same as leaving the field out, which also gives the zero value:
a create has no stored value to lose, and an update replaces the whole
record. Only a patch tells the two apart, where `null` would clear a stored
value, so only a patch refuses it.

## One resolver for every model

Since the object type of a model is the same wherever it appears, its
[metadata]({{< relref "../schema/metadata" >}}) can name the model, and one
resolver can serve the lookup and list fields of every model. It reads the
model from the metadata of the type it returns, which
`ReturnTypeMetadata` finds under the list and non-null wrappers, and tells a
list from a lookup by the field's type, unless the field's own metadata says:

```go
const (
	modelKey = "example.model"
	listKey  = "example.list"
)

type Store interface {
	Read(ctx context.Context, model reflect.Type, list bool, args map[string]interface{}) (interface{}, error)
	Write(ctx context.Context, op graphql.Operation, model reflect.Type, args map[string]interface{}) (interface{}, error)
}

func resolverModel(p graphql.ResolveParams) (reflect.Type, error) {
	model, ok := graphql.MetadataValue[reflect.Type](p.Info.FieldMetadata(), modelKey)
	if !ok {
		model, ok = graphql.MetadataValue[reflect.Type](p.Info.ReturnTypeMetadata(), modelKey)
	}
	if !ok {
		return nil, fmt.Errorf("no model for field %q", p.Info.FieldName)
	}
	return model, nil
}

func newQueryResolver(store Store) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		model, err := resolverModel(p)
		if err != nil {
			return nil, err
		}
		list, explicit := graphql.MetadataValue[bool](p.Info.FieldMetadata(), listKey)
		if !explicit {
			_, list = graphql.GetNullable(p.Info.ReturnType).(*graphql.List)
		}
		return store.Read(p.Context, model, list, p.Args)
	}
}

func newMutationResolver(store Store, op graphql.Operation) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		model, err := resolverModel(p)
		if err != nil {
			return nil, err
		}
		return store.Write(p.Context, op, model, p.Args)
	}
}
```

A registration helper written once then exposes a model with one call:

```go
type LookupArgs struct {
	ID int
}

type ListArgs struct {
	Limit int `gql:"default:20"`
}

type Resolvers struct {
	Query, Create, Update, Patch graphql.FieldResolveFn
}

func registerModel[T any](query, mutation graphql.Fields, reg *graphql.TypeRegistry,
	r Resolvers, singular, plural string) error {
	graphql.ObjectOf[T](reg, graphql.ObjectOfConfig{
		Metadata: graphql.NewMetadata(map[string]interface{}{modelKey: reflect.TypeFor[T]()}),
	})
	err := graphql.RegisterQueries(query, reg, graphql.QueriesConfig[T, LookupArgs, ListArgs]{
		Get:  graphql.OperationConfig[LookupArgs, *T]{Name: singular, Resolve: r.Query},
		List: graphql.OperationConfig[ListArgs, []T]{Name: plural, Resolve: r.Query},
	})
	if err != nil {
		return err
	}
	name := strings.ToUpper(singular[:1]) + singular[1:]
	return graphql.RegisterMutations(mutation, reg, graphql.MutationsConfig[T]{
		Create: graphql.OperationConfig[T, T]{Name: "create" + name, Resolve: r.Create},
		Update: graphql.OperationConfig[T, T]{Name: "update" + name, Resolve: r.Update},
		Patch:  graphql.OperationConfig[T, T]{Name: "patch" + name, Resolve: r.Patch},
	})
}

r := Resolvers{
	Query:  newQueryResolver(store),
	Create: newMutationResolver(store, graphql.Create),
	Update: newMutationResolver(store, graphql.Update),
	Patch:  newMutationResolver(store, graphql.Patch),
}
if err := registerModel[Product](queryFields, mutationFields, reg, r, "product", "products"); err != nil {
	return err
}
if err := registerModel[Category](queryFields, mutationFields, reg, r, "category", "categories"); err != nil {
	return err
}
```

Two calls make ten fields that share four resolvers. The resolvers check the
field's metadata first, for a field whose type is an envelope, such as a page
object or a mutation payload shared by several models: the envelope's
metadata cannot name the model, and a page's type is not a list, so the
field's own `Metadata` gives both:

```go
graphql.OperationConfig[ListArgs, []Product]{
	Name: "productPage",
	Type: productPage,
	Metadata: graphql.NewMetadata(map[string]interface{}{
		modelKey: reflect.TypeFor[Product](),
		listKey:  true,
	}),
	Resolve: r.Query,
}
```

The store returns a value with the shape of the envelope for this field.

## Errors

The registrars check every field before they add any, so on error the map is
unchanged. They return an error when the model is not a struct type, when the
map or the registry is nil, when a field has no name or an invalid one, sets
neither or both of `Handle` and `Resolve`, sets `Args` with `Handle` or sets
`Handle` with arguments that are not a struct type, and when two fields have
the same name or the map already has a field with that name. A config left
zero adds no field, so a model can have only a lookup, or only some of its
mutations.

Errors in the derived types, such as a struct field with no GraphQL type, are
reported by `graphql.NewSchema`, as for `ObjectOf` and `ArgsOf`.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/gql-go/graphql"
)

type Product struct {
	ID   int    `gql:"key"`
	Name string `gql:"input"`
}

type GetProductArgs struct {
	ID int
}

type ListProductArgs struct {
	Search *string
	Limit  int `gql:"default:20"`
}

type ProductStore struct {
	products []Product
}

func (s *ProductStore) Get(p graphql.OperationParams[GetProductArgs]) (*Product, error) {
	for i := range s.products {
		if s.products[i].ID == p.Input.ID {
			return &s.products[i], nil
		}
	}
	return nil, nil
}

func (s *ProductStore) List(p graphql.OperationParams[ListProductArgs]) ([]Product, error) {
	var found []Product
	for _, product := range s.products {
		if len(found) == p.Input.Limit {
			break
		}
		if p.Input.Search == nil || strings.Contains(product.Name, *p.Input.Search) {
			found = append(found, product)
		}
	}
	return found, nil
}

func (s *ProductStore) Create(p graphql.OperationParams[Product]) (Product, error) {
	product := p.Input
	product.ID = len(s.products) + 1
	s.products = append(s.products, product)
	return product, nil
}

func (s *ProductStore) Patch(p graphql.OperationParams[Product]) (Product, error) {
	for i := range s.products {
		if s.products[i].ID == p.Input.ID {
			if p.Given.Has("Name") {
				s.products[i].Name = p.Input.Name
			}
			return s.products[i], nil
		}
	}
	return Product{}, fmt.Errorf("no product %d", p.Input.ID)
}

func main() {
	products := &ProductStore{products: []Product{{1, "Lamp"}, {2, "Desk"}, {3, "Chair"}}}

	queryFields := graphql.Fields{}
	mutationFields := graphql.Fields{}
	reg := graphql.NewTypeRegistry()
	err := graphql.RegisterQueries(queryFields, reg,
		graphql.QueriesConfig[Product, GetProductArgs, ListProductArgs]{
			Get: graphql.OperationConfig[GetProductArgs, *Product]{
				Name:   "product",
				Handle: products.Get,
			},
			List: graphql.OperationConfig[ListProductArgs, []Product]{
				Name:   "products",
				Handle: products.List,
			},
		},
	)
	if err != nil {
		log.Fatal(err)
	}
	err = graphql.RegisterMutations(mutationFields, reg,
		graphql.MutationsConfig[Product]{
			Create: graphql.OperationConfig[Product, Product]{
				Name:   "createProduct",
				Handle: products.Create,
			},
			Patch: graphql.OperationConfig[Product, Product]{
				Name:   "patchProduct",
				Handle: products.Patch,
			},
		},
	)
	if err != nil {
		log.Fatal(err)
	}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: queryFields}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: mutationFields}),
	})
	if err != nil {
		log.Fatal(err)
	}

	for _, query := range []string{
		`{
			product(id: 2) { id name }
			missing: product(id: 9) { id }
			products(search: "a", limit: 5) { name }
		}`,
		`mutation {
			created: createProduct(name: "Shelf") { id name }
			renamed: patchProduct(id: 2, name: "Standing desk") { id name }
			failed: patchProduct(id: 9, name: "x") { id }
		}`,
	} {
		out, _ := json.MarshalIndent(graphql.Do(graphql.Params{Schema: schema, RequestString: query}), "", "  ")
		fmt.Println(string(out))
	}
}
```

{{% /details %}}

Output:

```json
{
  "data": {
    "missing": null,
    "product": {
      "id": 2,
      "name": "Desk"
    },
    "products": [
      {
        "name": "Lamp"
      },
      {
        "name": "Chair"
      }
    ]
  }
}
{
  "data": {
    "created": {
      "id": 4,
      "name": "Shelf"
    },
    "failed": null,
    "renamed": {
      "id": 2,
      "name": "Standing desk"
    }
  },
  "errors": [
    {
      "message": "no product 9",
      "locations": [
        {
          "line": 4,
          "column": 4
        }
      ],
      "path": [
        "failed"
      ]
    }
  ]
}
```
