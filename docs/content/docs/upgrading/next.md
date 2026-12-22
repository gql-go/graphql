---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Defaults that their type cannot represent are not printed

**Who is affected:** code that snapshots or compares introspection
`defaultValue` or `PrintSchema` SDL for an
argument or input field whose `DefaultValue` holds a value that is not one of
its enum's values (such as the zero value `""` of a string-based enum, in a
struct, a map or directly), or a value that is not a valid `Int` or `Float`
(such as `"abc"`, or an `int64` beyond 32 bits for `Int`).

**What changed:** such a value is left out instead of being printed as a
string or number literal that `ValidateSDL` rejects
([#464](https://github.com/gql-go/graphql/issues/464)). Inside an input
object, the field is left out, so `Clause{}` with an empty `Dialect` prints as
`{}`; when leaving the field out would make the object invalid (a non-null
field without a default, or a OneOf input object) or the value is a list item,
the whole default is not printed, and introspection returns `null` for it.
`FindDangerousChanges` compares and shows such a default as before, as in
`changed from {dialect: ""} to {dialect: "mysql"}`, since execution still
uses it. Resolver execution is unaffected:
resolvers receive the configured Go `DefaultValue` as before.

**How to adjust:** update affected snapshots once. To have the default
printed, set it to a value of the type, such as the Go value of an enum value:

```go
// Before: prints as {dialect: ""}, now as {}.
DefaultValue: Clause{},
// Prints as {dialect: POSTGRES}.
DefaultValue: Clause{Dialect: DialectPostgres},
```
