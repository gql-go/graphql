---
title: Loaders
description: "A DataLoader for Go GraphQL servers: a loader fetches the keys that resolvers of one level of the result load, from any field, in one call, and keeps them for the request."
weight: 5
---

A [batch resolver]({{< relref "batch-resolvers" >}}) loads the calls of one
field together. A loader (`v0.20.0`) loads keys: the resolvers of any field
ask it for a key, and it fetches the keys of one level of the result in one
call, each key once, and keeps what it fetched for the rest of the request.
The `author` and the `editor` of a list of books, both people, are one fetch.

## A loader

Declare the loader once, next to the schema, with the function that fetches
a batch of keys. It returns one `LoaderResult` for each key, in the order of
the keys:

```go
var people = graphql.NewLoader(func(ctx context.Context, ids []string) []graphql.LoaderResult[*Person] {
	found, err := db.PeopleByID(ctx, ids) // one query, a map by id
	results := make([]graphql.LoaderResult[*Person], len(ids))
	for i, id := range ids {
		switch person, ok := found[id]; {
		case err != nil:
			results[i].Err = err
		case !ok:
			results[i].Err = fmt.Errorf("no person %q", id)
		default:
			results[i].Value = person
		}
	}
	return results
})
```

With an `Err` for a key that is not found, the fields that load it fail,
instead of getting the zero value of `V`, such as a nil `*Person`, as their
value.

The value of a key may itself be what `Load` returned for another key, in a
loader of `interface{}` values that resolves an alias, for example: the field
gets the value of that other key, and so does the function of `Thunk`. With
the cache, a value that leads back to a key it came from fails its field
with `graphql: a loaded value waits for itself`. With `NoCache`, each step
fetches again, so such a loop is the application's recursion, as is a
function that keeps returning a function: neither is detected, as for any
resolver, and both end only with the context of the request. So does a fetch
function that waits, through `Thunk`, for a key of its own call: the value
comes only once that call returns. A key of a later part of its batch, which
`MaxBatch` divides, is fine: the fetch runs that part.

A resolver returns what `Load` returns, with its `ResolveParams` and the key:

```go
"author": &graphql.Field{
	Type: personType,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		return people.Load(p, p.Source.(*Book).AuthorID)
	},
},
"editor": &graphql.Field{
	Type: personType,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		return people.Load(p, p.Source.(*Book).EditorID)
	},
},
```

For `{ books { author { name } editor { name } } }` the executor resolves
`books`, the `author` and `editor` of each book load their keys, and the
loader fetches them in one call once the execution reaches that level. Nothing
is created per request: what a loader has pending and what it keeps belong to
the execution, and end with it. The keys are of any comparable type.

## Using the value

What `Load` returns stands for the value: the resolver returns it as it is.
To use the value, such as one part of it or the values of several keys,
`Thunk` adds the key to the batch in the same way and returns a function
that waits for its value. The resolver returns a function that calls it,
which the executor calls once the level is fetched:

```go
"credits": &graphql.Field{
	Type: graphql.String,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		book := p.Source.(*Book)
		author, editor := people.Thunk(p, book.AuthorID), people.Thunk(p, book.EditorID)
		return func() (interface{}, error) {
			a, err := author()
			if err != nil {
				return nil, err
			}
			e, err := editor()
			if err != nil {
				return nil, err
			}
			return a.Name + ", edited by " + e.Name, nil
		}, nil
	},
},
```

Call the function from the one the resolver returns, not in the resolver
itself: called before the resolver returns, it fetches the batch at once,
with only the keys it has then. A key loaded from the returned function, such
as one that depends on another value loaded, is fetched in a batch of its
own; model such a step as a field of the loaded value instead, so that its
keys are batched at their own level.

## What is fetched together

- The keys loaded at one level of the result, from every field and every
  item, are one batch, as the
  [levels of a batch resolver]({{< relref "batch-resolvers#what-is-in-a-batch" >}})
  are. Each loader has its own batches.
- A key is in its batch once, however many fields load it.
- The fetch function gets the context of the first `Load` of its batch. It
  carries the values of the request, such as the signed-in user, for each
  batch.
- A key's value is shared by every field that loads it in the same batch
  and, with the cache, in the rest of the request, so the fetch must return
  what any of them may see: the context it gets is that of only one of them.
  Check what depends on the field, such as a permission that differs from
  one field to another, in the resolver, or give each such scope a loader of
  its own.

## The cache

A loader keeps the result of each key for the rest of the request, its error
included: a later `Load` of the key, at any level and from any field, gets
it without a fetch. A key loaded at a level is not in the fetch of a deeper
level.

A mutation that changes what a loader keeps tells it, with the
`ResolveParams` of its resolver:

- `Clear(p, key)` drops what the loader keeps for the key, so that the next
  `Load` fetches it again.
- `Prime(p, key, value)` keeps a value for the key without a fetch, unless
  the loader keeps one already: call `Clear` first to replace it.

```go
"renamePerson": &graphql.Field{
	Type: personType,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		person, err := db.Rename(p.Context, p.Args["id"].(string), p.Args["name"].(string))
		if err != nil {
			return nil, err
		}
		people.Clear(p, person.ID)
		people.Prime(p, person.ID, person)
		return person, nil
	},
},
```

With `NoCache` the loader keeps nothing: each level fetches the keys it
loads, still each key once within the level.

```go
var stock = graphql.NewLoaderWithConfig(fetchStock, graphql.LoaderConfig{NoCache: true})
```

## Limiting a batch

`MaxBatch` is the most keys the fetch function receives at a time, for what
it calls that is limited, such as the parameters of one SQL statement. With
more keys, it is called again for the rest:

```go
var people = graphql.NewLoaderWithConfig(fetchPeople, graphql.LoaderConfig{MaxBatch: 500})
```

`Name` identifies the loader to an extension that
[observes batches]({{< relref "../execution/extensions#batches" >}}) (`v0.21.0`).

## Concurrency

The fetch function follows the
[concurrency of the schema]({{< relref "concurrent-resolvers#concurrency-in-the-schema" >}}),
or `LoaderConfig.Concurrency`: `LoaderConcurrencyOn` or
`LoaderConcurrencyOff` in place of the schema's setting. A concurrent fetch
runs in a goroutine of its own and counts as one resolver within the limits,
the fetches of the loaders of a level run at once, and so do the parts of a
batch that `MaxBatch` divides. Otherwise a fetch gets no goroutine of its
own: it runs on the goroutine that needs its keys, that of the execution, one
after the other, or that of whatever waits for them in the function of
`Thunk`, such as a concurrent resolver or the fetch of a concurrent loader.
Two fetches of a loader that is not concurrent may therefore run at once; a
fetch that is not safe for that, such as one on a single connection, needs
the fields that load through it kept on the goroutine of the execution as
well, with `Concurrency: graphql.FieldConcurrencyOff`, and no concurrent fetch
that waits for its keys through `Thunk`. A resolver in a goroutine of its
own that waits in the function of `Thunk` before it returns, while the fetch
waits for a place, runs the fetch itself, in the place it holds.

A resolver that runs in a goroutine of its own may call `Load` after its
level was fetched, and so may a function that a resolver returned: such keys
are fetched in a batch of their own when the execution waits for them. Keep
the fields that load on the goroutine of the execution, with
`Concurrency: graphql.FieldConcurrencyOff`, when the schema is concurrent, and
let the loader's fetch be the part that runs in parallel.

## Errors

- The `Err` of a result fails the fields that loaded its key, as an error
  returned by a resolver does; their value is `null`.
- A panic in the fetch function is recovered and fails every key it
  received.
- A fetch function that returns another number of results than it received
  keys fails every one of them: `graphql: the fetch function of a
  Loader[string] returned 2 results for 3 keys`.
- When the context of the request has ended, a fetch that has not started
  is not called, and its keys fail with the error of the context.

## Middleware, extensions and tests

[Field middleware]({{< relref "field-middleware" >}}) receives what `Load`
returned from the resolver it wraps: not the value, but a value that stands
for it. Return it as it is. The
[hooks of an extension]({{< relref "../execution/extensions#concurrent-fields" >}})
get the value of the field once its key is fetched, as for a batch field.

Outside an execution, with a `ResolveParams` that a test built, `Load` and
the function of `Thunk` fetch their key alone and return its value, and
`Clear` and `Prime` do nothing, so a resolver that loads can be tested by
calling it.
