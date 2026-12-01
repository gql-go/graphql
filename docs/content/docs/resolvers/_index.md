---
title: Resolvers
weight: 4
---

A resolver is the Go function that produces the value of a field. The executor
calls it with the parent value, the field's arguments and information about the
request, and completes what it returns according to the field's type.

Fields without a resolver use the [default resolver]({{< relref "default-resolver" >}}),
which reads the value from the parent. Guides on the request context and
concurrent resolvers follow, as tracked in
[#93](https://github.com/gql-go/graphql/issues/93).

{{< cards >}}
  {{< card link="resolve-functions" title="Resolve functions" icon="code" subtitle="ResolveParams and ResolveInfo, return values and errors, sharing and testing resolvers." >}}
  {{< card link="default-resolver" title="Default resolver" icon="switch-vertical" subtitle="How fields without a resolver read structs, maps and FieldResolver values, and the cases to watch." >}}
{{< /cards >}}
