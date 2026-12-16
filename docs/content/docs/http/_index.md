---
title: HTTP
description: "Serve a GraphQL schema over HTTP in Go, with a handler of your own or with gql-go/handler."
weight: 12
sidebar:
  exclude: true
---

`graphql.Do` runs a request given as text; serving it over HTTP takes a handler
that reads the request and writes the result. You can write one in a few lines
and mount it in any router, or use [`gql-go/handler`](https://github.com/gql-go/handler).

{{< cards >}}
  {{< card link="serving-over-http" title="Serving over HTTP" icon="globe-alt" subtitle="A handler of your own for any router or framework, the request context, and the ready-made gql-go/handler." >}}
{{< /cards >}}
