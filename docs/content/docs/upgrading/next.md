---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## A description on the schema definition parses

**Who is affected:** code that parses SDL with a description before the
schema definition, such as `"""The API""" schema { query: Query }`.

**What changed:** it parses, as the October 2021 edition of the
specification allows, into `ast.SchemaDefinition.Description`, and prints
back the same way. It was a syntax error
([#26](https://github.com/gql-go/graphql/issues/26)).

**How to adjust:** nothing.

## `__Schema` has a `description` field

**Who is affected:** code that snapshots or compares full introspection
results, such as schema exporters and snapshot tests.

**What changed:** the `__Schema` introspection type has a nullable
`description: String` field, as in the October 2021 edition of the
specification. It is `null` unless `SchemaConfig.Description` is set
([#26](https://github.com/gql-go/graphql/issues/26)).

**How to adjust:** update introspection snapshots once.

## Conflicts through nested fragments are reported

**Who is affected:** clients that send a document in which a field and a field
of a fragment spread inside another fragment share a response name but cannot
be merged, such as `{ dog { x: name ...A } }` with `fragment A on Dog { ...B }`
and `fragment B on Dog { x: nickname }`.

**What changed:** validation reports the conflict, `Fields "x" conflict
because name and nickname are different fields`, as it already did without
the intermediate fragment and as `graphql-js` does
([#312](https://github.com/gql-go/graphql/issues/312)). Before, such a
document was accepted and the response held only one of the two fields under
`x`.

**How to adjust:** give the fields different aliases, so that the response
holds both.

## "Did you mean" suggestions are those of `graphql-js`

**Who is affected:** clients or tests that compare the full message of a
validation error that suggests names, such as `Cannot query field "x" on type
"Query". Did you mean ...?`.

**What changed:** which names are suggested follows `graphql-js`: names are
compared without case, a name that differs only in case is the closest, and a
name is suggested when at most about 40% of the input has to change to reach
it ([#326](https://github.com/gql-go/graphql/issues/326)). Before, the
comparison was case-sensitive, did not count a swap of two adjacent
characters as one change, and accepted changes of up to half the longer name,
so long names got suggestions that shared little with them and short ones
fewer. Only the suggestions in the messages change; no document is
accepted or rejected differently.

**How to adjust:** nothing, unless a test expects the old suggestions; update
it to the new message.
