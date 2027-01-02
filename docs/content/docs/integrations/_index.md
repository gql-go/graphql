---
title: Integrations
description: "Connect a Go GraphQL schema to what surrounds it: serve it over HTTP with any router or with gql-go/handler, and send its traces and metrics to OpenTelemetry."
weight: 7
---

The library runs requests and depends only on the Go standard library. These
guides connect it to the rest of a service. Code that needs another dependency
is in a module of its own, which you add only if you use it.

{{< cards >}}
  {{< card link="../http/serving-over-http" title="Serving over HTTP" icon="globe-alt" subtitle="A handler of your own for any router or framework, the request context, and the ready-made gql-go/handler." >}}
  {{< card link="../execution/opentelemetry" title="OpenTelemetry" icon="chart-bar" subtitle="Traces and metrics of operations, batches and fields with otelgql, and what is recorded of each request." >}}
{{< /cards >}}
