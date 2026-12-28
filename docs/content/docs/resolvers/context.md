---
title: Context
description: "Pass a context.Context to GraphQL resolvers in Go for request-scoped values, deadlines and cancellation."
weight: 3
---

The `context.Context` of a request reaches every resolver as `p.Context`. It
carries request-scoped values, such as the signed-in user or a cache that lives
for one request, and the request's deadline or cancellation. This page adds both
to the catalogue; the [complete program](#complete-program) is at the end.

## Passing a context

`graphql.Params.Context` is the context of the request:

```go
result := graphql.Do(graphql.Params{
	Schema:        schema,
	RequestString: query,
	Context:       ctx,
})
```

Resolvers read it as `p.Context`; `ResolveType` and `IsTypeOf` functions get it
as `p.Context` too. Without one, the request runs with `context.Background()`.

[`gql-go/handler`](https://github.com/gql-go/handler) passes the HTTP request's
context, `r.Context()`, from `ServeHTTP`; call `ContextHandler(ctx, w, r)`
instead to pass a context of your own, for example one that carries the user
that your authentication middleware found.

## Request values

Store values under a key of an unexported type, so that no other package can
read or overwrite them, and give them typed accessors:

```go
type contextKey int

const userKey contextKey = 0

// WithUser returns a context that carries the signed-in user.
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, userKey, u)
}

// UserFrom returns the signed-in user, or nil.
func UserFrom(ctx context.Context) *User {
	u, _ := ctx.Value(userKey).(*User)
	return u
}
```

A resolver can then check who is asking:

```go
Resolve: func(p graphql.ResolveParams) (interface{}, error) {
	user := UserFrom(p.Context)
	if user == nil {
		return nil, errors.New("not signed in")
	}
	return user.Name, nil
},
```

Put in the context what belongs to the request, such as the user, a request ID
or a per-request cache. Long-lived dependencies, such as a database handle,
belong in the struct or closure your resolvers are built from.

## Per-request caches

When several fields load the same data, a cache stored in the context lets the
request load it once, without sharing results between requests:

```go
// authorName returns the author's name, loading it at most once per request.
func authorName(ctx context.Context, id string) string {
	cache := ctx.Value(authorCacheKey).(*authorCache)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if name, ok := cache.authors[id]; ok {
		return name
	}
	cache.lookups++ // stands for a database query
	name := map[string]string{"le-guin": "Ursula K. Le Guin"}[id]
	cache.authors[id] = name
	return name
}
```

Create the cache for each request, where the context is built, and guard it with
a mutex: resolvers of one request can run concurrently. In the example, three
books by the same author cause one lookup. To load the authors of a whole
level of the response together, use a
[batch resolver]({{< relref "batch-resolvers" >}}) (`v0.19.0`).

## Passing values to the fields below

A resolver gives the resolvers below its field a context of their own with
`graphql.SetChildContext` (`v0.21.0`). A child cannot see the arguments of its
parent, so the parent passes the ones that matter:

```go
"product": &graphql.Field{
	Type: productType,
	Args: graphql.FieldConfigArgument{
		"id":       {Type: graphql.NewNonNull(graphql.ID)},
		"currency": {Type: graphql.String},
	},
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		currency, _ := p.Args["currency"].(string)
		graphql.SetChildContext(p, WithCurrency(p.Context, currency))
		return loadProduct(p.Context, p.Args["id"])
	},
},
```

The `price` of that product, at any depth, reads `CurrencyFrom(p.Context)`. The
same call passes what the parent computed, such as a transaction or a decision
about permissions. The
[example of `SetChildContext`](https://pkg.go.dev/github.com/gql-go/graphql#example-SetChildContext)
is complete and runs.

- **Only the fields below see it.** Siblings keep their context, and two aliases of
  one field each pass their own. The items of a list share what the resolver of
  the list set.
- **Call it before the resolver returns**, or before the function that the
  resolver returned does. It works in a batch resolver too, with the
  `ResolveParams` of each call, and in a typed field with `p.Params`.
- **Derive it from `p.Context`**, or the fields below lose the values and the
  deadline of the request. Execution keeps watching the context of the request: a
  shorter deadline is for the resolvers below to watch.

{{< callout type="warning" >}}
A [loader]({{< relref "loaders" >}}) fetches the keys of several parents at once,
with the context of only one of them. A fetch that reads a tenant or a permission
from a context set by a parent applies it to the keys of the others. Make it part
of the key instead:

```go
type orderKey struct{ Tenant, ID string }

return orders.Load(p, orderKey{TenantFrom(p.Context), id})
```
{{< /callout >}}

## Deadlines and cancellation

When the context is done, because its deadline passed or it was cancelled,
execution stops waiting for the result and returns, after running the
execution-finished hooks of any [extensions](https://pkg.go.dev/github.com/gql-go/graphql#Extension),
with `data` set to `null` and the context's error, without field errors.
Extensions may add their own errors:

```json
{"data":null,"errors":[{"message":"context deadline exceeded","locations":[]}]}
```

Fields that had already resolved are discarded. A few details:

- Parsing and validation run before the context is checked, so they still take
  their time, and an invalid document returns its syntax or validation error
  instead of the context's.
- The same happens when execution completes at the moment the context is done:
  its result is discarded, even a complete one (`v0.21.0`; before, either could
  be returned, at random). The error is no record of which side effects of a
  mutation happened.
- Execution checks the context before it calls each resolver, and stops
  calling resolvers once it is done: a request whose context was done before
  the call runs none, and fields not yet resolved are not resolved (`v0.15.0`;
  before, they still ran after `graphql.Do` had returned). A context that ends
  between that check and the call still lets that one resolver start.
  Resolvers that are running when the context ends continue until they return, as do the functions that concurrent resolvers already returned,
  and for a mutation the side effects of the fields that ran can happen while
  the client receives an error.

So a resolver that does slow work should watch the context itself, and pass it
on to the calls it makes, such as database queries and HTTP requests:

```go
Resolve: func(p graphql.ResolveParams) (interface{}, error) {
	select {
	case <-time.After(time.Second): // stands for slow work
		return "ready", nil
	case <-p.Context.Done():
		return nil, p.Context.Err()
	}
},
```

## Waiting for the resolvers

A resolver that does not watch the context is still running when `Do` returns
the context's error, which is a problem when the caller then releases what the
resolver uses, such as a database transaction that it rolls back. With
`WaitForResolvers` (`v0.20.0`), `Do` returns only once what it started has
returned:

```go
tx, err := db.BeginTx(context.Background(), nil)
if err != nil {
	return nil, err
}
defer tx.Rollback() // does nothing after Commit
result := graphql.Do(graphql.Params{
	Schema:           schema,
	RequestString:    query,
	Context:          WithTx(r.Context(), tx),
	WaitForResolvers: true,
})
if result.HasErrors() {
	return result, nil // no resolver uses tx any more: it can be rolled back
}
return result, tx.Commit()
```

- It waits for resolvers, concurrent ones included, batch resolvers and the
  fetches of loaders, also when the failure of another field discarded their
  result. It does not wait for a goroutine that a resolver starts.
- The result is the one `Do` returns without it: when the context has ended,
  its error alone, and no resolver starts after that. The resolvers that were
  running finish, side effects included, and so do the functions that
  resolvers had returned, which are still called.
- `Do` no longer returns at the deadline of the context, but when the running
  resolvers return, and never does if one of them never returns. Resolvers
  that watch the context, as above, keep that wait short. The failure of
  another field does not end the context, so a resolver whose result it
  discarded is waited for in full: do not have it wait for a `cancel` that
  runs after `Do` or in the `ExecutionFinishFunc` of an extension, and give
  its work a deadline of its own.
- The execution runs on the goroutine that called `Do`, which makes small
  requests faster: a context that may end otherwise needs a goroutine that
  `Do` can leave behind. A context that never ends, such as
  `context.Background()`, needs none either way.
- A resolver that runs on the goroutine of the execution and calls
  `runtime.Goexit`, as `t.FailNow` does in a test, ends the goroutine that
  called `Do`, with the field or with a context that never ends. Otherwise
  `Do` returns an error.

**When to set it.** In a server, whose request context can always end, set it
when your resolvers, and the functions they return, are quick, or watch
`p.Context` and give their own work a deadline: small requests are served
faster, and no resolver of a request runs after its response. The price is paid
when a request is cancelled or reaches its deadline, and when the failure of a
field discards work that is still running: `Do` returns only once that work has
finished, its clean-up included. Leave it out when that may take long. The time
of `graphql.Do` with a context that can end and a
[plan cache]({{< relref "../execution/query-plans#plan-cache" >}}), one request
at a time on `linux/amd64`:

| Request | Default | `WaitForResolvers` |
| --- | ---: | ---: |
| `{ __typename }` | 6.9 µs | 1.4 µs |
| One object with a list of 5 | 38.5 µs | 9.0 µs |

What is saved is starting a goroutine, growing its stack and waking the caller.
It matters for small requests, and is lost in the noise for a list of 100
objects. A busy server gains less: with 80 goroutines sending the request of
the second row, over 20 CPUs, one completes every 6.8 µs by default and every
4.3 µs with the field.

`ExecuteParams` has the same field. `Subscribe` returns its channel at once, and
applies the field to each event: the resolvers have returned once the channel
is closed, so read it until then before releasing what they use.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/gql-go/graphql"
)

// contextKey is unexported, so no other package can read or overwrite the
// values stored under it.
type contextKey int

const (
	userKey contextKey = iota
	authorCacheKey
)

type User struct {
	Name string
}

// WithUser returns a context that carries the signed-in user.
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, userKey, u)
}

// UserFrom returns the signed-in user, or nil.
func UserFrom(ctx context.Context) *User {
	u, _ := ctx.Value(userKey).(*User)
	return u
}

// authorCache remembers the authors looked up during one request.
type authorCache struct {
	mu      sync.Mutex
	authors map[string]string
	lookups int
}

func withAuthorCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, authorCacheKey, &authorCache{authors: map[string]string{}})
}

// authorName returns the author's name, loading it at most once per request.
func authorName(ctx context.Context, id string) string {
	cache := ctx.Value(authorCacheKey).(*authorCache)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if name, ok := cache.authors[id]; ok {
		return name
	}
	cache.lookups++ // stands for a database query
	name := map[string]string{"le-guin": "Ursula K. Le Guin"}[id]
	cache.authors[id] = name
	return name
}

type Book struct {
	Title    string `json:"title"`
	AuthorID string `json:"-"`
}

var books = []*Book{
	{Title: "A Wizard of Earthsea", AuthorID: "le-guin"},
	{Title: "The Tombs of Atuan", AuthorID: "le-guin"},
	{Title: "The Farthest Shore", AuthorID: "le-guin"},
}

func newSchema() (graphql.Schema, error) {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
			"author": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return authorName(p.Context, p.Source.(*Book).AuthorID), nil
				},
			},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"books": &graphql.Field{
				Type: graphql.NewList(bookType),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return books, nil
				},
			},
			"me": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					user := UserFrom(p.Context)
					if user == nil {
						return nil, errors.New("not signed in")
					}
					return user.Name, nil
				},
			},
			"report": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					select {
					case <-time.After(time.Second): // stands for slow work
						return "ready", nil
					case <-p.Context.Done():
						return nil, p.Context.Err()
					}
				},
			},
		},
	})
	return graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
}

func run(ctx context.Context, schema graphql.Schema, query string) {
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}

	// A signed-in request with its own cache.
	ctx := withAuthorCache(WithUser(context.Background(), &User{Name: "Ged"}))
	run(ctx, schema, `{ me books { title author } }`)
	fmt.Println("author lookups:", ctx.Value(authorCacheKey).(*authorCache).lookups)

	// An anonymous request.
	run(withAuthorCache(context.Background()), schema, `{ me }`)

	// A request with a deadline shorter than the work.
	ctx, cancel := context.WithTimeout(withAuthorCache(context.Background()), 50*time.Millisecond)
	defer cancel()
	run(ctx, schema, `{ report }`)
}
```

{{% /details %}}

Running it prints the signed-in request, the number of author lookups, the
anonymous request and the request whose deadline passed:

```text
{
  "data": {
    "books": [
      {
        "author": "Ursula K. Le Guin",
        "title": "A Wizard of Earthsea"
      },
      {
        "author": "Ursula K. Le Guin",
        "title": "The Tombs of Atuan"
      },
      {
        "author": "Ursula K. Le Guin",
        "title": "The Farthest Shore"
      }
    ],
    "me": "Ged"
  }
}
author lookups: 1
{
  "data": {
    "me": null
  },
  "errors": [
    {
      "message": "not signed in",
      "locations": [
        {
          "line": 1,
          "column": 3
        }
      ],
      "path": [
        "me"
      ]
    }
  ]
}
{
  "data": null,
  "errors": [
    {
      "message": "context deadline exceeded",
      "locations": []
    }
  ]
}
```
