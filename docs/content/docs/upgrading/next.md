---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## `PlanCache` entries are shared by copies of a schema

**Who is affected:** code that calls `PlanCache.Get` with the addresses of
different copies of one schema, that calls `Schema.AppendType` on a schema
whose queries are cached, or that caches with `Normalize` queries with enum
or custom scalar literals.

**What changed:** an entry is reused for copies of the schema it was planned
against that have the same extensions, not only for the same
`*graphql.Schema` pointer, and an entry planned before `AppendType` changed
the schema is not reused, so the query is validated again against the new
types ([#33](https://github.com/gql-go/graphql/issues/33)). Before, every
lookup through the address of another copy missed, and a query rejected
before `AppendType` stayed rejected. With `Normalize`, an enum literal becomes
a synthetic variable holding the name of its value, as a client would send
it, instead of its internal value, which `ExecutePlan` coerced again as a
variable and rejected; literals of custom scalars, or of lists and input
objects that hold one, stay in the document, since a scalar's `ParseValue`
need not accept what its `ParseLiteral` returns. So `PlanResult.SynthArgs`
holds an enum's name where it held its internal value.
Results are the same, except that a query that `AppendType` made valid, or
one with an enum literal, now succeeds; `HitsMisses` counts more hits for
copies, one miss per cached query after `AppendType`, and one entry per
distinct custom scalar literal.

**How to adjust:** nothing, unless a metric depends on those counts.
