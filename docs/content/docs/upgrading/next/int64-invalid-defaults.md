### Defaults that Int64 and Uint64 cannot represent are not printed

**Who is affected:** schemas with an argument or input field of type `Int64` or
`Uint64` whose `DefaultValue` is not an integer in the range of the scalar, such
as `"abc"`, `1.5`, `-1` for `Uint64` or a null `sql.NullInt64`, alone or inside a
list or an input object.

**What changed:** `PrintSchema` leaves such a default out, and introspection
returns `null` as its `defaultValue`, as they do for the built-in scalars since
[v0.19.0]({{< relref "/docs/upgrading/v0.19" >}}). In an input object, the field
that holds it is left out; a list that holds it is not printed. Before, they
printed a literal that is not valid for the type, such as `v: Int64 = "abc"`, or
`null` for an infinite float in `PrintSchema`
([#621](https://github.com/gql-go/graphql/issues/621)). Resolvers still receive
the `DefaultValue` as it is.

**How to adjust:** set a `DefaultValue` that is an integer, or a decimal string,
in the range of the scalar, or remove it. Update a stored copy of the SDL that has
such a default.
