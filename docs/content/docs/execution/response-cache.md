---
title: Response cache
description: "Serve repeated GraphQL queries in Go from your own key-value store, with cache hints in the schema, scopes per caller or tenant, and versioned keys."
url: /docs/response-cache/
weight: 7
---

A response cache (`v0.20.0`) serves the result of a query from a store
instead of running its resolvers again. A [plan cache]({{< relref "query-plans" >}})
saves the parsing, validation and planning of a repeated request; the response
cache saves the execution too, for the requests that return the same data
during some time: polling, reference data, a screen that sends the same query
several times while it loads.

The library provides the mechanism. The application provides three things:

- the **store**, such as the key-value store it already runs;
- the **scopes**: who a request is made for, at each level the schema uses;
- the **invalidation**, through the time each field may be served and,
  optionally, versions in the key.

Nothing is cached until the schema says so, field by field, and a request
that does not set `ResponseCache` costs what it cost before.

## Cache hints

A `CacheHint` on a field says how long its value may be served and who may
share it. A hint on an object type is the default for the fields that type
declares:

```go
country := graphql.NewObject(graphql.ObjectConfig{
	Name:      "Country",
	CacheHint: &graphql.CacheHint{MaxAge: time.Hour, Scope: graphql.CacheShared},
	Fields:    graphql.Fields{"code": &graphql.Field{Type: graphql.String}},
})

query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
	"countries": &graphql.Field{
		Type:      graphql.NewList(country),
		CacheHint: &graphql.CacheHint{MaxAge: time.Hour, Scope: graphql.CacheShared},
		Resolve:   resolveCountries,
	},
	"me": &graphql.Field{
		Type:      user,
		CacheHint: &graphql.CacheHint{MaxAge: time.Minute}, // per caller
		Resolve:   resolveMe,
	},
}})
```

`Scope` is one of:

| Scope | Who shares the value |
|-------|----------------------|
| `graphql.CachePerCaller`, the zero value | Only the caller it was computed for. |
| `graphql.CacheShared` | Every caller. |
| A level of the application, such as `graphql.CacheScope("tenant")` | The callers for which the level's function returns the same string. |

A hint without a `Scope` is per caller, so sharing a value is always written
out. `ObjectOfConfig`, `TypedFieldConfig` and `OperationConfig` have the same
`CacheHint` field. The fields that `PageOf` and `ConnectionOf` derive, such as
`items`, `edges` and `pageInfo`, need no hint: the field that returns the page
or the connection decides, and the item type keeps its own. A field you add
to one of those types is a field like any other, and needs its hint.

### The policy of a response

A response has one policy, the most restrictive among the fields its
operation selects:

- its `MaxAge` is the smallest one;
- its scopes are **all** the levels its fields name. A response with a field
  per tenant and a field per caller is keyed by both. Levels are not ordered,
  since two of them, such as per role and per office, need not contain one
  another;
- **a field without a hint makes the response not cacheable**, and so does a
  hint with no `MaxAge`: `&graphql.CacheHint{}` on a field opts it out of its
  type's hint.

A field selected through an interface or a union takes the most restrictive
hint among its possible types; a hint on a field of the interface itself is
not read. `__typename` is neutral. `@include` and `@skip`
do not narrow the policy: a field counts even when a directive leaves it out.

The policy is computed once for each plan. `Plan.CachePolicy` returns it, and
its `Blocker` names the field, or the reason, that keeps a plan out of the
cache:

```go
plan, _ := graphql.PlanQuery(&schema, document, "")
policy := plan.CachePolicy()
fmt.Println(policy.Cacheable(), policy.MaxAge, policy.Scopes, policy.Blocker)
```

## The cache

```go
cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{
	Store: store,
	Scopes: map[graphql.CacheScope]func(context.Context) (string, bool){
		graphql.CachePerCaller: func(ctx context.Context) (string, bool) {
			user, ok := auth.UserID(ctx)
			return user, ok
		},
		"tenant": func(ctx context.Context) (string, bool) {
			tenant, ok := auth.TenantID(ctx)
			return tenant, ok
		},
	},
	Namespace: buildVersion,
})
if err != nil {
	log.Fatal(err)
}
if err := cache.CheckSchema(&schema); err != nil {
	log.Fatal(err)
}

result := graphql.Do(graphql.Params{
	Schema:        schema,
	RequestString: query,
	Context:       ctx,
	ResponseCache: cache,
})
```

`Params.ResponseCache` works through plans. Without `Params.PlanCache`, `Do`
uses a normalizing plan cache that the response cache owns; a request larger
than the plan cache accepts is not cached. `ExecuteParams.ResponseCache` does
the same for `ExecutePlan`, and for `Execute`, which computes the policy on
every call.

### The store

`ResponseStore` has two methods, and values cross it as bytes:

```go
type ResponseStore interface {
	Get(ctx context.Context, key string) (value []byte, found bool, err error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
}
```

`ttl` is the `MaxAge` of the response's policy. The caller owns the slice
`Get` returns, so a store that keeps values in memory returns a copy, and
`Set` must not change the slice it receives: a store that compresses or
encrypts writes to a buffer of its own. An error or a panic of the store
never fails a request: it is counted, and the request runs as it would
without a cache.

### Scopes

`Scopes` has one function for each level the schema uses other than
`CacheShared`. It returns the string that identifies the caller at that
level, and `false` to leave the request out of the cache, for an
unauthenticated request or an administrator who impersonates a user, say.

- When the function of **any** level of a policy returns `false`, or an empty
  string, the whole request is not cached.
- A policy with a level that has no function is never stored as shared: the
  request is not cached and is counted in `Misconfigured`.
  `CheckSchema` reports such levels when the application starts.
- `CacheShared` is a reserved name: `NewResponseCache` rejects a function for
  it.

### What is in the key

The key is a SHA-256, in hexadecimal, of:

- `Namespace`;
- a fingerprint of the schema, so that servers with the same schema share
  entries and a changed schema does not reach the old ones;
- the document, as the plan cache fingerprints it, so that layout does not
  matter, and the operation name;
- the variables the operation declares, whatever the order of their keys,
  including the literals that normalization turns into variables. Values of
  different Go types, such as `int(1)` and `float64(1)`, are kept apart,
  since a scalar may coerce them differently. A value of a Go type of your
  own, passed as a variable by code that calls `Do`, is told apart by that
  type and its JSON: state that its JSON does not show is not in the key;
- the `MaxAge` of the policy, so that a hint you shorten does not reach the
  entries stored for the longer time;
- each scope level of the policy, with the string of its function;
- the string `Version` returns.

The schema fingerprint is its SDL, which does not change when a resolver
does. Put the build version in `Namespace`, or a deploy that changes what a
resolver returns keeps reaching the old entries until their `MaxAge`.

### Requests with extensions

{{< callout type="warning" >}}
`Params.RequestExtensions` (`v0.21.0`) is **not** in the key. When a resolver
returns other data because of it, one request may receive the response of another.
{{< /callout >}}

Give such data a scope of its own, whose function returns what the resolvers read.
The function receives only the context, so put the value there before `Do`:

```go
type previewKey struct{}

const PreviewScope graphql.CacheScope = "preview"

cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{
	Store: store,
	Scopes: map[graphql.CacheScope]func(context.Context) (string, bool){
		PreviewScope: func(ctx context.Context) (string, bool) {
			preview, _ := ctx.Value(previewKey{}).(bool)
			return strconv.FormatBool(preview), true
		},
	},
})

preview, _ := request.Extensions["preview"].(bool)
ctx = context.WithValue(ctx, previewKey{}, preview)
```

The hint of a field that reads the extension, and is otherwise the same for every
caller, then names the scope:
`CacheHint: &graphql.CacheHint{MaxAge: time.Hour, Scope: PreviewScope}`.

A hint has one scope, so **do not put it in place of `CachePerCaller` or of a
tenant's**: the callers would share their data. For such a field, keep its scope
and add the value to what the function of that scope returns:

```go
graphql.CachePerCaller: func(ctx context.Context) (string, bool) {
	user := UserFrom(ctx)
	if user == nil || user.ID == "" {
		return "", false
	}
	preview, _ := ctx.Value(previewKey{}).(bool)
	return fmt.Sprintf("%t/%s", preview, user.ID), true
},
```

Still return `false` for a caller without an identifier: with the value added, the
string is no longer empty, and such callers would share it. Quote a value that is
a string, as in `fmt.Sprintf("%q/%q", locale, user.ID)`, so that no two pairs give
the same scope.

The value comes from the client: it may choose among the answers that the caller
can see, and never whose data is returned.

A request that asks for something about its own execution, such as a trace that
resolvers [add to the response]({{< relref "extensions#adding-to-the-response-from-a-resolver" >}}),
must not be a hit, since no resolver runs on one. Leave the cache out of that
call:

```go
params := graphql.Params{
	Schema:            schema,
	RequestString:     request.Query,
	OperationName:     request.OperationName,
	VariableValues:    request.Variables,
	RequestExtensions: request.Extensions,
	Context:           ctx, // with what the scopes read
}
if trace, _ := request.Extensions["trace"].(bool); !trace {
	params.ResponseCache = cache
}
```

## What is never cached

- Mutations and subscriptions.
- A request of a schema with extensions, unless
  [`AllowExtensions`](#schemas-with-extensions) is set.
- A result with errors, checked after the hooks of
  [extensions]({{< relref "extensions" >}}) ran and before the
  [error presenter]({{< relref "errors#presenting-errors" >}}), which sees
  errors as it does without a cache.
- A result to which a resolver added
  [response extensions]({{< relref "extensions#adding-to-the-response-from-a-resolver" >}})
  (`v0.21.0`), such as a warning about incomplete data, which a hit would lose.
- Introspection: `__schema` and `__type`.
- A request with a root value: `Params.Root`, a non-empty `Params.RootObject`
  or `ExecuteParams.Root`. The root is not part of the key; set `AllowRoot`
  when the scopes cover whatever it holds that changes the result.
- A result larger than `MaxValueBytes`, 1 MiB by default.
- An operation nested deeper than `parser.DefaultMaxDepth`, 1000 levels,
  whatever `ParseOptions.MaxDepth` allowed.

The stored value is the JSON of `Data` as execution gave it, and nothing
else.

### Schemas with extensions

A schema that has [extensions]({{< relref "extensions" >}}) is cached only
with `AllowExtensions`. Without it its requests are not cached, they are
counted in `Misconfigured`, and `CheckSchema` reports it.

Extension data belongs to its request: the execution hooks and `GetResult`
run on a hit as on a miss, so that tracing opened in `Init` still closes, and
only `ResolveFieldDidStart` does not, since no field is resolved. An extension
that only observes, such as tracing or metrics, needs nothing else.

An execution finish hook that **changes** `Data`, to remove what the caller
may not see, say, is why the option exists. The cache keeps the data from
before the hooks, so that one caller's change is never served to another, and
the hook runs again on a hit. There `Data` is a `json.RawMessage`, not a map:
a hook that asserts a map and returns when the assertion fails would leave the
data unchanged. Before you set `AllowExtensions`, make such a hook handle the
stored JSON, or set `DecodeHits`, with which it receives a decoded value.

## The result of a hit

`Result.FromCache` tells that the data came from the cache. `Result.Data` is
then the stored JSON as a `json.RawMessage`, which `encoding/json` writes as
it is: nothing is decoded or encoded again. Each result holds bytes of its
own.

Code that reads `Result.Data` after `Do`, with an assertion to
`map[string]interface{}`, does not match on a hit. Set `DecodeHits` to get a
decoded value instead; its numbers are `json.Number`, unlike in an executed
result, where they have the Go types the resolvers returned.

## Invalidation

A cached response is served until its `MaxAge` passes. To stop serving it
sooner, change its key. `Plan.CacheSelection` lists the object types and
fields an operation selects, and `Version` receives it for every cacheable
request:

```go
Version: func(ctx context.Context, selection graphql.CacheSelection) (string, error) {
	var version strings.Builder
	for _, name := range selection.Types {
		fmt.Fprintf(&version, "%s=%d;", name, versions.Of(name))
	}
	return version.String(), nil
},
```

Incrementing the version of `Account`, from a mutation, a job or another
service, makes every entry that selected it unreachable; the store expires
them. There is no automatic invalidation. The
[example on pkg.go.dev](https://pkg.go.dev/github.com/gql-go/graphql#example-ResponseCache)
runs this with a per-caller policy.

`Version` runs on every request, before the lookup. If it reads the versions
from a remote store, each hit costs two round trips: keep the versions in
memory and refresh them at a short interval.

## Concurrent identical requests

With `SingleFlight`, identical requests that arrive at the same time in one
process share one lookup and, on a miss, one execution: the others wait for
it, or for their own context, and receive a copy of its encoded result. When
that result cannot be cached, each of them executes.

A request that arrives while the first one runs the execution finish hooks of
extensions does not wait for it, and executes: a hook may run the same request
itself. A **resolver** must not: a resolver that runs the request it is part
of, and waits for it, waits for itself.

It is off by default, because the waiting requests take the latency of the
first one and receive data read inside its transaction.

## Observing the cache

`ResponseCache.Stats` returns counters to publish as metrics:

| Counter | A request that |
|---------|----------------|
| `Hits` | was served from the store |
| `Misses` | was cacheable and was executed |
| `Shared` | took the result of an identical request, with `SingleFlight` |
| `Uncacheable` | has a policy that is not cacheable |
| `Bypassed` | was left out: a scope or `Version` declined, a root value, variables that cannot be encoded |
| `Misconfigured` | has a scope level without a function, or a schema with extensions without `AllowExtensions` |

`Stored` counts the results written, and `StoreErrors` the errors and panics
of the store and the stored values that were not a JSON object.

`OnDecision` is called once for each request with a `CacheDecision`: the
operation name, the outcome, the policy with its `Blocker`, the reason of a
bypass and the error of the store. Use it for hit rates by operation, and to
find the field that keeps a query out of the cache.

## Before you enable it

On a hit **no resolver runs**. What that means for an application:

- **Authorization inside resolvers does not run either.** The scopes keep
  callers apart, but a caller whose permissions were revoked keeps receiving
  the cached answer until `MaxAge`, unless a scope or the version changes with
  the permissions.
- **An extension's finish hook that changes `Data` must handle a hit**, as
  [Schemas with extensions](#schemas-with-extensions) describes, before
  `AllowExtensions` is set.
- **A scope must contain everything that decides what a caller sees**: the
  tenant, the role, the office. A scope that is too coarse serves one
  caller's data to another, and the library cannot detect it.
- **Take who the caller is from what the server authenticated**, never from a
  value the client controls, such as a header it sends. Such a value may only be
  added to it, as for [the extensions of a request](#requests-with-extensions).
- **`CacheShared` is for data that is the same for everyone.** A field whose
  resolver filters by tenant and is marked shared leaks between tenants.
  Search the schema for `CacheShared` when you review it.
- **A field that hides data by returning `null` without an error is cached
  as `null`.** Only results with errors stay out.
- **Whoever can write to the store can change the responses.** Encrypt or
  sign the values in your `ResponseStore` if the store is not trusted.
- **Data written outside GraphQL** is served stale until `MaxAge`, unless
  the writer increments a version.
