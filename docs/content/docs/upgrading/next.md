---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## `Boolean` serializes values of defined bool types

**Who is affected:** resolvers that return a value of a defined type whose
underlying type is `bool`, such as `type Flag bool`, or a pointer to one, for a
`Boolean` field.

**What changed:** such a value serializes as its underlying `bool`, as
`encoding/json` does. Before, the default serialization returned `false`
whatever the value, without an error, so `Flag(true)` reached the client as
`false`; the strict serialization mode already returned `true`
([#260](https://github.com/gql-go/graphql/issues/260)). A nil pointer to such a
type is `null`, as a nil `*bool` is. A type with a `Value` method, such as a
database null type, is not converted and serializes as before.

**How to adjust:** remove conversions to `bool` added in resolvers to work
around it, except for types with a `Value` method, which still need theirs. A
field that relied on always getting `false` now gets the value.


## A name in the `gql` tag keeps a `json:"-"` field in GraphQL

**Who is affected:** structs derived with `ObjectOf`, `InputOf`, `ArgsOf` or
decoded with `ArgsAs` that have a field tagged both `json:"-"` and with a
`name:` in its `gql` tag, or both `graphql:"-"` and a `name:` in its `gql`
tag.

**What changed:** such a field is part of the GraphQL types, under that name,
and hidden from JSON only, as a name in the `graphql` tag already made it.
Before, it was left out. The `graphql` tag is deprecated in favour of the
`gql` tag, which now does all it does
([#271](https://github.com/gql-go/graphql/issues/271)).

**How to adjust:** to keep such a field out of GraphQL, tag it `gql:"-"`
instead of naming it.

## Field errors keep the extensions of more errors

**Who is affected:** schemas whose concurrent resolvers return a function that
returns an error implementing `gqlerrors.ExtendedError`, and resolvers that
return, or panic with, a `gqlerrors.FormattedError` with `Extensions`.

**What changed:** those extensions reach the error's `extensions` in the
response, as they already did for an `ExtendedError` returned by a resolver.
Before, the error had no `extensions`
([#62](https://github.com/gql-go/graphql/issues/62)). An error passed to
`gqlerrors.FormatError` that implements `ExtendedError` itself gets its
extensions too.

**How to adjust:** nothing, unless a client relied on those errors having no
`extensions`.
