---
title: gql-go/handler
description: "Behaviour changes in each release of gql-go/handler: who is affected, what changed and how to adjust."
weight: 1000
---

The behaviour changes of each release of
[`gql-go/handler`](https://github.com/gql-go/handler), by release.

## Next release

No changes yet.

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
[Serving over HTTP]({{< relref "../http/serving-over-http#gql-gohandler" >}}).
