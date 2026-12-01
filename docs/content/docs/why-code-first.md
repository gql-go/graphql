---
title: Why code-first
weight: 2
---

In this library the schema is not a file that something else turns into Go: it
is Go. Every type, field and resolver is a value built by your program, with the
whole language available to build it. This page explains what that gives you,
and what it costs; the [complete program](#complete-program) at the end shows the
ideas together.

## The schema is a Go value

`graphql.NewObject`, `graphql.Fields` and `graphql.NewSchema` are ordinary
constructors, so the tools you already use to organise code apply to the schema
too:

- A **function** that returns a type is a reusable piece of schema. A paginated
  list, a standard set of audit fields or an error union is written once and
  called wherever it is needed.
- A **loop** builds fields from data: one field per column, per enum value or
  per entry in a configuration table.
- A **package** owns the types of its domain and exports them, and the schema
  is assembled from those packages like any other Go program.

Nothing here is special to GraphQL. There is no template language, no
configuration file that maps types to code, and no naming convention the tools
depend on.

## No generate step

Because the schema is built when the program runs, there is nothing to
regenerate when it changes. A change to a type is a change to Go code: it shows
up in review as the lines that changed, `go build` and `go vet` check it, and it
cannot fall out of sync with a generated copy, because there is none. A new
contributor clones the repository and runs `go test ./...`.

## Schemas built at runtime

A schema can depend on information that only exists when the program starts or
when a request arrives:

- Types derived from database metadata, from a plugin registry or from a
  feature flag.
- One schema per tenant or per API version, each built by the same function
  with different input, and chosen per request.
- Types added after the schema exists, with `Schema.AppendType`, before the
  schema serves requests: it is not safe to call while queries run. To change
  a schema in use, build a new one and switch to it.

`graphql.NewSchema` checks the result the same way in every case, so a
schema built from data gets the same validation as one written by hand.

## Testing without a server

A schema is a value and `graphql.Do` is a function call, so a test can build the
schema, run a query and compare the result, with no HTTP server and no mocks.
Resolvers are plain functions as well, and can be called directly with a
`graphql.ResolveParams` that the test fills in; see
[Resolve functions]({{< relref "resolvers/resolve-functions" >}}).

## What you give up

Code-first trades compile-time checks for flexibility. The Go compiler does not
know that a field declared as `Int` has a resolver returning an `int`, or that
an argument named `id` exists: resolvers receive their arguments as
`map[string]interface{}` and return `interface{}`. `graphql.NewSchema` checks
the types and fields when the program starts, but not what resolvers return.
By default, a value that does not fit its field is converted or becomes `null`
without an error. For built-in scalars and enums, the
[serialization modes]({{< relref "execution/serialization" >}}) (`v0.11.0`)
make it a field error (strict) or pass it to an `OnInvalidValue` callback
(report); custom scalars are not checked. Tests catch it when they run the
resolver and check its result.

The roadmap narrows that gap without adding a generate step: typed arguments
and sources through generics
([#37](https://github.com/gql-go/graphql/issues/37)), types derived from Go
structs ([#39](https://github.com/gql-go/graphql/issues/39)), and building a
schema from SDL with resolvers attached in Go, for teams that design the schema
first ([#40](https://github.com/gql-go/graphql/issues/40)).

## Complete program

The program builds a `Book` type from a list of columns, wraps it in a page
type with a reusable function, and runs a query against the result.

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
)

// column describes a field, as it could come from database metadata.
type column struct {
	name string
	typ  graphql.Output
}

// objectFromColumns builds an object type with one field per column. The
// default resolver reads each field from a map source by its name.
func objectFromColumns(name string, columns []column) *graphql.Object {
	fields := graphql.Fields{}
	for _, c := range columns {
		fields[c.name] = &graphql.Field{Type: c.typ}
	}
	return graphql.NewObject(graphql.ObjectConfig{Name: name, Fields: fields})
}

// pageOf builds a page type for any object type.
func pageOf(item *graphql.Object) *graphql.Object {
	return graphql.NewObject(graphql.ObjectConfig{
		Name: item.Name() + "Page",
		Fields: graphql.Fields{
			"items": &graphql.Field{Type: graphql.NewList(item)},
			"total": &graphql.Field{Type: graphql.Int},
		},
	})
}

func main() {
	book := objectFromColumns("Book", []column{
		{name: "title", typ: graphql.String},
		{name: "year", typ: graphql.Int},
	})

	books := []interface{}{
		map[string]interface{}{"title": "The Go Programming Language", "year": 2015},
		map[string]interface{}{"title": "Learning GraphQL", "year": 2018},
	}

	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"books": &graphql.Field{
				Type: pageOf(book),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"items": books, "total": len(books)}, nil
				},
			},
		},
	})

	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		log.Fatalf("failed to create schema: %v", err)
	}

	r := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ books { total items { title year } } }`,
	})
	if len(r.Errors) > 0 {
		log.Fatalf("failed to execute operation: %+v", r.Errors)
	}
	rJSON, _ := json.Marshal(r)
	fmt.Printf("%s\n", rJSON)
}
```

Running it prints:

```json
{"data":{"books":{"items":[{"title":"The Go Programming Language","year":2015},{"title":"Learning GraphQL","year":2018}],"total":2}}}
```
