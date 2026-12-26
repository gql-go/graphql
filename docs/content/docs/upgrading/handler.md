---
title: gql-go/handler
description: "Behaviour changes in each release of gql-go/handler: who is affected, what changed and how to adjust."
weight: 1000
---

The behaviour changes of each release of
[`gql-go/handler`](https://github.com/gql-go/handler), by release.

## Next release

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

**How to adjust:** nothing to change. Resolvers that counted calls, or tests
that expected the unformatted errors in the page, see one call and the
formatted errors.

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
[Serving over HTTP]({{< relref "../serving-over-http#gql-gohandler" >}}).
