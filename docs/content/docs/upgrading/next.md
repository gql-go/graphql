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
type is `null`, as a nil `*bool` is.

**How to adjust:** remove any conversion to `bool` added in resolvers to work
around it. A field that relied on always getting `false` now gets the value.

