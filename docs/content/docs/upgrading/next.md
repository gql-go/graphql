---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

### Resolvers see the operation name of their own request with a normalizing plan cache

**Who is affected:** code that uses a `PlanCache` with `Normalize` set and
reads the name of the operation in a resolver, from `ResolveInfo.Operation`,
when requests select their single operation without passing
`OperationName`.

**What changed:** documents that differ only in the name of their operation,
such as `query Foo { a }` and `query Bar { a }`, keep cache entries of their
own. Before, the second request reused the entry of the first, and its
resolvers saw the name `Foo`.

**How to adjust:** nothing. A cache that serves many such documents holds one
entry for each name.
