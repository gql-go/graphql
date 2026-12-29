---
title: Extensions
description: "Write a GraphQL extension in Go for tracing, metrics and logging across parsing, validation, execution and resolvers."
weight: 5
---

An extension is notified as a request goes through parsing, validation,
execution and each field's resolver, and can add values to the `extensions` of
the response. Extensions suit cross-cutting work such as tracing, metrics and
logging. This page builds an extension that times every resolver; the
[complete program](#complete-program) is at the end.

## Registering an extension

An extension implements the
[`graphql.Extension`](https://pkg.go.dev/github.com/gql-go/graphql#Extension)
interface and is registered on the schema:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:      queryType,
	Extensions: []graphql.Extension{Tracing{}},
})
```

`schema.AddExtensions` adds extensions to a schema that already exists.

One extension value serves every request of the schema, concurrently. Keep
per-request state in the context, as the example does, not in the extension's
fields.

## Hooks

A request through `graphql.Do` calls the hooks in this order:

| Hook | When | Returns |
|------|------|---------|
| `Init(ctx, *Params)` | Before parsing. | The context for the next hooks. |
| `ParseDidStart(ctx)` | Before parsing. | A context, and a `ParseFinishFunc` called with the syntax error or nil. |
| `ValidationDidStart(ctx)` | Before validation. | A context, and a `ValidationFinishFunc` called with the validation errors. |
| `ExecutionDidStart(ctx)` | Before execution. | A context, and an `ExecutionFinishFunc` called with the result. |
| `ResolveFieldDidStart(ctx, *ResolveInfo)` | Before each field's resolver. | A context, and a `ResolveFieldFinishFunc` called with the value and the error the resolver returned. |
| `HasResult()`, `GetResult(ctx)` | After execution. | Whether to add a value to the response, and the value. |

Each hook receives the context returned by the hook before it, and the context
returned by `ExecutionDidStart` reaches the resolvers as `p.Context`
(since `v0.12.2`; `v0.9.0` to `v0.12.1` lost it,
[#142](https://github.com/gql-go/graphql/issues/142)). `graphql.Execute` runs a
parsed document, so it calls only `ExecutionDidStart`, `ResolveFieldDidStart`
and `GetResult`; that makes `ExecutionDidStart` the place to set up per-request
state that should work with both. `GetResult` receives the context returned by
`ExecutionDidStart`, without what `ResolveFieldDidStart` added, so keep values
that `GetResult` reads in a structure created at execution start, as the trace
below is:

```go
// ExecutionDidStart creates the request's trace, so the extension works with
// graphql.Execute as well as graphql.Do.
func (Tracing) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	t := &trace{start: time.Now()}
	return context.WithValue(ctx, traceKey{}, t), func(*graphql.Result) {}
}
```

When a request stops early, the later hooks are not called: after a syntax
error, `ParseFinishFunc` is the last one, and after validation errors,
`ValidationFinishFunc`. When the document is valid but its operation cannot be
chosen or planned, only an extension with
[`OperationRejected`](#rejected-operations) is told.

Return a finish function from each of these hooks, even one that does nothing: a nil
function panics when it is called, with the effects described in
[Hook failures](#hook-failures).

`GetResult` puts its value in `result.Extensions` under the extension's
`Name()`:

```go
func (Tracing) GetResult(ctx context.Context) interface{} {
	t, _ := ctx.Value(traceKey{}).(*trace)
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return map[string]interface{}{
		"duration": time.Since(t.start).Round(10 * time.Millisecond).String(),
		"fields":   append([]FieldTiming(nil), t.fields...),
	}
}
```

Give every extension a distinct name. The results are kept by name, so of two
extensions with the same name, only the result of the last one is returned.

In each stage that a request reaches, the hooks run in the order the extensions
were registered, and so do the finish functions they return, also for extensions
with the same name (since `v0.21.0`; before, the finish functions of a stage or
field ran in no particular order, and only the last of those with one name did).

## The operation

An extension that also implements
[`graphql.OperationExtension`](https://pkg.go.dev/github.com/gql-go/graphql#OperationExtension)
(`v0.21.0`) receives the operation when the execution starts, right before its
`ExecutionDidStart`, which gets the context it returns:

```go
func (Tracing) OperationDidStart(ctx context.Context, operation graphql.OperationInfo) (context.Context, graphql.OperationHooks) {
	t := &trace{start: time.Now(), operation: operation.Type + " " + operation.Name}
	return context.WithValue(ctx, traceKey{}, t), graphql.OperationHooks{
		SkipFields: !sampled(ctx),
	}
}
```

With it, the `ExecutionDidStart` of the example on this page leaves the trace that
is in its context instead of creating one.

`OperationInfo` has the type of the operation, its name, which the client
chooses and may leave out, and its definition in the document. `PlanCached`
(`v0.21.0`) tells that the plan came from a
[plan cache]({{< relref "query-plans" >}}): the document was not validated or
planned again, so the validation hooks took almost no time, and neither did the
parse hooks unless the cache normalizes, which parses every request. The hook runs on
every way to execute an operation: `graphql.Do`, `Execute` and `ExecutePlan`,
also when the plan comes from a [plan cache]({{< relref "query-plans" >}}), and
for each event of a subscription.

With `SkipFields`, the extension gets no `ResolveFieldDidStart` in this
execution. Each extension decides for itself, and when all of them skip the
fields, a field [costs](#cost) what it does without extensions. Use it for
requests that are not sampled, or when the extension records no fields.

### Rejected operations

A valid document may still have no operation to execute: `OperationName` names
none of its operations, or is empty while there are several. The execution does
not start, so neither `OperationDidStart` nor `ExecutionDidStart` runs. An
extension that counts failed requests, or has a span for each request, also
implements
[`graphql.RejectionExtension`](https://pkg.go.dev/github.com/gql-go/graphql#RejectionExtension)
(`v0.21.0`), which receives the errors instead. Errors in the values of the variables are not
among them: the `ExecutionFinishFunc` receives those.

```go
func (Tracing) OperationRejected(ctx context.Context, errs []gqlerrors.FormattedError) {
	log.Printf("rejected: %v", errs)
}
```

It is called by `graphql.Do`, with or without a
[plan cache]({{< relref "query-plans" >}}), and by `Execute`. `ExecutePlan` has
its operation already, and `Subscribe` calls no hook before its first event.

## Batches

A [batch resolver]({{< relref "../resolvers/batch-resolvers" >}}) and the fetch
function of a [loader]({{< relref "../resolvers/loaders" >}}) do the work of many
fields in one call, which the field hooks do not show: they only see each field
wait. An extension that also implements
[`graphql.BatchExtension`](https://pkg.go.dev/github.com/gql-go/graphql#BatchExtension)
(`v0.21.0`) is called around each of these calls:

```go
func (Tracing) BatchDidStart(ctx context.Context, batch graphql.BatchInfo) (graphql.BatchContextFunc, graphql.BatchFinishFunc) {
	start := time.Now()
	return nil, func(failed int, err error) {
		log.Printf("%s: %d keys, %d failed, %s", batch.Name, batch.Size, failed, time.Since(start))
	}
}
```

- `BatchInfo.Kind` tells a batch resolver, `BatchField`, from a loader,
  `BatchLoader`. The name of the first is its field, such as `Book.author`; that
  of a loader is its `LoaderConfig.Name`, empty unless you set it.
- `MaxBatch` splits a batch in several calls, each with its hook.
- The finish function receives how many calls or keys failed and the error of the
  first of them. After a panic, all of them failed.
- The hook receives the context of the first call, or of the first `Load`. The
  function that it returns adds what the hook made, such as a span, to a context.
  It is called with the context of a fetch and with that of each call of a batch
  resolver, since these may have several parents, each with its
  [context for the fields below]({{< relref "../resolvers/context" >}}). Derive the
  result from the context the function receives, not from the one of the hook:

  ```go
  return func(ctx context.Context) context.Context {
  	return context.WithValue(ctx, spanKey{}, span)
  }, finish
  ```

  Return nil when there is nothing to add. The finish function may be nil too.
- Concurrent batches call the hook, and its finish function, concurrently. Guard
  what they share.

## Timing fields

`ResolveFieldDidStart` runs right before the resolver, and the function it
returns right after, which makes a resolver's duration the time between the
two:

```go
func (Tracing) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	t, _ := ctx.Value(traceKey{}).(*trace)
	if t == nil {
		return ctx, func(interface{}, error) {}
	}
	start := time.Now()
	return ctx, func(interface{}, error) {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.fields = append(t.fields, FieldTiming{
			Path: pathString(info.Path),
			// Rounded so that the output of this example is the same on
			// every run; keep the full precision in real code.
			Duration: time.Since(start).Round(10 * time.Millisecond).String(),
		})
	}
}
```

The trace is guarded by a mutex: when a request is cancelled, `graphql.Do`
returns, and `GetResult` runs, while resolvers that already started can still
finish and call their finish functions. No new field starts after the
cancellation.

The finish function sees what the resolver returned, before the value is
completed. For a [concurrent resolver]({{< relref "../resolvers/concurrent-resolvers" >}}),
that is the function the executor calls later, so the measured time covers
starting the work, not waiting for it. Fields without a resolver are timed too,
since the default resolver runs for them. To leave out the fields that only read
a value, ask their definition whether it `HasResolver` (`v0.21.0`):

```go
if !info.FieldDefinition().HasResolver() {
	return ctx, func(interface{}, error) {}
}
```

It is true for a field to which the application gave a `Resolve` or a
`BatchResolve`. `Resolve != nil` does not tell them apart, since the fields that
[`ObjectOf`]({{< relref "../go-type-mapping/objects-from-structs" >}}) derives
from a struct have a function of the library, and so do those of introspection.

When a resolver panics, the finish function is called with a nil value and an
error for the panic, a `gqlerrors.FormattedError` whose `Kind()` is
`gqlerrors.KindPanic` (since `v0.21.0`; before, it was not called).

### Concurrent fields

For a field that the executor runs concurrently, with
[`SchemaConfig.Concurrency`]({{< relref "../resolvers/concurrent-resolvers#concurrency-in-the-schema" >}})
(`v0.19.0`), `ResolveFieldDidStart` is called on the goroutine of the
execution before the resolver starts in its own, and the resolver receives the
context it returns. The finish function is called on the goroutine of the
execution too, when the result of the resolver is collected, with the value
and the error the resolver returned. An extension therefore needs no more
locking than without concurrency, and the time between the two calls includes
the wait until the executor collects the result. When the value a field is
part of was replaced by `null` before that, by the failure of a non-null
field, the finish function is called at the end of the execution with a nil
value and `graphql.ErrFieldDiscarded`, while the resolver may still be
running. When the context of the request ends while the field waits for its
turn or for its resolver, the finish function is called with a nil value and
the error of the context. When the resolver panics, the finish function receives
the error for the panic, as without concurrency.

The same holds for a field with a
[batch resolver]({{< relref "../resolvers/batch-resolvers" >}}) and for one
whose resolver returns what a
[loader]({{< relref "../resolvers/loaders" >}}) returned (`v0.20.0`), whether
or not they run concurrently: the finish function is called when the result
is collected, with the value fetched for the field.

## Per-field context

The context returned by `ResolveFieldDidStart` applies to its field: the
field's resolver, the `ResolveType` or `IsTypeOf` of its value and its
sub-fields, including those of a concurrent resolver, receive it, and the next
field starts from its parent's context. That makes it the place for a per-field
span or deadline, with each field's span the child of its parent field's
(`v0.15.0`; before, every field resolved after it started from that context,
siblings included; see
[Upgrading]({{< relref "../upgrading/v0.15#the-context-returned-by-resolvefielddidstart-applies-to-its-field" >}})).

## Adding to the response from a resolver

A resolver, a batch resolver or field middleware that only has something to
report needs no extension. `graphql.SetResponseExtension` and
`graphql.AppendResponseExtension` (`v0.21.0`) write to the `extensions` of the
response:

```go
Resolve: func(p graphql.ResolveParams) (interface{}, error) {
	prices, stale, err := loadPrices(p.Context)
	if stale {
		graphql.AppendResponseExtension(p, "warnings", "prices may be out of date")
	}
	return prices, err
},
```

```json
{"data":{"prices":[10,20]},"extensions":{"warnings":["prices may be out of date"]}}
```

- `SetResponseExtension` sets a value and `AppendResponseExtension` adds to a
  list, for what several fields report. On one key, a value that was set takes the
  place of the list, whichever came first.
- Both are safe in [concurrent resolvers]({{< relref "../resolvers/concurrent-resolvers" >}}),
  where the order of a list, and which of two values set is the last, may vary.
- The values must encode as JSON, or the whole response does not. Do not change a
  map or a slice after passing it: the response holds it, and not a copy.
- They return `false`, and do nothing, for a key that is the name of an extension
  of the schema, in a `Subscribe` function, and in a resolver that is still running
  when the execution, or the context of the request, has ended. The fetch function of a
  [loader]({{< relref "../resolvers/loaders" >}}) has no `ResolveParams`: the
  resolver that loads can call them.
- When the context of the request ends first, the response has none of them.

A result with such entries is not kept in a
[response cache]({{< relref "response-cache" >}}), since they tell about one
execution. For something every request reports, such as a metric, write an
extension, whose `GetResult` runs on a hit too.

## Hook failures

A panic in a hook is recovered and reported as an error named after the
extension and the hook, such as `tracing.ExecutionDidStart: ...`. These errors
have no location or path.

| Hook that panics | Effect |
|------------------|--------|
| `Init`, `ParseDidStart`, `ValidationDidStart`, `OperationDidStart`, `ExecutionDidStart`, and the parse and validation finish functions | The request stops and `data` is `null`. When a parse or validation finish function panics after a syntax or validation error, the response has both errors; otherwise the hook's error is the only one. When a `DidStart` hook panics, the finish functions of the extensions that started that stage are called with its error (since `v0.21.0`; before, they were not called), and an error of theirs is added. |
| `OperationRejected` | The error is added to those of the request. |
| `ResolveFieldDidStart` | The field resolves as usual, with the error added; that extension's finish function is not called for the field. |
| `BatchDidStart`, `BatchContextFunc` | The batch runs as usual, with the error added; after a panic in `BatchDidStart`, that extension's finish function is not called for it. As for `BatchFinishFunc`, the error is left out when the failure of another field discarded every result of the batch, unless `WaitForResolvers` is set. |
| `BatchFinishFunc`, `ExecutionFinishFunc`, `ResolveFieldFinishFunc`, `HasResult`, `GetResult` | The error is added to the response, and the data is kept. A panic in `HasResult` is reported as `GetResult`. |

When `Params.Context` or `ExecuteParams.Context` is not set, the hooks receive
`context.Background()`, as resolvers do.

## Cost

Without extensions, the field hooks are skipped. With one extension, every
resolved field allocates and calls the hooks. For a query of 1,001 fields
measured on `master`, an extension whose hooks do nothing took:

| Extensions | Memory | Allocations |
|------------|--------|-------------|
| none | 460 KB | 4,780 |
| one, doing nothing | 765 KB | 8,790 |
| one, with `SkipFields` | 460 KB | 4,780 |

That is about four allocations per field before the extension does any work, so
keep the field hooks cheap, or leave them out with
[`SkipFields`](#the-operation) for the requests that do not need them.

## Limits

Extensions observe a request; they do not change it. A hook cannot replace a
field's value, skip its resolver or retry it. Field middleware, which wraps
resolvers and can do all three, is on the roadmap
([#12](https://github.com/gql-go/graphql/issues/12)).

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// FieldTiming is the time one field's resolver took.
type FieldTiming struct {
	Path     string `json:"path"`
	Duration string `json:"duration"`
}

// trace collects the timings of one request.
type trace struct {
	mu     sync.Mutex
	start  time.Time
	fields []FieldTiming
}

type traceKey struct{}

// Tracing is an extension that reports how long each resolver took, under
// "tracing" in the response's extensions.
type Tracing struct{}

func (Tracing) Name() string { return "tracing" }

func (Tracing) Init(ctx context.Context, p *graphql.Params) context.Context { return ctx }

func (Tracing) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}

func (Tracing) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}

// ExecutionDidStart creates the request's trace, so the extension works with
// graphql.Execute as well as graphql.Do.
func (Tracing) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	t := &trace{start: time.Now()}
	return context.WithValue(ctx, traceKey{}, t), func(*graphql.Result) {}
}

func (Tracing) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	t, _ := ctx.Value(traceKey{}).(*trace)
	if t == nil {
		return ctx, func(interface{}, error) {}
	}
	start := time.Now()
	return ctx, func(interface{}, error) {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.fields = append(t.fields, FieldTiming{
			Path: pathString(info.Path),
			// Rounded so that the output of this example is the same on
			// every run; keep the full precision in real code.
			Duration: time.Since(start).Round(10 * time.Millisecond).String(),
		})
	}
}

func (Tracing) HasResult() bool { return true }

func (Tracing) GetResult(ctx context.Context) interface{} {
	t, _ := ctx.Value(traceKey{}).(*trace)
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return map[string]interface{}{
		"duration": time.Since(t.start).Round(10 * time.Millisecond).String(),
		"fields":   append([]FieldTiming(nil), t.fields...),
	}
}

// pathString formats a response path as "books.0.title".
func pathString(p *graphql.ResponsePath) string {
	var parts []string
	for _, k := range p.AsArray() {
		parts = append(parts, fmt.Sprint(k))
	}
	return strings.Join(parts, ".")
}

// Book is a book in the catalogue.
type Book struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

var books = []*Book{
	{ID: "1", Title: "A Wizard of Earthsea"},
	{ID: "2", Title: "The Left Hand of Darkness"},
}

// slow stands for a call to another service.
func slow(d time.Duration, v interface{}) (interface{}, error) {
	time.Sleep(d)
	return v, nil
}

func main() {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
			"rating": &graphql.Field{
				Type: graphql.Float,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return slow(30*time.Millisecond, 4.5)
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
					return slow(20*time.Millisecond, books)
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:      queryType,
		Extensions: []graphql.Extension{Tracing{}},
	})
	if err != nil {
		log.Fatal(err)
	}

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ books { title rating } }`,
		Context:       context.Background(),
	})
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		log.Fatal(err)
	}
}
```

{{% /details %}}

Running it prints the data and, under `extensions`, the time each resolver
took. `books` and each `rating` sleep; each `title` uses the default resolver:

```json
{
  "data": {
    "books": [
      {
        "rating": 4.5,
        "title": "A Wizard of Earthsea"
      },
      {
        "rating": 4.5,
        "title": "The Left Hand of Darkness"
      }
    ]
  },
  "extensions": {
    "tracing": {
      "duration": "80ms",
      "fields": [
        {
          "path": "books",
          "duration": "20ms"
        },
        {
          "path": "books.0.title",
          "duration": "0s"
        },
        {
          "path": "books.0.rating",
          "duration": "30ms"
        },
        {
          "path": "books.1.title",
          "duration": "0s"
        },
        {
          "path": "books.1.rating",
          "duration": "30ms"
        }
      ]
    }
  }
}
```
