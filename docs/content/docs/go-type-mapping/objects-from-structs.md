---
title: Objects from structs
description: "Derive GraphQL object types from Go structs with ObjectOf: names, descriptions and nullability from struct tags, embedded and recursive structs, and database null types."
url: /docs/schema/objects-from-structs/
weight: 1
prev: /docs/schema/metadata
---

`graphql.ObjectOf` (`v0.15.0`) derives an object type from a Go struct, with a
field for each of its exported fields, so a model does not have to be written
twice. This page shows how fields are named and typed and how to adjust them;
the [complete program](#complete-program) is at the end.

```go
type User struct {
	ID        uint           `gql:"description:Database identifier."`
	Name      string         `gql:"description:Full name, as shown in the profile."`
	Nickname  sql.NullString
	CreatedAt time.Time
	Password  string `json:"-"`
}

reg := graphql.NewTypeRegistry()
userType := graphql.ObjectOf[User](reg, graphql.ObjectOfConfig{})
```

`userType` is an ordinary `*graphql.Object` named `User`, with the fields
`id: Int!`, `name: String!`, `nickname: String` and `createdAt: DateTime!`.
Each field has a resolver that reads the struct field directly, so the type
works with a `User` or a `*User` as the source, without any schema option.
Since every derived field has its own resolver, the
[default resolver]({{< relref "../resolvers/default-resolver" >}}) of the
schema, `SchemaConfig.DefaultResolver` included, does not apply to them: a
field that needs authorization or redaction gets its own resolver through
[`ObjectOfConfig.Fields`](#adding-fields).

## Names

A field's GraphQL name is, in this order:

1. the `name:` option of its `gql` tag;
2. the name in its [deprecated `graphql` tag](#the-graphql-tag), then in its
   `json` tag;
3. its Go name in lower camel case: `CreatedAt` is `createdAt`, `ID` is `id`,
   `URLPath` is `urlPath`.

A field tagged `gql:"-"`, `graphql:"-"` or `json:"-"` is left out, so a
password hidden from JSON is hidden from GraphQL too, unless its `gql` or
`graphql` tag gives it a name: `` Token string `gql:"name:token" json:"-"` ``
is hidden from JSON only (`v0.16.0`; before, only a name in the `graphql` tag
did that). The `gql` option `noinput` also keeps a field tagged `json:"-"` or
`graphql:"-"` in object types. Unexported fields are left out.

Two fields with one GraphQL name, such as `Name` and a `Title` tagged
`json:"name"`, make the type invalid; rename or leave out one of them.

## The gql tag

The `gql` tag holds GraphQL options separated by semicolons:

```go
type User struct {
	ID       uint    `gql:"name:id;description:Database identifier."`
	Username string  `gql:"deprecated:Use nickname, the username is no longer shown."`
	Email    *string `gql:"name:login!;description:Login e-mail, unique"`
	Nickname string  `gql:"?"`
}
```

| Option | Effect |
|--------|--------|
| `name:N` | The GraphQL name. |
| `description:D` | The field's description. |
| `deprecated:R` | Marks the field deprecated with that reason, and in [inputs and arguments]({{< relref "inputs-from-structs#deprecated-fields" >}}) when configured to (`v0.21.0`). |
| `!` | Makes the field non-null. |
| `?` | Makes the field nullable. |
| `noinput` | Leaves the field out of [input object types and arguments]({{< relref "inputs-from-structs#one-struct-two-roles" >}}). |
| `nooutput` | Leaves the field out of object types. |
| `default:V` | The [default value]({{< relref "inputs-from-structs#default-values" >}}) of the field in inputs and arguments (`v0.16.0`); object types ignore it. |
| `-` | Leaves the field out. |

With a `name:`, the `!` or `?` goes at the end of the name, `name:login!`, and
not as an option of its own. GraphQL names have neither character, so it is
never part of the name; at the end of a description or a deprecation reason it
is text. A description can contain commas and colons. A semicolon in a value is
written `\;` (`v0.16.0`), which is `\\;` in Go source, since the value of a
struct tag is a quoted string: ``gql:"description:Sort order\\; newest first"``.
An unknown option, such as a misspelled `descripton:`, makes the type invalid
instead of being ignored.

## The graphql tag

The `graphql` tag is deprecated (`v0.16.0`) in favour of the `gql` tag, and
still works as it always has. To migrate a field, move what its `graphql` tag
says into its `gql` tag, keeping the options already there:

- `graphql:"x"` becomes `gql:"name:x"`; next to `gql:"noinput"`, it becomes
  `gql:"name:x;noinput"`.
- `graphql:"-"` becomes `gql:"-"`. When the `gql` tag already has a name, or
  the option `noinput` or `nooutput`, drop `graphql:"-"` and keep the `gql`
  tag as it is: the name already wins over `graphql:"-"`, and the option
  alone leaves the field out of the same role.
- A name with `nooutput`, as in `gql:"name:x;nooutput"`, is not read by the
  default resolver, since the field is left out of object types, while
  `graphql:"x"` next to `gql:"nooutput"` is. A type written by hand that
  reads such a field needs its own `Resolve` for it.

When a field has both tags, a name in the `gql` tag wins over the `graphql`
tag; other `gql` options leave its name as it is. The default resolver, on a
type written by hand, matches a field by either name, so keep a different
`graphql` name, or give the field its own `Resolve`, while such a type still
uses it.

A bare word in the `gql` tag is an option, not a name, so `gql:"x"` is not
`graphql:"x"`. `ObjectOf`, `InputOf` and `ArgsOf` reject an unknown option,
but the default resolver and `ArgsAs` ignore a `gql` tag they cannot read,
unless the schema sets
[strict tags]({{< relref "../resolvers/default-resolver#strict-tags" >}})
(`v0.16.0`). On
a type written by hand, the default resolver then matches the field only by
its Go name and its `json` or `graphql` tag, and gives `null` when none
matches. `ArgsAs` takes the argument named by its `graphql` tag, else its
`json` tag, else its Go name without regard to case, and leaves the field at
its zero value when the arguments have none of that name. Keep the `name:`
when migrating.

The `graphql` tag, inherited from `graphql-go/graphql`, only names a field: a
bare word in it is a name, so `graphql:"input"` is the field or argument
called `input`. The `gql` tag needs bare words as options (`input`, `create`,
`key`, `noinput`), so extending `graphql` with that syntax would silently
change what existing tags mean. The `graphql` key is also used by GraphQL
client libraries for query syntax, such as `graphql:"user(login: $login)"`.
The library keeps reading the `graphql` tag, with no plan to remove it.

## Types and nullability

| Go type | GraphQL type |
|---------|--------------|
| `string` | `String` |
| `bool` | `Boolean` |
| any integer type, `int64` and `uint` included | `Int` |
| `float32`, `float64` | `Float` |
| `time.Time` | `DateTime` |
| a defined type of a string, bool, integer or float type, such as `type Status string` | the same as that type |
| `sql.NullString`, `sql.NullInt64`, `sql.NullTime`, `sql.Null[T]` and the like, and wrappers that embed one, such as `struct{ sql.NullString }` | the type of their value |
| a slice or an array | a list of its item type |
| a struct | an object type derived the same way |
| a type configured as a scalar or enum (`v0.15.0`) | that scalar or enum, as described in [Scalars and enums from Go types]({{< relref "scalars-from-types" >}}) |

A Go value always has a value, so a field is non-null unless its type can hold
none: a pointer, a slice, or a database null type, that is a struct with a
`Valid` field and `Scan` and `Value` methods, or a struct whose only field is
an embedded database null type, as null libraries define their types. A struct
whose value is unexported, or whose tags leave one of those fields out, is
derived as an object instead, so what an object type would hide stays hidden. A field
promoted from an embedded
pointer is nullable too, since the pointer can be nil. The `!` and `?` options
override this.

`Int` is 32 bits in GraphQL. An `int64` or `uint` larger than that has no
valid serialization; the [strict serialization mode]({{< relref "../execution/serialization" >}})
reports it. Configure `int64` and `uint64` with the `Int64` and `Uint64`
scalars (`v0.20.0`) to hold their whole range, as described in
[Scalars and enums from Go types]({{< relref "scalars-from-types#ready-scalars-and-enums" >}}).

A Go type with no GraphQL counterpart, such as a map or a slice type that
contains itself, makes the type invalid, with an error that names the field, as
does a name that begins with `__`, which GraphQL reserves for introspection. Leave it out with `gql:"-"`, or give the
field yourself, as described in [Adding fields](#adding-fields).

## Nested, recursive and embedded structs

A field of a struct type is derived through the registry, which returns the
same object for a Go type it has already derived. So a type used in several
places is one GraphQL type, and a struct that refers to itself works:

```go
type Category struct {
	Name     string
	Parent   *Category
	Children []Category
}
```

A nested struct's type is named after its Go type, and two Go types with the
same name in one registry are an error.

The fields of an embedded struct are promoted, as in Go, which is how a model
embedding a base struct shared by every model, with `ID`, `CreatedAt` and
`UpdatedAt`, gets `id`, `createdAt` and `updatedAt`.
The fields are those Go selects by their Go names: the shallowest field wins,
and two fields with one name at the same depth are both left out. A field left
out with a tag still hides the fields with its Go name deeper down, so
`` Password string `json:"-"` `` never lets an embedded `Password` through, and
the fields of an embedded struct left out hide those with their Go names too.
An embedded struct with a name of its own in a tag, such as
`` Base `json:"base"` ``, is a field with that name instead; its fields are
not promoted, but still hide those with their Go names, as in Go.

## Adding fields

`ObjectOfConfig.Fields` adds fields to the derived ones, or takes the place of
a derived field with the same name, for values that need a resolver or that
have no GraphQL type to derive:

```go
userType := graphql.ObjectOf[User](reg, graphql.ObjectOfConfig{
	Name:        "User",
	Description: "A registered user.",
	Fields: graphql.Fields{
		"posts": &graphql.Field{
			Type:    graphql.NewList(postType),
			Resolve: resolvePosts,
		},
	},
})
```

`ObjectOfConfig.Omit` lists the GraphQL names of derived fields to leave
out; a name the type does not derive, or that `Fields` also gives, is an error.
The other fields of `ObjectOfConfig` are those of `graphql.ObjectConfig`:
`Name`, which defaults to the Go type's name, `Description`, `Interfaces`,
`IsTypeOf` and `Metadata`.

The same struct can also be an input object type and the arguments of a
field; see [Inputs and arguments from structs]({{< relref "inputs-from-structs" >}}).

## Objects written by hand

A schema with object types written by hand can derive the others one at a
time. `ObjectOfConfig.Object` gives a Go type the object written for it, which
the registry uses wherever the Go type appears, so a derived type with a field
of that Go type refers to the same object instead of deriving a second one
with the same name:

```go
graphql.ConfigureType[Author](reg, graphql.ObjectOfConfig{Object: authorType})
bookType := graphql.ObjectOf[Book](reg, graphql.ObjectOfConfig{}) // Book.author is authorType
```

The other fields of the configuration stay empty, since the object has its
own. Its resolvers receive the value of a field of that Go type as the field
declares it, a `*Author` for a pointer field and an `Author` otherwise, as the
default resolver gives it, so resolvers written for the object keep working.
The registry cannot see the fields of an object written by hand, so a derived
type that would promote fields from an embedded struct configured this way is
an error until it gives or omits those fields, or leaves the embedded struct
out.

## Configuring nested types

A struct type that other types reach, such as `Post` when `User` has a
`Posts []Post` field, is derived along with them, so its configuration has to
be given first, with `graphql.ConfigureType`. The registry applies it whenever
it derives the type, which is how types that refer to each other are all
configured:

```go
reg := graphql.NewTypeRegistry()
if err := graphql.ConfigureType[Post](reg, graphql.ObjectOfConfig{
	Description: "A blog post.",
	Fields: graphql.Fields{
		"comments": &graphql.Field{Type: graphql.NewList(commentType), Resolve: resolveComments},
	},
}); err != nil {
	log.Fatal(err)
}
userType := graphql.ObjectOf[User](reg, graphql.ObjectOfConfig{Description: "A registered user."})
```

A configuration given to `ObjectOf` is recorded the same way. A type is
configured once, before it is derived: `ConfigureType` returns an error for a
type already derived or configured, for a type that maps to a scalar, such as
`time.Time` or `sql.NullString`, or for a name that is invalid or taken by
another Go type, and the refused configuration also makes the type invalid,
so that `graphql.NewSchema` rejects every type that uses it instead of using
the type without its configuration. `ObjectOf` without a configuration returns
the derived type. The registry keeps its own copy of the configuration's
`Fields` and `Interfaces`, and the zero `TypeRegistry` is ready to use.

The fields promoted from an embedded struct belong to the type that embeds
it, as in Go, and read its struct directly, so a field given in the
configuration of the embedded struct does not apply to them. A promoted field
with the name of such a field makes the embedding type invalid until that type
gives the field in its own `ObjectOfConfig.Fields`, or leaves the embedded
struct out:

```go
graphql.ConfigureType[Model](reg, graphql.ObjectOfConfig{
	Fields: graphql.Fields{"token": hiddenToken},
})
// User embeds Model, so it gives token too.
userType := graphql.ObjectOf[User](reg, graphql.ObjectOfConfig{
	Fields: graphql.Fields{"token": hiddenToken},
})
```

The same holds for a field that the configuration of the embedded struct
omits: the embedding type omits it too, or gives it. For the same reason,
configuring the fields of an embedded struct after a type that embeds it was
derived is refused, and makes that type invalid.

## Errors

A field that cannot be derived does not stop `ObjectOf`: the type it returns
reports the error through `Error()`, and `graphql.NewSchema` rejects it, as it
does a type built by hand with an invalid field. The error of a nested type
is reported by the types that use it too:

```text
graphql: field Data of main.User: no GraphQL type for map[string]string; leave it out with gql:"-" or give the field in ObjectOfConfig.Fields
```

## Existing code using BindFields and BindArg

`BindFields` builds a `graphql.Fields` map from a struct value. For a
simple field, the part of its `json` tag before the comma supplies the
GraphQL name. The generated resolver reads the same tag from the source
struct. `BindArg` selects fields by the exact names in their `json` tags,
up to the first comma. In this example, pass `"year"`. Passing `"Year"`
(the Go field name) or no names produces an empty argument map. Unmatched
names are silently ignored.

```go
type Book struct {
	Title string `json:"title,omitempty"`
	Year  int    `json:"year"`
}

fields := graphql.BindFields(Book{})
args := graphql.BindArg(Book{}, "year")
fmt.Println(fields["title"].Type, args["year"].Type, len(args))
// String Int 1
```

Use exported fields and pass a struct or a non-nil pointer to one.
`BindFields` descends into nested structs and cannot handle recursive
types. For recursive models use `ObjectOf` (see
[Nested, recursive and embedded structs](#nested-recursive-and-embedded-structs)).
When moving to `ObjectOf` and
[`ArgsOf`]({{< relref "inputs-from-structs" >}}), check the exposed names,
field selection and nullability. In particular, an exported field without
a `json` tag can become visible.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gql-go/graphql"
)

// Model is embedded in every model, with the fields they share.
type Model struct {
	ID        uint `gql:"description:Database identifier."`
	CreatedAt time.Time
	DeletedAt sql.NullTime
}

type User struct {
	Model
	Name     string `gql:"description:Full name, as shown in the profile."`
	Nickname sql.NullString
	Password string `json:"-"`
	Posts    []Post
}

type Post struct {
	Model
	Title  string
	Author *User
}

func main() {
	reg := graphql.NewTypeRegistry()
	userType := graphql.ObjectOf[User](reg, graphql.ObjectOfConfig{Description: "A registered user."})

	user := &User{
		Model:    Model{ID: 1, CreatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		Name:     "Ursula",
		Nickname: sql.NullString{String: "UKL", Valid: true},
		Password: "secret",
	}
	user.Posts = []Post{{Model: Model{ID: 10}, Title: "Earthsea", Author: user}}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"user": &graphql.Field{
					Type:    userType,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return user, nil },
				},
			},
		}),
	})
	if err != nil {
		log.Fatal(err)
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		user { id name nickname createdAt deletedAt posts { title author { name } } }
	}`})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}
```

{{% /details %}}

Running it prints:

```json
{
  "data": {
    "user": {
      "createdAt": "2026-01-02T00:00:00Z",
      "deletedAt": null,
      "id": 1,
      "name": "Ursula",
      "nickname": "UKL",
      "posts": [
        {
          "author": {
            "name": "Ursula"
          },
          "title": "Earthsea"
        }
      ]
    }
  }
}
```
