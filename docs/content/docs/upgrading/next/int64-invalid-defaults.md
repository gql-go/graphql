### Defaults that Int64 and Uint64 cannot represent are not printed

**Who is affected:** schemas with an argument or input field of type `Int64` or
`Uint64` whose `DefaultValue` the scalar does not serialize, alone or inside a
list or an input object:

- a value that is not an integer in the range of the scalar, such as `"abc"`,
  `1.5`, `-1` for `Uint64` or a null `sql.NullInt64`;
- a `float64` that is not below 2^53 in magnitude, or a `float32` not below 2^24,
  even a whole one, such as `float64(1 << 60)`;
- a value of a Go type that the scalar does not take, such as a `*big.Int`.

**What changed:** `PrintSchema` leaves such a default out, and introspection
returns `null` as its `defaultValue`, as they do for the built-in scalars since
[v0.19.0]({{< relref "/docs/upgrading/v0.19" >}}). In an input object, the field
that holds it is left out, or the whole default when the object needs that field,
as when it is non-null without a default; a list that holds it is not printed.
Before, they printed the text of the value, most often a literal that is not valid
for the type, such as `v: Int64 = "abc"`, or `null` for an infinite float in
`PrintSchema` ([#621](https://github.com/gql-go/graphql/issues/621)). Resolvers
still receive the `DefaultValue` as it is. `NewSchema` rejects these defaults in
the same release, so this applies to a schema built with
`SchemaConfig.AllowInvalidDefaultValues`
([#468](https://github.com/gql-go/graphql/issues/468)).

**How to adjust:** set a `DefaultValue` that the scalar serializes, or remove it.
For a large value, use an integer or a decimal string, such as `int64(1 << 60)` or
`"1152921504606846976"`. Update a stored copy of the SDL that has such a default.
