---
title: gql-go/handler
description: "Behaviour changes in each release of gql-go/handler: who is affected, what changed and how to adjust."
weight: 1000
---

The behaviour changes of each release of
[`gql-go/handler`](https://github.com/gql-go/handler), by release.

## Next release

### GraphiQL 6.1.1 is the default page

**Who is affected:** applications with `GraphiQL: true`, `handler.NewConfig()`
included, that set neither `GraphiQLConfig.Version` nor
`GraphiQLConfig.Template`.

**What changed:** browsers get GraphiQL 6.1.1, which has an editor for request
headers, instead of GraphiQL 0.11.11. Its scripts load from `esm.sh` instead of
`cdn.jsdelivr.net`, as JavaScript modules, which need a current browser. The
page keeps queries in its URL, but not mutations. Requests that do not get the
page are answered as before.

**How to adjust:** if a content security policy or a firewall restricts the
page, allow what [GraphiQL in the handler]({{< relref "../integrations/serving-over-http#graphiql-in-the-handler" >}})
lists. To keep the old page, which is now legacy, set its version:

```go
h := handler.New(&handler.Config{
	Schema:         &schema,
	GraphiQL:       true,
	GraphiQLConfig: &handler.GraphiQLConfig{Version: "0.11.11"},
})
```

## v0.5.0

### A request answered with the GraphiQL page is executed once

**Who is affected:** applications with `GraphiQL: true`, for requests that
carry a query, no `raw` query parameter and an `Accept` header with
`text/html` and without `application/json`, which the handler answers with the
GraphiQL page.

**What changed:** the handler executed such a request twice, once for the
response and once to fill the page, so a mutation sent this way ran twice, and
the result shown in the page did not go through `FormatErrorFn`. The request
is now executed once, and the page shows the result with the errors that
`FormatErrorFn` formatted.

**How to adjust:** no configuration change is needed. Update tests that
counted resolver calls to expect the calls of one execution of the operation,
and tests that checked the errors in the page to expect the output of
`FormatErrorFn`.

### gql-go/handler requires gql-go/graphql v0.20.0 or later

**Who is affected:** applications that build with a version of
`gql-go/graphql` older than `v0.20.0`, whether they require it themselves or
through another module; `go list -m github.com/gql-go/graphql` prints the
version a build selects.

**What changed:** `gql-go/handler` requires at least `v0.20.0` of
`gql-go/graphql`, the first release with `Params.ResponseCache` and
`ResultJSON`, which `Config.ResponseCache` and `Config.OmitEmptyLocations`
use. Go builds the highest version that any module requires, so upgrading the
handler brings the library to at least `v0.20.0`, with the behaviour changes
of each release in between.

**How to adjust:** before you upgrade the handler, read the pages of this guide
for the `gql-go/graphql` releases after the one your build selects today, up
to the one it selects afterwards, and adjust the code each one names.

## v0.4.1 and v0.3.2

### Mutations require a POST with a JSON or GraphQL body

**Who is affected:** clients that send mutations in a `GET` request or a form
body.

**What changed:** mutations run only from a `POST` with an `application/json`
or `application/graphql` body. `graphql-go/handler` ran them from `GET`
requests and form bodies too, which allowed cross-site request forgery with
cookie authentication
([GHSA-4gfj-j6mf-x2mh](https://github.com/gql-go/handler/security/advisories/GHSA-4gfj-j6mf-x2mh)).

**How to adjust:** send mutations as a `POST` with JSON; see
[Serving over HTTP]({{< relref "../integrations/serving-over-http#gql-gohandler" >}}).
