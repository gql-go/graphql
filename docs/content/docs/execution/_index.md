---
title: Execution
description: "How a GraphQL request is parsed, validated and executed in Go with graphql.Do and graphql.Execute, plus errors, serialization and extensions."
weight: 5
---

Executing a request takes three steps: parse the document, validate it against
the schema, and execute the chosen operation. `graphql.Do` runs all three;
`graphql.Execute` runs only the last, for a document you have already parsed and
validated.

{{< cards >}}
  {{< card link="do-and-execute" title="Do and Execute" icon="play" subtitle="Running requests, operations and variables, the root value, the result, and executing prepared documents." >}}
  {{< card link="errors" title="Errors" icon="exclamation-circle" subtitle="Request and field errors, error codes with extensions, reaching the original error, and masking internal errors." >}}
  {{< card link="serialization" title="Serialization" icon="adjustments" subtitle="Lenient, report and strict serialization of built-in scalars and enums, and moving to strict mode." >}}
  {{< card link="extensions" title="Extensions" icon="puzzle" subtitle="Hooks around parsing, validation, execution and each field, a tracing extension, hook failures and cost." >}}
{{< /cards >}}
