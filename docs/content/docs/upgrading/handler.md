---
title: gql-go/handler
description: "Behaviour changes in each release of gql-go/handler: who is affected, what changed and how to adjust."
weight: 1000
---

The behaviour changes of each release of
[`gql-go/handler`](https://github.com/gql-go/handler), by release.

## Next release

### gql-go/handler requires gql-go/graphql v0.19.1

**Who is affected:** applications whose `go.mod` requires a version of
`gql-go/graphql` older than `v0.19.1`.

**What changed:** `gql-go/handler` requires `gql-go/graphql` `v0.19.1`, for
`Params.PlanCache`, which `Config.PlanCache` uses. `v0.19.1` is the first
release whose normalizing plan cache keeps operations with different names
apart. Go builds the highest
version any module requires, so upgrading the handler brings the library to
`v0.19.1` too, with the behaviour changes of each release in between.

**How to adjust:** before you upgrade the handler, read the pages of this guide
for the `gql-go/graphql` releases after the one you use, up to
[v0.19]({{< relref "v0.19" >}}), and adjust the code each one names.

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
