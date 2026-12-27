---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

### The errors raised before `data` becomes null are reported

**Who is affected:** clients, tests and extensions that read the errors of a
result whose `data` is `null` because a non-null field failed and no value
above it is nullable.

**What changed:** the errors of the fields that failed before it are in
`errors`, in the order they were raised, before the error of the non-null
field. Before, only the last one was reported. `data` does not change, and the
fields after the failing one are still not resolved.

**How to adjust:** find the error that made `data` null by its `path`, not by
its position; it is not the first one when another field failed before it.
