---
title: Schema
description: "Build a GraphQL schema in Go code: objects, interfaces, unions, enums, input objects, custom scalars, directives and metadata."
weight: 3
---

A schema describes what clients can ask for. In this library it is built in Go
code: each GraphQL type is a value created with a constructor, and
`graphql.NewSchema` checks them and ties them to the root operation types.

| Kind         | Constructor             | Used for |
|--------------|-------------------------|----------|
| Object       | `graphql.NewObject`, or `graphql.ObjectOf` from a struct | Named sets of fields, and the `Query`, `Mutation` and `Subscription` roots. |
| Interface    | `graphql.NewInterface`  | Fields shared by several object types. |
| Union        | `graphql.NewUnion`      | A value that is one of several object types. |
| Enum         | `graphql.NewEnum`       | A fixed set of values. |
| Input object | `graphql.NewInputObject`| Structured arguments. |
| Scalar       | `graphql.NewScalar`     | Leaf values. `Int`, `Float`, `String`, `Boolean`, `ID` and `DateTime` are built in. |
| List         | `graphql.NewList`       | A list of another type. |
| Non-null     | `graphql.NewNonNull`    | A type that is never `null`. |

The guides in this section explain each kind, and the
[API reference](https://pkg.go.dev/github.com/gql-go/graphql) documents every
constructor and configuration option.

{{< cards >}}
  {{< card link="objects-and-fields" title="Objects and fields" icon="cube" subtitle="Object types, fields, arguments, lists and non-null, types that refer to each other, and the schema." >}}
  {{< card link="interfaces-and-unions" title="Interfaces and unions" icon="collection" subtitle="Abstract types, choosing the object type of a value, listing implementations, and querying with fragments." >}}
  {{< card link="enums" title="Enums" icon="view-list" subtitle="Named values mapped to Go values, enum fields and arguments, and deprecated values." >}}
  {{< card link="input-objects" title="Input objects" icon="pencil-alt" subtitle="Structured arguments, reading and decoding them, literals and variables, and mutations." >}}
  {{< card link="custom-scalars" title="Custom scalars" icon="hashtag" subtitle="The built-in scalars, and defining your own with Serialize, ParseValue and ParseLiteral." >}}
  {{< card link="directives" title="Directives" icon="at-symbol" subtitle="@include, @skip and @deprecated, declaring custom directives, and acting on them in resolvers." >}}
  {{< card link="metadata" title="Metadata" icon="tag" subtitle="Values of your own on types, fields and arguments, for generic resolvers and middleware." >}}
  {{< card link="objects-from-structs" title="Objects from structs" icon="duplicate" subtitle="Object types derived from Go structs, with names, descriptions and nullability from tags." >}}
  {{< card link="inputs-from-structs" title="Inputs and arguments from structs" icon="document-duplicate" subtitle="Input objects and field arguments derived from Go structs, decoded back by ArgsAs." >}}
  {{< card link="scalars-from-types" title="Scalars and enums from Go types" icon="variable" subtitle="Custom scalars and enums for Go types in derived types, ready or derived from the Go type." >}}
{{< /cards >}}
