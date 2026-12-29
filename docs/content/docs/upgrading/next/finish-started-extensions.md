### Extensions that started are finished when another one fails to start

**Who is affected:** schemas with two or more extensions, when the
`ParseDidStart`, `ValidationDidStart`, `OperationDidStart` or `ExecutionDidStart`
of one of them panics.

**What changed:** the request still stops with the error of the hook, before any
resolver runs, and the finish functions of the extensions that started the same
stage are called before it returns: a `ParseFinishFunc` with the first error, a
`ValidationFinishFunc` with the errors and an `ExecutionFinishFunc` with the
result that has them, which it may change, the errors sent to the client
included. If one panics, its error is added to the response. Before, none was
called, so a span or a timer started in that stage never ended
([#640](https://github.com/gql-go/graphql/issues/640)).

**How to adjust:** nothing, for a finish function that handles a syntax error,
validation errors or a result without data, which it receives for other requests
too.
