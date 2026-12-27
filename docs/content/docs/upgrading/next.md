---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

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
