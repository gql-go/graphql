---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Validation stops after 100 errors

**Who is affected:** clients or tests that rely on every error of a document
with more than 100 validation errors.

**What changed:** validation reports the first 100 errors and then stops, with
one more error, `Too many validation errors, error limit reached. Validation
aborted.`, as `graphql-js` does. Before, it reported every error, so a small
document could produce a response of megabytes.

**How to adjust:** nothing, unless the full list is needed. To raise the
limit, or to remove it for documents from trusted sources, set
`ValidationOptions.MaxErrors`:

```go
result := graphql.Do(graphql.Params{
	Schema:            schema,
	RequestString:     document,
	ValidationOptions: graphql.ValidationOptions{MaxErrors: -1},
})
```

See [Validation limits]({{< relref "../validation#validation-limits" >}}).

## `AddExtensions` on a copy of a schema keeps the other copies' extensions

**Who is affected:** code that copies a `graphql.Schema` value and calls
`AddExtensions` on more than one copy.

**What changed:** each copy keeps the extensions added to it. Before, copies
whose extensions shared spare capacity, as a `SchemaConfig.Extensions` slice
with room left gives them, wrote into the same array, so the extension added
to the last copy replaced the one added to the others.

**How to adjust:** nothing.

## `PlanCache` entries are shared by copies of a schema

**Who is affected:** code that calls `PlanCache.Get` with the addresses of
different copies of one schema, that calls `Schema.AppendType` on a schema
whose queries are cached, that keeps a plan `Get` returned and calls
`AddExtensions` on its schema before running it, or that caches with
`Normalize` queries with enum or custom scalar literals.

**What changed:** an entry is reused for copies of the schema it was planned
against that have the same extensions, not only for the same
`*graphql.Schema` pointer, and an entry planned before `AppendType` changed
the schema is not reused, so the query is validated again against the new
types ([#33](https://github.com/gql-go/graphql/issues/33)). Before, every
lookup through the address of another copy missed, and a query rejected
before `AppendType` stayed rejected. A plan runs with the extensions its
schema had when it was planned: an `AddExtensions` on the caller's schema
afterwards no longer reaches a plan already made, cached or kept by the
caller. `Get` returns its own copy of cached errors, so changing them no
longer changes what later calls get. With `Normalize`, an enum literal becomes
a synthetic variable holding the name of its value, as a client would send
it, instead of its internal value, which `ExecutePlan` coerced again as a
variable and rejected; literals of custom scalars, or of lists and input
objects that hold one, stay in the document, since a scalar's `ParseValue`
need not accept what its `ParseLiteral` returns. So `PlanResult.SynthArgs`
holds an enum's name where it held its internal value. Also with
`Normalize`: synthetic variable names skip every variable name the query
declares or uses, so a query that uses `$__pcv0` no longer has it defined,
or redefined, by a synthetic one; an input object literal with a repeated
field, or that omits a required one, stays in the document, so validation
rejects it as it does without a cache; and cached validation errors are
reused only for the query text that produced them, since their locations
depend on its layout.
Results are the same, except that a query that `AppendType` made valid, or
one with an enum literal, now succeeds, and that a query with an undefined
variable or a malformed input literal is now rejected; `HitsMisses` counts
more hits for copies, one miss per cached query after `AppendType`, and one
entry per distinct custom scalar literal.

**How to adjust:** nothing, unless a metric depends on those counts. To run
extensions added after a plan was made, call `Get` again for a new plan.
