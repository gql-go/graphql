---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

### A batch resolver that appends to its calls no longer changes other calls

**Who is affected:** a field with `MaxBatch` whose `BatchResolve` appends to
the slice of calls it receives.

**What changed:** each call of the batch resolver receives a slice whose
capacity ends with its calls, so an `append` copies them instead of writing
over the first calls of the next part of the batch. Before, those calls
could resolve with what the append wrote, such as the `Source` of another
call.

**How to adjust:** nothing.
