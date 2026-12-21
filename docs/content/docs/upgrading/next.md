---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Functions in named map sources are called

**Who is affected:** code that calls `DefaultResolveFn` with a named map, or
a map with named string keys, whose interface-valued field holds a
`func() interface{}`.

**What changed:** the resolver calls the function and returns its result, as
it does for `map[string]interface{}`. It previously returned the function
itself ([#368](https://github.com/gql-go/graphql/issues/368)).

**How to adjust:** callers that used the returned function directly should use
the returned value instead.

## Parsing leaves the source unchanged

**Who is affected:** code that reads `Source.Body`, or `Loc.Source`, after
parsing a document with an escaped triple quote, `\"""`, in a block string.

**What changed:** the lexer replaced the backslash of `\"""` with a quote in
the source body it was given, so the body, and the source lines that syntax
errors quote, no longer matched the document. It leaves the body as it is
([#434](https://github.com/gql-go/graphql/issues/434)); the block string's
value is the same.

**How to adjust:** nothing.

## Unicode escapes in strings follow the specification

**Who is affected:** code that parses strings with `\u{...}` escapes, with
escaped surrogate pairs such as `"\uD83D\uDE00"`, or with an escaped surrogate
on its own, such as `"\uD83D"`.

**What changed:** as the September 2025 edition of the specification and
`graphql-js` define them ([#31](https://github.com/gql-go/graphql/issues/31)):

- `\u{1F600}` escapes a character by its code point; it was a syntax error.
- An escaped surrogate pair is the character it encodes; it gave two
  replacement characters, U+FFFD.
- An escaped surrogate that is not part of a pair is a syntax error, such as
  `Invalid character escape sequence: \uD83D`; it gave a replacement
  character.

**How to adjust:** send the character, or escape it as a pair or as
`\u{...}`, instead of an unpaired surrogate.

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
it are not resolved; before, their resolvers had already been called. When the
function of a non-null field fails below a nullable value, the top-level
fields after it are resolved, as described in
[the entry below](#a-non-null-field-whose-function-fails-nulls-its-nearest-nullable-parent).
Mutations in which no resolver returns a function, and queries, are not
affected.

**How to adjust:** nothing, unless a mutation resolver started work that the
function of an earlier field waited for. That work does not start until the
earlier field is complete; start it in the earlier field, or move the two
into one field.

## A field node shared between two places is checked in each

**Who is affected:** code that builds a document by hand, rather than with
the parser, and puts the same `*ast.Field` in two places of different types,
such as two inline fragments or two fragments, then validates it.

**What changed:** `OverlappingFieldsCanBeMergedRule` compares the field in
each place it appears, so a field that returns different types in the two
places, such as `size` of type `Int` on `Dog` and `String` on `Cat`, is
reported as a conflict, as comparing every pair of fields, and `v0.8.1`,
always did. Before, the rule's faster check met the node once, kept the
first, and accepted the document. Documents from the parser never share a
node and are not affected.

**How to adjust:** nothing, unless such a document must be accepted; build
each field node once for each place it appears.

## Functions returned by resolvers are called in document order

**Who is affected:** code in which resolvers return a function
(`func() (interface{}, error)`), when it depends on the order in which the
functions of fields at the same depth are called, or compares the `errors` of
a result in which more than one of them failed.

**What changed:** the functions are still called one level of the result
after the other, those nearer the root first. In a level, they are called in
the order of their fields in the document and of their items in a list
([#35](https://github.com/gql-go/graphql/issues/35)); before, that order
followed the iteration of a map and so changed between executions, and the
errors the functions returned were in `errors` in that same order. Below a
top-level field of a mutation, the functions used to be called depth-first,
each with everything below it before the next; they are called level by
level, as in a query. A function that a scalar serializes to and that returns
another function is called until a value comes back; the inner function used
to be left in the result, which then failed to encode as JSON.

**How to adjust:** nothing for code that did not rely on an order. Update
snapshots of `errors` once: the order no longer varies.

## A non-null field whose function fails nulls its nearest nullable parent

**Who is affected:** code in which the resolver of a non-null field, or of a
field with non-null fields between it and the nearest nullable one, returns a
function (`func() (interface{}, error)`) that fails or returns `nil`, and
code with a scalar whose `Serialize` returns a function that panics, or a map
or list that holds one.

**What changed:** the failure puts `null` in the nearest nullable value above
the field, the rest of `data` is kept and `errors` has every error of the
request, as when the resolver fails without returning a function, as the
specification requires and as `graphql-js` does
([#411](https://github.com/gql-go/graphql/issues/411)). Before, the whole
`data` was `null`, and `errors` had only that error. For `{ book { title }
shelf }`, where `book` is nullable and the function of `title`, a `String!`,
fails:

```json
{"data": {"book": null, "shelf": "A"}, "errors": [{"message": "...", "path": ["book", "title"]}]}
```

where it was `{"data": null, "errors": [...]}`. The functions in a value
replaced by `null` this way are not called; the other functions of the
request are, where none was called after such a failure before. `data` is
still `null` when every value from the field up to the root is non-null. A
function that a scalar serialized to and that panics, alone or in a map or
list, fails its field in the same way, and its error has the path and the
location of the field; before, the panic made `data` `null` whatever the type
of the field, and the error had neither.

**How to adjust:** nothing for code that checks `errors`. Code that took a
`null` `data` as the sign of such a failure reads `errors` instead.

## `Int` literals outside the signed 32-bit range fail validation

**Who is affected:** clients that write an `Int` literal past
`-2147483648..2147483647` in a document, such as `{ x(a: 2147483648) }`;
code that calls `graphql.Int.ParseLiteral` with one; scalars derived from a
Go integer type, such as `type Money int64` through `ConfigureType`, which parse
as `Int` does; code that runs `Execute` on a document it did not validate;
and schemas derived from Go types whose integer field has a `default:` past
that range in its `gql` tag, such as `gql:"?;default:5000000000"` on an
`int64`.

**What changed:** `Int.ParseLiteral` returns `nil` for such a literal, so
validation reports `Argument "a" has invalid value 2147483648.`, as the
specification requires and as `graphql-js` does
([#288](https://github.com/gql-go/graphql/issues/288)). Before, on a 64-bit
platform, the resolver got the value, while a variable with the same value
was already rejected by `ParseValue`; through a `PlanCache` with
`Normalize`, the request already failed, with `Variable "$__pcv0" got
invalid value 2147483648.`, and now gets the validation error. A variable
default in the document, such as `query ($v: Int = 2147483648)`, fails with
`Variable "$v" has invalid default value: 2147483648.` A scalar derived from
a Go integer type rejects such a literal too, as it already rejected a
variable with that value. `Execute` on a document that was not validated
gives the argument its default, or leaves it out of `p.Args`, with no error;
before, the resolver got the value. A tag default past the range makes
`ObjectOf`, `InputOf` or `ArgsOf`, and so `NewSchema`, return an error.

**How to adjust:** send a value that fits, or declare the argument with a
scalar of your own for larger integers, such as one backed by `int64` or a
string; give a tag default a value in range, or the field such a scalar.
Validate a document with `ValidateDocument` before `Execute` to report such
a literal.

## A subscription must select one root field, without `@skip` or `@include`

**Who is affected:** clients that send a subscription with more than one
root field, or with a root field of introspection, such as
`subscription { a b }` or `subscription { __typename }`; clients that put
`@skip` or `@include` on the root selections of a subscription, directly or
through a fragment, such as `subscription ($b: Boolean!) { a @include(if: $b) }`;
and code that ranges over `graphql.SpecifiedRules`.

**What changed:** `SingleFieldSubscriptionsRule` joins
`graphql.SpecifiedRules`, as the "Single Root Field" rule of the September
2025 edition of the specification requires and as `graphql-js` does
([#150](https://github.com/gql-go/graphql/issues/150),
[#438](https://github.com/gql-go/graphql/issues/438)). Such a document fails
validation:

- `@skip` or `@include` on a root selection, whatever its argument, fails
  with ``Anonymous Subscription must not use `@skip` or `@include` directives
  in the top level selection.``, or `Subscription "S" must ...` for a named
  operation, at the directives. Before, a subscription with a single root
  field ran as the directive decided, and one left with no root field failed
  when it executed.
- More than one root field fails with `... must select only one top level
  field.`, at the fields past the first. Before, it passed validation and
  failed when it executed, with `Subscription must select exactly one top
  level field.` at the selection set.
- No root field, such as through a fragment on another type, fails with
  `... must select one top level field.` at the selection set.
- A root field of introspection fails with `... must not select an
  introspection top level field.`

`@skip` and `@include` below the root field, such as
`subscription { book { title @skip(if: $b) } }`, are not affected.
`ExecuteSubscription`, which does not validate, still reports a number of
root fields other than one with the execution error above.

**How to adjust:** send one subscription operation for each root field,
without `@skip` or `@include` on it. To choose among root fields, write one
operation for each in the document, such as
`subscription A { a } subscription B { b }`, and pick it with `operationName`
instead of a variable.

## Executable documents reject type system definitions

**Who is affected:** clients that send type system definitions or extensions
to `graphql.Do` or `graphql.Subscribe`, and callers that validate SDL with the
default `graphql.SpecifiedRules`.

**What changed:** `ExecutableDefinitionsRule` joins `graphql.SpecifiedRules`,
as the specification's "Executable Definitions" requires and as `graphql-js`
does ([#155](https://github.com/gql-go/graphql/issues/155)). Validation
reports an error at each type system definition or extension, up to the
validation error limit: `type Query { title: String }` produces
`The "Query" definition is not executable.` Before, such a document passed
validation and failed in execution with `GraphQL cannot execute a request
containing a ObjectDefinition`, without a location.

**How to adjust:** send only operations and fragments in requests. To check
SDL, use [`graphql.ValidateSDL`]({{< relref "../execution/validation#validating-sdl" >}}).

## String values are printed with GraphQL escapes

**Who is affected:** code that snapshots or compares the output of
`printer.Print`, `PrintSchema` or introspection `defaultValue` when a string
contains control characters (such as `\a`, `\v`, `\x00` or `\x08`) or
non-ASCII whitespace/format characters (such as U+00A0 or U+FEFF).

**What changed:** `printer.Print` now escapes `*ast.StringValue` nodes using
GraphQL string escape rules instead of Go's `strconv.Quote`, so printed strings
are valid GraphQL literals (for example, `\a` prints as `\u0007` and `\x08` as
`\b` instead of Go-only escapes that the GraphQL parser rejects).

**How to adjust:** update snapshots that contain affected characters once.
