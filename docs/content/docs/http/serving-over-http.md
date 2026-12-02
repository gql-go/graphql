---
title: Serving over HTTP
weight: 1
---

This page shows how to serve a schema over HTTP: with a handler of your own,
which fits any router or framework, or with the ready-made
[`gql-go/handler`](https://github.com/gql-go/handler) package. The
[complete program](#complete-program) serves a schema with a handler of its own
and authentication middleware.

## A handler of your own

A GraphQL request over HTTP is usually a `POST` whose JSON body holds `query`,
`operationName` and `variables`. A handler decodes it, runs `graphql.Do` with
the request's context, and writes the result as JSON:

```go
// GraphQLHandler serves schema over HTTP: it accepts POST requests with a
// JSON body and answers with the result as JSON.
func GraphQLHandler(schema graphql.Schema) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeErrors(w, http.StatusMethodNotAllowed, "GraphQL requests must use POST.")
			return
		}
		var req request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err := dec.Decode(&req); err != nil {
			writeErrors(w, http.StatusBadRequest, "The request body is not valid JSON: "+err.Error())
			return
		}
		result := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  req.Query,
			OperationName:  req.OperationName,
			VariableValues: req.Variables,
			// Resolvers see the request's context: its values, such as the
			// signed-in user, and its cancellation when the client leaves.
			Context: r.Context(),
		})
		writeJSON(w, http.StatusOK, result)
	})
}
```

Choices this handler makes, which you can change to suit your API:

- **Only `POST`.** The [GraphQL over HTTP](https://graphql.github.io/graphql-over-http/)
  specification allows `GET` too, for queries only. Accepting `POST` alone is
  the simplest choice that follows it; other methods get `405` with an `Allow`
  header.
- **A bounded body.** `http.MaxBytesReader` stops reading after 1 MiB, so a
  client cannot make the server read without limit.
- **Status codes.** A body that cannot be read gets `400`. A request that
  reaches `graphql.Do` gets `200`, even when the result has errors, which is what
  clients of the `application/json` media type expect; `data` and `errors` tell
  what happened.

The result encodes with `encoding/json` as it is. To change errors before they
are sent, such as hiding internal details, see
[Masking internal errors]({{< relref "../execution/errors#masking-internal-errors" >}}).

## Any router or framework

The handler is an `http.Handler`, so it mounts in the standard library's
`http.ServeMux`, and in any router that accepts one:

```go
mux := http.NewServeMux()
mux.Handle("/graphql", WithUser(GraphQLHandler(schema)))
log.Fatal(http.ListenAndServe(":8080", mux))
```

Web frameworks that have their own handler type provide a way to mount an
`http.Handler`, or give access to the underlying `*http.Request` and
`http.ResponseWriter`, which is all the handler needs. When a framework keeps
request values in its own context type, copy what resolvers need into the
request's `context.Context` before calling `graphql.Do`.

## The request context

`graphql.Do` gets `r.Context()`, so resolvers see the values that middleware
added to the request, and execution stops waiting when the client goes away.
Authentication middleware is the usual place to find the user:

```go
// WithUser is authentication middleware: it puts the user named in the
// X-User header in the request's context. Real code checks a token.
func WithUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := r.Header.Get("X-User"); name != "" {
			r = r.WithContext(context.WithValue(r.Context(), userKey{}, name))
		}
		next.ServeHTTP(w, r)
	})
}
```

Resolvers then read the user from `p.Context`, as described in
[Context]({{< relref "../resolvers/context" >}}).

## Doing more per request

The handler is the place to add work around execution:

- **Caching** the parsed and validated document of repeated queries, with
  [`PlanCache`]({{< relref "../query-plans" >}}).
- **Validation rules of your own**, such as a depth limit, by running the
  parse, validate and execute steps yourself, as in
  [Adding rules]({{< relref "../validation#adding-rules" >}}).
- **Tracing and metrics**, with [extensions]({{< relref "../execution/extensions" >}}).

## gql-go/handler

[`gql-go/handler`](https://pkg.go.dev/github.com/gql-go/handler) is a ready-made
`http.Handler`, with the in-browser GraphiQL editor:

```go
h := handler.New(&handler.Config{
	Schema:   &schema,
	Pretty:   true,
	GraphiQL: true,
})
mux.Handle("/graphql", h)
```

It reads the request in any of these forms:

| Request | Read from |
|---------|-----------|
| `GET` | `query`, `variables` (JSON) and `operationName` in the URL |
| `POST`, `application/json` | the JSON body; `variables` can also be a JSON string |
| `POST`, `application/graphql` | the body, as the query |
| `POST`, `application/x-www-form-urlencoded` | the form fields, like `GET` |

and answers with `200` and the result as JSON. A body that cannot be read
reaches `graphql.Do` as an empty request, so the response says
`Must provide an operation.` instead of describing the problem. Responses with
the status codes and media type of the GraphQL over HTTP specification are
planned ([gql-go/handler#4](https://github.com/gql-go/handler/issues/4)).

| Option | Effect |
|--------|--------|
| `Pretty` | Indents the JSON response. |
| `GraphiQL` | Serves GraphiQL to browsers, which send `Accept: text/html`; its scripts load from a CDN. |
| `Playground`, `PlaygroundConfig` | Serves GraphQL Playground instead. |
| `RootObjectFn` | Builds the root value from the request. It cannot read the body ([gql-go/handler#17](https://github.com/gql-go/handler/issues/17)). |
| `FormatErrorFn` | Replaces each error. It receives the located error, a `*gqlerrors.Error`, whose `OriginalError` field holds the resolver's error; the location and path are kept only if the function copies them. |
| `ResultCallbackFn` | Called after the response is written, with the result and the bytes sent. |

`handler.NewConfig()` returns a configuration with `Pretty` and `GraphiQL` on;
a `Config` literal starts with both off. Turn GraphiQL off where the schema
should not be browsable, such as in production, and bound the body size by
wrapping the handler, for example with `http.MaxBytesHandler(h, 1<<20)`; a body
over the limit gets an error response.

`ServeHTTP` passes `r.Context()` to `graphql.Do`; `ContextHandler(ctx, w, r)`
takes the context from you instead.

To keep your own handler and use only the request reading,
`handler.NewRequestOptions(r)` returns the query, variables and operation name
from any of the forms above. It does not report errors: a request it cannot read
gives empty options.

## Not covered yet

Subscriptions need a WebSocket or server-sent events transport, which neither
the library nor `gql-go/handler` provides yet; see
[Serving subscriptions]({{< relref "../subscriptions#serving-subscriptions" >}})
and [gql-go/handler#4](https://github.com/gql-go/handler/issues/4). File uploads
with multipart requests are planned in
[gql-go/handler#15](https://github.com/gql-go/handler/issues/15).

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// maxBodyBytes bounds the size of a request body.
const maxBodyBytes = 1 << 20

// request is the body of a GraphQL request over HTTP.
type request struct {
	Query         string                 `json:"query"`
	OperationName string                 `json:"operationName"`
	Variables     map[string]interface{} `json:"variables"`
}

// GraphQLHandler serves schema over HTTP: it accepts POST requests with a
// JSON body and answers with the result as JSON.
func GraphQLHandler(schema graphql.Schema) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeErrors(w, http.StatusMethodNotAllowed, "GraphQL requests must use POST.")
			return
		}
		var req request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err := dec.Decode(&req); err != nil {
			writeErrors(w, http.StatusBadRequest, "The request body is not valid JSON: "+err.Error())
			return
		}
		result := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  req.Query,
			OperationName:  req.OperationName,
			VariableValues: req.Variables,
			// Resolvers see the request's context: its values, such as the
			// signed-in user, and its cancellation when the client leaves.
			Context: r.Context(),
		})
		writeJSON(w, http.StatusOK, result)
	})
}

func writeErrors(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, &graphql.Result{
		Errors: []gqlerrors.FormattedError{gqlerrors.NewFormattedError(message)},
	})
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writing response: %v", err)
	}
}

type userKey struct{}

// WithUser is authentication middleware: it puts the user named in the
// X-User header in the request's context. Real code checks a token.
func WithUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := r.Header.Get("X-User"); name != "" {
			r = r.WithContext(context.WithValue(r.Context(), userKey{}, name))
		}
		next.ServeHTTP(w, r)
	})
}

func newSchema() (graphql.Schema, error) {
	return graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"me": &graphql.Field{
					Type: graphql.String,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						name, ok := p.Context.Value(userKey{}).(string)
						if !ok {
							return nil, errors.New("not signed in")
						}
						return name, nil
					},
				},
			},
		}),
	})
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/graphql", WithUser(GraphQLHandler(schema)))
	// A real server would call http.ListenAndServe(":8080", mux).

	send := func(method, body, user string) {
		r := httptest.NewRequest(method, "/graphql", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if user != "" {
			r.Header.Set("X-User", user)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		out, _ := io.ReadAll(w.Body)
		fmt.Printf("%s %d %s", method, w.Code, out)
	}
	send("POST", `{"query":"{ me }"}`, "ged")
	send("POST", `{"query":"{ me }"}`, "")
	send("POST", `{"query":`, "ged")
	send("GET", ``, "ged")
}
```

{{% /details %}}

The program serves the schema with `GraphQLHandler` behind `WithUser`, and sends
four requests through it with `httptest`: a signed-in query, an anonymous one,
a body that is not valid JSON, and a `GET`:

```text
POST 200 {"data":{"me":"ged"}}
POST 200 {"data":{"me":null},"errors":[{"message":"not signed in","locations":[{"line":1,"column":3}],"path":["me"]}]}
POST 400 {"data":null,"errors":[{"message":"The request body is not valid JSON: unexpected EOF","locations":[]}]}
GET 405 {"data":null,"errors":[{"message":"GraphQL requests must use POST.","locations":[]}]}
```
