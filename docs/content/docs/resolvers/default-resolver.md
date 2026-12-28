---
title: Default resolver
description: "How the default GraphQL resolver reads field values from Go structs and maps, and the cases where it does not find what you expect."
weight: 2
---

A field without `Resolve` uses `graphql.DefaultResolveFn`, which reads the
field's value from the parent value, `p.Source`. Most fields of a schema built
on Go structs or maps need no resolver at all. This page shows where the
default resolver looks and the cases where it does not find what you expect;
the [complete program](#complete-program) is at the end.

## Where it looks

It tries the source in this order and stops at the first that applies:

1. **A `graphql.FieldResolver`**: if the source has a method
   `Resolve(p graphql.ResolveParams) (interface{}, error)`, that method resolves
   every field of it.
2. **A struct**, or a pointer to one: the first field, in declaration order,
   that matches the GraphQL field (see [Structs](#structs)).
3. **A `map[string]interface{}`**: the value under the field's name.
4. **Any other map with `string` keys**, through reflection, such as
   `map[string]string` or `map[Key]string` with a named string key type.

When nothing matches, the value is `nil`: a nullable field is `null` without an
error, and a non-null field reports `Cannot return null for non-nullable field`
and the `null` propagates to its parent. The name used is
always the field's name in the schema, also when the query gives it an alias.
A default resolver that reports a missing field as an error is on the roadmap
([#9](https://github.com/gql-go/graphql/issues/9)).

## Structs

A struct field matches when its name equals the GraphQL field's name ignoring
case, or when its `json` tag gives exactly that name (the part before the
first comma, so `json:"publisher,omitempty"` gives `publisher`), or the
`name:` option of its `gql` tag does (`v0.15.0`), as in
`gql:"name:publisher"`, or the
[deprecated `graphql` tag]({{< relref "../go-type-mapping/objects-from-structs#the-graphql-tag" >}})
does; a `gql` tag in another format is ignored, unless
[strict tags](#strict-tags) are on:

```go
type Book struct {
	ID        string         `json:"id"` // matched by its json tag
	Title     string         // matched by its name, ignoring case
	PageCount int            `gql:"name:pages"` // matched by its gql name
	Subtitle  *string        `json:"subtitle"`
	Edition   sql.NullString `json:"edition"`
}
```

Struct fields are checked in declaration order, and the first match wins. A
few consequences:

- **A tag adds a name; it does not remove one.** `` Hidden string `json:"-"` ``
  still matches a GraphQL field named `hidden`, by its Go name.
- **Order decides between two matches.** With `` Title string `json:"name"` ``
  declared before `Name string`, the GraphQL field `name` returns `Title`.
- **Methods are not called.** A `Summary()` method does not resolve a `summary`
  field; write a resolver, or implement `FieldResolver`.
- **Fields promoted from an embedded struct are not found** by default. With
  `Base` embedded in `Book` and `ID` declared in `Base`, `id` is `null`; see
  [Embedded structs](#embedded-structs) for the option that finds them.
- **Unexported fields are skipped**, as `encoding/json` does: an exported field
  further down can still match by its tag, and without one the field is `null`
  (`v0.15.0`; before, a matching unexported field was an error).

A source that is a pointer to a struct is dereferenced. A pointer value is
dereferenced when the built-in scalar expects that Go type: `*string` for
`String` and `ID`, `*int` for `Int`, `*float64` for `Float` and `Int`, `*bool`
for `Boolean`. So `Subtitle *string` gives the string, or `null` for a nil
pointer. Other combinations are not converted: in the default lenient mode a
`String` field given an `*int` returns the pointer's address, such as
`"0x154fe0a3e580"`.

A struct value is always an object, even one the application considers
absent, such as an address with an empty key; see
[Returning null for absent objects]({{< relref "resolve-functions#returning-null-for-absent-objects" >}}).

## Embedded structs

Models often embed a common struct, such as one with an ID and timestamps.
The `DefaultResolver` option of the schema (`v0.15.0`) makes the default
resolver find the fields such a struct promotes:

```go
type Base struct {
	ID        string `json:"id"`
	CreatedAt time.Time
}

type Book struct {
	Base
	Title string `json:"title"`
}

schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:           queryType,
	DefaultResolver: graphql.DefaultResolverConfig{EmbeddedFields: true},
})
```

With it, `id` and `createdAt` of a `Book` come from `Base`. The direct fields
of the source are still checked first, as described in [Structs](#structs),
so nothing that resolves without the option changes. When no direct field
matches, the promoted fields are selected as
[`ObjectOf`]({{< relref "../go-type-mapping/objects-from-structs#nested-recursive-and-embedded-structs" >}})
selects them for the source's type, by their Go names as Go selects them; the
same selection serves `InputOf`, `ArgsOf` and `ArgsAs` (`v0.15.0`). Each then
publishes what its role keeps: a field tagged `gql:"nooutput"` is left out
here and stays in inputs. Among the selected fields, a GraphQL field's name is
matched by Go name, `json`, `graphql` or `gql` name, as for direct fields, so
a field declared by hand can also resolve by a `json` name that `ObjectOf`
would not publish:

- The shallowest field wins: a field of `Book.Base` hides one with the same
  Go name in a struct that `Base` embeds.
- Two fields with one Go name at the same depth, such as `ID` in two embedded
  structs, hide each other, and the field is `null`.
- A field left out by its tags, with `json:"-"`, a `gql` option or
  `graphql:"-"`, is not read, but still hides the fields with its Go name deeper down
  and takes part in ambiguity; the same holds for the fields of an embedded
  struct left out with such a tag.
- An embedded struct whose `json` or `graphql` tag, or the `name:` option of
  its `gql` tag, gives a name, such as
  `` Base `json:"base"` ``, is a field with that name, as in `encoding/json`,
  and its fields are not promoted, but still hide those with their Go names;
  one tagged `-` is skipped. A tag with options only, such as
  `json:",omitempty"`, gives no name, and the fields are promoted.
- When two promoted fields have different Go names but both match the
  GraphQL field's name, such as `Title` tagged `json:"label"` and `Label`, the
  field is `null`.
- An embedded pointer that is nil gives `null` for its fields.
- Exported fields of an unexported embedded struct are promoted, as in Go.
  A field with the tag `gql:"-"` is not, nor is one with the tag
  `graphql:"-"`, or `json:"-"` without a name in its `graphql` tag, unless its
  `gql` tag gives it a name or has the `noinput` option, which keeps it in
  object types only.
- A promoted field holds a value like a direct one: a field of type
  `func() (interface{}, error)` is called, as for a [concurrent resolver]({{< relref "concurrent-resolvers" >}}).

The path to each field is cached per Go type and field name. The
option applies to `graphql.DefaultResolveFn` during execution; called outside
execution, on a `ResolveParams` without a schema, it looks at direct fields
only.

## Strict tags

A `gql` tag in another format, such as `gql:"pages"`, where a bare word is an
option and not a name, makes `ObjectOf`, `InputOf` and `ArgsOf` fail, but the
default resolver ignores it, since the tag may belong to another library: the
field is then matched by its Go name and its `json` or `graphql` tag, and is
`null` when none matches.
`DefaultResolverConfig.StrictTags` (`v0.16.0`) makes the default resolver
reject such a struct as `ObjectOf` does, and `graphql.ArgsAs` too:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:           queryType,
	DefaultResolver: graphql.DefaultResolverConfig{StrictTags: true},
})
```

The default resolver then reports the error for every field it resolves from
that struct, with the same message `ObjectOf` gives, such as
`field Pages of main.Book: unknown gql tag option "pages"`; the tags of a
struct type are checked once. Since the default resolver only sees a struct
when a request returns one, the error appears at that point and not when the
schema is built.

## Replacing the default resolver

The same option can replace the default resolver for every field without
`Resolve` (`v0.15.0`), for example to read values from a model that keeps them
behind a method:

```go
DefaultResolver: graphql.DefaultResolverConfig{
	EmbeddedFields: true,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		if record, ok := p.Source.(*Record); ok {
			return record.Get(p.Info.FieldName), nil
		}
		return graphql.DefaultResolveFn(p)
	},
},
```

It runs for every such field of the schema, concurrently, so it should be
cheap and safe for concurrent use. Calling `graphql.DefaultResolveFn` for the
cases it does not handle keeps the behaviour described on this page,
`EmbeddedFields` included. A field with its own `Resolve` does not use it,
and neither do the fields of the built-in introspection types, such as
`__Type`, which keep the default resolver.

## Wrapper types

Types such as `sql.NullString`, and `null.*` types built on them, are structs.
The default resolver returns the struct, and what the response shows depends on
the schema's [serialization mode]({{< relref "../execution/serialization" >}}):

| Mode | A valid `sql.NullString{String: "first", Valid: true}` |
|------|--------------------------------------------------------|
| Lenient (default) | `"{first true}"`, the struct printed by `fmt` |
| Strict or report (`v0.11.0`) | strict returns `"first"`; report returns the lenient value and reports the difference |

Strict serialization unwraps any `driver.Valuer`, and for `String` and `ID` any
`encoding.TextMarshaler` or `fmt.Stringer`; an invalid wrapper becomes `null`.
`Int64` and `Uint64` unwrap a `driver.Valuer` in every mode (`v0.21.0`).
See [Custom scalars]({{< relref "../schema/custom-scalars#serializing" >}}) for
serializers of your own, which receive the wrapper as it is.

## Maps

With a `map[string]interface{}` source, the value under the field's name is
used. A value that is a function is treated specially:

| Value                            | Result |
|----------------------------------|--------|
| `func() interface{}`             | called, and its result is the value |
| `func() (interface{}, error)`    | run as a concurrent resolver |
| any other function               | a field error: ``Error resolving func. Expected `func() (interface{}, error)` signature`` |

Maps with other value types, such as `map[string]string`, are read through
reflection, as are maps whose key is a named string type, such as
`map[Key]string` (`v0.15.0`; before, such a map failed with a field error).
For these maps too, `DefaultResolveFn` calls a value of type
`func() interface{}` before returning it.

## FieldResolver

A source type can resolve its own fields by implementing
`graphql.FieldResolver`, which is useful for computed values:

```go
type Shelf struct {
	Books []*Book
}

func (s Shelf) Resolve(p graphql.ResolveParams) (interface{}, error) {
	switch p.Info.FieldName {
	case "count":
		return len(s.Books), nil
	case "totalPages":
		total := 0
		for _, b := range s.Books {
			total += b.PageCount
		}
		return total, nil
	}
	return nil, fmt.Errorf("unknown shelf field %q", p.Info.FieldName)
}
```

The method is used for every field of the type that has no `Resolve` of its
own, so it should handle each of them.

## Calling it from a resolver

`graphql.DefaultResolveFn` is exported, so a resolver can do some work and then
fall back to it:

```go
Resolve: func(p graphql.ResolveParams) (interface{}, error) {
	if !allowed(p.Context) {
		return nil, errors.New("not allowed")
	}
	return graphql.DefaultResolveFn(p)
},
```

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/gql-go/graphql"
)

type Book struct {
	ID        string         `json:"id"` // matched by its json tag
	Title     string         // matched by its name, ignoring case
	PageCount int            `gql:"name:pages"` // matched by its gql name
	Subtitle  *string        `json:"subtitle"`
	Edition   sql.NullString `json:"edition"`
}

// Shelf computes its fields: the default resolver calls Resolve for every
// field of a source that implements graphql.FieldResolver.
type Shelf struct {
	Books []*Book
}

func (s Shelf) Resolve(p graphql.ResolveParams) (interface{}, error) {
	switch p.Info.FieldName {
	case "count":
		return len(s.Books), nil
	case "totalPages":
		total := 0
		for _, b := range s.Books {
			total += b.PageCount
		}
		return total, nil
	}
	return nil, fmt.Errorf("unknown shelf field %q", p.Info.FieldName)
}

func ptr(s string) *string { return &s }

var books = []*Book{
	{ID: "1", Title: "A Wizard of Earthsea", PageCount: 183, Edition: sql.NullString{String: "first", Valid: true}},
	{ID: "2", Title: "The Tombs of Atuan", PageCount: 163, Subtitle: ptr("Earthsea, book two")},
}

func newSchema() (graphql.Schema, error) {
	authorType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Author",
		Fields: graphql.Fields{
			"name":     &graphql.Field{Type: graphql.String},
			"initials": &graphql.Field{Type: graphql.String},
		},
	})
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id":       &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
			"title":    &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
			"pages":    &graphql.Field{Type: graphql.Int},
			"subtitle": &graphql.Field{Type: graphql.String},
			"edition":  &graphql.Field{Type: graphql.String},
			"author": &graphql.Field{
				Type: authorType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					name := "Ursula K. Le Guin"
					// A map source: keys are field names; a func() interface{}
					// value is called.
					return map[string]interface{}{
						"name": name,
						"initials": func() interface{} {
							var initials []string
							for _, part := range strings.Fields(name) {
								initials = append(initials, part[:1])
							}
							return strings.Join(initials, "")
						},
					}, nil
				},
			},
		},
	})
	shelfType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Shelf",
		Fields: graphql.Fields{
			"count":      &graphql.Field{Type: graphql.Int},
			"totalPages": &graphql.Field{Type: graphql.Int},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"books": &graphql.Field{
				Type: graphql.NewList(bookType),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return books, nil
				},
			},
			"shelf": &graphql.Field{
				Type: shelfType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return Shelf{Books: books}, nil
				},
			},
		},
	})
	return graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		// Strict serialization unwraps sql.NullString and other driver.Valuer
		// values; see the Serialization option.
		Serialization: graphql.SerializationConfig{Mode: graphql.SerializationStrict},
	})
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}
	query := `{
  books { id title pages subtitle edition author { name initials } }
  shelf { count totalPages }
}`
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}
```

{{% /details %}}

Only `author` and the root fields have resolvers. Running the program prints:

```json
{
  "data": {
    "books": [
      {
        "author": {
          "initials": "UKLG",
          "name": "Ursula K. Le Guin"
        },
        "edition": "first",
        "id": "1",
        "pages": 183,
        "subtitle": null,
        "title": "A Wizard of Earthsea"
      },
      {
        "author": {
          "initials": "UKLG",
          "name": "Ursula K. Le Guin"
        },
        "edition": null,
        "id": "2",
        "pages": 163,
        "subtitle": "Earthsea, book two",
        "title": "The Tombs of Atuan"
      }
    ],
    "shelf": {
      "count": 2,
      "totalPages": 346
    }
  }
}
```
