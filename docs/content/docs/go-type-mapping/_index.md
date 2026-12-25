---
title: Go type mapping
description: "Derive GraphQL objects, inputs, arguments, scalars and enums from Go types."
weight: 4
---

Use `ObjectOf` to expose a Go struct as an object. For values supplied by
clients, use `InputOf` for an input object or `ArgsOf` for field arguments.
To expose the lookup, list, page and connection queries of a model in one
call, use `RegisterQueries`, and `RegisterMutations` for its create, update,
patch and delete mutations. If a field uses a custom Go type, choose how to
represent it as a scalar or enum.

{{< cards >}}
  {{< card link="../schema/objects-from-structs" title="Objects from structs" icon="duplicate" subtitle="Object types derived from Go structs, with names, descriptions and nullability from tags." >}}
  {{< card link="../schema/inputs-from-structs" title="Inputs and arguments from structs" icon="document-duplicate" subtitle="Input objects and field arguments derived from Go structs, decoded back by ArgsAs." >}}
  {{< card link="../schema/queries-and-mutations" title="Queries and mutations from Go types" icon="search" subtitle="Lookup, list, page, connection, create, update, patch and delete fields of a model registered in one call, with typed handlers or shared resolvers." >}}
  {{< card link="../schema/scalars-from-types" title="Scalars and enums from Go types" icon="variable" subtitle="Custom scalars and enums for Go types in derived types, ready or derived from the Go type." >}}
{{< /cards >}}
