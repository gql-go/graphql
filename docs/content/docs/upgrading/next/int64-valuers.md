### Int64 and Uint64 return the value of a driver.Valuer

**Who is affected:** schemas with a field of type `Int64` or `Uint64` that
resolves to a `driver.Valuer`, such as `sql.NullInt64`, and clients that handle
the error of that field.

**What changed:** the field returns the value, or `null` for a null one. Before,
it was a field error, `Int64 cannot represent value: {"Int64":7,"Valid":true}`,
also for a null one ([#619](https://github.com/gql-go/graphql/issues/619)). A
defined integer type with a `Value` method, such as `type ID int64`, still
returns its integer. A value that is not an integer in the range of the scalar
is still a field error.

**How to adjust:** nothing is needed. A resolver that unwraps the value only to
avoid the error can return it as it is.
