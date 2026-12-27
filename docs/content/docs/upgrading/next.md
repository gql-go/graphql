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

### Patch inputs take whole list items and whole struct keys

**Who is affected:** schemas with an input of `graphql.Patch`, from `ArgsOf`,
`InputOf` or `RegisterMutations`, whose model has a list of structs or a key
whose type is a struct.

**What changed:** the items of a list, and a struct key, have in a patch the
input they have in an update, with the same required fields. Before, all their
fields were optional. A list is written as a whole, so a field that a client
left out of an item was stored as its zero value, without an error, and a part
of a key could select another record.

```graphql
# Before
patchOrder(id: Int!, lines: [PatchLineInput!]): Order
# Now
patchOrder(id: Int!, lines: [UpdateLineInput!]): Order
```

A nested input outside a list, such as `address: PatchAddressInput`, does not
change: a patch writes only the fields it gives.

**How to adjust:**

- Clients send whole items. An operation that declares a variable as
  `[PatchLineInput!]` changes it to `[UpdateLineInput!]`, even when it already
  sends whole items.
- Clients send every required field of a struct key, and an operation that
  declares a variable as `PatchOrderKeyInput!` changes it to
  `UpdateOrderKeyInput!`.
- A resolver that merges partial items, reading `p.Args`, keeps a field of the
  item optional with `gql:"create;update?"`. It is then optional in updates
  too.
- An `InputOfConfig` with `Operation: graphql.Patch`, for a type used only in
  lists or as a key, moves to `graphql.Update`.

### CoercionSpec rejects variables of another JSON type

**Who is affected:** schemas with `Coercion.Mode` set to `CoercionSpec`, when
clients send a variable of a built-in scalar with a value of another JSON type,
such as `"3"` or `3.5` for an `Int`, `3` for a `String` or `1` for a `Boolean`,
or send `null` for a variable that a `@skip` or `@include` directive uses. The
default mode, `CoercionLegacy`, does not change. With `CoercionReport`,
`OnDifference` receives these values too.

**What changed:** the request is rejected before any resolver runs, as the
specification and `graphql-js` do. Before, the value was converted, and the
directive received the default of the variable, as in the default mode.

The directives are checked before the execution, where `graphql-js` evaluates
them as it goes. So a `null` variable also rejects the request when its
directive is below a field that would resolve to `null`, or on another spread
of a fragment that the same selections already spread.

```text
Variable "$pages" got invalid value "3".
Expected type "Int", found "3".
```

**How to adjust:**

- Before upgrading a schema in spec mode to production, run it for a while with
  `CoercionReport`: `OnDifference` tells the requests that would be rejected,
  with the new kind `CoercionValueRejected`, or `CoercionNullRejected` for the
  directives, and the name of the variable in the new field `Variable`. It also
  keeps the legacy values in `p.Args`, so do it where the resolvers accept them.
- Fix the clients that send them. Until then, `CoercionLegacy` keeps the old
  behaviour, with its other rules.
- An `OnDifference` that reads `Path` or `FieldName` handles an empty one: it is
  empty when `Variable` is set.
