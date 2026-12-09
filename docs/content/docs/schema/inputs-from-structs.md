---
title: Inputs and arguments from structs
description: "Derive GraphQL input objects and field arguments from Go structs with InputOf and ArgsOf, and use one struct as model, input and arguments."
weight: 9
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
and `ArgsOf` do not apply the `deprecated:` option, which applies to object
types only. A Go array has no GraphQL input type, since a list has no length;
use a slice. An input object that reaches itself through singular non-null
fields only, such as ``Next *Node `gql:"!"` ``, is an error, since no
value could fill it; a list, such as `children: [NodeInput!]!`, ends with an
empty one, so a recursive list is valid. The fields of an unexported embedded pointer, which
`ArgsAs` cannot allocate, are left out of inputs.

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

A field tagged `graphql:"-"`, or `json:"-"` without a name in a `graphql` tag,
is left out of both roles, unless its `gql` tag has a role option: `nooutput` above keeps the password in inputs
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
add or replace arguments, with their default values, and `Omit` leaves
arguments out. That configuration is given before `ArgsOf` derives the
arguments: one that gives or omits fields afterwards is refused, and later
`ArgsOf` calls for that struct return invalid arguments. A map that an
earlier call returned stays as it was, since it belongs to the caller. The result is a new map,
so an argument can also be added or replaced in it directly. For `ArgsOf[*T]`, decode with `ArgsAs[T]`, since
`ArgsAs` takes a struct type. With a
[`TypedField`]({{< relref "../resolvers/resolve-functions#typed-fields" >}}),
the same struct is the arguments type parameter.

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
