---
title: Queries from Go types
description: "Register the lookup and list query fields of a model with RegisterQueries: arguments derived from structs, decoded for typed handlers, or one generic resolver shared by every model."
url: /docs/schema/queries-and-mutations/
weight: 3
---

`graphql.RegisterQueries` (`v0.20.0`) adds the query fields of a model to a
`graphql.Fields` map in one call: a lookup field that returns one record and a
list field that returns many. It derives the object type with
[`ObjectOf`]({{< relref "objects-from-structs" >}}), derives the arguments of
each field from its own struct with
[`ArgsOf`]({{< relref "inputs-from-structs#arguments" >}}), and connects the
resolver. The [complete program](#complete-program) is at the end.

```go
type Product struct {
	ID   int
	Name string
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
the lookup and the arguments of the list, so a lookup can require a key while
a list takes filters and pagination. The application owns data access,
authorization, filtering, ordering and pagination; `RegisterQueries` only
builds the fields.

## Output types

`Get` returns the model's object type, nullable, so that a record not found
is `null`. `List` returns a nullable list of non-null objects, `[Product!]`,
since the items of a `[]Product` are values; a nil slice that `Handle`
returns is `null`. The model is therefore a struct type, not a pointer. Both
fields use the object type that the registry derives for the model, the same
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
a nil slice it returns is an empty list, so return `nil` for `null`. It suits a schema that already has resolvers, and
one resolver shared by many fields. On this path, `Args` replaces the derived
arguments: a nil map keeps those derived from the struct, an empty map
declares none, and any other map is used as given, to keep an existing
argument contract.

A field sets exactly one of `Handle` and `Resolve`. With `Handle`, the
arguments are always the ones derived from the struct it decodes, so setting
`Args` too is an error.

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
}

func newQueryResolver(store Store) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		model, ok := graphql.MetadataValue[reflect.Type](p.Info.FieldMetadata(), modelKey)
		if !ok {
			model, ok = graphql.MetadataValue[reflect.Type](p.Info.ReturnTypeMetadata(), modelKey)
		}
		if !ok {
			return nil, fmt.Errorf("no model for field %q", p.Info.FieldName)
		}
		list, explicit := graphql.MetadataValue[bool](p.Info.FieldMetadata(), listKey)
		if !explicit {
			_, list = graphql.GetNullable(p.Info.ReturnType).(*graphql.List)
		}
		return store.Read(p.Context, model, list, p.Args)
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

func registerModel[T any](fields graphql.Fields, reg *graphql.TypeRegistry,
	resolve graphql.FieldResolveFn, singular, plural string) error {
	graphql.ObjectOf[T](reg, graphql.ObjectOfConfig{
		Metadata: graphql.NewMetadata(map[string]interface{}{modelKey: reflect.TypeFor[T]()}),
	})
	return graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[T, LookupArgs, ListArgs]{
		Get:  graphql.OperationConfig[LookupArgs, *T]{Name: singular, Resolve: resolve},
		List: graphql.OperationConfig[ListArgs, []T]{Name: plural, Resolve: resolve},
	})
}

resolve := newQueryResolver(store)
if err := registerModel[Product](queryFields, reg, resolve, "product", "products"); err != nil {
	return err
}
if err := registerModel[Category](queryFields, reg, resolve, "category", "categories"); err != nil {
	return err
}
```

Two calls make four fields that share one resolver. The resolver checks the
field's metadata first, for a field whose type is an envelope, such as a page
object shared by several models: the envelope's metadata cannot name the
model, and its type is not a list, so the field's own `Metadata` gives both:

```go
graphql.OperationConfig[ListArgs, []Product]{
	Name: "productPage",
	Type: productPage,
	Metadata: graphql.NewMetadata(map[string]interface{}{
		modelKey: reflect.TypeFor[Product](),
		listKey:  true,
	}),
	Resolve: resolve,
}
```

The store returns a value with the shape of the page object for this field.

## Errors

`RegisterQueries` checks every field before it adds any, so on error the map
is unchanged. It returns an error when the model is not a struct type, when
the map or the registry is nil, when a
field has no name or an invalid one, sets neither or both of `Handle` and
`Resolve`, sets `Args` with `Handle` or sets `Handle` with arguments that are
not a struct type, and when two fields have the same
name or the map already has a field with that name. A config left zero adds
no field, so a model can have only a lookup or only a list.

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
	ID   int
	Name string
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

func main() {
	products := &ProductStore{products: []Product{{1, "Lamp"}, {2, "Desk"}, {3, "Chair"}}}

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
	if err != nil {
		log.Fatal(err)
	}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: queryFields}),
	})
	if err != nil {
		log.Fatal(err)
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		product(id: 2) { id name }
		missing: product(id: 9) { id }
		products(search: "a", limit: 5) { name }
	}`})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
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
```
