---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Operations, fragments and variable definitions take descriptions

**Who is affected:** code that parses documents with a string before an
operation, a fragment or a variable definition, such as
`"Lists books." query { books { title } }`, and code that compares the
syntax error of a description before a shorthand query.

**What changed:** the parser accepts these descriptions, as the September 2025
edition of the specification allows, into the new `Description` field of
`ast.OperationDefinition`, `ast.FragmentDefinition` and
`ast.VariableDefinition`, and the printer prints them back; they were syntax
errors. Execution ignores them. A description before a shorthand query,
`"d" { f }`, is still an error, now with `graphql-js`'s message
`Unexpected description, descriptions are not supported on shorthand queries.`
at the description instead of `Unexpected {` at the brace ([#30](https://github.com/gql-go/graphql/issues/30)).

**How to adjust:** nothing, unless code relies on such documents failing to
parse.

## `@deprecated` applies to arguments and input fields

**Who is affected:** code that snapshots or compares introspection results,
and code that validates SDL documents with `@deprecated` on an argument or an
input field.

**What changed:** `graphql.DeprecatedDirective` lists the locations
`ARGUMENT_DEFINITION` and `INPUT_FIELD_DEFINITION`, as in the September 2025
edition of the specification and in `graphql-js`, so introspection reports
them and validation accepts `@deprecated` there; it reported
`Directive "deprecated" may not be used on ARGUMENT_DEFINITION.` before.
`__InputValue` has the new fields `isDeprecated` and `deprecationReason`, and
`__Field.args`, `__Directive.args` and `__Type.inputFields` take
`includeDeprecated` ([#28](https://github.com/gql-go/graphql/issues/28)).

**How to adjust:** update introspection snapshots once.

## `SpecifiedDirectives` includes `@oneOf`

**Who is affected:** code that snapshots or compares introspection results
or validation errors, code that ranges over `graphql.SpecifiedDirectives`, and
a schema that declares its own directive named `oneOf` next to
`graphql.SpecifiedDirectives`.

**What changed:** `graphql.SpecifiedDirectives` includes `@oneOf`, the
directive of OneOf input objects in the September 2025 edition of the
specification, as `graphql-js` does, so `__schema { directives }` lists it
after `@specifiedBy`. `__Type` has the new field `isOneOf`
([#27](https://github.com/gql-go/graphql/issues/27)). Validation knows the
directive: `{ book @oneOf }` fails with `Directive "oneOf" may not be used on
FIELD.` instead of `Unknown directive "oneOf".`, and `input X @oneOf { ... }`
in a document passed to `ValidateDocument` is no longer an unknown directive.
A schema that also declares its own `oneOf` directive gets the error `There
can be only one directive named "@oneOf".`

**How to adjust:** update introspection and validation snapshots once. For a directive of
your own named `oneOf`, list the built-in directives you keep instead of
appending `graphql.SpecifiedDirectives`, as shown for `@specifiedBy` in
[v0.18]({{< relref "v0.18#directive-names-are-unique-in-a-schema" >}}), or
use `InputObjectConfig.IsOneOf`.

## Mutation fields that return a function run in document order

**Who is affected:** mutations in which a resolver, of a top-level field or
of a field below one, returns a function (`func() (interface{}, error)`), when
the order in which those functions run matters, or when one of them relies on
the resolver of a later top-level field having already been called.

**What changed:** each top-level field of a mutation is completed before the
next one is resolved, as the specification requires and as `graphql-js` does:
its resolver is called, then the function it returned, if any, then the
functions of the fields below it
([#102](https://github.com/gql-go/graphql/issues/102)). Before, every
top-level resolver was called first and the functions afterwards, in an order
that followed the iteration of a map and so changed between executions: for
`mutation { c a b }` the functions ran as `c`, `a`, `b` most of the time and
in another order now and then. The errors of the top-level fields follow the
same order. When the failure of a function reaches a non-null top-level
field, or the context ends while a function runs, the top-level fields after
it are not resolved; before, their resolvers had already been called. When a function
below a nullable top-level field fails in a way that used to make the whole
`data` null, such as the function of a non-null field
([#411](https://github.com/gql-go/graphql/issues/411)), that top-level field
is null and the ones after it are resolved. Mutations in which no resolver
returns a function, and queries, are not affected.

**How to adjust:** nothing, unless a mutation resolver started work that the
function of an earlier field waited for. That work does not start until the
earlier field is complete; start it in the earlier field, or move the two
into one field.
