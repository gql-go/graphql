---
title: Batch resolvers
description: "Solve the N+1 query problem in a Go GraphQL server: a batch resolver receives every call of a field at one level of the result and loads them together."
weight: 5
---

A resolver is called once for each value of its parent, so the `author` of a
list of a hundred books is a hundred calls, and a hundred queries when each
one reads the database: the N+1 problem. A batch resolver (`v0.19.0`) is
called once for all of them.

## A batch resolver

Set `BatchResolve` on the field in place of `Resolve`. It receives the
`ResolveParams` of every call, each with its own `Source`, `Args` and
`Context`, and returns one `BatchResult` for each, in the same order:

```go
"author": &graphql.Field{
	Type: authorType,
	BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
		ids := make([]string, len(calls))
		for i, call := range calls {
			ids[i] = call.Source.(*Book).AuthorID
		}
		authors, err := loadAuthors(calls[0].Context, ids) // one query
		results := make([]graphql.BatchResult, len(calls))
		for i, id := range ids {
			results[i] = graphql.BatchResult{Value: authors[id], Err: err}
		}
		return results
	},
},
```

For `{ books { title author { name } } }` the executor resolves `books`,
gathers the `author` call of each book, and calls the batch resolver once:
one load for twenty books instead of twenty.

A `BatchResult` is what `Resolve` would have returned for that call: its
`Value` is completed as the value of the field, and its `Err` is the error of
that field alone. A field has `Resolve` or `BatchResolve`; `NewSchema` rejects
one that has both.

## What is in a batch

A batch is every call of one field at one level of the result:

- A level is a depth of the result, where the items of a list are one level
  below the list. In `{ a: book { author } b: book { author } }` the two
  calls are one batch, with or without aliases; in
  `{ book { author sequel { author } } }` they are two, since the second
  `author` is known only once `sequel` is.
- Each field is its own batch: `author` and `publisher` of the same books are
  two calls, one for each field. The same key asked for twice is in the batch
  twice; remove the repetition in the batch resolver when it matters, or use
  a [loader]({{< relref "loaders" >}}), which fetches the keys of every field
  of a level together, each once.
- The order of the calls in a batch is not part of the contract: it follows
  the order in which the executor reached them. Rely on the position of each
  call, which is the position of its result.
- Below a top-level field of a mutation, a batch holds the calls of that
  top-level field only, since each one is complete before the next starts.

## Limiting a batch

`MaxBatch` is the most calls the batch resolver receives at a time, for what
it calls that is limited, such as the parameters of one SQL statement. With
more calls, it is called again for the rest:

```go
"author": &graphql.Field{
	Type:         authorType,
	MaxBatch:     500,
	BatchResolve: loadAuthorsBatch,
},
```

## Concurrency

A batch resolver follows the
[concurrency of the schema]({{< relref "concurrent-resolvers#concurrency-in-the-schema" >}})
and the `Concurrency` of its field. When the field is concurrent, the batch
resolver is called in a goroutine of its own and counts as one resolver
within the limits, the batches of a level are called at once, and so are the
parts of a batch that `MaxBatch` divides. Otherwise it is called on the
goroutine of the execution, one batch after the other.

## Errors

- The `Err` of a result fails its call, as an error returned by a resolver
  does.
- A panic in the batch resolver is recovered and fails every call it
  received with it.
- A batch resolver that returns another number of results than it received
  calls fails every one of them: `graphql: BatchResolve of Book.author
  returned 2 results for 3 calls`.
- The executor collects the results of a batch field after the fields that
  are resolved at once, as it does for a
  [resolver that returns a function]({{< relref "concurrent-resolvers#how-returned-functions-work" >}}).
  When a non-null field fails and its parent becomes `null`, the errors of
  the batch fields inside that parent are therefore not reported, and their
  calls are still in the batch.
- When the context of the request has ended, a batch resolver that has not
  started is not called, and its calls fail with the error of the context.

## Middleware and extensions

[Field middleware]({{< relref "field-middleware" >}}) runs for each call,
before the call joins its batch: it can change the call, such as its `Args`,
or fail it or answer in its place without calling `next`, and that call is
then not in the batch. Calling `next` adds the call to the batch. What `next`
returns is not the value of the field but a value that stands for it, and
never an error: return it as it is, from the middleware itself. A middleware
that calls `next` once it has returned, from a function it returned or in a
goroutine, still gets the right result, but the call is then resolved alone,
when its result is waited for. A middleware that calls `next` with a
`ResolveParams` it built, instead of the one it received, resolves each call
alone too.

The [hooks of an extension]({{< relref "../execution/extensions#concurrent-fields" >}})
run for each call, as for a concurrent field: `ResolveFieldDidStart` before
the middleware, whether or not the call then joins a batch, and the finish
function when the result of the call is collected, with its value and its
error. When a middleware returns a function, the finish function receives
that function, as for any resolver that returns one. An extension can also observe
[each call of the batch resolver]({{< relref "../execution/extensions#batches" >}})
(`v0.21.0`).
