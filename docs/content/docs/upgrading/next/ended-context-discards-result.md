### A context that has ended always discards the result

**Who is affected:** requests whose context is cancelled, or reaches its
deadline, at about the moment their execution completes, and code that reads
the data or the field errors of such a result.

**What changed:** the result is `data` set to `null` and the error of the
context, with the kind `KindContext`, without field errors. Before, when the
context had ended by the time the execution completed, `graphql.Do`, `Execute`
and `ExecutePlan` returned that or the result of the execution, at random. The
latter could be complete, or have the error of the context in each field that
failed because of it ([#608](https://github.com/gql-go/graphql/issues/608)). `WaitForResolvers`
already did this, and a context that never ends is not affected.

**How to adjust:** nothing, for code that handles the error of the context,
which most of these requests already returned. When the result matters even if
the client goes away, such as that of a mutation, execute the operation with a
context detached from the one of the request, as in
[v0.15]({{< relref "/docs/upgrading/v0.15" >}}).
