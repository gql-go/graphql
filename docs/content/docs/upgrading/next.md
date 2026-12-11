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
zero, and an operation nested deeper than 1000 levels fails with `Operation is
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
