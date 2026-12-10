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
returns an error implementing `gqlerrors.ExtendedError`; resolvers that
return, or panic with, a `gqlerrors.FormattedError` with `Extensions`; and
resolvers that return an error wrapping either of them, with
`fmt.Errorf("...: %w", err)`, `errors.Join` or an `Unwrap` method of their
own.

**What changed:** those extensions reach the error's `extensions` in the
response, as they already did for an `ExtendedError` returned by a resolver.
Before, the error had no `extensions`
([#62](https://github.com/gql-go/graphql/issues/62),
[#14](https://github.com/gql-go/graphql/issues/14)). When several errors in
the chain have extensions, the outermost one's are used. An error passed to
`gqlerrors.FormatError` gets them the same way.

**How to adjust:** nothing, unless a client relied on those errors having no
`extensions`.

## `VisitInParallel` resumes a visitor after a skipped node that another edits

**Who is affected:** code that combines visitors with `visitor.VisitInParallel`,
directly or as custom rules passed to `ValidateDocument`, where one visitor
returns `ActionSkip` for a node and another visitor edits that node with
`ActionUpdate`: replacing or removing it when entering it, or updating it when
leaving it before the skipping visitor's turn.

**What changed:** the visitor that skipped the node resumes after it, at the
next node. Before, `VisitInParallel` cleared a skip only when the skipped node
itself was left, compared by identity, and only if no earlier visitor had
returned an update for it on leave; a replaced or removed node never matched,
and that visitor got no further calls for the rest of the visit
([#268](https://github.com/gql-go/graphql/pull/268)). The built-in validation
rules do not edit nodes and are not affected.

**How to adjust:** nothing, unless a visitor relied on getting no calls after
such a node.

## Descriptions that a block string would change print as strings

**Who is affected:** code that prints SDL with `printer.Print`, or compares its
output, for descriptions with leading or trailing blank lines, indentation
common to every line, a carriage return or a control character.

**What changed:** such a description prints as a string with escapes, such as
`"\nleading newline"`, instead of a block string. The parser normalizes block
strings, so the printed description used to change when parsed again, and a
control character made the printed document fail to parse
([#86](https://github.com/gql-go/graphql/issues/86)). Other descriptions still
print as block strings.

**How to adjust:** update snapshots of printed SDL that contain such
descriptions.

