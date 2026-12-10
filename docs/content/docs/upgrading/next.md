---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Non-null arguments and input fields with a default value are optional

**Who is affected:** schemas with a non-null argument, of a field or a
directive, or a non-null input object field, that has a `DefaultValue`, and
clients or tests that rely on the error for omitting it.

**What changed:** such an argument or field is optional, as the specification
requires and `graphql-js` does
([#59](https://github.com/gql-go/graphql/issues/59)). Omitting it, in the query
or in a variable holding an input object, applies the default; before,
validation failed with `Field "books" argument "limit" of type "Int!" is
required but not provided.` or `In field "format": Expected "String!", found
null.`. A nullable variable, such as `$l: Int`, may be passed to it, and the
default applies when the variable is not sent and declares no default of its
own; before, validation failed with
`Variable "$l" of type "Int" used in position expecting type "Int!".`. A
`null` literal is still a validation error. A variable sent as `null` gets a
default by default, as for other arguments, and is a field error in spec mode. A
non-null argument or field without a default is still required.

**How to adjust:** nothing, unless something relied on those errors. Remove
`DefaultValue` from a non-null argument or field that must stay required.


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

**Who is affected:** structs with a field tagged with a `name:` in its `gql`
tag and also `json:"-"` or `graphql:"-"`, when they are derived with
`ObjectOf`, `InputOf` or `ArgsOf`, decoded with `ArgsAs`, or the source of a
type written by hand that uses the default resolver.

**What changed:** such a field is part of the derived types under that name,
so `ArgsOf` adds it as an argument, which is required when its type derives
as non-null; `ArgsAs` decodes the argument of that name into it, and the default resolver
reads it for a field of that name, as a name in the `graphql` tag already
made them do. Before, the field was left out, and the default resolver gave
another struct field that matched the name, by its Go name or `json` tag, or
`null` when none did. A `json:"-"` tag still hides the field from
`encoding/json`. A struct that looks like a database null type, with a
`Valid bool` and one other field, a `Value` method, and a `Scan` method on it
or on its pointer, derives as the type of that other field, such as `String`
or `[String!]`, once neither of its fields is left out; before, it derived as
an object type. When the name is also the name of
another field of the struct, such as `Token` next to
`` Secret string `json:"-" gql:"name:token"` ``, the type is invalid and the
schema fails to build. The `graphql` tag is deprecated in favour of the `gql`
tag, which now does all it does
([#271](https://github.com/gql-go/graphql/issues/271)).

**How to adjust:** `gql:"-"` in place of the name restores the previous
behaviour in every case above. To keep the field in object types only, add
the option `noinput` to the name, as in `gql:"name:secret;noinput"`, which
also keeps a struct that looks like a database null type an object type; it
does not fix a clash of names, which object types still have, and it cannot
go with an operation token such as `create` or `key`, nor with a field that
`TypeRegistry.KeyField` reports as a key. For a new argument that operations
do not send, make the field's type a pointer or an `Optional` and remove a
`!` from its `gql` tag; a key of an update stays required whatever its type.
For a type written by hand, give the GraphQL field its own `Resolve` if it
must read another struct field.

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


## Validation errors give the index of the invalid list element

**Who is affected:** code or clients that read the `In element #N` lines of
validation errors for a list argument or variable with invalid elements.

**What changed:** `N` is the zero-based index of the element in the list, as
in `graphql-js`, so `["x", 1, "y", 2]` for `[String]` reports `#1` and `#3`.
Before, `N` was the position of the message among the element's own messages,
counted from one, so every invalid scalar element was reported as `#1`
([#118](https://github.com/gql-go/graphql/issues/118)).

**How to adjust:** update code or tests that match these messages.

## `Int` and `Float` accept `json.Number`

**Who is affected:** resolvers that return a `json.Number` or a
`*json.Number` for an `Int` or `Float` field, such as a value read from a map
decoded with `json.Decoder.UseNumber`, and requests whose variables are
decoded that way.

**What changed:** such a value serializes as its number, and a variable with
one is accepted. `Int` takes it only when its decimal value is exactly an
integer in the signed 32-bit range, so `"1.0"` and `"1e2"` are accepted and
`"1.5"` and `"1.0000000000000001"` are not; `Float` takes any finite value.
Before, the field resolved to `null` and the variable was rejected as an
invalid value ([#115](https://github.com/gql-go/graphql/issues/115)).

**How to adjust:** remove conversions of `json.Number` added in resolvers or
before execution to work around it. A field that relied on getting `null`
for such a value now gets the number.
