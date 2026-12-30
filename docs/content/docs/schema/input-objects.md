---
title: Input objects
description: "Define GraphQL input objects in Go and use them as arguments, with a mutation that adds a book as the example."
weight: 4
---

An input object groups several values into one argument, such as the data of a
new book passed to a mutation. Its fields can be scalars, enums, lists and other
input objects, but not object types. This page adds an `addBook` mutation to the
catalogue; the [complete program](#complete-program) is at the end. An input
object can also be derived from a Go struct; see
[Inputs and arguments from structs]({{< relref "../go-type-mapping/inputs-from-structs" >}}).

## Defining an input object

`graphql.NewInputObject` takes a map of fields. Each field has a type, and
optionally a default value and a description:

```go
addBookInputType := graphql.NewInputObject(graphql.InputObjectConfig{
	Name:        "AddBookInput",
	Description: "The data needed to add a book to the catalogue.",
	Fields: graphql.InputObjectConfigFieldMap{
		"title": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String)},
		"pages": &graphql.InputObjectFieldConfig{Type: graphql.Int},
		"format": &graphql.InputObjectFieldConfig{
			Type:         formatType,
			DefaultValue: Paperback,
		},
		"tags": &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
	},
})
```

It is used as the type of an argument, usually non-null:

```go
"addBook": &graphql.Field{
	Type: graphql.NewNonNull(bookType),
	Args: graphql.FieldConfigArgument{
		"input": &graphql.ArgumentConfig{Type: graphql.NewNonNull(addBookInputType)},
	},
	Resolve: addBook,
},
```

Input objects that refer to each other take their fields as a
`graphql.InputObjectConfigFieldMapThunk`, as objects do with `FieldsThunk`.
A nullable field or a list must break the chain: an input object that
references itself through non-null fields only, as `next: NodeInput!` in
`NodeInput`, could never be filled, and `NewSchema` rejects it (`v0.15.0`).
`next: NodeInput` and `next: [NodeInput!]!` are valid.

`AddFieldConfig` on an input object whose fields are a thunk records the error
`Cannot add field to a thunk`, unless `InputObjectConfig.AllowThunkFieldAdditions` is set
(`v0.20.0`). With it, the thunk still runs when the fields are first read, and
not again for later additions, which are applied to a copy of the map it
returns. An invalid added field is reported by `Error` once the fields are
read. As for objects, the thunk must not call `AddFieldConfig` on its own type.

Use input types only where the specification allows them: scalars, enums and
input objects (and lists and non-null of those) for arguments and input fields,
and output types for the fields of objects and interfaces. `NewSchema` and
`AppendType` reject a type in the wrong position (`v0.18.0`), as
`graphql-js` does:

```text
The type of Query.book(filter:) must be Input Type but got: Book.
The type of Query.search must be Output Type but got: BookInput.
```

## Reading the value

The argument arrives in `p.Args` as a `map[string]interface{}`, with each field
coerced like an argument of its type: `Int` as `int`, an enum as its Go value, a
list as `[]interface{}`, and a nested input object as another
`map[string]interface{}`.

```go
input := p.Args["input"].(map[string]interface{})
title := input["title"].(string)
pages, hasPages := input["pages"].(int)
```

A field with a `DeprecationReason` is deprecated (`v0.19.0`), as for
[arguments]({{< relref "objects-and-fields#arguments" >}}): it keeps working,
introspection lists it in `inputFields` only with `includeDeprecated: true`,
and `NewSchema` rejects it when it is required, non-null without a
`DefaultValue` (`Required input field AddBookInput.title cannot be
deprecated.`). The input objects and arguments that `InputOf` and `ArgsOf`
derive apply the `deprecated:` option of the `gql` tag with
[`InputOfConfig.DeprecateInputs`]({{< relref "../go-type-mapping/inputs-from-structs#deprecated-fields" >}})
(`v0.21.0`).

A field that the client omits is absent from the map, unless it has a
`DefaultValue`. As with arguments, the default is passed as it is, without
coercion: give it the Go value (`Paperback`, not `"PAPERBACK"`), and the right Go
type (`10.0` for a `Float` field). `NewSchema` reports a default that is
[not valid for its type]({{< relref "objects-and-fields#arguments" >}})
(`v0.21.0`).

A non-null field with a `DefaultValue` is optional, as the specification
requires: the client may omit it, in a literal or in a variable, and the field
gets its default (`v0.16.0`). A `null` literal for it is still an error, and
so is `{"a": null}` inside the value of a variable. A nullable variable used as
the value of the field, such as `{a: $v}` with `$v` sent as `null`, gets the
variable's default when it declares one other than `null`, and the field's
otherwise; in spec mode it is an error.

By default, an explicit `null` for a field is not kept either: a variable
holding `{"format": null}` gets the field's default, and `format: null` or
`format: $f` inside a literal, with `$f` set to `null`, leaves the field out of
the map. The specification keeps both as `null`. `p.ArgumentState("input",
"format")` tells an explicit `null` from an omitted field, and the `Coercion`
option keeps the `null` in the map (`v0.12.0`); see
[Null and omitted arguments]({{< relref "objects-and-fields.md#null-and-omitted-arguments" >}}).

Reading many fields from the map is tedious. `graphql.ArgsAs` (`v0.14.0`)
decodes the arguments of a field into a struct, input objects included:

```go
type AddBookInput struct {
	Title  string   `json:"title"`
	Pages  int      `json:"pages"`
	Format Format   `json:"format"`
	Tags   []string `json:"tags"`
}

type AddBookArgs struct {
	Input AddBookInput `json:"input"`
}

args, err := graphql.ArgsAs[AddBookArgs](p)
```

When the struct does not match the schema, the error names the value, such as
`graphql: cannot decode argument "input.pages": string does not fit int`. The
rules are in
[Typed arguments and sources]({{< relref "../resolvers/resolve-functions#typed-arguments-and-sources" >}}).

## Literals and variables

A client can write the input in the document:

```graphql
mutation {
  addBook(input: {title: "A Wizard of Earthsea", pages: 183, format: HARDCOVER}) {
    id title format
  }
}
```

or, as HTTP clients usually do, send it as a variable, which arrives as JSON and
is coerced the same way, apart from explicit `null` values (above) and
non-integer numbers for `Int` (below):

```go
graphql.Do(graphql.Params{
	Schema:        schema,
	RequestString: `mutation ($input: AddBookInput!) { addBook(input: $input) { id } }`,
	VariableValues: map[string]interface{}{
		"input": map[string]interface{}{"title": "The Dispossessed"},
	},
})
```

Validation checks the input before any resolver runs. A missing non-null field,
a field the type does not have, or a value of the wrong type is reported with
the field that caused it:

```text
Argument "input" has invalid value {pages: 183}.
In field "title": Expected "String!", found null.

Argument "input" has invalid value {title: "T", isbn: "0-06-093"}.
In field "isbn": Unknown field.

Argument "input" has invalid value {title: "T", pages: "183"}.
In field "pages": Expected type "Int", found "183".

Variable "$input" got invalid value {"pages":183}.
In field "title": Expected "String!", found null.
```

Variables are coerced more leniently than literals by default: a variable
`pages: 3.5` arrives as `int(3)`, while the literal `pages: 3.5` fails
validation. With
[`CoercionSpec`]({{< relref "objects-and-fields#null-and-omitted-arguments" >}}),
the variable is rejected too (`v0.21.0`).

## OneOf input objects

A OneOf input object (`v0.19.0`) takes exactly one of its fields, as `@oneOf`
marks it in SDL. It fits an argument that can be given in several ways, such
as a book found by its id or by its ISBN:

```go
bookByType := graphql.NewInputObject(graphql.InputObjectConfig{
	Name:    "BookBy",
	IsOneOf: true,
	Fields: graphql.InputObjectConfigFieldMap{
		"id":   &graphql.InputObjectFieldConfig{Type: graphql.ID},
		"isbn": &graphql.InputObjectFieldConfig{Type: graphql.String},
	},
})
```

A value gives one field, not `null`, so the map in `p.Args` has exactly one
key. The fields themselves are nullable and have no default value; `NewSchema`
and `AppendType` reject the type otherwise, with `graphql-js`'s messages:

```text
OneOf input field BookBy.id must be nullable.
OneOf input field BookBy.isbn cannot have a default value.
```

Validation reports a literal with no field, several fields or a `null` field,
and a variable used as a field that is not declared non-null, since it could
be sent as `null`. A variable of the whole input object is checked when the
request runs:

```text
Argument "by" has invalid value {id: "1", isbn: "0-06-093"}.
OneOf Input Object "BookBy" must specify exactly one key.

Argument "by" has invalid value {id: null}.
Field "BookBy.id" must be non-null.

Variable "$id" is of type "ID" but must be non-nullable to be used for OneOf Input Object "BookBy".

Variable "$by" got invalid value {}.
Exactly one key must be specified for OneOf type "BookBy".
```

Introspection reports such a type with `isOneOf: true`, and `false` for other
input objects. `graphql.SpecifiedDirectives` includes `@oneOf`, so that
introspection lists it.

A OneOf input object counts as a cycle when every one of its fields leads
back to it, since a value must give one of them: with `input BookBy @oneOf
{ related: Related }` and `input Related { book: BookBy! }`, no finite value
fits, and `NewSchema` reports it, as the September 2026 edition of the
specification requires:

```text
Input Object BookBy cannot be provided a finite value because it references itself through fields: BookBy.related, Related.book.
```

A field of another type, such as `id: ID`, or a list, which can be empty,
gives a way out.

## Mutations

The example uses an input object in a mutation, the usual place for one. A
mutation is a field of the `Mutation` root type, given to `NewSchema` next to
`Query`:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:    queryType,
	Mutation: mutationType,
})
```

Mutation resolvers are where side effects belong. When a document has several
mutation fields, their resolvers are called one after another, in document
order, as the specification requires. A resolver that returns a function, to
run concurrently, keeps that order: the function is called, and the field
completed, before the next mutation field is resolved (`v0.19.0`; see
[Concurrent resolvers]({{< relref "/docs/resolvers/concurrent-resolvers#mutations" >}})).

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
)

type Format int

const (
	Hardcover Format = iota + 1
	Paperback
	Ebook
)

type Book struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Pages  int      `json:"pages"`
	Format Format   `json:"format"`
	Tags   []string `json:"tags"`
}

// AddBookInput mirrors the AddBookInput type of the schema.
type AddBookInput struct {
	Title  string   `json:"title"`
	Pages  int      `json:"pages"`
	Format Format   `json:"format"`
	Tags   []string `json:"tags"`
}

// AddBookArgs mirrors the arguments of the addBook field.
type AddBookArgs struct {
	Input AddBookInput `json:"input"`
}

var books []*Book

func newSchema() (graphql.Schema, error) {
	formatType := graphql.NewEnum(graphql.EnumConfig{
		Name: "Format",
		Values: graphql.EnumValueConfigMap{
			"HARDCOVER": &graphql.EnumValueConfig{Value: Hardcover},
			"PAPERBACK": &graphql.EnumValueConfig{Value: Paperback},
			"EBOOK":     &graphql.EnumValueConfig{Value: Ebook},
		},
	})

	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id":     &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
			"title":  &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
			"pages":  &graphql.Field{Type: graphql.Int},
			"format": &graphql.Field{Type: graphql.NewNonNull(formatType)},
			"tags":   &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
		},
	})

	addBookInputType := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:        "AddBookInput",
		Description: "The data needed to add a book to the catalogue.",
		Fields: graphql.InputObjectConfigFieldMap{
			"title": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String)},
			"pages": &graphql.InputObjectFieldConfig{Type: graphql.Int},
			"format": &graphql.InputObjectFieldConfig{
				Type:         formatType,
				DefaultValue: Paperback,
			},
			"tags": &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
		},
	})

	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"books": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(bookType))),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return books, nil
				},
			},
		},
	})

	mutationType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Mutation",
		Fields: graphql.Fields{
			"addBook": &graphql.Field{
				Type: graphql.NewNonNull(bookType),
				Args: graphql.FieldConfigArgument{
					"input": &graphql.ArgumentConfig{Type: graphql.NewNonNull(addBookInputType)},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					args, err := graphql.ArgsAs[AddBookArgs](p)
					if err != nil {
						return nil, err
					}
					in := args.Input
					book := &Book{
						ID:     fmt.Sprint(len(books) + 1),
						Title:  in.Title,
						Pages:  in.Pages,
						Format: in.Format,
						Tags:   in.Tags,
					}
					books = append(books, book)
					return book, nil
				},
			},
		},
	})

	return graphql.NewSchema(graphql.SchemaConfig{
		Query:    queryType,
		Mutation: mutationType,
	})
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}

	// The input as a literal in the document.
	literal := `mutation {
  addBook(input: {title: "A Wizard of Earthsea", pages: 183, format: HARDCOVER}) {
    id title format
  }
}`
	// The input as a variable, as an HTTP client sends it.
	withVariable := `mutation ($input: AddBookInput!) {
  addBook(input: $input) { id title format tags }
}`
	variables := map[string]interface{}{
		"input": map[string]interface{}{
			"title": "The Dispossessed",
			"tags":  []interface{}{"science fiction", "utopia"},
		},
	}

	for _, r := range []*graphql.Result{
		graphql.Do(graphql.Params{Schema: schema, RequestString: literal}),
		graphql.Do(graphql.Params{Schema: schema, RequestString: withVariable, VariableValues: variables}),
	} {
		out, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(out))
	}
}
```

{{% /details %}}

The first mutation passes the input as a literal; the second as a variable,
without `format`, so the default `PAPERBACK` applies. Running the program
prints:

```json
{
  "data": {
    "addBook": {
      "format": "HARDCOVER",
      "id": "1",
      "title": "A Wizard of Earthsea"
    }
  }
}
{
  "data": {
    "addBook": {
      "format": "PAPERBACK",
      "id": "2",
      "tags": [
        "science fiction",
        "utopia"
      ],
      "title": "The Dispossessed"
    }
  }
}
```

When a list argument or variable has invalid items, validation errors report
their zero-based positions. For example, `In element #0` points to the first
item, not the first error.
