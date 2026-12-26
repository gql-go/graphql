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

### Visitor edits apply to nodes held in interface-typed fields

**Who is affected:** code that calls `visitor.Visit` with a function that
returns `visitor.ActionUpdate` and a new node for a node held in a field of an
interface type, such as the value of an argument (`Argument.Value`), the type
inside a list or non-null type, or the value of an object field.

**What changed:** the edit replaces the node, as `graphql-js`'s `visit` does
and as the language tools guide describes. Before, such an edit was silently
ignored and the document kept the old node; edits of nodes in fields of a
concrete type, such as a `Name`, and of slice elements, such as an
`Argument`, already applied. With `CopyOnEdit`, edits of nodes nested under
such a field, such as the `Name` of a variable used as an argument value or
of a type inside a variable's type, were lost too and now apply. A returned
node that does not implement the field's interface still leaves the field as
it is.

**How to adjust:** nothing, unless the code relied on such an edit being
ignored: stop returning `ActionUpdate` for those nodes.

### Subscribe errors have the field's location and path

**Who is affected:** code or clients that read the errors of a subscription
whose field's `Subscribe` function returns an error or `nil, nil`, or whose
field's arguments fail to coerce, which happens with `CoercionSpec`.

**What changed:** the error has the subscription field's location and
`path`, with the field's response key, as a field error does and as
`graphql-js` reports it, for example:

```json
{"data":null,"errors":[{"message":"not allowed","locations":[{"line":1,"column":16}],"path":["onEvent"]}]}
```

Before, it had an empty `locations` list and no `path`. The message and the
extensions are unchanged. A `*gqlerrors.Error` that `Subscribe` returns is
kept as it is, with its own locations and path, as for field resolvers.
`OriginalError()` of the formatted error is now the located
`*gqlerrors.Error`, as for field errors, instead of the error `Subscribe`
returned.

**How to adjust:** code that told these errors apart by their missing location
or path, or that compares the whole error, as a snapshot test does, updates
the expected error. An error presenter that matches the `Subscribe` error
through `OriginalError()`, with a type assertion or `errors.As`, uses
`Cause()` instead, which reaches it for subscriptions and field errors alike:

```go
var denied *DeniedError
if errors.As(err.Cause(), &denied) {
	// ...
}
```

### A batch resolver that appends to its calls no longer changes other calls

**Who is affected:** a field with `MaxBatch` whose `BatchResolve` appends to
the slice of calls it receives.

**What changed:** each call of the batch resolver receives a slice whose
capacity ends with its calls, so an `append` copies them instead of writing
over the first calls of the next part of the batch. Before, those calls
could resolve with what the append wrote, such as the `Source` of another
call.

**How to adjust:** nothing.

### Visitor removals in fields that are not lists

**Who is affected:** code that calls `visitor.Visit` with a function that
returns `visitor.ActionUpdate` and `nil`, or a nil pointer to a node such as
`(*ast.Name)(nil)`, for a node held in a field that is not a list, such as
the value of an argument, the default value of a variable or the name of an
operation.

**What changed:** the node is removed: the field is left empty and `Visit`
returns the edited document, as the language tools guide describes and as
`graphql-js`'s `visit` does. Before, `Visit` returned a
`map[string]interface{}` in place of the node that held the field, so the
result was not an `ast.Node`. Removing a node from a list, such as an
argument or a selection, already worked. A nil pointer of a type that is not a
node, such as `(*string)(nil)`, is still a value, as any other value that is
not a node.

**How to adjust:** nothing, unless the code read that map: read the edited
node instead.

### A request whose context never ends runs on the caller's goroutine

**Who is affected:** code that calls `Do`, `Execute` or `ExecutePlan` without
a context, or with one that never ends, such as `context.Background()`, and
whose resolvers call `runtime.Goexit`, usually through `t.FailNow` or
`t.Fatal` in a test, or depend on which goroutine they run on.

**What changed:** such a request runs on the goroutine of its caller instead
of a new one, which makes small requests about three times as fast. A resolver
that calls `runtime.Goexit` therefore ends the goroutine that called `Do`, so
`t.Fatal` in a resolver stops the test. Before, `Do` returned a result with
`data` set to `null` and no error. With a context that may end, `Do` still
returns, and the result has the error `graphql: the resolver ended its
goroutine without returning`. An event of a subscription still runs in a
goroutine of its own, whatever the context: its result has the same error,
and the subscription goes on.

**How to adjust:** nothing, unless a resolver relies on ending only its own
request: return an error instead of calling `runtime.Goexit`.

### An object's interfaces error stays after its fields are defined again

**Who is affected:** code with an object whose `Interfaces` is of an
unknown type, or lists something that is not an interface, and that builds a
schema with it after the object's fields were defined again, for example
after an `AddFieldConfig`; and code with an object whose fields are invalid,
such as one without fields, that builds a schema with it after reading its
interfaces once its fields were read.

**What changed:** the error, such as `Unknown Object.Interfaces type: int`,
stays: `Error` returns it and every `NewSchema` or `AppendType` with the
object fails with it, as for an interface. An error of `ObjectOf`, such as a
struct with no field to derive, is still the one reported when the object
has both. Before, defining the fields again cleared the interfaces error, so
a later `NewSchema` accepted the object and ignored its `Interfaces`.

Likewise, defining the interfaces of an object no longer clears an error of
its fields, such as an object without fields, which `NewSchema` accepted when
its interfaces had been read after its fields.

**How to adjust:** give `Interfaces` a `[]*graphql.Interface` or a
`graphql.InterfacesThunk` that returns interfaces, and give every object at
least one valid field.

### Literal arguments of a cached plan are not shared between requests

**Who is affected:**

- Resolvers that change the contents of a list, an input object or a custom
  scalar's value, such as a map, in `p.Args`.
- Custom scalars whose `ParseLiteral` returns anything but a number, a string
  or a boolean, or that are used in a field that has a list, an input object or
  such a scalar among its literal arguments.

**What changed:** each request coerces such literals for itself, so a change
that a resolver makes to them is not seen by other requests. Before, a plan
that ran more than once kept one value, and every request with the same query
received it with the changes of the earlier ones. `ParseLiteral` runs once more
for each request for these arguments, in addition to validation and planning,
also without a plan cache.

Within one request, the calls of a field, such as those for the items of a
list, still share the value, as they share the value of a variable. A field of
a fragment that is spread in several places now shares it among those places
too. A default value, that of an input object's field included, is still the
one in the schema, shared by every request.

**How to adjust:** a resolver that changes the contents of its arguments copies
them first. A `ParseLiteral` that is slow or has side effects takes into
account that it runs one more time for each request.
