---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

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
