---
title: Objects and fields
description: "Define GraphQL object types in Go with graphql.NewObject: fields, resolvers, arguments, lists, non-null types and types that refer to each other."
weight: 1
---

An object type is a named set of fields, and most of a schema is made of them.
Each field has a type, optional arguments, and a resolver that produces its
value. This page builds a small catalogue of books and authors that uses each
of these pieces; the [complete program](#complete-program) is at the end.

## Defining an object

`graphql.NewObject` creates an object type from an `ObjectConfig`:

```go
bookType := graphql.NewObject(graphql.ObjectConfig{
	Name:        "Book",
	Description: "A book in the catalogue.",
	Fields: graphql.Fields{
		"id":    &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
		"title": &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"tags":  &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
	},
})
```

The name must match `[_a-zA-Z][_a-zA-Z0-9]*` and be unique in the schema. The
description is shown by introspection, and so by tools such as GraphiQL.

A `graphql.Field` has these options:

| Option              | Purpose |
|---------------------|---------|
| `Type`              | The type of the value: a scalar, object, interface, union or enum, possibly wrapped in a list or non-null. |
| `Args`              | The arguments the field accepts. See [Arguments](#arguments). |
| `Resolve`           | The function that returns the value. Optional. |
| `Description`       | Documentation shown by introspection. |
| `DeprecationReason` | Marks the field as deprecated, with the reason shown by introspection. The field keeps working. |

## Resolving a field

A resolver receives a `graphql.ResolveParams` and returns the value of the field
and an error:

```go
"author": &graphql.Field{
	Type: graphql.NewNonNull(authorType),
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		book := p.Source.(*Book)
		return authors[book.AuthorID], nil
	},
},
```

`p.Source` is the value returned for the parent object; here, the `*Book` that
the `book` or `books` field returned. On the root type it is the non-nil `Root`
(`v0.19.0`) or the `RootObject` given to `graphql.Do`, or a nil
`map[string]interface{}` when neither is given.

A field without `Resolve` uses the default resolver, which reads the field from
the source: a map key with the field's name, or the first struct field whose name
matches it ignoring case, or whose `json` tag or `gql` name matches it exactly. In
the example, `id`, `title` and `tags` come from the `Book` struct this way.

A resolver that returns an error, or panics, produces a field error: the field
is `null`, the error is listed in the response's `errors` with its path, and the
other fields resolve normally.

## Arguments

`Args` declares the arguments of a field, and the resolver reads them from
`p.Args`:

```go
"books": &graphql.Field{
	Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(bookType))),
	Args: graphql.FieldConfigArgument{
		"limit": &graphql.ArgumentConfig{
			Type:         graphql.Int,
			DefaultValue: 10,
			Description:  "Maximum number of books to return.",
		},
	},
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		limit := p.Args["limit"].(int)
		if limit < 0 {
			return nil, fmt.Errorf("limit must not be negative, got %d", limit)
		}
		if limit < len(books) {
			return books[:limit], nil
		}
		return books, nil
	},
},
```

Arguments are validated and coerced before the resolver runs, so a resolver can
rely on their types. A query that omits a non-null argument, or passes a value
of the wrong type, fails validation and no resolver runs:

```json
{
  "data": null,
  "errors": [
    {
      "message": "Field \"book\" argument \"id\" of type \"ID!\" is required but not provided.",
      "locations": [{ "line": 1, "column": 3 }]
    }
  ]
}
```

The values in `p.Args` have these Go types:

| GraphQL type          | Go type in `p.Args` |
|-----------------------|---------------------|
| `Int`                 | `int` |
| `Float`               | `float64` |
| `String`, `ID`        | `string` (an `ID` given as `7` arrives as `"7"`) |
| `Boolean`             | `bool` |
| Enum                  | the enum value's `Value` |
| List                  | `[]interface{}`; a single value passed to a list argument arrives as a list of one |
| Input object          | `map[string]interface{}` |

A `DefaultValue` is passed to the resolver as it is, without coercion, so give
it the Go type from this table: `DefaultValue: 10` on a `Float` argument arrives
as `int` when the query omits the argument, and `p.Args["rate"].(float64)`
panics. Write `10.0` instead.

Introspection shows the default as GraphQL syntax for the argument's type, as
`graphql-js` does: an enum's `Value` as the enum value's name, a list as a list,
a `map[string]interface{}` as an input object, and a custom scalar through its
`Serialize` (`v0.15.0`; before, only `int`, `float64`, `bool` and `string`
defaults were shown correctly). An `ID` default is shown as given: `7` for an
`int`, `"7"` for a `string`.

`NewSchema` reports the default values that are not valid for their types, those
of input fields and directive arguments included (`v0.21.0`). The error lists all
of them, with the path to the value inside a list or an input object:

```text
Query.books(limit:) has invalid default value: "ten" is not a value of Int.
Query.books(where:) has invalid default value at .tags[1]: null is not a value of the non-null type String!.
```

A default for a custom scalar or `DateTime` is not checked, except that it cannot
be null where the type is non-null.
`SchemaConfig.AllowInvalidDefaultValues` builds the schema with the invalid ones.

An argument that the query omits and that has no `DefaultValue` is absent from
`p.Args`; read it with the two-value form, `v, ok := p.Args["limit"]`.

A non-null argument is required only when it has no `DefaultValue`, as in the
specification (`v0.16.0`). With `"limit": &graphql.ArgumentConfig{Type:
graphql.NewNonNull(graphql.Int), DefaultValue: 10}`, `books` is valid and the
resolver gets `10`, a nullable variable such as `$l: Int` may be passed to
`limit`, and the default of `limit` applies when the variable is not sent and
declares no default of its own. `books(limit: null)` is still a validation
error; a variable sent as `null` gets a default by default, and is a field
error in spec mode. Validation treats directive arguments the same way.

An argument with a `DeprecationReason` is deprecated (`v0.19.0`), as
`@deprecated` marks it in SDL. It keeps working; introspection leaves it out
of `args` unless the client asks with `args(includeDeprecated: true)`, and
then reports `isDeprecated` and `deprecationReason`. Only an optional argument
can be deprecated, since a client cannot stop sending a required one:
`NewSchema` rejects a non-null argument without a `DefaultValue` that has a
`DeprecationReason`, as `graphql-js` does:

```text
Required argument Query.books(limit:) cannot be deprecated.
```

### Null and omitted arguments

The specification treats `books`, `books(limit: null)` and `books(limit: 5)` as
three different requests: omitted, where the default applies; an explicit
`null`, which the resolver receives as `null`; and a value. By default, as in
the original library, an explicit `null` is treated like an omitted argument:
`p.Args["limit"]` is `10` in the first two requests. Inside an input object,
the default is not consistent: a field written as `null` in the query is
dropped even when it has a default, while a field sent as `null` in a variable
gets its default.

`p.ArgumentState` tells the three cases apart in every mode (`v0.12.0`). It
takes the argument name, followed by input field names and list indexes for a
value inside it:

```go
switch p.ArgumentState("limit") {
case graphql.ArgumentOmitted: // not in the query, or a variable that was not sent
case graphql.ArgumentNull:    // limit: null, or a variable sent as null
case graphql.ArgumentSet:     // any other value
}
```

This is what an update needs to tell "clear the description", `{description:
null}`, from "leave it as it is", no `description`:
`p.ArgumentState("input", "description")`.

The indexes are those of `p.Args`: a single value given for a list argument,
such as `tags: "x"`, is at index 0 (since `v0.14.0`; before, it read as
omitted).

A struct decoded with `graphql.ArgsAs` (`v0.14.0`) carries the same answer
in fields of type `graphql.Optional[T]`, which hold the state next to the value:

```go
type UpdateBookArgs struct {
	ID    string `gql:"name:id"`
	Input struct {
		Title       graphql.Optional[string] `gql:"name:title"`
		Description graphql.Optional[string] `gql:"name:description"`
	} `gql:"name:input"`
}

args, err := graphql.ArgsAs[UpdateBookArgs](p)
if err != nil {
	return nil, err
}
if title, ok := args.Input.Title.Get(); ok {
	book.Title = title
}
if args.Input.Description.State() == graphql.ArgumentNull {
	book.Description = ""
}
```

`Get` returns the value and whether the request gave one, `State` returns the
`ArgumentState`, and `Value` returns what `p.Args` holds, which is the
`DefaultValue` when the request gave none.

To test code that consumes the decoded input, construct all three states
directly (`v0.14.0`). The zero value represents an omitted field. An empty
string still counts as a supplied value.

```go
var patch UpdateBookArgs
fmt.Println(patch.Input.Title.State() == graphql.ArgumentOmitted)
patch.Input.Title = graphql.OptionalNull[string]()
fmt.Println(patch.Input.Title.State() == graphql.ArgumentNull)
patch.Input.Title = graphql.OptionalOf("")
value, set := patch.Input.Title.Get()
fmt.Println(value == "", set)
```

The first two lines print `true` and the last prints `true true`.

Inside the value of a custom scalar, the state does not come from the request,
which gives the scalar as one value: it comes from what the scalar's
`ParseValue` or `ParseLiteral` returned. A key with a value is set, a key with
`nil` is null and a missing key is omitted, whether the client wrote that key
or the scalar added it. See
[Typed arguments and sources]({{< relref "../resolvers/resolve-functions#typed-arguments-and-sources" >}}).

The `Coercion` option of the schema (`v0.12.0`) makes `p.Args` itself follow
the specification:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query: queryType,
	Coercion: graphql.CoercionConfig{
		Mode: graphql.CoercionReport,
		OnDifference: func(ctx context.Context, d graphql.CoercionDifference) {
			log.Printf("%s %s.%s %v at %v", d.Kind, d.ParentType, d.FieldName, d.Argument, d.Path)
		},
	},
})
```

- `CoercionSpec` keeps an explicit `null` in `p.Args`, as the specification and
  `graphql-js` do: `p.Args["limit"]` is `nil` for `books(limit: null)`, even
  though `limit` has a `DefaultValue`, and an input object keeps a field sent
  as `null` as a key with a `nil` value. A `DefaultValue` applies only when the
  value is omitted. A variable of a built-in scalar takes only its JSON type
  (`v0.21.0`), as [the table below](#variables-in-spec-mode) shows.
- `CoercionReport` keeps the `CoercionLegacy` result in `p.Args` and calls `OnDifference` wherever
  spec mode would behave differently, with a `Kind`:
  - `CoercionNullDropped` (`null dropped`): the key is absent by default;
  - `CoercionNullDefaulted` (`null defaulted`): the default replaces the `null`, in `LegacyValue`;
  - `CoercionDefaultApplied` (`default applied`): an input field whose variable is not sent gets its
    default in spec mode, in `SpecValue`, and is absent by default;
  - `CoercionNullRejected` (`null rejected`): a variable with a default, such as `$v: String = "a"`,
    is sent as `null` for a non-null argument or field. By default the
    default is used; spec mode returns a field error, such as `Argument "id"
    of non-null type "ID!" must not be null.`, and the resolver does not run.
    When a `@skip` or `@include` directive uses the variable, spec mode rejects
    the request (`v0.21.0`);
  - `CoercionValueRejected` (`value rejected`, `v0.21.0`): a value in a variable
    is of another JSON type, which the default converts, and spec mode rejects
    the request.

  For the last two cases that reject the request, the difference is in the
  request and not in a field: `Variable` has the name of the variable,
  `Argument` is the path inside its value, and `Path`, `ParentType` and
  `FieldName` are empty. At most 50 values of one variable are told.

Spec mode changes `p.Args` for every resolver of the schema, and a resolver
written for the default can fail: in spec mode, `books(limit: null)` makes
`p.Args["limit"].(int)` panic, which the executor reports as a field error.
Any single-value type assertion on `p.Args`, such as `p.Args["x"].(T)`, fails
this way when the client sends `null`, also for an argument with a
`DefaultValue`.

If your resolvers use that pattern widely, stay in the default mode and call
`p.ArgumentState` in the resolvers that need to tell `null` from omitted. To
switch to spec mode instead, run report mode first, fix the resolvers it points
to, and only then switch. Report mode can log a lot: every explicit `null`
sent where there is a `DefaultValue` is reported, as `null defaulted`, or as
`null dropped` for an input object field written as `null` in the query. In a
schema that gives most arguments a default, that can be nearly every request,
so filter by `Kind` or field, or sample, in `OnDifference`. A resolver that works in both modes reads the value
with the two-value form:

```go
limit, ok := p.Args["limit"].(int)
if !ok {
	limit = len(books) // limit: null returns every book
}
```

### Variables in spec mode

The default mode converts a variable of a built-in scalar from other JSON
types. `CoercionSpec` rejects them with a request error, wherever they are in
the value of the variable (`v0.21.0`):

| Type | `CoercionSpec` takes | It rejects, and the default converts |
|------|----------------------|--------------------------------------|
| `Int` | whole numbers, `3.0` included | `3.5` to `3`, `"3"` to `3`, `true` to `1` |
| `Float` | numbers | `"3.5"` to `3.5`, `true` to `1` |
| `String` | strings | `3` to `"3"`, `true` to `"true"`, objects and lists to their text in Go |
| `Boolean` | booleans | `1` and `"x"` to `true` |
| `ID` | strings and whole numbers | `3.5` to `"3.5"`, `true` to `"true"`, objects and lists to their text in Go |

```text
Variable "$pages" got invalid value 3.5.
Expected type "Int", found "3.5".
```

Variables that Go code gives may have an equivalent Go type, such as an `int64`
or a `json.Number` for an `Int`, or a type defined as a string for a `String`.
Custom scalars and `DateTime` decide in their own `ParseValue`. A `DefaultValue`
in the schema is not coerced in any mode: give it the Go value that the resolver
expects.

## Lists and non-null

Every type is nullable unless it is wrapped in `graphql.NewNonNull`, and
`graphql.NewList` makes a list of another type. The wrappers combine:

```go
graphql.String                                                          // String
graphql.NewNonNull(graphql.String)                                      // String!
graphql.NewList(graphql.String)                                         // [String]
graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(graphql.String))) // [String!]!
```

| GraphQL      | Meaning |
|--------------|---------|
| `String`     | A string or `null`. |
| `String!`    | Never `null`. |
| `[String]`   | `null`, or a list whose items may be `null`. |
| `[String!]!` | Always a list, and no item is `null`. |

A list field accepts any Go slice or array. A `nil` slice is returned as an
empty list; return `nil` itself for `null`.

Non-null is a promise that the executor enforces. When a non-null field resolves
to `null`, the field is reported as an error and the `null` moves up to the
nearest parent that can be `null`. If the catalogue had a book whose author is
missing, `Book.author`, an `Author!`, would resolve to `null` and the whole `book`
would become `null`:

```json
{
  "data": { "book": null },
  "errors": [
    {
      "message": "Cannot return null for non-nullable field Book.author.",
      "locations": [{ "line": 1, "column": 25 }],
      "path": ["book", "author"]
    }
  ]
}
```

Make a field non-null when the value can always be produced, such as an ID, and
leave it nullable when a failure to produce it should not hide its siblings.

## Types that refer to each other

`Author.books` returns books and `Book.author` returns an author, so each type
refers to the other. Go evaluates the arguments of `NewObject` immediately, which
gives two ways to build such types.

**`FieldsThunk`**: pass the fields as a function, which the library calls once
both types exist:

```go
var bookType *graphql.Object

authorType := graphql.NewObject(graphql.ObjectConfig{
	Name: "Author",
	Fields: graphql.FieldsThunk(func() graphql.Fields {
		return graphql.Fields{
			"name":  &graphql.Field{Type: graphql.String},
			"books": &graphql.Field{Type: graphql.NewList(bookType)},
		}
	}),
})

bookType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Book",
	Fields: graphql.Fields{
		"title":  &graphql.Field{Type: graphql.String},
		"author": &graphql.Field{Type: authorType},
	},
})
```

Build the types inside a function, as above. With package-level variables the Go
compiler rejects the thunk with `initialization cycle for authorType`, because
the function refers to `bookType`, whose initializer refers to `authorType`.

**`AddFieldConfig`**: with package-level variables, define one side without the
field that closes the cycle, and add it in `init`:

```go
var authorType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Author",
	Fields: graphql.Fields{
		"name": &graphql.Field{Type: graphql.String},
	},
})

var bookType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Book",
	Fields: graphql.Fields{
		"title":  &graphql.Field{Type: graphql.String},
		"author": &graphql.Field{Type: authorType},
	},
})

func init() {
	authorType.AddFieldConfig("books", &graphql.Field{
		Type: graphql.NewList(bookType),
	})
}
```

`AddFieldConfig` works when `Fields` is a `graphql.Fields` map, and must run
before `graphql.NewSchema`. On an object whose `Fields` is a `FieldsThunk`,
`AddFieldConfig` does nothing unless `ObjectConfig.AllowThunkFieldAdditions` is
set (`v0.20.0`). With it, the thunk still runs when the fields are first read,
and not again for later additions, which are applied to a copy of the map it
returns. The thunk runs inside `graphql.NewSchema`, so it must not call
`AddFieldConfig` on its own type.

`AddFieldConfig` leaves out a field whose type is not valid in its position,
such as an input object as the type of a field or an object as the type of an
argument, and records the error that `graphql.NewSchema` reports for it, which
`Error` returns.

## The schema

Objects become reachable through the root types of a schema: `Query` is
required, and `Mutation` and `Subscription` are optional.

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query: queryType,
})
```

`NewSchema` checks every type reachable from the roots and returns the first
problem as an error, for example:

```text
Names must match /^[_a-zA-Z][_a-zA-Z0-9]*$/ but "Bad-Name" does not.
Empty fields must be an object with field names as keys or a function which return such an object.
```

Do not use the schema returned with an error: it is incomplete, even if it
answers some requests.

Build the schema once, at startup, and reuse it for every request.

`SchemaConfig.Description` describes the schema itself (`v0.18.0`).
Introspection reports it in `__schema { description }`, which is `null` for a
schema without one, and `Schema.Description` returns it.

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:       queryType,
	Description: "The catalogue API.",
})
```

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

type Author struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Book struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Tags     []string `json:"tags"`
	AuthorID string   `json:"-"`
}

var authors = map[string]*Author{
	"1": {ID: "1", Name: "Ursula K. Le Guin"},
}

var books = []*Book{
	{ID: "1", Title: "A Wizard of Earthsea", Tags: []string{"fantasy"}, AuthorID: "1"},
	{ID: "2", Title: "The Dispossessed", Tags: []string{"science fiction"}, AuthorID: "1"},
}

func newSchema() (graphql.Schema, error) {
	// Declared first so that the Author fields can refer to it.
	var bookType *graphql.Object

	authorType := graphql.NewObject(graphql.ObjectConfig{
		Name:        "Author",
		Description: "A person who wrote at least one book.",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id":   &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
				"name": &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
				"books": &graphql.Field{
					Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(bookType))),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						author := p.Source.(*Author)
						var written []*Book
						for _, b := range books {
							if b.AuthorID == author.ID {
								written = append(written, b)
							}
						}
						return written, nil
					},
				},
			}
		}),
	})

	bookType = graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id":    &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
			"title": &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
			"tags":  &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
			"author": &graphql.Field{
				Type: graphql.NewNonNull(authorType),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return authors[p.Source.(*Book).AuthorID], nil
				},
			},
		},
	})

	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"book": &graphql.Field{
				Type:        bookType,
				Description: "Looks up a book by its ID.",
				Args: graphql.FieldConfigArgument{
					"id": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					id := p.Args["id"].(string)
					for _, b := range books {
						if b.ID == id {
							return b, nil
						}
					}
					return nil, nil
				},
			},
			"books": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(bookType))),
				Args: graphql.FieldConfigArgument{
					"limit": &graphql.ArgumentConfig{
						Type:         graphql.Int,
						DefaultValue: 10,
						Description:  "Maximum number of books to return.",
					},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					limit := p.Args["limit"].(int)
					if limit < 0 {
						return nil, fmt.Errorf("limit must not be negative, got %d", limit)
					}
					if limit < len(books) {
						return books[:limit], nil
					}
					return books, nil
				},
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
  book(id: "1") {
    title
    author {
      name
      books { title }
    }
  }
}`
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}
```

{{% /details %}}

Running it prints:

```json
{
  "data": {
    "book": {
      "author": {
        "books": [
          {
            "title": "A Wizard of Earthsea"
          },
          {
            "title": "The Dispossessed"
          }
        ],
        "name": "Ursula K. Le Guin"
      },
      "title": "A Wizard of Earthsea"
    }
  }
}
```

The keys come out in alphabetical order because `result.Data` is a map and
`encoding/json` sorts map keys.
