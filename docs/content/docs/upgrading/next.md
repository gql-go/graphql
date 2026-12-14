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
