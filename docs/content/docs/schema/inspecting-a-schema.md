---
title: Inspecting a schema
description: "Look up types, fields and arguments in Go and find the objects an interface or union can return."
weight: 4
---

To check a schema at startup or generate a list of operations, read the
`graphql.Schema` you built. You can inspect a field's type and arguments
without executing a query or calling a field resolver.

## Print the schema as SDL

`graphql.PrintSchema` (`v0.19.0`) returns a schema's SDL with its descriptions,
default values, and directive definitions. It orders types and fields by name
so the output can go in version control or a CI snapshot. For example,
`fmt.Println(graphql.PrintSchema(schema))` prints the schema to standard output.

Use [`BuildSchema`]({{< relref "dynamic-schemas#build-a-schema-from-sdl" >}})
to read the SDL back and attach Go resolvers.

## Start at a root or look up a name

`QueryType()` returns the object where queries start. Check `MutationType()`
and `SubscriptionType()` for `nil` before reading their fields, since both
roots are optional. Their names are chosen by the schema author.

Use `schema.Type("Book")` when you know a type's name. It returns `nil`
for an unknown name. Use a checked type assertion to tell whether the
result is an object, an enum or another kind of type.

The following program prints the signature of a field and the name of the
type inside its list. The field has no resolver because the program only
reads its definition.

```go
package main

import (
	"fmt"
	"log"

	"github.com/gql-go/graphql"
)

func main() {
	book := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
		},
	})
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Catalogue",
		Fields: graphql.Fields{
			"books": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(book)),
				Args: graphql.FieldConfigArgument{
					"limit": &graphql.ArgumentConfig{Type: graphql.Int},
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		log.Fatal(err)
	}

	root := schema.QueryType()
	field := root.Fields()["books"]
	if field == nil {
		log.Fatal("missing books field")
	}
	fmt.Printf("%s.%s: %s\n", root.Name(), field.Name, field.Type)
	for _, arg := range field.Args {
		fmt.Printf("  %s: %s\n", arg.Name(), arg.Type)
	}
	if obj, ok := graphql.GetNamed(field.Type).(*graphql.Object); ok {
		if title := obj.Fields()["title"]; title != nil {
			fmt.Println(obj.Name(), title.Type)
		}
	}
}
```

```text
Catalogue.books: [Book]!
  limit: Int
Book String
```

`GetNullable` removes one outer non-null wrapper, leaving `[Book]` in
this example. `GetNamed` removes all list and non-null wrappers, leaving
`Book`. Keep the original type when you need to know whether the list or
its elements can be null.

## Find possible object types

For an [interface or union]({{< relref "interfaces-and-unions" >}}),
`schema.PossibleTypes` lists the concrete objects a resolver can return.
For example, in a schema with a `SearchResult` union and a `Book` object,
check membership before generating a fragment on `Book`.

```go
result, abstract := schema.Type("SearchResult").(*graphql.Union)
bookType, object := schema.Type("Book").(*graphql.Object)
if abstract && object && schema.IsPossibleType(result, bookType) {
	fmt.Println("SearchResult can be a Book")
}
```

## Walk the schema

`schema.TypeMap()` includes built-in and introspection types as well as
application types. Treat the returned map and the maps from `Fields()` as
read-only. For reproducible output, collect and sort the names before
printing. When following fields recursively, keep a set of visited type
names so that a reference from `Book` to `Author` and back terminates.

The [Schema API](https://pkg.go.dev/github.com/gql-go/graphql#Schema)
also exposes `Directives()` and `Directive(name)` for inspecting the
directives available to operations.

## Compare schemas for compatibility

`graphql.FindBreakingChanges` and `graphql.FindDangerousChanges`
(`v0.19.0`) compare an old and a new schema in deterministic order. Each
result has a machine-readable `Kind` and a human-readable `Description`.
For example, removing `Book.title` produces a breaking
`FIELD_REMOVED` change, while adding an enum value produces a dangerous
`VALUE_ADDED_TO_ENUM` change because clients may assume an exhaustive list.

In CI, call `graphql.FindBreakingChanges(previous, current)` to check
whether the new schema can invalidate existing operations.
