---
title: Serving over HTTP
description: "Serve a GraphQL API over HTTP in Go: a handler of your own for any router, authentication middleware, or the ready-made gql-go/handler."
url: /docs/http/serving-over-http/
weight: 1
prev: /docs/execution/subscriptions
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
		// Browsers send a JSON body to another site only after a CORS
		// preflight, so requiring it also keeps out forms from other sites.
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			writeErrors(w, http.StatusUnsupportedMediaType, "GraphQL requests must be application/json.")
			return
		}
		// A pointer, so that a body of null is told apart from an object.
		var req *request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err := dec.Decode(&req); err != nil {
			writeErrors(w, http.StatusBadRequest, "The request body is not valid JSON: "+err.Error())
			return
		}
		if err := dec.Decode(&struct{}{}); req == nil || err != io.EOF {
			writeErrors(w, http.StatusBadRequest, "The request body must hold a single JSON object.")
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
- **Only `application/json`.** Browsers send a JSON body to another site only
  after a CORS preflight, which the server can refuse. A form or plain text body
  needs no preflight, so with cookie authentication another site could make a
  signed-in user's browser send one; requiring JSON keeps those out, and other
  types get `415`. Applications that authenticate with cookies still need a
  CSRF defense for anything else they accept, and a strict CORS policy.
- **A bounded body, holding one JSON object.** `http.MaxBytesReader` stops
  reading after 1 MiB, so a client cannot make the server read without limit,
  and anything after the first JSON value is rejected.
- **Status codes.** A body that cannot be read gets `400`. A request that
  reaches `graphql.Do` gets `200`, even when the result has errors, which is what
  clients of the `application/json` media type expect; `data` and `errors` tell
  what happened.

The result encodes with `encoding/json` as it is. To change errors before they
are sent, such as hiding internal details, see
[Presenting errors]({{< relref "../execution/errors#presenting-errors" >}}).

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

- **Limits on the document**, its number of tokens and its nesting depth,
  with `Params.ParseOptions`, as in
  [Parser limits]({{< relref "../execution/do-and-execute#parser-limits" >}}).
- **Caching** the parsed and validated document of repeated queries, with
  a [`PlanCache`]({{< relref "../execution/query-plans" >}}), which `graphql.Do` takes
  in `Params.PlanCache` and `gql-go/handler` in `Config.PlanCache`.
- **Waiting for the resolvers** of a request whose client went away, with
  `Params.WaitForResolvers` (`v0.20.0`), so that none runs after the response.
  `gql-go/handler` has no option for it. It also makes small requests faster;
  see
  [when to set it]({{< relref "../resolvers/context#waiting-for-the-resolvers" >}}).
- **Serving a result from a store**, without running the resolvers again, with
  a [`ResponseCache`]({{< relref "../execution/response-cache" >}}), in
  `Params.ResponseCache` or in `Config.ResponseCache` of `gql-go/handler`.
- **Validation rules of your own**, such as a depth limit, by running the
  parse, validate and execute steps yourself, as in
  [Adding rules]({{< relref "../execution/validation#adding-rules" >}}).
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

{{< callout type="warning" >}}
Since `v0.4.1` and `v0.3.2`, mutations run only from a `POST` with an
`application/json` or `application/graphql` body; other requests that select a
mutation get `405` (`GET`) or `415` without executing it. Earlier versions ran
them from any request form, which allowed cross-site request forgery with
cookie authentication
([GHSA-4gfj-j6mf-x2mh](https://github.com/gql-go/handler/security/advisories/GHSA-4gfj-j6mf-x2mh)).
Upgrade, and send mutations as `POST` with JSON.
{{< /callout >}}

It reads the request in any of these forms, with the operation in the URL taking
precedence over the body:

| Request | Read from |
|---------|-----------|
| `GET` | `query`, `variables` (JSON) and `operationName` in the URL |
| `POST`, `application/json` | the JSON body; `variables` can also be a JSON string |
| `POST`, `application/graphql` | the body, as the query |
| `POST`, `application/x-www-form-urlencoded` | the form fields, like `GET` |

Queries run from any of them; mutations only from the two `POST` forms that
need a CORS preflight. The handler answers with `200` and the result as JSON,
except for those rejected mutations. A body that cannot be read
reaches `graphql.Do` as an empty request, so the response says
`Must provide an operation.` instead of describing the problem. Responses with
the status codes and media type of the GraphQL over HTTP specification are
planned ([gql-go/handler#4](https://github.com/gql-go/handler/issues/4)).

| Option | Effect |
|--------|--------|
| `Pretty` | Indents the JSON response. |
| `GraphiQL` | Serves GraphiQL to browsers, which send `Accept: text/html`; its scripts load from a CDN. |
| `GraphiQLConfig` | Its `Endpoint` is the URL that GraphiQL sends operations to, for a page served at another path than the API. Empty, or with a nil `GraphiQLConfig`, the default, it is the URL of the page (`v0.5.0`). Its `Version` and `Template` choose the page; see [GraphiQL in the handler](#graphiql-in-the-handler) (`v0.6.0`). |
| `Playground`, `PlaygroundConfig` | Serves GraphQL Playground instead. |
| `RootObjectFn` | Builds the root value from the request. The handler has already read the body, so `r.Body` is empty unless `RestoreRequestBody` is set; the fields of a form body are in `r.FormValue`. |
| `RestoreRequestBody` | Leaves `r.Body` readable from the start after the handler has read a JSON or `application/graphql` body, for `RootObjectFn` and the code around the handler. It is restored once: a reader that consumes it, such as `RootObjectFn`, leaves it empty for the next unless it restores it in turn. A form body is still consumed (`v0.5.0`). |
| `PlanCache` | Passed to `graphql.Do` in `Params.PlanCache` for every request, so that a query the cache still holds skips validation and planning; see [Query plans and caching]({{< relref "../execution/query-plans" >}}). Nil, the default, plans every request (`v0.5.0`). |
| `ResponseCache` | Passed to `graphql.Do` in `Params.ResponseCache` for every request. A request that the cache holds a result for is served without running its resolvers; see [Response cache]({{< relref "../execution/response-cache" >}}) and [its notes for the handler](#response-cache-in-the-handler). Nil, the default, executes every request (`v0.5.0`). |
| `OmitEmptyLocations` | Leaves the `locations` key out of the errors that have no location, as in the specification, in every response and in the GraphiQL page. By default such an error has `"locations": []`, or `null` when `FormatErrorFn` sets none (`v0.5.0`). |
| `FormatErrorFn` | Replaces each error with the one it returns. It receives an `error`: for errors in the document and in resolvers, a `*gqlerrors.Error` with `Locations`, `Path` and, for resolvers, `OriginalError`; other errors, such as an empty request, are plain errors, so use `errors.As` rather than a type assertion. The location and path reach the client only if the function copies them. It undoes the [error presenter]({{< relref "../execution/errors#hiding-internal-errors" >}}) of the schema, since it receives the original error: use one or the other. |
| `ResultCallbackFn` | Called after a JSON response is written, with the request's params, the result and the encoded body; not when GraphiQL or Playground is served. For a rejected mutation, `params.RootObject` is nil, since `RootObjectFn` does not run (`v0.4.2`, `v0.3.3`). |

`handler.NewConfig()` returns a configuration with `Pretty` and `GraphiQL` on;
a `Config` literal starts with both off. Turn GraphiQL off where the schema
should not be browsable, such as in production, and bound the body size by
wrapping the handler, for example with `http.MaxBytesHandler(h, 1<<20)`; a body
over the limit gets an error response. The limit applies to the body only: a
request with the operation in its URL is read from there, whatever its body.

`ServeHTTP` passes `r.Context()` to `graphql.Do`; `ContextHandler(ctx, w, r)`
takes the context from you instead.

To keep your own handler and use only the request reading,
`handler.NewRequestOptions(r)` returns the query, variables and operation name
from any of the forms above. It does not report errors: a request it cannot read
gives empty options. It does not check the method or content type either, so a
server that executes the options itself must apply the same rule as the
handler: run mutations only from a `POST` with an `application/json` or
`application/graphql` body.

### GraphiQL in the handler

Since `v0.6.0` of the handler, `GraphiQL` serves GraphiQL 6.1.1, which has an
editor for request headers, for example to send an `Authorization` header. Set
`GraphiQLConfig.Version` to choose the version:

| `Version` | Page |
|-----------|------|
| empty, the default | The newest one below. It may change in a later release of the handler. |
| `"6.1.1"` | GraphiQL 6.1.1, with scripts from `esm.sh`. |
| `"0.11.11"` | Legacy: GraphiQL 0.11.11, the only one before `v0.6.0`, with scripts from `cdn.jsdelivr.net`. It cannot send request headers. Use it only when the page of 6.1.1 cannot run, such as behind a policy that you cannot change or in an old browser. |

With `GraphiQL` on and no `Template`, `handler.New` panics on any other version.
To serve one that is not in the table, use
[a page of your own](#a-graphiql-page-of-your-own).

The page of 6.1.1 keeps a query and its variables in its URL, so that it can be
shared, but not a mutation nor the headers. Keep secrets out of the query and
the variables, since the URL also stays in the browser history and in server
logs. The result it shows when it loads is computed without the headers of the
editor; run the query again to send them.

Its scripts come from `esm.sh`, in pinned versions. If your server sends a content
security policy, it has to allow, for this page:

```
script-src 'unsafe-inline' https://esm.sh;
style-src 'unsafe-inline' https://esm.sh;
font-src data:;
img-src data:;
worker-src blob: https://esm.sh;
connect-src 'self'
```

With an `Endpoint` on another origin, add that origin to `connect-src`. The
API also needs a CORS policy that allows the origin of the page, with
credentials, and the `Content-Type` header and those sent from the editor.

#### A GraphiQL page of your own

To serve another version of GraphiQL, load the scripts from your own host or use
a nonce in the policy, set `GraphiQLConfig.Template` to an
[`html/template`](https://pkg.go.dev/html/template). It is used whatever `Version`
says, and is executed with a
[`GraphiQLPage`](https://pkg.go.dev/github.com/gql-go/handler#GraphiQLPage). When it
fails, the response is a `500` without the error, so test the template with
`Execute`:

```go
page := template.Must(template.ParseFiles("graphiql.html"))
h := handler.New(&handler.Config{
	Schema:         &schema,
	GraphiQL:       true,
	GraphiQLConfig: &handler.GraphiQLConfig{Template: page},
})
```

In a script of the template, the fields are written as JavaScript strings, already
quoted and escaped:

```html
<script type="module">
  const { origin, pathname } = window.location;
  const endpoint = {{ .Endpoint }} || origin + pathname;
  const initialQuery = {{ .Query }};
  const initialVariables = {{ .Variables }};
  const initialResult = {{ .Result }};
</script>
```

`OperationName` is the operation the request selected, and `Request` is the
request for the page, from which a function of the template can read a nonce. The
pages of the handler are templates of the same kind, in its
[`graphiql`](https://github.com/gql-go/handler/tree/master/graphiql) directory:
copy one to start from.

### Response cache in the handler

A result served from the cache runs no resolver, nor the authorization inside
it. Read [Before you enable it]({{< relref "../execution/response-cache#before-you-enable-it" >}})
first: the scopes must tell apart the callers that may see different data.

Three options of `ResponseCacheConfig` matter with `Config.ResponseCache`:

- **`AllowRoot`, with `RootObjectFn`.** The root object is not part of the
  key, so a request whose `RootObjectFn` returns a non-empty root is not
  cached unless `AllowRoot` is set. Set it only when the scopes cover whatever
  the root holds that changes the result.
- **`DecodeHits`, with `ResultCallbackFn`.** For a result served from the
  cache, `Result.Data` is a `json.RawMessage`, not a map, unless `DecodeHits`
  is set. `Result.FromCache` tells such a result apart.
- **`AllowExtensions`, with a schema that has extensions.** Its requests are
  not cached without it; see
  [Schemas with extensions]({{< relref "../execution/response-cache#schemas-with-extensions" >}}).

The scopes read the request's context, so the middleware that authenticates
the caller runs before the handler, as in
[The request context](#the-request-context).

## Not covered yet

Subscriptions need a WebSocket or server-sent events transport, which neither
the library nor `gql-go/handler` provides yet; see
[Serving subscriptions]({{< relref "../execution/subscriptions#serving-subscriptions" >}})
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
	"mime"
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
		// Browsers send a JSON body to another site only after a CORS
		// preflight, so requiring it also keeps out forms from other sites.
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			writeErrors(w, http.StatusUnsupportedMediaType, "GraphQL requests must be application/json.")
			return
		}
		// A pointer, so that a body of null is told apart from an object.
		var req *request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err := dec.Decode(&req); err != nil {
			writeErrors(w, http.StatusBadRequest, "The request body is not valid JSON: "+err.Error())
			return
		}
		if err := dec.Decode(&struct{}{}); req == nil || err != io.EOF {
			writeErrors(w, http.StatusBadRequest, "The request body must hold a single JSON object.")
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

	send := func(method, contentType, body, user string) {
		r := httptest.NewRequest(method, "/graphql", strings.NewReader(body))
		r.Header.Set("Content-Type", contentType)
		if user != "" {
			r.Header.Set("X-User", user)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		out, _ := io.ReadAll(w.Body)
		fmt.Printf("%s %d %s", method, w.Code, out)
	}
	const typeJSON = "application/json"
	send("POST", typeJSON, `{"query":"{ me }"}`, "ged")
	send("POST", typeJSON, `{"query":"{ me }"}`, "")
	send("POST", typeJSON, `{"query":`, "ged")
	send("POST", "text/plain", `{"query":"{ me }"}`, "ged")
	send("GET", "", ``, "ged")
}
```

{{% /details %}}

The program serves the schema with `GraphQLHandler` behind `WithUser`, and sends
five requests through it with `httptest`: a signed-in query, an anonymous one,
a body that is not valid JSON, a plain text body, and a `GET`:

```text
POST 200 {"data":{"me":"ged"}}
POST 200 {"data":{"me":null},"errors":[{"message":"not signed in","locations":[{"line":1,"column":3}],"path":["me"]}]}
POST 400 {"data":null,"errors":[{"message":"The request body is not valid JSON: unexpected EOF","locations":[]}]}
POST 415 {"data":null,"errors":[{"message":"GraphQL requests must be application/json.","locations":[]}]}
GET 405 {"data":null,"errors":[{"message":"GraphQL requests must use POST.","locations":[]}]}
```
