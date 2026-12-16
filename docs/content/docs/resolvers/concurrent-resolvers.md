---
title: Concurrent resolvers
description: "Run slow GraphQL resolvers concurrently in Go by returning a function that waits for work started in a goroutine."
weight: 4
---

Resolvers run one after another. When fields wait on slow work, such as calls
to other services, a resolver can start that work in a goroutine and return a
function that waits for it; the executor calls the function later, after the
other fields of the same level have started their work. This page shows how it
works and the helper the [complete program](#complete-program) uses.

## How it works

A resolver that returns a value of type `func() (interface{}, error)` defers its
field: the executor stores the function, resolves the remaining fields, and then
calls the stored functions one at a time, level by level. The function's result
is the field's value. A level is a depth of the result: the functions of the
fields nearest the root are called first. Within a level, they are called in
the order of their fields in the document and of their items in a list
(`v0.19.0`; before, that order changed between executions).

An error the function returns is the error of its field, as if the resolver
had returned it: the field is `null`, or, when its type is non-null, the
nearest nullable parent is (`v0.19.0`; before, the whole `data` was `null`
for a non-null field).

The executor calls those functions in its own goroutine, so the work only runs
in parallel if the resolver has already started it before returning:

```go
Resolve: func(p graphql.ResolveParams) (interface{}, error) {
	ch := make(chan interface{}, 1)
	go func() { ch <- slowWork() }() // starts now
	return func() (interface{}, error) {
		return <-ch, nil // waits later
	}, nil
},
```

Three fields doing 100 ms of work each, measured on `master`:

| Where the work runs | Time |
|---------------------|------|
| In a goroutine started by the resolver | 100 ms |
| Inside the returned function | 300 ms |

The same applies to every item of a list: three books with a field each take
100 ms, not 300 ms. Fields of the next level start only when the value of their
parent is known, so `books { author { name } }` with 100 ms on `author` and
on `name` takes 200 ms.

## A helper

A helper keeps the pattern in one place, and handles two things a plain
goroutine does not:

```go
// async starts fetch in a goroutine and returns a function that waits for its
// result, which is what a concurrent resolver returns.
func async(ctx context.Context, fetch func(context.Context) (interface{}, error)) (interface{}, error) {
	type result struct {
		value interface{}
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		// A panic in this goroutine would stop the program; turn it into
		// an error for the field instead.
		defer func() {
			if r := recover(); r != nil {
				ch <- result{err: fmt.Errorf("panic: %v", r)}
			}
		}()
		value, err := fetch(ctx)
		ch <- result{value, err}
	}()
	// The function can be called more than once, for example when a map
	// value is selected under two aliases, so it keeps the first result.
	var once sync.Once
	var r result
	return func() (interface{}, error) {
		once.Do(func() {
			select {
			case r = <-ch:
			case <-ctx.Done():
				r = result{err: ctx.Err()}
			}
		})
		return r.value, r.err
	}, nil
}
```

- **Panics.** The executor recovers panics in resolvers and in the returned
  function, and reports them as field errors. It cannot recover a panic in a
  goroutine you started: that stops the whole program, so the helper recovers
  it and returns it as an error.
- **The request context.** The work receives `p.Context` and the waiting stops
  when the context is done, so an abandoned request does not keep a resolver
  waiting; see [Context]({{< relref "context#deadlines-and-cancellation" >}}).
- **Repeated calls.** The executor can call the same function more than once,
  when a map value is selected under two aliases, so the function keeps its
  first result instead of waiting on the channel again.

A resolver then reads:

```go
Resolve: func(p graphql.ResolveParams) (interface{}, error) {
	id := p.Source.(*Book).ID
	return async(p.Context, func(ctx context.Context) (interface{}, error) {
		return slowCall(ctx, id != "2")
	})
},
```

Read what the work needs from `p` before starting the goroutine, as `id` is
here, and guard any state that several goroutines share.

## Errors

An error returned by the function, or a panic inside it, is a field error with
the field's path, like one returned by the resolver itself.

A function of any other type is an error: ``Error resolving func. Expected
`func() (interface{}, error)` signature``.

The function can itself return a function of that type, as a resolver that
wraps a concurrent one does: the executor calls each in turn until it gets a
value (`v0.15.0`; before, the inner function was left in `Result.Data`, which
then failed to encode as JSON).

## Mutations

The top-level fields of a mutation run one after another, in the order of the
document. Each one is completed before the next is resolved: the function its
resolver returned is called, and so are the functions of the fields below it
(`v0.19.0`; before, the functions were called after every mutation resolver
had run, in an order that changed between executions). Work that a mutation
resolver starts and that the function it returns waits for is therefore over
when the next field begins. Work the function does not wait for, such as a
goroutine left running, still overlaps with the fields after it.

## Without a resolver

A `map[string]interface{}` source whose value is a
`func() (interface{}, error)` is treated the same way by the
[default resolver]({{< relref "default-resolver#maps" >}}).

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/gql-go/graphql"
)

// async starts fetch in a goroutine and returns a function that waits for its
// result, which is what a concurrent resolver returns.
func async(ctx context.Context, fetch func(context.Context) (interface{}, error)) (interface{}, error) {
	type result struct {
		value interface{}
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		// A panic in this goroutine would stop the program; turn it into
		// an error for the field instead.
		defer func() {
			if r := recover(); r != nil {
				ch <- result{err: fmt.Errorf("panic: %v", r)}
			}
		}()
		value, err := fetch(ctx)
		ch <- result{value, err}
	}()
	// The function can be called more than once, for example when a map
	// value is selected under two aliases, so it keeps the first result.
	var once sync.Once
	var r result
	return func() (interface{}, error) {
		once.Do(func() {
			select {
			case r = <-ch:
			case <-ctx.Done():
				r = result{err: ctx.Err()}
			}
		})
		return r.value, r.err
	}, nil
}

type Book struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// slowCall stands for a call to another service that takes 100 ms.
func slowCall(ctx context.Context, value interface{}) (interface{}, error) {
	select {
	case <-time.After(100 * time.Millisecond):
		return value, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func newSchema() (graphql.Schema, error) {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
			"rating": &graphql.Field{
				Type: graphql.Float,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					id := p.Source.(*Book).ID
					return async(p.Context, func(ctx context.Context) (interface{}, error) {
						return slowCall(ctx, map[string]float64{"1": 4.5, "2": 4.2, "3": 4.4}[id])
					})
				},
			},
			"inStock": &graphql.Field{
				Type: graphql.Boolean,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					id := p.Source.(*Book).ID
					return async(p.Context, func(ctx context.Context) (interface{}, error) {
						return slowCall(ctx, id != "2")
					})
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
					return []*Book{
						{ID: "1", Title: "A Wizard of Earthsea"},
						{ID: "2", Title: "The Tombs of Atuan"},
						{ID: "3", Title: "The Farthest Shore"},
					}, nil
				},
			},
		},
	})
	return graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}
	start := time.Now()
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ books { title rating inStock } }`,
		Context:       context.Background(),
	})
	// Six calls of 100 ms each, run at the same time.
	fmt.Println("took about", time.Since(start).Round(100*time.Millisecond))
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}
```

{{% /details %}}

Three books with two fields of 100 ms each make six calls, which run at the same
time. Running the program prints:

```text
took about 100ms
{
  "data": {
    "books": [
      {
        "inStock": true,
        "rating": 4.5,
        "title": "A Wizard of Earthsea"
      },
      {
        "inStock": false,
        "rating": 4.2,
        "title": "The Tombs of Atuan"
      },
      {
        "inStock": true,
        "rating": 4.4,
        "title": "The Farthest Shore"
      }
    ]
  }
}
```
