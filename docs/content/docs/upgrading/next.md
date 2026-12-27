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
above it is nullable, or because a resolver called `runtime.Goexit`.

**What changed:** the errors of the fields that failed before it are in
`errors`, in the order they were raised, before the error that made `data`
null. Before, only that one was reported. `data` does not change, and neither
does which fields are resolved.

**How to adjust:** find the error that made `data` null by its `path`, not by
its position; it is not the first one when another field failed before it. The
error of a `runtime.Goexit` has a `path` only when the resolver was concurrent
or part of a batch.

### A type definition without a block prints without one

**Who is affected:**

- Code that prints a type definition whose `Fields` or `Values` is nil, from
  `parser.ParseSDL` or built by hand.
- Code that tells a nil list from an empty one in the object, interface, enum
  and input definitions, or their extensions, that `parser.ParseSDL` returns.

**What changed:** `printer.Print` writes `type Foo` for such a definition, where
it wrote `type Foo {}`, which is not valid GraphQL and which `ParseSDL`
rejects. An empty list that is not nil still prints as `{}`. In the tree, the
list of a definition without a block is nil, where it was an empty list. The
same holds for interfaces, enums, input objects and their extensions, except
that an `ast.TypeSystemExtension` still prints without an empty block.

`parser.Parse` also accepts these definitions, such as `type Foo`, `enum E` and
`extend type Foo @d`, which were syntax errors, and still accepts `type Foo {}`.

**How to adjust:** test for an empty list with `len`, not by comparing with
nil. To print `{}`, set the list to an empty one.

### Errors of a result compare by their kind too

**Who is affected:** code, usually a test, that compares a
`gqlerrors.FormattedError` of a result, or the whole `Result`, with
`reflect.DeepEqual` against an error it built by hand.

**What changed:** an error of a result records its
[kind and rule]({{< relref "../execution/errors#kinds-of-error" >}}) in
unexported fields, which `reflect.DeepEqual` compares, so it differs from an
error built by hand with the same message, locations and path. The JSON of the
response and the exported fields are the same.

**How to adjust:** compare the JSON of the results, or the exported fields:

```go
got := result.Errors[0]
if got.Message != want.Message || !reflect.DeepEqual(got.Path, want.Path) {
	t.Errorf("got %v, want %v", got, want)
}
```

### Errors of MaxDepthRule and MaxAliasesRule match ErrLimit

**Who is affected:** code that uses `graphql.MaxDepthRule` or
`graphql.MaxAliasesRule` and checks errors with
`errors.Is(err, gqlerrors.ErrLimit)`.

**What changed:** the errors of the two rules match `gqlerrors.ErrLimit`, as
those of the other document limits do, and the new sentinels
`graphql.ErrMaxOperationDepth` and `graphql.ErrMaxAliases`. Before, they matched
neither.

**How to adjust:** nothing, unless the code must treat these errors apart from
the other limits: check the sentinel of the rule first.
