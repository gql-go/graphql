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

## Documents and operations nested deeper than 1000 levels are rejected

**Who is affected:** code that parses documents nested deeper than 1000
levels, counting selection sets, list and object values and list types, and
operations that nest deeper than 1000 levels once their fragments are
expanded, counting each level of fields and each fragment spread or inline
fragment nested within a level.

**What changed:** the parser stops at 1000 levels with `Document contains more
than 1000 levels of nesting. Parsing aborted.` when `ParseOptions.MaxDepth` is
zero, in documents and in values parsed with `parser.ParseValue`, and an
operation nested deeper than 1000 levels fails with `Operation is
nested deeper than 1000 levels, counting fragment spreads.` and no `data`. The
error comes from validation in `Do` and `ValidateDocument` when the fields
rule that compares fragments goes that deep, and otherwise from planning, in
`PlanQuery`, `Execute`, `ExecutePlan`, `Subscribe` and `ExecuteSubscription`;
an operation with `@include` or `@skip` on a variable is planned when it runs,
so `PlanQuery` returns a plan and the error comes from `ExecutePlan`. Below a
field of an interface or union type, which is planned for each type the
request meets, the error is a field error of that field. Before, such
documents could exhaust the stack, which ends the process
([GHSA-cvhr-hrvp-7692](https://github.com/gql-go/graphql/security/advisories/GHSA-cvhr-hrvp-7692)).
The search for fragment cycles in validation no longer recurses once per
fragment; its results do not change.

**How to adjust:** nothing for real documents. To parse a deeper document,
such as generated data in a value, set `MaxDepth` above it or to a negative
value:

```go
doc, err := parser.Parse(parser.ParseParams{
	Source:  source,
	Options: parser.ParseOptions{MaxDepth: -1},
})
```

The limit on operations is fixed at 1000 levels and has no option.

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
