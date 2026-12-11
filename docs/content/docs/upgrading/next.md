---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Malformed type references are syntax errors

**Who is affected:** documents with a type reference that is not a named type
or a list type closed by `]`, in variable definitions or in the type system
language, such as `$v: ]`, `$v: [Int)` or a missing type, `$v: )`.

**What changed:** the parser rejects them with a syntax error at the token
that does not fit, such as `Expected Name, found ]` or `Expected ], found )`,
as `graphql-js` does. Before, some of them parsed into a type without a named
type, which made validation panic, and others, such as `[Int)`, parsed as if
the `]` were there ([GHSA-6xf6-p2mm-fj7p](https://github.com/gql-go/graphql/security/advisories/GHSA-6xf6-p2mm-fj7p)).

**How to adjust:** nothing for valid documents. Fix documents that relied on
the parser accepting a type reference without its closing `]`.
