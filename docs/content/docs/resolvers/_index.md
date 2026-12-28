---
title: Resolvers
description: "How GraphQL resolvers work in Go: resolve functions, the default resolver, the request context, concurrent resolvers, batch resolvers, loaders and field middleware."
weight: 5
---

A resolver is the Go function that produces the value of a field. The executor
calls it with the parent value, the field's arguments and information about the
request, and completes what it returns according to the field's type.

Fields without a resolver use the [default resolver]({{< relref "default-resolver" >}}),
which reads the value from the parent.

{{< cards >}}
  {{< card link="resolve-functions" title="Resolve functions" icon="code" subtitle="ResolveParams and ResolveInfo, return values and errors, sharing and testing resolvers." >}}
  {{< card link="default-resolver" title="Default resolver" icon="switch-vertical" subtitle="How fields without a resolver read structs, maps and FieldResolver values, and the cases to watch." >}}
  {{< card link="context" title="Context" icon="link" subtitle="Request values such as the signed-in user, per-request caches, and deadlines and cancellation." >}}
  {{< card link="concurrent-resolvers" title="Concurrent resolvers" icon="lightning-bolt" subtitle="Returning a function to run slow work in parallel, a helper, errors and mutations." >}}
  {{< card link="batch-resolvers" title="Batch resolvers" icon="collection" subtitle="One call for every value of a field at a level of the result, to load them together instead of one by one." >}}
  {{< card link="loaders" title="Loaders" icon="database" subtitle="A DataLoader: keys loaded from any field at a level fetched in one call, each once, and kept for the request." >}}
  {{< card link="selections" title="Selected fields" icon="view-list" subtitle="Seeing the fields requested below the current one, to load only the columns and relations that the query needs." >}}
  {{< card link="field-middleware" title="Field middleware" icon="adjustments" subtitle="Wrapping the resolvers of a schema in one place: authorization that fails closed, argument rewriting and logging." >}}
{{< /cards >}}
