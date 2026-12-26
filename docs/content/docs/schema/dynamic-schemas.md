---
title: Dynamic schemas
description: "Build a schema from configuration and register types before serving requests."
weight: 2
---

A catalogue can offer a different set of fields for each installation.
Build the field map from the installation's configuration at startup. The
schema then describes exactly the fields a client can select.

## Build a schema from SDL

`graphql.BuildSchema` (`v0.19.0`) validates an SDL document and builds a
schema from its definitions and extensions. Pass Go resolvers by object
and field name. For example, the key `Fields["Query"]["hello"]` configures
the resolver for the `hello` field in `type Query { hello: String! }`.
Fields without a resolver use the default resolver.

Use `ResolveTypes` or `IsTypeOf` to bind runtime values to the object types
of an interface or union, and `Scalars` to supply custom scalar coercion
functions. With no implementation, a custom scalar converts literals to Go
values and serializes strings, booleans, and numbers. The default type
resolver recognizes `__typename` in a `map[string]interface{}` and can use
the object types' `IsTypeOf` predicates.

The program below declares a union, a custom scalar and a field with an
argument in SDL, and supplies the Go code for each of them. The fields of
`Book` and `Film` have no resolver, so the default resolver reads them from
the structs by their `json` tags.

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

const sdl = `
scalar Date

type Book {
  title: String!
  published: Date!
}

type Film {
  title: String!
  released: Date!
}

union Item = Book | Film

type Query {
  "Items that came out on or after a date."
  items(since: Date!): [Item!]!
}
`

type Book struct {
	Title     string    `json:"title"`
	Published time.Time `json:"published"`
}

type Film struct {
	Title    string    `json:"title"`
	Released time.Time `json:"released"`
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// parseDate returns nil for a value that is not a date, which rejects the
// request.
func parseDate(value interface{}) interface{} {
	s, ok := value.(string)
	if !ok {
		return nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil
	}
	return t
}

func items(p graphql.ResolveParams) (interface{}, error) {
	since := p.Args["since"].(time.Time)
	found := []interface{}{}
	for _, b := range []Book{
		{Title: "Dune", Published: date(1965, time.August, 1)},
		{Title: "Neuromancer", Published: date(1984, time.July, 1)},
	} {
		if !b.Published.Before(since) {
			found = append(found, b)
		}
	}
	for _, f := range []Film{
		{Title: "Alien", Released: date(1979, time.May, 25)},
	} {
		if !f.Released.Before(since) {
			found = append(found, f)
		}
	}
	return found, nil
}

func main() {
	schema, err := graphql.BuildSchema(sdl, graphql.BuildSchemaOptions{
		Fields: map[string]map[string]graphql.SDLFieldResolver{
			"Query": {"items": {Resolve: items}},
		},
		ResolveTypes: map[string]graphql.ResolveTypeFn{
			"Item": func(p graphql.ResolveTypeParams) *graphql.Object {
				name := "Film"
				if _, ok := p.Value.(Book); ok {
					name = "Book"
				}
				return p.Info.Schema.Type(name).(*graphql.Object)
			},
		},
		Scalars: map[string]graphql.ScalarConfig{
			"Date": {
				Serialize: func(value interface{}) interface{} {
					if t, ok := value.(time.Time); ok {
						return t.Format(time.DateOnly)
					}
					return nil
				},
				ParseValue: parseDate,
				ParseLiteral: func(value ast.Value) interface{} {
					if s, ok := value.(*ast.StringValue); ok {
						return parseDate(s.Value)
					}
					return nil
				},
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	result := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `{
			items(since: "1970-01-01") {
				... on Book { title published }
				... on Film { title released }
			}
		}`,
	})
	data, err := json.Marshal(result)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(data))
}
```

Running it prints:

```json
{"data":{"items":[{"published":"1984-07-01","title":"Neuromancer"},{"released":"1979-05-25","title":"Alien"}]}}
```

A key in `Fields`, `ResolveTypes`, `IsTypeOf` or `Scalars` that the SDL does
not declare is an error, so a misspelled name fails when the schema is built.

Errors from SDL validation carry source locations. To validate an SDL
document without constructing a schema, use
[`ValidateSDL`]({{< relref "../execution/validation#validating-sdl" >}}).

## Add fields before building the schema

Start with a `graphql.Fields` map. Pass it to `NewObject` and use
`AddFieldConfig` for fields that depend on configuration. A `FieldsThunk`
is a different way to supply fields. When using one, return the complete
map from the thunk. See [Types that refer to each other]({{< relref "objects-and-fields#types-that-refer-to-each-other" >}}).

The program below reads the list of available editions from a map. Change
the map and run it again to see how validation responds to a missing field.

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
)

func main() {
	editions := map[string]interface{}{
		"paperback": "Available",
		"ebook":     "Coming soon",
	}
	query := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{},
	})
	for name := range editions {
		query.AddFieldConfig(name, &graphql.Field{Type: graphql.String})
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		log.Fatal(err)
	}

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RootObject:    editions,
		RequestString: "{ paperback ebook }",
	})
	data, err := json.Marshal(result)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(data))
}
```

The [default resolver]({{< relref "../resolvers/default-resolver" >}})
looks up each field by name in the root map. With both fields enabled the
response is equivalent to

```json
{"data":{"ebook":"Coming soon","paperback":"Available"}}
```

## Register a type separately

`NewSchema` follows references from the root types. Put additional types
you already know about in `SchemaConfig.Types`. For example, an object
implementing an interface might never appear directly as a field's return
type.

If a module supplies a type after `NewSchema`, call `AppendType` during
setup. Insert this block after checking the schema error above.

```go
binding := graphql.NewEnum(graphql.EnumConfig{
	Name: "Binding",
	Values: graphql.EnumValueConfigMap{
		"PAPERBACK": &graphql.EnumValueConfig{Value: "paperback"},
		"EBOOK":     &graphql.EnumValueConfig{Value: "ebook"},
	},
})
if err := schema.AppendType(binding); err != nil {
	log.Fatal(err)
}
fmt.Println(schema.Type("Binding").Name()) // Binding
```

This makes `Binding` available by name, including through introspection.
The query fields still return `String` because they describe availability.
Registering an enum does not add a field or change existing field types.

## Publish a finished schema

Finish all calls to `AppendType` before sharing the schema. A copy of a
`Schema` can share its type map with the original. Do not append from
concurrent goroutines or while requests are running. A nested call from a
type definition can return `graphql.ErrAppendTypeInProgress` (see
[Upgrading to v0.14]({{< relref "../upgrading/v0.14" >}})).

For a live configuration change, build a fresh schema with new type
definitions. Switch new requests to it under synchronization and let
in-flight requests finish with the old schema. Rebuild any
[plans you keep]({{< relref "../execution/query-plans" >}}) for the new schema.
