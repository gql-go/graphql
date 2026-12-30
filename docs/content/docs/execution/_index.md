---
title: Execution
description: "How a GraphQL request is parsed, validated and executed in Go with graphql.Do and graphql.Execute, plus errors, serialization and extensions."
weight: 6
---

Executing a request takes three steps: parse the document, validate it against
the schema, and execute the chosen operation. `graphql.Do` runs all three;
`graphql.Execute` runs only the last, for a document you have already parsed and
validated.

{{< cards >}}
  {{< card link="do-and-execute" title="Do and Execute" icon="play" subtitle="Running requests, operations and variables, the root value, the result, and executing prepared documents." >}}
  {{< card link="../validation" title="Validation" icon="shield-check" subtitle="The specified rules, validating documents yourself, and writing and adding rules such as a depth limit." >}}
  {{< card link="errors" title="Errors" icon="exclamation-circle" subtitle="Request and field errors, error codes with extensions, reaching the original error, and masking internal errors." >}}
  {{< card link="serialization" title="Serialization" icon="adjustments" subtitle="Lenient, report and strict serialization of built-in scalars and enums, and moving to strict mode." >}}
  {{< card link="extensions" title="Extensions" icon="puzzle" subtitle="Hooks around parsing, validation, execution and each field, a tracing extension, hook failures and cost." >}}
  {{< card link="opentelemetry" title="OpenTelemetry" icon="chart-bar" subtitle="Traces and metrics of operations, batches and fields with otelgql, and what is recorded of each request." >}}
  {{< card link="../query-plans" title="Query plans and caching" icon="chip" subtitle="Skipping validation and planning for repeated queries with PlanCache, normalization, and plans you keep." >}}
  {{< card link="../response-cache" title="Response cache" icon="database" subtitle="Serving repeated queries from your own store, with cache hints in the schema, scopes per caller and versioned keys." >}}
  {{< card link="../subscriptions" title="Subscriptions" icon="rss" subtitle="Subscription fields, running them with Subscribe, producing events, and ending them cleanly." >}}
{{< /cards >}}
