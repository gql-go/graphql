### An error that panics fails its field only

**Who is affected:** applications in which a resolver returns, or panics with, an
error whose `Error`, `Extensions` or `Unwrap` method panics, such as a nil pointer
of an error type of their own.

**What changed:** the field that failed has the error, with its path and
locations. A nullable field becomes `null` and the fields around it keep their
values; a non-null field makes the nearest nullable object or list item above it
`null`, or `data` itself, as with any other error. The message is the text of the
panic, its kind is `gqlerrors.KindPanic` and `SchemaConfig.PanicHandler` is told
about it. Before, the object around the field became `null`, `data` itself
for a root field, with an error that did not name the field
([#672](https://github.com/gql-go/graphql/issues/672)).

**How to adjust:** nothing is needed. To find the resolver, look at the `path` of
the error: most often it returns a variable of a pointer type, such as
`var err *NotFound`, as an `error`, which is then not nil. Return `nil` instead.
