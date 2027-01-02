---
title: Documentation
description: "Guides for gql-go/graphql, a code-first GraphQL library for Go: schema, resolvers, execution, subscriptions, validation and serving over HTTP."
weight: 1
---

`github.com/gql-go/graphql` is a code-first implementation of GraphQL in Go: the
schema is defined in Go code, and queries, mutations and subscriptions run
against it. It follows the [GraphQL specification](https://spec.graphql.org/)
and uses [`graphql-js`](https://github.com/graphql/graphql-js) as the reference
for behaviour.

It is the community-maintained continuation of
[`graphql-go/graphql`](https://github.com/graphql-go/graphql). Code written
against `graphql-go/graphql` `v0.8.1` keeps compiling. Bug fixes apply by default.
Changes to valid behaviour are opt-in.

## Start here

{{< cards >}}
  {{< card link="getting-started" title="Getting started" icon="play" subtitle="Install the library, define a first schema and run a query against it." >}}
  {{< card link="why-code-first" title="Why code-first" icon="light-bulb" subtitle="The schema as Go code: composed with functions, built at runtime, tested without a server, no generate step and no dependencies outside the standard library." >}}
{{< /cards >}}

## Schema

{{< cards >}}
  {{< card link="schema/objects-and-fields" title="Objects and fields" icon="cube" subtitle="Object types, fields, arguments, lists and non-null, and types that refer to each other." >}}
  {{< card link="schema/dynamic-schemas" title="Dynamic schemas" icon="puzzle" subtitle="Build a schema from configuration and register types before serving requests." >}}
  {{< card link="schema/interfaces-and-unions" title="Interfaces and unions" icon="collection" subtitle="Abstract types, ResolveType and IsTypeOf, and querying them with fragments." >}}
  {{< card link="schema/enums" title="Enums" icon="view-list" subtitle="Named values mapped to Go values, in fields and arguments." >}}
  {{< card link="schema/input-objects" title="Input objects" icon="pencil-alt" subtitle="Structured arguments for mutations, from literals and variables." >}}
  {{< card link="schema/inspecting-a-schema" title="Inspecting a schema" icon="search" subtitle="Look up types, fields and arguments in Go and find the objects an interface or union can return." >}}
  {{< card link="schema/custom-scalars" title="Custom scalars" icon="hashtag" subtitle="Leaf types with your own conversion to and from Go." >}}
  {{< card link="schema/directives" title="Directives" icon="at-symbol" subtitle="Built-in and custom directives in queries." >}}
  {{< card link="schema/introspection" title="Introspection" icon="eye" subtitle="Query the schema from a client and discover fields, arguments and concrete types." >}}
  {{< card link="schema/metadata" title="Metadata" icon="tag" subtitle="Values of your own attached to schema elements." >}}
{{< /cards >}}

## Go type mapping

{{< cards >}}
  {{< card link="schema/objects-from-structs" title="Objects from structs" icon="duplicate" subtitle="Object types derived from Go structs and their tags." >}}
  {{< card link="schema/inputs-from-structs" title="Inputs and arguments from structs" icon="document-duplicate" subtitle="Input objects and arguments derived from Go structs." >}}
  {{< card link="schema/queries-and-mutations" title="Queries and mutations from Go types" icon="search" subtitle="The queries and mutations of a model, registered in one call." >}}
  {{< card link="schema/scalars-from-types" title="Scalars and enums from Go types" icon="variable" subtitle="Map custom Go types to scalars and enums in derived objects and inputs." >}}
{{< /cards >}}

## Resolvers

{{< cards >}}
  {{< card link="resolvers/resolve-functions" title="Resolve functions" icon="code" subtitle="ResolveParams and ResolveInfo, return values, errors and panics, and testing resolvers." >}}
  {{< card link="resolvers/default-resolver" title="Default resolver" icon="switch-vertical" subtitle="How fields without a resolver read structs, maps and FieldResolver values." >}}
  {{< card link="resolvers/context" title="Context" icon="link" subtitle="Request values, per-request caches, deadlines and cancellation." >}}
  {{< card link="resolvers/concurrent-resolvers" title="Concurrent resolvers" icon="lightning-bolt" subtitle="Running slow work in parallel by returning a function." >}}
  {{< card link="resolvers/batch-resolvers" title="Batch resolvers" icon="collection" subtitle="One call for every value of a field at a level of the result." >}}
  {{< card link="resolvers/loaders" title="Loaders" icon="database" subtitle="A DataLoader: keys loaded from any field, fetched together and once." >}}
  {{< card link="resolvers/selections" title="Selected fields" icon="view-list" subtitle="The fields requested below the current one, to load only what the query needs." >}}
  {{< card link="resolvers/field-middleware" title="Field middleware" icon="adjustments" subtitle="Wrap resolvers to check permissions, rewrite arguments or log field access." >}}
{{< /cards >}}

<span id="other-topics"></span>

## Execution

{{< cards >}}
  {{< card link="execution/do-and-execute" title="Do and Execute" icon="play" subtitle="Running requests, operations, variables, the result, and prepared documents." >}}
  {{< card link="validation" title="Validation" icon="shield-check" subtitle="The specified rules, validating documents yourself, and writing and adding rules such as a depth limit." >}}
  {{< card link="execution/errors" title="Errors" icon="exclamation-circle" subtitle="Field errors, error codes, and masking internal errors." >}}
  {{< card link="execution/serialization" title="Serialization" icon="adjustments" subtitle="Reporting and rejecting values that cannot be serialized." >}}
  {{< card link="execution/extensions" title="Extensions" icon="puzzle" subtitle="Tracing, metrics and logging with hooks on every request and field." >}}
  {{< card link="query-plans" title="Query plans and caching" icon="chip" subtitle="Skipping validation and planning for repeated queries with PlanCache, normalization, and plans you keep." >}}
  {{< card link="response-cache" title="Response cache" icon="database" subtitle="Serving repeated queries from your own store, with cache hints in the schema, scopes per caller and versioned keys." >}}
  {{< card link="subscriptions" title="Subscriptions" icon="rss" subtitle="Subscription fields, running them with Subscribe, producing events, and ending them cleanly." >}}
{{< /cards >}}

<span id="http"></span>

## Integrations

{{< cards >}}
  {{< card link="http/serving-over-http" title="Serving over HTTP" icon="globe-alt" subtitle="Serving a schema from any router or framework, or with gql-go/handler." >}}
  {{< card link="execution/opentelemetry" title="OpenTelemetry" icon="chart-bar" subtitle="Traces and metrics of operations, batches and fields, with otelgql." >}}
{{< /cards >}}

## Language tools

{{< cards >}}
  {{< card link="language-tools" title="Language tools" icon="code" subtitle="Parsing documents, the syntax tree, printing, and walking and rewriting it with the visitor." >}}
{{< /cards >}}

## Migration and upgrades

{{< cards >}}
  {{< card link="migrating" title="Migrating from graphql-go" icon="switch-horizontal" subtitle="Move from graphql-go/graphql: the steps, what stays the same and the few changes that may need action." >}}
  {{< card link="upgrading" title="Upgrading" icon="book-open" subtitle="Check behaviour changes between releases and how to adapt your code." >}}
{{< /cards >}}

## Where to find what

These guides explain how to use the library. The details of each type and
function are in the API reference.

{{< cards >}}
  {{< card link="https://pkg.go.dev/github.com/gql-go/graphql" title="API reference" icon="book-open" subtitle="Every type and function, with runnable examples, on pkg.go.dev." >}}
  {{< card link="https://github.com/gql-go/graphql/tree/master/examples" title="Examples" icon="code" subtitle="Complete programs: CRUD, context, concurrent resolvers, custom scalars, HTTP servers." >}}
  {{< card link="https://github.com/gql-go/graphql#roadmap" title="Roadmap" icon="map" subtitle="What is planned next, with an issue for each item." >}}
  {{< card link="https://github.com/gql-go/graphql/releases" title="Release notes" icon="tag" subtitle="The changes in each version and who made them." >}}
{{< /cards >}}

## Versions

The guides describe the latest release. A feature added after `v0.9.0` is
marked with the version that introduced it.

## Getting help

- Questions and ideas: [GitHub Discussions](https://github.com/orgs/gql-go/discussions).
- Bugs and differences from the specification:
  [open an issue](https://github.com/gql-go/graphql/issues/new/choose).
- Security problems: follow the
  [security policy](https://github.com/gql-go/.github/blob/master/SECURITY.md)
  instead of opening a public issue.
- Something wrong or missing in these pages: use "Edit this page on GitHub" on
  any page, or open an issue.
