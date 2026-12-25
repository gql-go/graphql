---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

### AddFieldConfig rejects a field whose type is in the wrong position

**Who is affected:** code that calls `AddFieldConfig` on an object, interface
or input object with a field whose type the specification does not allow
there: an input object as the type of an object or interface field, an object
as the type of an argument, or an output type as the type of an input field.

**What changed:** `AddFieldConfig` leaves such a field out and records the
error that `NewSchema` reports for it, such as `The type of Query.s must be
Output Type but got: PositionInput.`, which `Error` returns until a valid
field with the same name replaces it. Until then, a later `NewSchema` or
`AppendType` with the type fails with that error. A
schema built before the call keeps working without the field: a request for
a newly rejected field fails validation instead of reaching a field that
cannot be completed, and if the rejected field would have replaced one of the
same name, the original field stays available.
Before, the field was added; `NewSchema` rejected it when the call came
first, and a schema built before served the field and failed only when its
value was completed.

**How to adjust:** give the field a type that is valid in its position. Code
that calls `AddFieldConfig` only with valid fields, from `init` or later, is
not affected.

### A batch resolver that appends to its calls no longer changes other calls

**Who is affected:** a field with `MaxBatch` whose `BatchResolve` appends to
the slice of calls it receives.

**What changed:** each call of the batch resolver receives a slice whose
capacity ends with its calls, so an `append` copies them instead of writing
over the first calls of the next part of the batch. Before, those calls
could resolve with what the append wrote, such as the `Source` of another
call.

**How to adjust:** nothing.
