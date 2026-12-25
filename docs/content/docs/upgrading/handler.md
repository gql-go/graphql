---
title: gql-go/handler
description: "Behaviour changes in each release of gql-go/handler: who is affected, what changed and how to adjust."
weight: 1000
---

The behaviour changes of each release of
[`gql-go/handler`](https://github.com/gql-go/handler), by release.

## Next release

### gql-go/handler requires gql-go/graphql v0.19.1 or later

**Who is affected:** applications that build with a version of
`gql-go/graphql` older than `v0.19.1`, whether they require it themselves or
through another module; `go list -m github.com/gql-go/graphql` prints the
version a build selects.

**What changed:** `gql-go/handler` requires at least `v0.19.1` of
`gql-go/graphql`, for `Params.PlanCache`, which `Config.PlanCache` uses.
`v0.19.1` is the first release whose normalizing plan cache keeps operations
with different names apart. Go builds the highest version that any module
requires, so upgrading the handler brings the library to at least `v0.19.1`,
with the behaviour changes of each release in between.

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
[Serving over HTTP]({{< relref "../serving-over-http#gql-gohandler" >}}).
