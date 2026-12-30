---
title: Inputs and arguments from structs
description: "Derive GraphQL input objects and field arguments from Go structs with InputOf and ArgsOf, including create, update, patch and delete inputs, and use one struct as model, input and arguments."
url: /docs/schema/inputs-from-structs/
weight: 2
---

`graphql.InputOf` and `graphql.ArgsOf` (`v0.15.0`) derive input object types
and field arguments from Go structs, by the rules
[`ObjectOf`]({{< relref "objects-from-structs" >}}) uses for object types, and
[`ArgsAs`]({{< relref "../resolvers/resolve-functions#typed-arguments-and-sources" >}})
decodes the arguments back into the same structs. So one struct can be the
model, the input and the arguments. The [complete program](#complete-program)
is at the end.

```go
type Address struct {
	Street string
	City   string
}

reg := graphql.NewTypeRegistry()
addressInput := graphql.InputOf[Address](reg, graphql.InputOfConfig{})
```

`addressInput` is an ordinary `*graphql.InputObject` named `AddressInput`, with
the fields `street: String!` and `city: String!`.

## Names and types

Fields are named, described and typed as for [object
types]({{< relref "objects-from-structs" >}}): the `gql` tag first, then
`graphql`, then `json`, then the Go name in lower camel case, and the same
Go types map to the same scalars and lists. A struct field of a struct type is
derived as another input object through the registry.

An input object type is named after its Go type with an `Input` suffix, so the
object type and the input object type of one struct do not clash: `Address`
gives the object type `Address` and the input object type `AddressInput`. A Go
type whose name already ends in `Input`, such as `UpdateUserInput`, keeps its
name, so deriving both its object type and its input object type in one
registry is a name clash; give one of them a `Name`.

## Required and optional fields

A field with a value is required, and a field that can hold no value is
optional:

| Go type | Input field |
|---------|-------------|
| `string`, `int`, a struct... | required: `String!`, `Int!`, `AddressInput!` |
| a pointer, a slice, `sql.NullString` and the like | optional |
| `graphql.Optional[T]` | optional, and the resolver can tell a field left out from an explicit `null` |

The `!` and `?` options of the `gql` tag override this. `InputOf`
and `ArgsOf` apply the `deprecated:` option only when
[configured to](#deprecated-fields). A Go array has no GraphQL input type, since a list has no length;
use a slice. An input object that reaches itself through singular non-null
fields only, such as ``Next *Node `gql:"!"` ``, is an error, since no
value could fill it; a list, such as `children: [NodeInput!]!`, ends with an
empty one, so a recursive list is valid. The fields of an unexported embedded pointer, which
`ArgsAs` cannot allocate, are left out of inputs.

## Default values

The `default:` option of the `gql` tag gives an input field or an argument a
default value (`v0.16.0`), written as a GraphQL value literal, as after `=` in
SDL:

```go
type ListArgs struct {
	OrderBy string   `gql:"?;default:\"id DESC\";description:Sort order\\; newest first."`
	Size    int      `gql:"?;default:10"`
	From    int      `gql:"default:0"`
	Colors  []Color  `gql:"default:[RED, BLUE]"`
	Page    PageSpec `gql:"default:{number: 1}"`
}
```

```graphql
orderBy: String = "id DESC"
size: Int = 10
from: Int! = 0
colors: [Color!] = [RED, BLUE]
page: PageSpecInput! = {number: 1}
```

A client that leaves the field out gets the default, which introspection shows
and `ArgsAs` decodes like a value the client sent. A string is written in
escaped quotes, and a semicolon in it as `\\;`, as in any value of the tag.

- The default does not change the type: a non-null field with a default, such
  as `from` above, is
  [optional]({{< relref "../schema/objects-and-fields#arguments" >}}), but a client
  cannot send `null` for it; `?` makes it nullable.
- The literal is checked against the field's type when the type or the
  arguments are derived. One that is not a valid value of it, has a variable,
  or is `null`, which is the same as no default, makes the type or the
  arguments invalid, and so does every type derived with it that reaches it,
  so `NewSchema` rejects the schema.
- An object literal gets the defaults of the fields it leaves out, as in a
  query. In a recursive type, a default that would contain itself, such as
  ``Next *Node `gql:"default:{name: \"end\"}"` ``, whose `next` would get the
  same default again, is invalid; end it with a value, as in
  `default:{name: \"end\", next: null}`.
- Inputs of `graphql.Patch` leave the default out, since a field left out of a
  patch keeps its value, and so do inputs of `graphql.Delete`, whose keys a
  client always gives; inputs of no operation, of `graphql.Create` and of
  `graphql.Update` have it, except for a key in an update, which a client
  always gives. Object types ignore the option, so one struct still serves as
  model and input.
- A field given in `InputOfConfig.Fields` replaces the derived one, default
  included.

## One struct, two roles

A model often has fields that belong to only one role: an identifier and
timestamps that the server sets, which inputs must not take, and a password
that inputs take and objects must not show. Two options of the `gql` tag say
so:

| Option | Effect |
|--------|--------|
| `noinput` | Leaves the field out of input object types and arguments. |
| `nooutput` | Leaves the field out of object types. |

On an embedded struct field, they apply to all the fields promoted from it,
which is how a model leaves out the fields of a base struct it cannot tag,
such as one from another package:

```go
type User struct {
	store.Model `gql:"noinput"`
	Name        string
	Password    string `json:"-" gql:"nooutput"`
}
```

A field tagged `graphql:"-"`, or `json:"-"` without a name in its `graphql`
tag, is left out of both roles, unless its `gql` tag gives it a name or has a
role option. A name keeps it in the roles its options do not leave it out of;
`nooutput` above keeps the password in inputs
while hiding it from JSON and from object types. `gql:"-"` leaves a field out
of both roles.

## Arguments

`graphql.ArgsOf` returns the arguments of a field as a
`graphql.FieldConfigArgument`, with an argument for each field the input
object type of the struct would have, and `ArgsAs` decodes them back:

```go
type UpdateUserArgs struct {
	ID   int  `gql:"name:id;description:The user to update."`
	User User `gql:"name:user"`
}

"updateUser": &graphql.Field{
	Type: userType,
	Args: graphql.ArgsOf[UpdateUserArgs](reg),
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		args, err := graphql.ArgsAs[UpdateUserArgs](p)
		// ...
	},
},
```

The arguments follow the configuration of the input object type of the
struct, given with `graphql.ConfigureType` and an `InputOfConfig`: its `Fields`
add or replace arguments, with their default values, `Omit` leaves arguments
out, and `DeprecateInputs` [deprecates them](#deprecated-fields). That
configuration is given before `ArgsOf` derives the arguments: one with any of the
three afterwards is refused, and later
`ArgsOf` calls for that struct return invalid arguments. A map that an
earlier call returned stays as it was, since it belongs to the caller. The result is a new map,
so an argument can also be added or replaced in it directly. For `ArgsOf[*T]`, decode with `ArgsAs[T]`, since
`ArgsAs` takes a struct type. With a
[`TypedField`]({{< relref "../resolvers/resolve-functions#typed-fields" >}}),
the same struct is the arguments type parameter.

## Composing argument groups

A field often takes several groups of arguments, such as a search filter and
pagination, some derived with `ArgsOf` and some written by hand to keep an
existing API. `graphql.MergeArgs` (`v0.20.0`) composes them into a new map:

```go
type SearchArgs struct {
	Search *string
}

type PaginationArgs struct {
	Limit  int `gql:"default:20"`
	Offset int `gql:"default:0"`
}

args, err := graphql.MergeArgs(
	graphql.ArgsOf[SearchArgs](reg),
	graphql.ArgsOf[PaginationArgs](reg),
)
if err != nil {
	return err
}

queryFields["products"] = &graphql.Field{
	Type:    graphql.NewList(productType),
	Args:    args,
	Resolve: resolveProducts,
}
```

The field takes `search`, `limit` and `offset`, and each group stays
available to other fields. A struct that embeds the groups' structs decodes
them all with `ArgsAs`.

A name that more than one group gives is an error, even when the definitions
are the same: no group takes precedence, so an argument is never replaced by
accident. A nil `ArgumentConfig` is an error too. The error names the
duplicate arguments and then the nil ones, each list sorted. To give one field a different argument on purpose, compose
groups that do not overlap and change the argument in the result, where the
field is defined:

```go
existingArgs := graphql.FieldConfigArgument{
	"includeArchived": {Type: graphql.Boolean, DefaultValue: false},
}

args, err := graphql.MergeArgs(existingArgs, graphql.ArgsOf[PaginationArgs](reg))
if err != nil {
	return err
}
// This field includes archived products by default.
args["includeArchived"].DefaultValue = true
```

Other fields that use `existingArgs` keep `false`: the result is a new map,
and each `ArgumentConfig` in it is a copy, so adding, removing or changing
its arguments leaves the groups as they are. The copy is shallow: the types,
the values inside a default value, such as a map or a slice, and the
`Metadata` of an argument stay shared with the group, so change those by
replacing them rather than in place. `graphql.NewSchema` validates the
composed arguments as any others.

## Configuration

`InputOfConfig.Input` gives a Go type an input object written by hand, used
wherever the Go type appears, as `ObjectOfConfig.Object` does for
[objects]({{< relref "objects-from-structs#objects-written-by-hand" >}}); the
other fields stay empty with it, and `ArgsOf` for that Go type is an error,
since its arguments are not derived from its fields.

`InputOfConfig` has the fields of `graphql.InputObjectConfig`: `Name`,
`Description` and `Fields`, which adds fields to the derived ones or takes the
place of a derived field with the same name, as to give a default value. `Omit`
lists the GraphQL names of derived fields to leave out; `ObjectOfConfig` has it
too:

```go
newUserInput := graphql.InputOf[User](reg, graphql.InputOfConfig{
	Name: "NewUser",
	Fields: graphql.InputObjectConfigFieldMap{
		"role": &graphql.InputObjectFieldConfig{Type: graphql.String, DefaultValue: "reader"},
	},
	Omit: []string{"password"},
})
```

A name in `Omit` that the type does not derive, or that `Fields` also gives,
is an error. An input object type that other types reach is configured before
they are derived, with `graphql.ConfigureType` and an `InputOfConfig`, as
described for [object types]({{< relref "objects-from-structs#configuring-nested-types" >}}).
The object type and the input object type of one struct are configured apart.

## Create, update and patch inputs

A create, update or patch mutation takes its arguments from the same model,
but not all of its fields, and not with the same rules. `ArgsOf` and
`InputOf` derive the input of an operation (`v0.15.0`), `graphql.Create`,
`graphql.Update` or `graphql.Patch`, from tokens of the `gql` tag:

```go
type Address struct {
	Street string `gql:"input"`
	City   string `gql:"input"`
}

type Order struct {
	ID        string    `gql:"key"`             // generated: not in create, required in update and patch
	Customer  string    `gql:"create"`          // set once, on create
	Email     string    `gql:"create!;update?"` // required on create, optional on update
	Note      *string   `gql:"input"`           // in every operation; a pointer is optional
	Address   *Address  `gql:"input"`
	Reason    *string   `gql:"update"`
	CreatedAt time.Time // no token: in no operation's input
}

graphql.ArgsOf[Order](reg, graphql.Create) // customer: String!, email: String!, note: String, address: CreateAddressInput
graphql.ArgsOf[Order](reg, graphql.Update) // id: String!, email: String, note: String, address: UpdateAddressInput, reason: String
graphql.ArgsOf[Order](reg, graphql.Patch)  // id: String!, email: String, note: String, address: PatchAddressInput, reason: String
graphql.ArgsOf[Order](reg, graphql.Delete) // id: String!

graphql.InputOf[Order](reg, graphql.InputOfConfig{Operation: graphql.Create}) // CreateOrderInput
```

| Token | The field is in the inputs of |
|-------|-------------------------------|
| `input` | create, update and patch |
| `create` | create |
| `update` | update and patch |
| `key` | update, patch and delete, always required; create too with `create` |

`graphql.Delete` (`v0.20.0`) derives the input of a delete: the keys of the
model only, all required and without default values, whatever their other
tokens. A key whose type is a struct takes the input it has in an update,
such as `UpdateOrderKeyInput`, so that a client sends the same key to both.
A model with no key has no delete input; `ArgsOf` reports it.

Operation inputs are opt-in: a field without a token is in none of them, so a
field nobody marked, such as the tenant of a record, cannot be written by a
client by mistake. `ArgsOf` and `InputOf` without an operation keep the rules
above, where every field that is not left out is an input.

- A suffix sets whether the field is required in the operations of its
  token: `!` required, `?` optional, as in `input!` or `update?`. Without
  one, the Go type decides, as for any input: a value is required, and a
  pointer, a slice, a database null type and an `Optional` are optional.
- `create` and `update` together give a field different rules per
  operation, as `create!;update?`.
- The field's own `!` or `?` sets its type in object types and in inputs
  without an operation, not in operation inputs: `Name *string` with
  `gql:"!;input?"` is `String!` in object types and optional in operation
  inputs.
- In a patch, every field but the key is optional, whatever its suffix,
  since a patch gives any subset of the fields.
- A struct field of a struct type is derived with the same operation, from
  the tokens of its own fields, which it needs as well: an `Address` in a
  patch is a `PatchAddressInput`.
- The items of a list in a patch have the input they have in an update: with
  `Lines []Line`, both take `lines: [UpdateLineInput!]`. A patch replaces a
  list as a whole, so an item that left out a field would write its zero
  value. To keep a field of an item optional, mark it `update?`. Before
  `v0.21.0`, the items were a `PatchLineInput` with every field optional.
- A key whose type is a struct has in a patch the input it has in an update
  too, since a part of a key can select another record.

Contradictions are errors when the type is derived: an unknown suffix such as
`create*`, a suffix on `key`, the same token twice, `input` with `create` or
`update`, `key` with `input` or `update`, `noinput` with any token, and a
token on an embedded struct whose fields are promoted, which goes on those
fields instead. `ArgsOf` with an operation and no field marked for it is an
error too.

The input object of an operation is named after it, as the mutation reads:
`CreateOrderInput`, `UpdateOrderInput`, `PatchOrderInput`,
`DeleteOrderInput`. `InputOfConfig` configures the input of its
`Operation`, each operation on its own, and
`Name` changes one name:

```go
graphql.ConfigureType[Address](reg, graphql.InputOfConfig{Operation: graphql.Patch, Name: "AddressChange"})
```

### Fields a patch gave

A patch has to tell `{note: null}`, which clears the note, from no `note` at
all, which keeps it. Both decode to the zero value. `graphql.ArgsAsGiven`
decodes as `ArgsAs` does and also returns the fields given, a
`graphql.Given`, so the resolver writes only those and keeps the others:

```go
// With CoercionSpec, which keeps the explicit null in p.Args.
order, given, err := graphql.ArgsAsGiven[Order](p)
// patchOrder(id: "42", note: null, address: {city: "Lisbon"})
given.Leaves()              // [ID Note Address.City]
given.Paths()               // [ID Note Address Address.City]
given.Has("Address.Street") // false

// store stands for the application's storage: it writes the fields named,
// a nil Note included, and leaves the others as they are, Address.Street
// among them.
err = store.UpdateFields(ctx, order, given.Leaves())
```

A path is the Go names of the fields, joined by dots. `Leaves` returns what a
partial update writes: the values given as a whole. A nested input that the
operation gives field by field, as an input object, is not one of them: its
fields that were given are, so the others keep their stored values, and an
empty one, `address: {}`, writes nothing. Everything else is given as a
whole: a scalar, a `null`, a list, a value decoded whole by its `Scan`, and a
value that code put in the arguments as a Go value of the field's type rather
than as a map, since it holds every field.

`Paths` returns every path, nested inputs included, and `Names` the fields of
the struct itself, its own and then those promoted from the structs it
embeds; writing a nested input by its name replaces its fields that were not
given with what the struct holds for them. `Has` checks one path.
`Optional[T]` stays available for a field whose own type has to carry the
state.

A field is given when the arguments hold a value or an explicit `null` for it
as they are decoded, so `Given` and the struct always agree:

- A field whose argument code removed from `p.Args` before the resolver, as a
  middleware that decrypts a secret argument and drops the original, is not
  given; one that code added or replaced is.
- A value that only comes from the default of its argument or input field,
  because the operation omits it, is not given. Code that changes such a
  value cannot be told apart from the default: its value is not given
  either. A value that must count goes in a key without a default, or the
  resolver reads `p.Args` for it.
- The default coercion drops an explicit `null` from `p.Args`, or replaces
  it with a default, of the schema or of a variable, so there a `null` is not
  given, nor is a value that code sets in its place, and a patch cannot
  clear a field with it. To clear fields, enable
  [`CoercionSpec`]({{< relref "../schema/objects-and-fields#null-and-omitted-arguments" >}}),
  which keeps the `null`, or use an `Optional[T]` field, which tells it in
  every mode.
- With a `ResolveParams` built by hand, as in a unit test of a resolver, the
  keys present in `Args` decide, nested ones included, and a `nil` value is
  an explicit `null`.

### Keys from another tag

Models often declare their key already, in a tag or a convention of the
library that stores them. `TypeRegistry.KeyField` tells a key field apart
without the `key` option, so that the key is said once. How a library marks
it is up to that library, and may change between its versions; for models
that mark it with `db:"id,pk"`:

```go
reg.KeyField = func(t reflect.Type, f reflect.StructField) bool {
	return slices.Contains(strings.Split(f.Tag.Get("db"), ","), "pk")
}
```

A field `KeyField` reports is a key as if it had the `key` option, promoted
from an embedded struct included, with the same rules:
`create` puts it in create inputs, and `input`, `update` and `noinput` are
errors. When `KeyField` reports a key of a struct, a `key` option on another
of its fields is an error, so a model says its keys one way.

### Deprecated fields

The `deprecated:` option of the `gql` tag applies to object types. With
`InputOfConfig.DeprecateInputs` (`v0.21.0`) it also deprecates, with the same
reason, the input field that `InputOf` derives and the argument that `ArgsOf`
derives:

```go
type ListArgs struct {
	Query  *string
	Sort   *string `gql:"deprecated:Use orderBy."`
	Offset int     `gql:"default:0;deprecated:Use after."`
}

err := graphql.ConfigureType[ListArgs](reg, graphql.InputOfConfig{DeprecateInputs: true})
args := graphql.ArgsOf[ListArgs](reg) // sort and offset are deprecated
```

Only an optional field can be deprecated, since a client cannot stop sending a
required one: one that can hold no value, or has a default value. A tag on a
required field is an error, so that it is not ignored. With `Sort` a `string` and
not a `*string`, and no default, `ArgsOf` reports:

```text
graphql: field Sort of main.ListArgs as arguments is required, so InputOfConfig.DeprecateInputs cannot deprecate it; make it optional or give it in InputOfConfig.Fields
```

The option is of one type. It covers the fields promoted from embedded structs, and
not the input object types of its struct fields, which are configured apart, as are
the inputs of each [operation](#create-update-and-patch-inputs). The same tag may be
an error in the input of `Create`, where the field is required, and deprecate it in
that of `Patch`, where it is optional. A field given in `Fields` has its own
`DeprecationReason`.

[`graphql.NoDeprecatedRule`]({{< relref "../execution/validation#deprecated-elements" >}})
rejects the documents that use a deprecated field or argument.

## Errors

As with `ObjectOf`, a field that cannot be derived makes the input object type
invalid, and `graphql.NewSchema` rejects it. When the arguments cannot be
derived, `ArgsOf` returns a single argument named `invalid` whose type reports
the error, so that `graphql.NewSchema` rejects the field:

```text
graphql: field Data of main.UpdateUserArgs: no GraphQL type for map[string]string; leave it out with gql:"-" or give the field in InputOfConfig.Fields
```

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gql-go/graphql"
)

// Model is embedded in every model, with the fields they share.
type Model struct {
	ID        uint
	CreatedAt time.Time
}

type Address struct {
	Street string
	City   string
}

type User struct {
	Model    `gql:"noinput"`
	Name     string `gql:"description:Full name, as shown in the profile."`
	Password string `json:"-" gql:"nooutput"`
	Nickname *string
	Address  Address
}

type CreateUserArgs struct {
	User User `gql:"name:user"`
}

func main() {
	reg := graphql.NewTypeRegistry()
	userType := graphql.ObjectOf[User](reg, graphql.ObjectOfConfig{})

	var users []*User
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"users": &graphql.Field{
					Type:    graphql.NewList(userType),
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return users, nil },
				},
			},
		}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name: "Mutation",
			Fields: graphql.Fields{
				"createUser": &graphql.Field{
					Type: userType,
					Args: graphql.ArgsOf[CreateUserArgs](reg),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						args, err := graphql.ArgsAs[CreateUserArgs](p)
						if err != nil {
							return nil, err
						}
						user := args.User
						user.ID = uint(len(users) + 1)
						user.CreatedAt = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
						users = append(users, &user)
						return &user, nil
					},
				},
			},
		}),
	})
	if err != nil {
		log.Fatal(err)
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation {
		createUser(user: {name: "Ursula", password: "secret", address: {street: "1 Main St", city: "Portland"}}) {
			id name nickname createdAt address { city }
		}
	}`})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
	fmt.Println("stored password:", users[0].Password)
}
```

{{% /details %}}

The `createUser` argument has the type `UserInput!`, with the fields `name`,
`password`, `nickname` and `address: AddressInput!`, and `User` has `id`,
`createdAt`, `name`, `nickname` and `address`, without `password`. Running it
prints:

```text
{
  "data": {
    "createUser": {
      "address": {
        "city": "Portland"
      },
      "createdAt": "2026-12-07T00:00:00Z",
      "id": 1,
      "name": "Ursula",
      "nickname": null
    }
  }
}
stored password: secret
```
