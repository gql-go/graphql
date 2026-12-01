---
title: Resolvers
weight: 4
---

A resolver is the Go function that produces the value of a field. The executor
calls it with the parent value, the field's arguments and information about the
request, and completes what it returns according to the field's type.

Fields without a resolver use the default resolver, which reads the value from
the parent. The guides in this section cover writing resolvers, the default
resolver, the request context and resolvers that run concurrently.

{{< cards >}}
  {{< card link="resolve-functions" title="Resolve functions" icon="code" subtitle="ResolveParams and ResolveInfo, return values and errors, sharing and testing resolvers." >}}
{{< /cards >}}
