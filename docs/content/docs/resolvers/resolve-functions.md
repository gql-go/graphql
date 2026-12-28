---
title: Resolve functions
description: "Write GraphQL resolve functions in Go: what a resolver receives about the field and what it returns."
weight: 1
---

A resolve function has the type `graphql.FieldResolveFn`:

```go
type FieldResolveFn func(p graphql.ResolveParams) (interface{}, error)
```

It receives everything about the field being resolved in `p`, and returns the
field's value and an error. This page adds resolvers to a small catalogue; the
[complete program](#complete-program) is at the end.

## ResolveParams

| Field     | Content |
|-----------|---------|
| `Source`  | The value returned for the parent object. On a root field, the non-nil `Root` (`v0.19.0`) or the `RootObject` given to `graphql.Do`, or a nil `map[string]interface{}` when neither is given. |
| `Args`    | The field's arguments, coerced to Go values. See [Arguments]({{< relref "../schema/objects-and-fields#arguments" >}}). |
| `Info`    | A `graphql.ResolveInfo` describing where the field is in the request. |
| `Context` | The `context.Context` given to `graphql.Do`, for cancellation and request-scoped values. |

`p.ArgumentState(name, ...)` tells whether the request gave an argument, gave it
as `null` or left it out; see
[Null and omitted arguments]({{< relref "../schema/objects-and-fields#null-and-omitted-arguments" >}}).

A field without `Resolve` uses the default resolver, which reads the value from
`Source`; its lookup rules are in
[Resolving a field]({{< relref "../schema/objects-and-fields#resolving-a-field" >}}).
In the example, `id` and `title` of `Book` come from the struct that way.

A resolver usually starts by asserting the parent's Go type:

```go
func resolveAuthor(p graphql.ResolveParams) (interface{}, error) {
	return authorNames[p.Source.(*Book).AuthorID], nil
}
```

## Typed arguments and sources

`graphql.ArgsAs` and `graphql.SourceAs` (`v0.14.0`) replace the type
assertions on `p.Args` and `p.Source` with a struct and an error:

```go
type BookArgs struct {
	ID string `gql:"name:id"`
}

func resolveBook(p graphql.ResolveParams) (interface{}, error) {
	args, err := graphql.ArgsAs[BookArgs](p)
	if err != nil {
		return nil, err
	}
	book, ok := books[args.ID]
	if !ok {
		return nil, fmt.Errorf("no book with ID %s", args.ID)
	}
	return book, nil
}

func resolveAuthor(p graphql.ResolveParams) (interface{}, error) {
	book, err := graphql.SourceAs[*Book](p)
	if err != nil {
		return nil, err
	}
	return authorNames[book.AuthorID], nil
}
```

`ArgsAs` fills a struct from `p.Args`:

- Each call receives a struct of its own, but the calls of one request that
  decode the same list or input object share the contents of its slices, maps
  and nested pointers. Copy them before changing them, as with the contents of
  `p.Args`.
- A field takes the argument named by the `name:` option of its `gql` tag
  (`v0.15.0`), else by its deprecated `graphql` tag, else by its `json` tag, else the one
  that matches its name without regard to case, which are the names the
  default resolver reads, so one struct can serve as input and as output.
  `gql:"-"` and the `gql` option `noinput` skip the field. `json:"-"` skips
  it too, unless its `graphql` tag gives it a name, or its `gql` tag does
  (`v0.16.0`), and so does `graphql:"-"`, unless its `gql` tag gives it a
  name (`v0.16.0`); the `gql` option `nooutput` keeps a field tagged with
  either, as for
  [derived input objects]({{< relref "../go-type-mapping/inputs-from-structs#one-struct-two-roles" >}}).
  A `gql` tag in another format is ignored, unless the schema sets
  [strict tags]({{< relref "default-resolver#strict-tags" >}}) (`v0.16.0`),
  where it is an error. The fields of embedded structs
  count as fields of the struct, selected as for derived input objects
  (`v0.15.0`): a field hides those with its Go name deeper down, even when
  its tags leave it out, and two with one Go name at the same depth hide each
  other. Two fields for one argument, such as `A` tagged `gql:"name:x"` and `B`
  tagged `json:"x"`, or a field without a tag whose name matches more than one
  argument, such as `id` and `ID`, are an error; give them distinct names.
- Unlike `ArgsAs`, the default resolver takes the first struct field, in
  declaration order,
  that matches by its Go name or its tags, so the two can differ when the Go
  name of one field is the tag name of another: with `Secret string`
  declared before `` Token string `gql:"name:secret"` ``, `ArgsAs` fills
  `Token` from the argument `secret`, while the default resolver reads
  `Secret` for the field `secret`. Give such fields distinct names, or the
  output field its own `Resolve`.
- An input object decodes into a nested struct, and a list into a slice.
- A value is converted to the field's type when it fits: an `Int` argument
  fills an `int64` or a `uint8`, a `String` or an enum value fills a named
  string type. A number that overflows, or a value of another kind, is an
  error that names the value, such as `graphql: cannot decode argument
  "input.items[1].quantity": string does not fit int`.
- A value that fits neither way is decoded through a method of the field's
  type (`v0.15.0`): `Scan` of a `sql.Scanner`, as for `sql.NullString` or a
  soft-delete timestamp, and then, for a string, `UnmarshalText` of an
  `encoding.TextUnmarshaler`, as for a UUID or a `time.Time`. `Scan` receives
  a database value, converted as `database/sql` converts query arguments: an
  enum value of a named string type as a `string`, an `int` as an `int64`, a
  `driver.Valuer` through `Value`. When `Scan` rejects that value, it gets
  the value as the scalar parsed it, such as the enum's Go value, and a value
  that cannot be converted is passed as it is. An error or a
  panic of the method is a decode error that names the argument, such as
  `graphql: cannot decode argument "count": string into sql.NullInt64: ...`.
  `json.Unmarshaler` is not used. For a custom scalar, the value is what its
  `ParseValue` returns for a variable and its `ParseLiteral` returns for a
  literal, so both must fit the field by one of these rules.
- An argument without a field is ignored. An argument that `p.Args` does not
  hold, or holds as `nil`, leaves its field at the zero value: an omitted
  argument with a `DefaultValue` fills the field with the default. Use a
  pointer when `nil` should mean "no value", or `graphql.Optional[T]` to tell
  `null` from omitted, as in
  [Null and omitted arguments]({{< relref "../schema/objects-and-fields#null-and-omitted-arguments" >}}).
  For a partial update, `graphql.ArgsAsGiven` (`v0.15.0`) also returns the
  fields the arguments gave, as described in
  [Fields a patch gave]({{< relref "../go-type-mapping/inputs-from-structs#fields-a-patch-gave" >}}).

`SourceAs` returns `p.Source` as the type asked for, and an error instead of a
panic when it is something else, `nil` or a nil pointer. It accepts a `*Book`
where a `Book` is asked for, and the other way around.

Both work on a `ResolveParams` built by hand, so resolvers that use them are
tested like any other; see [Testing resolvers](#testing-resolvers).

## Typed fields

`graphql.TypedField` (`v0.14.0`) builds a field whose resolver receives the
source and the arguments already typed, and returns a Go type instead of
`interface{}`:

```go
"book": graphql.TypedField(graphql.TypedFieldConfig[any, BookArgs, *Book]{
	Type: bookType,
	Args: graphql.FieldConfigArgument{
		"id": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
	},
	Resolve: func(p graphql.TypedParams[any, BookArgs]) (*Book, error) {
		book, ok := books[p.Args.ID]
		if !ok {
			return nil, fmt.Errorf("no book with ID %s", p.Args.ID)
		}
		return book, nil
	},
}),

"author": graphql.TypedField(graphql.TypedFieldConfig[*Book, graphql.NoArgs, string]{
	Type: graphql.String,
	Resolve: func(p graphql.TypedParams[*Book, graphql.NoArgs]) (string, error) {
		return authorNames[p.Source.AuthorID], nil
	},
}),
```

The three type parameters are the Go type of the source, the struct for the
arguments and the type the resolver returns. `any` accepts every source, as on
a root field, and `graphql.NoArgs` is for a field without arguments.
`TypedField` returns an ordinary `*graphql.Field`, so typed and untyped fields
live in the same `graphql.Fields`, and a codebase can move one field at a time.

`TypedParams` has `Source` and `Args` with those types, `Context` and `Info` as
in `ResolveParams`, and the original `ResolveParams` in `Params`, for
`p.Params.ArgumentState` or a helper that takes one. The source is read as by
`SourceAs` and the arguments as by `ArgsAs`: a source of another type is a
field error, not a panic. When the resolver returns an error, the field is
`null`, whatever value it returns with it.

The arguments struct is checked against `Args` when the schema is built.
`graphql.NewSchema` returns an error when a field of the struct has no
argument, which catches a misspelled tag, or has a type that can never hold
the argument's value, in nested input objects and lists too:

```text
Query.book: field ID of main.BookArgs has type int, which cannot hold argument "id" of type ID!
```

An argument without a field in the struct is fine, and the value of a custom
scalar is not checked, since the schema does not know its Go type. Neither is
a field whose type has a `Scan` or `UnmarshalText` method, for a scalar or
enum argument, since what the method accepts is only known when it runs. The type
the resolver returns is checked by the compiler against the function only, not
against the field's `Type`.

To register the query and mutation fields of a model together, with typed
handlers or resolvers shared by several models, see
[Queries and mutations from Go types]({{< relref "../go-type-mapping/queries-and-mutations" >}}).

## ResolveInfo

`p.Info` describes the field within the request:

| Field            | Use |
|------------------|-----|
| `FieldName`      | The name of the field in the schema, also when the query gives it an alias. |
| `Path`           | Where the value goes in the response. `Path.AsArray()` returns it as a slice of response keys (aliases included) and list indexes, such as `[books 0 title]`. |
| `ParentType`     | The object type the field belongs to. |
| `ReturnType`     | The field's type, with its list and non-null wrappers. |
| `FieldASTs`      | The selections of the field in the query, for reading directives; see [Directives]({{< relref "../schema/directives" >}}). For the fields selected below it, use [`p.Selections`]({{< relref "selections" >}}). |
| `Fragments`      | The fragment definitions of the document, by name. |
| `Operation`      | The operation being executed, an `*ast.OperationDefinition`. |
| `VariableValues` | The request's variables, after coercion. |
| `RootValue`      | The root value of the request. |
| `Schema`         | The schema. |

These make it possible to write code that works for any field, such as logging,
metrics or authorization, by wrapping resolvers:

```go
func logged(next graphql.FieldResolveFn) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		value, err := next(p)
		fmt.Printf("%v (%s.%s): err=%v\n", p.Info.Path.AsArray(), p.Info.ParentType, p.Info.FieldName, err)
		return value, err
	}
}
```

Wrap each field's resolver with it: `Resolve: logged(resolveBook)`. A built-in
way to run a chain of functions around every resolver is on the roadmap
([#12](https://github.com/gql-go/graphql/issues/12)).

## Return values

The value a resolver returns is completed according to the field's type: a
scalar or enum value is serialized, an object value becomes the `Source` of its
fields' resolvers, and a list is completed item by item. A `nil` value is
`null`.

A nil map is not `nil`: it is completed as any other value. For an object
field, it becomes the `Source` of the object's fields, so a field with its own
resolver still returns a value and a non-null field without one reports an
error; for an interface or union field, it goes to `ResolveType`. Set `CompletionConfig.NilMapAsNull` (`v0.20.0`) to complete it
as `null`, as a nil pointer is:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:      queryType,
	Completion: graphql.CompletionConfig{NilMapAsNull: true},
})
```

A non-nil error becomes a field error. The error's message is listed in the
response's `errors`, with the field's location and path:

```go
func resolveBook(p graphql.ResolveParams) (interface{}, error) {
	id := p.Args["id"].(string)
	book, ok := books[id]
	if !ok {
		return nil, fmt.Errorf("no book with ID %s", id)
	}
	return book, nil
}
```

The field is `null`. If the field is nullable, the other fields resolve
normally; if it is non-null, the `null` propagates to the parent, as described
below.

Return either a value or an error. When a resolver returns both, the value
stays in the response next to the error, a behaviour inherited from
`graphql-go/graphql` that the specification does not have
([#125](https://github.com/gql-go/graphql/issues/125)).

A resolver that panics produces a field error too, so a bug in one resolver does
not take down the request:

| Panic value   | Error message |
|---------------|---------------|
| an `error`    | its `Error()` |
| a `string`    | the string |
| anything else | `An unknown error occurred.` |

A runtime error, such as an assignment to a nil map, is an `error` value, so its
message reaches the client, unless an
[error presenter]({{< relref "../execution/errors#presenting-errors" >}})
(`v0.16.0`) masks it. Options to report panics to your code and to keep
their details out of responses are on the roadmap
([#67](https://github.com/gql-go/graphql/issues/67),
[#73](https://github.com/gql-go/graphql/issues/73)).

When a non-null field fails, the errors raised before it are kept, and the
fields of the same parent that come after it are not resolved, as the
specification allows. With
[concurrent resolvers]({{< relref "concurrent-resolvers" >}}), they may have
started already; those whose results were not collected yet are not waited for,
so their errors are not reported.

## Returning null for absent objects

A struct value is always an object, so a model that holds an optional
relationship as a struct value, such as an `Address` with an empty `ID` for a
customer without one, returns an object where the application means none.
`graphql.NullIf` (`v0.20.0`) wraps a resolver and returns `null` when a
predicate of the application says the result is absent:

```go
type Address struct {
	ID   string
	City string
}

type Customer struct {
	ShippingAddress Address `json:"shippingAddress"`
}

customerFields["shippingAddress"] = &graphql.Field{
	Type: addressType,
	Resolve: graphql.NullIf(graphql.DefaultResolveFn, func(address Address) bool {
		return address.ID == ""
	}),
}
```

An address with an empty `ID` becomes `shippingAddress: null`, and the
resolvers of its fields do not run; one with an `ID` and an empty `City` stays
an object. The predicate is the only rule: other zero-valued fields remain
data. It wraps any resolver the same way, such as one that marks a lookup that
found nothing:

```go
productFields["supplier"] = &graphql.Field{
	Type: supplierType,
	Resolve: graphql.NullIf(catalog.ResolveSupplier, func(supplier *Supplier) bool {
		return !supplier.Found
	}),
}
```

The predicate runs only on a result that holds its type: of that exact type
for a concrete type, or implementing it for an interface type. A result of
another type is returned as it is: `NullIf[Address]` never runs for a
resolver that returns an `*Address`, so give the predicate the type the
resolver returns. That lets an interface or union field return different
types on purpose. An
error, a `nil` result and a nil pointer skip the predicate too, and so do a
function the resolver returns for the executor to call later and the result of
a [batch resolver]({{< relref "batch-resolvers" >}}); normalize those where
their final value is produced. On a non-null field, a `null` from the
predicate is an error that propagates to the parent, as for any resolver.

`NullIf` applies to the fields that use it. With a default resolver configured
for the schema, wrap the `next` resolver that
[field middleware]({{< relref "field-middleware" >}}) receives instead of
`DefaultResolveFn`. When the model can change, a pointer field, `nil` for an
absent relationship, or a resolver that returns `nil` gives `null` without a
predicate.

## Testing resolvers

Resolve functions are plain Go functions, and `ResolveParams` and `ResolveInfo`
are plain structs, so a test can call a resolver directly with only the fields
it uses:

```go
func TestResolveBook(t *testing.T) {
	got, err := resolveBook(graphql.ResolveParams{
		Args: map[string]interface{}{"id": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if title := got.(*Book).Title; title != "A Wizard of Earthsea" {
		t.Errorf("got %q", title)
	}
}
```

Outside execution, `p.ArgumentState` answers from `Args`: a key holding `nil`
is `ArgumentNull`, a missing key is `ArgumentOmitted`.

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

type Book struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	AuthorID string `json:"-"`
}

var books = map[string]*Book{
	"1": {ID: "1", Title: "A Wizard of Earthsea", AuthorID: "le-guin"},
}

var authorNames = map[string]string{"le-guin": "Ursula K. Le Guin"}

// resolveBook returns the book with the id argument, or an error.
func resolveBook(p graphql.ResolveParams) (interface{}, error) {
	id := p.Args["id"].(string)
	book, ok := books[id]
	if !ok {
		return nil, fmt.Errorf("no book with ID %s", id)
	}
	return book, nil
}

// resolveAuthor returns the name of the author of the source book.
func resolveAuthor(p graphql.ResolveParams) (interface{}, error) {
	return authorNames[p.Source.(*Book).AuthorID], nil
}

// logged wraps a resolver and prints where in the response it ran.
func logged(next graphql.FieldResolveFn) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		value, err := next(p)
		fmt.Printf("%v (%s.%s): err=%v\n", p.Info.Path.AsArray(), p.Info.ParentType, p.Info.FieldName, err)
		return value, err
	}
}

func newSchema() (graphql.Schema, error) {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id":     &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
			"title":  &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
			"author": &graphql.Field{Type: graphql.String, Resolve: logged(resolveAuthor)},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"book": &graphql.Field{
				Type: bookType,
				Args: graphql.FieldConfigArgument{
					"id": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
				},
				Resolve: logged(resolveBook),
			},
		},
	})
	return graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}
	query := `{
  found: book(id: "1") { title author }
  missing: book(id: "9") { title }
}`
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}
```

{{% /details %}}

{{% details title="main_test.go" closed="true" %}}

```go
package main

import (
	"testing"

	"github.com/gql-go/graphql"
)

func TestResolveBook(t *testing.T) {
	got, err := resolveBook(graphql.ResolveParams{
		Args: map[string]interface{}{"id": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if title := got.(*Book).Title; title != "A Wizard of Earthsea" {
		t.Errorf("got %q", title)
	}

	if _, err := resolveBook(graphql.ResolveParams{
		Args: map[string]interface{}{"id": "9"},
	}); err == nil {
		t.Error("want an error for an unknown ID")
	}
}

func TestResolveAuthor(t *testing.T) {
	got, err := resolveAuthor(graphql.ResolveParams{
		Source: &Book{AuthorID: "le-guin"},
	})
	if err != nil || got != "Ursula K. Le Guin" {
		t.Errorf("got %v, %v", got, err)
	}
}
```

{{% /details %}}

`found` and `missing` are aliases of `book`. Running the program logs each
wrapped resolver, with the alias in the path:

```text
[found] (Query.book): err=<nil>
[found author] (Book.author): err=<nil>
[missing] (Query.book): err=no book with ID 9
```

and prints:

```json
{
  "data": {
    "found": {
      "author": "Ursula K. Le Guin",
      "title": "A Wizard of Earthsea"
    },
    "missing": null
  },
  "errors": [
    {
      "message": "no book with ID 9",
      "locations": [
        {
          "line": 3,
          "column": 3
        }
      ],
      "path": [
        "missing"
      ]
    }
  ]
}
```
