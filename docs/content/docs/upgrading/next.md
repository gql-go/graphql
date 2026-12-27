---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

### Arguments with a list or an input object are coerced once for each request

**Who is affected:** resolvers that change the contents of a list or an input
object in `p.Args`, when the operation writes the arguments of the field with a
variable, or when the schema uses `CoercionSpec`; and custom scalars whose
`ParseLiteral` returns another value each time.

**What changed:** the arguments of a field that hold a list, an input object or
a literal longer than 64 bytes, or that are more than 64, are coerced once for
each request, and the calls of the field, such as those for the items of a list
or for the places that spread its fragment, share their contents. Before, arguments with a variable,
and every argument with `CoercionSpec`, were coerced again for each call. Each
call still receives a `p.Args` map of its own, so adding, replacing or removing
an argument in it does not affect the others.

**How to adjust:** a resolver that changes the contents of its arguments copies
them first, with a copy of each nested value that it changes:

```go
ids := slices.Clone(p.Args["ids"].([]interface{}))
filter := maps.Clone(p.Args["filter"].(map[string]interface{}))
```

With concurrent resolvers the copy is required: calls that change the same map
at the same time end the program with `concurrent map writes`.

### ArgsAs decodes lists and input objects once for each request

**Who is affected:** resolvers that change the contents of a slice, a map or a
nested pointer that they get from `ArgsAs` or `ArgsAsGiven`, or as the
arguments of `TypedField` or the input of a registered operation; code that changes
the contents of a list or an input object of `p.Args` in place between two
calls of `ArgsAs`; and `Scan` and `UnmarshalText` methods with side effects.

**What changed:** a list, an input object or a string longer than 64 bytes is
decoded once for each request into the same Go type, and the calls that decode
it, such as those for the items of a list or for every field that uses the same
variable, share the result. Before, each call decoded it again. Each call still
receives a struct of its own, and a pointer in it points to a value of its own;
the contents of slices and maps, and the pointers inside nested values, are
shared.

**How to adjust:** copy a slice, a map or a nested value before changing it, as
with `p.Args`, always when resolvers run concurrently. To change an argument
before it is decoded, replace it in `p.Args` with a changed copy.

```go
args, err := graphql.ArgsAs[SearchArgs](p)
// ...
ids := slices.Clone(args.IDs)
slices.Sort(ids)
```

### CoercionSpec errors tell the place of an invalid value

**Who is affected:** code or clients that read the message of the field error
for a null in a non-null position inside an argument, in schemas that use
`CoercionSpec`.

**What changed:** the message tells the position of the value inside the
argument and the reason, as `graphql-js` 17 does, instead of the whole
argument. For `f(ids: [1, $id])` with `$id` null:

```text
Argument "ids" has invalid value at [1]: Expected variable "$id" provided to non-null type "Int!" not to be null.
```

Before, it was `Argument "ids" has invalid value [1, $id].`

**How to adjust:** update tests that compare the message.
