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

## `VisitInParallel` resumes a visitor after a node replaced on enter

**Who is affected:** code that combines visitors with `visitor.VisitInParallel`
where one visitor returns `ActionSkip` for a node and another replaces or
removes that node with `ActionUpdate` when entering it.

**What changed:** the visitor that skipped the node resumes after it, at the
next node. Before, `VisitInParallel` waited for the skipped node itself to be
left, compared by identity, so a replaced or removed node never matched and
that visitor got no further calls for the rest of the visit
([#268](https://github.com/gql-go/graphql/pull/268)). The validator's rules do
not edit nodes and are not affected.

**How to adjust:** nothing, unless a visitor relied on getting no calls after
such a node.
