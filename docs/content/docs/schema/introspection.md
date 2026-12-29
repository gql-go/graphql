---
title: Introspection
description: "Query the schema from a client and discover fields, arguments and concrete types."
weight: 7
---

A client can discover the shape of a GraphQL API with an ordinary query.
Send the examples below through the same endpoint as an application query,
or pass the query text to `graphql.Do` as `RequestString`.

## Discover the roots

The `__schema` field on the query root describes the schema. Start here
instead of assuming the root is called `Query`.

```graphql
{
  __schema {
    queryType { name }
    mutationType { name }
    subscriptionType { name }
  }
}
```

For the schema in [Getting started]({{< relref "../getting-started" >}})
only the query root, `RootQuery`, is present. An absent mutation or subscription root
appears as `null`.

## Inspect a type by name

Use `__type` on the query root to look up one named type. Supply the root
name you just discovered as the `name` variable, for example `{"name":"RootQuery"}`. An unknown name returns
`null`.

```graphql
query Describe($name: String!) {
  __type(name: $name) {
    kind
    name
    fields(includeDeprecated: true) {
      name
      isDeprecated
      deprecationReason
      args { name defaultValue }
      type {
        kind
        name
        ofType { kind name ofType { kind name } }
      }
    }
  }
}
```

By default `fields` omits deprecated fields. Request them when checking
what an older client still uses. On servers from `v0.19.0`, the query above
still omits deprecated arguments. To include them, replace the `args`
selection with `args(includeDeprecated: true) { name defaultValue isDeprecated deprecationReason }`.
Keep the original selection on `v0.18.0`.

For an argument, `defaultValue` is a string
containing a GraphQL literal, or `null` if there is no default. A default
that its type cannot represent, such as a Go value that is not one of an
enum's values, is `null` too, and a field of an input object that holds one
is left out of the literal (`v0.19.0`). Since `v0.21.0`, `NewSchema` rejects most
of them, unless `SchemaConfig.AllowInvalidDefaultValues` is set.

For a field of type `[Book]!`, read `kind` from the outside in. The first
level is `NON_NULL`, the next is `LIST` and the last is `OBJECT` with
`name` equal to `Book`. The wrappers have no name. Add another `ofType`
level for `[Book!]!`.

Choose the fields that match the type you are inspecting.

| Type | What to select |
| --- | --- |
| Interface or union | `possibleTypes { name }` for the concrete object types |
| Enum | `enumValues(includeDeprecated: true) { name isDeprecated }` |
| Input object | `inputFields { name defaultValue }` and `isOneOf` (`v0.19.0`) |
| Scalar | `specifiedByURL` (`v0.18.0`) for the format specification, if any |

To discover directives, query `__schema { directives { name locations isRepeatable } }`
(`isRepeatable` since `v0.18.0`). From `v0.19.0`, `args` and `inputFields`
also accept `includeDeprecated: true`. Omit fields and arguments unsupported
by the server version, since validation checks the whole query.

## Identify an object in a response

`__typename` returns the concrete type of the object at the current
position. For example, a client can use it to choose how to display each
result of a search that returns a union.

```graphql
{
  search {
    __typename
    ... on Book { title }
    ... on Author { name }
  }
}
```

This example assumes a `search` field whose possible types include `Book`
and `Author`. See [Interfaces and unions]({{< relref "interfaces-and-unions" >}})
for how to define those types in Go.

## Restrict schema discovery

Introspection is enabled by default, up to two nested lists of `fields`,
`interfaces`, `possibleTypes` or `inputFields`
([`MaxIntrospectionDepthRule`]({{< relref "../execution/validation#the-specified-rules" >}}),
applied since `v0.19.2` and `v0.9.6`, exported in `v0.20.0`). To turn it off for a request, add
`graphql.NoSchemaIntrospectionRule` to `ValidationRules` alongside any other
rules you use.

```go
result := graphql.Do(graphql.Params{
	Schema:          schema,
	RequestString:   "{ __schema { queryType { name } } }",
	ValidationRules: []graphql.ValidationRuleFn{graphql.NoSchemaIntrospectionRule},
})
fmt.Println(result.HasErrors()) // true
```

The built-in [introspection rule]({{< relref "../execution/validation#limits-and-introspection" >}})
(`v0.17.0`) rejects queries using `__schema` or `__type` while allowing
`__typename`. Apply authorization to the application fields themselves.
Clients that already know a field's name can still request it.
