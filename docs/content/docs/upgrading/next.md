---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Conditionless inline fragments work below wrapped fields

**Who is affected:** clients whose queries use inline fragments without a type
condition under a non-null or list field.

**What changed:** validation uses the field's named type for the fragment's
inherited type, so these valid selections are accepted.

**How to adjust:** nothing. Explicit type conditions are still checked for
overlap as before.
