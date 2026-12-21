---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Conditionless inline fragments work below wrapped fields

**Who is affected:** clients whose queries use inline fragments without a type
condition under a non-null or list field.

**What changed:** validation uses the field's named type for the fragment's
inherited type, so these valid selections are accepted.

**How to adjust:** nothing. Explicit type conditions are still checked for
overlap as before.

## Struct and array default values format as GraphQL literals

**Who is affected:** code that snapshots or compares introspection
`defaultValue` or `PrintSchema` SDL results for arguments or input fields
whose `DefaultValue` is a Go struct (or pointer to struct) for an input
object, a Go array for a list, or a pointer for an `ID` scalar.

**What changed:** introspection `defaultValue`, `PrintSchema` and
`FindDangerousChanges` format Go struct defaults for input objects as GraphQL
input-object literals (matching exported fields by Go name or `gql`, `graphql`
or `json` tag, including embedded structs and `Optional[T]`), Go array defaults
for lists as GraphQL list literals, and pointer defaults for `ID` as their
dereferenced value ([#461](https://github.com/gql-go/graphql/issues/461)).
Before, a struct default such as `struct{ Name string }{Name: "demo"}` printed
as the string literal `"{demo}"`, a Go array as `"[a b]"`, and a `*string` on
`ID` as a pointer address, which were not valid GraphQL literals for their
types. Resolver execution is unaffected.

**How to adjust:** update affected introspection and SDL snapshots once.
