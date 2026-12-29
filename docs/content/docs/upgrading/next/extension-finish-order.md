### The finish functions of extensions run in order

**Who is affected:** schemas with two or more extensions, when a
`ParseFinishFunc`, `ValidationFinishFunc` or `ExecutionFinishFunc` changes the
result, uses what another extension leaves or panics, and schemas with two
extensions of the same name.

**What changed:** these functions are called for every extension, in the order the
extensions were registered, as those of a field are. The errors of the ones that
panic are in that order too. Before, they ran in a random order, which changed
from one request to the next, and of the extensions with the same name only the
last one had its functions called
([#639](https://github.com/gql-go/graphql/issues/639)).

**How to adjust:** when one extension must finish before another, register it
first. If a schema has the same extension twice by mistake, remove one, since
both are finished now. The result of an extension is still kept by name, so give
each one its own.
