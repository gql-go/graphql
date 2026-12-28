### Int64 and Uint64 return the value of a driver.Valuer

**Who is affected:** schemas with a field of type `Int64` or `Uint64` that
resolves to a `driver.Valuer`, such as `sql.NullInt64`, or with an argument or
input field of these types that has one as its `DefaultValue`, and clients that
handle the error of such a field.

**What changed:** the field returns the value, or `null` for a null one. Before,
it was a field error, `Int64 cannot represent value: {"Int64":7,"Valid":true}`,
also for a null one ([#619](https://github.com/gql-go/graphql/issues/619)). A
value that is not an integer in the range of the scalar is still a field error.
`PrintSchema` and introspection show such a default, when it is an integer in
that range, as `7` instead of the string `"{7 true}"`.

A defined number, string or boolean type with a `Value` method, such as
`type ID int64`, does not change: it still stands for itself.

**How to adjust:** nothing is needed in the resolvers; one that unwraps the value
only to avoid the error can return it as it is. Update a stored copy of the SDL
that has such a default.
