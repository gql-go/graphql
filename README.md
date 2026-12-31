[![gql-go/graphql: code-first GraphQL for Go](.github/banner.webp)](https://gql-go.github.io/graphql/)

# graphql

[![CI](https://github.com/gql-go/graphql/actions/workflows/ci.yml/badge.svg)](https://github.com/gql-go/graphql/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/gql-go/graphql?sort=semver)](https://github.com/gql-go/graphql/releases/latest)
[![Coverage](https://codecov.io/gh/gql-go/graphql/graph/badge.svg)](https://codecov.io/gh/gql-go/graphql)
[![Documentation](https://img.shields.io/badge/docs-guides-e10098)](https://gql-go.github.io/graphql/)
[![Go Reference](https://pkg.go.dev/badge/github.com/gql-go/graphql.svg)](https://pkg.go.dev/github.com/gql-go/graphql)

A code-first implementation of GraphQL in Go, following the official reference
implementation [`graphql-js`](https://github.com/graphql/graphql-js).

This is a community-maintained continuation of
[`graphql-go/graphql`](https://github.com/graphql-go/graphql).

Guides: [gql-go.github.io/graphql](https://gql-go.github.io/graphql/). API
reference: [pkg.go.dev](https://pkg.go.dev/github.com/gql-go/graphql).

## Why this repository exists

`graphql-go/graphql` was created by [Hafiz Ismail](https://github.com/sogko) and
has been maintained for years by [Chris Ramón](https://github.com/chris-ramon).
It is a solid library that many production systems depend on, and every line of
it is their work and that of its contributors. Thank you.

The original project is in maintenance mode. Its last release, `v0.8.1`, is from
April 2023. Fixes merged since then have not been released, and pull requests
for long-requested features have been open for years. `graphql-go/graphql`
still lacks features from three editions of the GraphQL specification
([October 2021](https://spec.graphql.org/October2021/),
[September 2025](https://spec.graphql.org/September2025/) and
[September 2026](https://spec.graphql.org/September2026/)).

This repository exists to keep the library moving:

- regular releases;
- issues and pull requests that get an answer;
- catching up with the current GraphQL specification;
- new features, added without breaking the code you already have.

It is not a rewrite and not a different library. If the original project resumes
active development, we will gladly work on bringing the two back together.

## Our commitments

**Specification compliance.** The library follows the
[GraphQL specification](https://spec.graphql.org/) and uses `graphql-js` as the
reference for behaviour. Where the library differs from the specification today,
that is a bug or a roadmap item, not a design choice.

**Backward compatibility.** Code written against `graphql-go/graphql` `v0.8.1`
keeps compiling, and keeps behaving the same way wherever its behaviour was
correct:

- the API only grows: new fields on config structs, new functions next to the
  existing ones, and CI rejects the removal or change of an exported symbol;
- bugs inherited from upstream, such as panics, races, results that change
  between runs and behaviour that departs from the specification, are fixed in
  the default behaviour;
- a change to behaviour that is valid today is opt-in, enabled through
  configuration;
- a security fix changes the default when a vulnerability cannot be fixed
  safely behind an option, even in a patch release, with an advisory that says
  what changed and what to do, as the
  [security policy](https://github.com/gql-go/.github/blob/master/SECURITY.md)
  describes;
- every behaviour change is listed by release, with how to adjust the code, in
  [Upgrading between releases](https://gql-go.github.io/graphql/docs/upgrading/);
- each minor release is first published as a release candidate, such as
  `v0.15.0-rc.1`, that you can try on your code before the release, as
  described in
  [Release candidates](https://gql-go.github.io/graphql/docs/upgrading/#release-candidates).

[Why some behaviour changes](https://gql-go.github.io/graphql/docs/migrating/#why-some-behaviour-changes)
explains where the line is drawn and why.

## Getting started

```bash
go get github.com/gql-go/graphql
```

The module depends only on the Go standard library, so it brings no other
module into your project; see
[Why code-first](https://gql-go.github.io/graphql/docs/why-code-first/#only-the-standard-library).

The example below defines a schema with a single `hello` field and runs a query
against it.

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
)

func main() {
	fields := graphql.Fields{
		"hello": &graphql.Field{
			Type: graphql.String,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return "world", nil
			},
		},
	}
	rootQuery := graphql.ObjectConfig{Name: "RootQuery", Fields: fields}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(rootQuery)})
	if err != nil {
		log.Fatalf("failed to create schema: %v", err)
	}

	r := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ hello }`})
	if len(r.Errors) > 0 {
		log.Fatalf("failed to execute operation: %+v", r.Errors)
	}
	rJSON, _ := json.Marshal(r)
	fmt.Printf("%s\n", rJSON) // {"data":{"hello":"world"}}
}
```

More examples are in [`examples/`](examples/). The
[guides](https://gql-go.github.io/graphql/docs/) cover the rest, including the
options that change behaviour, such as
[strict serialization](https://gql-go.github.io/graphql/docs/execution/serialization/)
of scalars and enums.

### Migrating from `graphql-go/graphql`

The package name and the API are unchanged; only the module path is different.
Replace the import prefix across your code:

```
github.com/graphql-go/graphql  ->  github.com/gql-go/graphql
```

### Go version

gql-go requires Go 1.27 or newer. The original library supported Go 1.21, which
has been out of support since 2024; as a project starting over, gql-go moved to
the current Go release to use the language as it is today and to stay on Go
versions that receive fixes ([#5](https://github.com/gql-go/graphql/issues/5)).
With the default `GOTOOLCHAIN=auto`, the `go` command downloads Go 1.27 when
needed.

If you cannot upgrade Go yet, stay on `v0.9.x`: it builds with Go 1.21 and
receives security fixes until Go 1.27 reaches end of support, expected in August
2027.

## Features

### Inherited from `graphql-go/graphql`

- [Operations](https://gql-go.github.io/graphql/docs/execution/do-and-execute/):
  queries and mutations (`Do`, `Execute`) and
  [subscriptions](https://gql-go.github.io/graphql/docs/subscriptions/) (`Subscribe`).
- [Type system](https://gql-go.github.io/graphql/docs/schema/):
  objects, interfaces, unions, enums, input objects, lists and non-null,
  defined in Go code. See how to
  [build schemas from configuration](https://gql-go.github.io/graphql/docs/schema/dynamic-schemas/)
  and [inspect schemas in Go](https://gql-go.github.io/graphql/docs/schema/inspecting-a-schema/).
  The Go type mapping section covers
  [existing struct bindings](https://gql-go.github.io/graphql/docs/schema/objects-from-structs/#existing-code-using-bindfields-and-bindarg).
- [Scalars](https://gql-go.github.io/graphql/docs/schema/custom-scalars/):
  `Int`, `Float`, `String`, `Boolean`, `ID` and `DateTime`, plus custom scalars.
- [Directives](https://gql-go.github.io/graphql/docs/schema/directives/):
  `@include`, `@skip` and `@deprecated`, plus custom directives declared in the schema.
- [Introspection](https://gql-go.github.io/graphql/docs/schema/introspection/) and
  [validation](https://gql-go.github.io/graphql/docs/validation/), with custom
  rules through `ValidateDocument` that can
  [follow fragments and variable uses](https://gql-go.github.io/graphql/docs/validation/#follow-fragments-and-variable-uses).
- [Language tools](https://gql-go.github.io/graphql/docs/language-tools/):
  [lexer](https://gql-go.github.io/graphql/docs/language-tools/#tokens-and-locations),
  parser, printer and
  [visitor](https://gql-go.github.io/graphql/docs/language-tools/#visiting)
  for queries and schema definition language (`language/`).
- [Resolvers](https://gql-go.github.io/graphql/docs/resolvers/):
  `context.Context` propagation, a default resolver for structs
  and maps, lazily defined fields for circular types, and resolvers that return
  a function to run concurrently.
- [Extensions](https://gql-go.github.io/graphql/docs/execution/extensions/):
  hooks around parsing, validation, execution and field resolution.

### Added in gql-go

- [Query plans and caching](https://gql-go.github.io/graphql/docs/query-plans/):
  `PlanQuery`, `ExecutePlan` and `PlanCache`, to reuse the planning work of a
  repeated operation, and [`Params.PlanCache`](https://gql-go.github.io/graphql/docs/query-plans/#in-graphqldo)
  to validate and plan a repeated operation once in `graphql.Do`, and to share
  the plan of a repeated subscription in
  [`graphql.Subscribe`](https://gql-go.github.io/graphql/docs/query-plans/#in-graphqlsubscribe).
- [Strict serialization](https://gql-go.github.io/graphql/docs/execution/serialization/)
  of scalars and enums, with a report mode to find the values it would change.
- [Null arguments](https://gql-go.github.io/graphql/docs/schema/objects-and-fields/#null-and-omitted-arguments):
  the `null` literal, `ResolveParams.ArgumentState` to tell an explicit `null`
  from an omitted argument, and the `Coercion` option, whose
  [spec mode](https://gql-go.github.io/graphql/docs/schema/objects-and-fields/#variables-in-spec-mode)
  rejects variables of another JSON type.
- [`Result.ErrorsJoined`](https://gql-go.github.io/graphql/docs/execution/errors/#reaching-the-original-error):
  the errors of a result as one Go `error`, for `errors.Is` and `errors.As`.
- [Kinds of error](https://gql-go.github.io/graphql/docs/execution/errors/#kinds-of-error):
  `FormattedError.Kind` tells a syntax, validation, resolver or panic error
  from the others, and `ErrorCodes` gives
  [a code to each](https://gql-go.github.io/graphql/docs/execution/errors/#codes-for-every-error).
- [Metadata](https://gql-go.github.io/graphql/docs/schema/metadata/) on types,
  fields and arguments, the equivalent of `extensions` in `graphql-js`.
- [Typed resolvers](https://gql-go.github.io/graphql/docs/resolvers/resolve-functions/#typed-fields):
  `TypedField`, `ArgsAs`, `SourceAs`, `Optional` and `TypedEnum`.
- [Objects](https://gql-go.github.io/graphql/docs/schema/objects-from-structs/),
  [inputs and arguments](https://gql-go.github.io/graphql/docs/schema/inputs-from-structs/)
  and [scalars and enums](https://gql-go.github.io/graphql/docs/schema/scalars-from-types/)
  derived from Go types, including create, update and patch inputs from one
  struct, and [deprecated inputs](https://gql-go.github.io/graphql/docs/schema/inputs-from-structs/#deprecated-fields).
- A [default resolver](https://gql-go.github.io/graphql/docs/resolvers/default-resolver/)
  that can be replaced on the schema and can find fields promoted from embedded
  structs.
- [Field middleware](https://gql-go.github.io/graphql/docs/resolvers/field-middleware/):
  a chain around the resolvers of the schema's fields, registered on the
  schema; introspection fields and `Subscribe` functions are not wrapped.
- An [error presenter](https://gql-go.github.io/graphql/docs/execution/errors/#presenting-errors)
  that presents or masks every error of a result in one place, and
  `FormattedError.Cause` to reach the error a resolver returned.
  [`MaskErrors`](https://gql-go.github.io/graphql/docs/execution/errors/#hiding-internal-errors)
  is a presenter that hides the errors not meant for clients, panics included.
- A [panic handler](https://gql-go.github.io/graphql/docs/execution/errors/#reporting-panics):
  `SchemaConfig.PanicHandler` receives each panic of a request with its stack,
  for logs and crash reports.
- [Parser limits](https://gql-go.github.io/graphql/docs/execution/do-and-execute/#parser-limits)
  on the tokens and the nesting of a document.
- [Custom validation rules in `Do`](https://gql-go.github.io/graphql/docs/validation/#adding-rules),
  and [ready-made rules](https://gql-go.github.io/graphql/docs/validation/#limits-and-introspection)
  for maximum depth, maximum aliases, disabling introspection and
  [rejecting deprecated elements](https://gql-go.github.io/graphql/docs/validation/#deprecated-elements).
- [Validation limits](https://gql-go.github.io/graphql/docs/validation/#validation-limits)
  on the work of validating a document and on the errors it reports, and
  [limit errors](https://gql-go.github.io/graphql/docs/execution/do-and-execute/#parser-limits)
  that `errors.Is` matches, to tell a rejected document from a failed one.
- [`HideSuggestions`](https://gql-go.github.io/graphql/docs/validation/#hiding-the-schema):
  validation errors that do not suggest the names of the schema.
- [OpenTelemetry traces and metrics](https://gql-go.github.io/graphql/docs/execution/opentelemetry/),
  in the [`gql-go/otelgql`](https://github.com/gql-go/otelgql) module.
- The [October 2021](https://spec.graphql.org/October2021/) edition of the
  specification: [interfaces that implement interfaces](https://gql-go.github.io/graphql/docs/schema/interfaces-and-unions/#interfaces-that-implement-interfaces),
  [repeatable directives](https://gql-go.github.io/graphql/docs/schema/directives/#declaring-a-directive),
  [`@specifiedBy`](https://gql-go.github.io/graphql/docs/schema/custom-scalars/#defining-a-scalar),
  a [description on the schema](https://gql-go.github.io/graphql/docs/schema/objects-and-fields/#the-schema)
  and [directives on variable definitions](https://gql-go.github.io/graphql/docs/schema/directives/#declaring-a-directive).
- The [September 2025](https://spec.graphql.org/September2025/) edition of the
  specification: [`@oneOf` input objects](https://gql-go.github.io/graphql/docs/schema/input-objects/#oneof-input-objects)
  (including rejecting recursive ones with no finite value),
  [`@deprecated` on arguments and input fields](https://gql-go.github.io/graphql/docs/schema/directives/#built-in-directives),
  [schema coordinates](https://gql-go.github.io/graphql/docs/language-tools/#schema-coordinates),
  [descriptions on executable documents](https://gql-go.github.io/graphql/docs/upgrading/v0.19/#operations-fragments-and-variable-definitions-take-descriptions),
  [full Unicode support in the lexer](https://gql-go.github.io/graphql/docs/upgrading/v0.19/#unicode-escapes-in-strings-follow-the-specification),
  and [single root field validation for subscriptions](https://gql-go.github.io/graphql/docs/validation/#the-specified-rules)
  (without `@skip` or `@include`).
- [Concurrent resolvers](https://gql-go.github.io/graphql/docs/resolvers/concurrent-resolvers/):
  opt-in parallel execution of sibling fields through `SchemaConfig.Concurrency`
  and `Field.Concurrency`, with concurrency limits.
- [Batch resolvers](https://gql-go.github.io/graphql/docs/resolvers/batch-resolvers/):
  `Field.BatchResolve`, to resolve a field across sibling items in one call.
- [Selected fields](https://gql-go.github.io/graphql/docs/resolvers/selections/):
  `ResolveParams.Selections` tells a resolver which fields the operation
  selects below it, to load only those.
- [Context for the fields below](https://gql-go.github.io/graphql/docs/resolvers/context/#passing-values-to-the-fields-below):
  `SetChildContext` passes values, such as the arguments of a field, to the
  resolvers below it.
- [Request extensions](https://gql-go.github.io/graphql/docs/execution/do-and-execute/#request-extensions):
  resolvers read the `extensions` of a request, and
  [add to those of the response](https://gql-go.github.io/graphql/docs/execution/extensions/#adding-to-the-response-from-a-resolver)
  with `AppendResponseExtension`.
- Hooks for tracing: extensions are told
  [the operation](https://gql-go.github.io/graphql/docs/execution/extensions/#the-operation),
  [batch calls](https://gql-go.github.io/graphql/docs/execution/extensions/#batches)
  and the end of a field that panics, and
  [`RedactLiterals` and `OperationSignature`](https://gql-go.github.io/graphql/docs/language-tools/#redacted-text-and-signatures)
  print a document without the values in it.
- [Custom root values](https://gql-go.github.io/graphql/docs/execution/do-and-execute/#root-value):
  `Params.Root`, to pass any Go value as the root in `Do` and `Subscribe`.
- Schema utilities: [validate SDL](https://gql-go.github.io/graphql/docs/validation/#validating-sdl)
  (`ValidateSDL`), [build a schema from SDL](https://gql-go.github.io/graphql/docs/schema/dynamic-schemas/#build-a-schema-from-sdl)
  (`BuildSchema`), [print a schema as SDL](https://gql-go.github.io/graphql/docs/schema/inspecting-a-schema/#print-the-schema-as-sdl)
  (`PrintSchema`) and [detect breaking and dangerous changes](https://gql-go.github.io/graphql/docs/schema/inspecting-a-schema/#compare-schemas-for-compatibility)
  (`FindBreakingChanges`, `FindDangerousChanges`).
- [Queries and mutations of a model](https://gql-go.github.io/graphql/docs/schema/queries-and-mutations/):
  `RegisterQueries` and `RegisterMutations` add its lookup, list, create,
  update, patch and delete fields in one call, with
  [pages](https://gql-go.github.io/graphql/docs/schema/queries-and-mutations/#paged-queries)
  and [Relay cursor connections](https://gql-go.github.io/graphql/docs/schema/queries-and-mutations/#cursor-connections),
  and [`MergeArgs`](https://gql-go.github.io/graphql/docs/schema/inputs-from-structs/#composing-argument-groups)
  composes groups of arguments.
- [Loaders](https://gql-go.github.io/graphql/docs/resolvers/loaders/):
  a generic `Loader` that fetches the keys requested by any field at one level
  of the result in one call, and keeps them for the request.
- A [response cache](https://gql-go.github.io/graphql/docs/response-cache/):
  opt-in `CacheHint`s and `Params.ResponseCache`, to serve the result of a
  query from a store that the application provides.
- [`Int64`, `Uint64`, `JSON` and `JSONObject`](https://gql-go.github.io/graphql/docs/schema/custom-scalars/#64-bit-integers-and-json)
  scalars.
- [`NullIf`](https://gql-go.github.io/graphql/docs/resolvers/resolve-functions/#returning-null-for-absent-objects),
  to return `null` for an absent object, and
  [`CompletionConfig.NilMapAsNull`](https://gql-go.github.io/graphql/docs/resolvers/resolve-functions/#return-values),
  to complete a nil map as `null`.
- [`WaitForResolvers`](https://gql-go.github.io/graphql/docs/resolvers/context/#waiting-for-the-resolvers):
  `Do` returns only once the resolvers it started have returned.
- [`AllowThunkFieldAdditions`](https://gql-go.github.io/graphql/docs/schema/objects-and-fields/#types-that-refer-to-each-other):
  `AddFieldConfig` on objects and input objects whose fields are a thunk.
- [`ResultJSON`](https://gql-go.github.io/graphql/docs/execution/errors/#formattederror):
  encodes a result without the empty `locations` of errors that have none.

## Roadmap

Everything below is planned as an additive, backward-compatible change. The order
inside each group is the intended priority; it will change with feedback. Each
item links to its issue: comment there if it matters to you or before starting
work on it. The [Roadmap project](https://github.com/orgs/gql-go/projects/1)
shows what is free to pick up and what is in progress. Bugs are not listed here:
they are issues with the
[`bug` label](https://github.com/gql-go/graphql/issues?q=is%3Aissue+is%3Aopen+label%3Abug),
fixed in the next release. A delivered item stays here, marked "In the next
release", until its release; then a feature moves to [Features](#features), and
any other item leaves the list.

### 1. Correctness

- Scalars can report a serialization error, through a serialize function
  that returns one. ([#8](https://github.com/gql-go/graphql/issues/8))
- Strict default resolver: a field it cannot find on the source becomes an
  error instead of a silent `null`. ([#9](https://github.com/gql-go/graphql/issues/9))
- A resolver that returns a value and an error yields `null` for the field,
  as the specification requires. ([#125](https://github.com/gql-go/graphql/issues/125))
- A cancelled mutation returns the fields that ran, instead of `null`. ([#239](https://github.com/gql-go/graphql/issues/239))
- An option to skip a field's resolver when an extension's
  `ResolveFieldDidStart` fails. ([#182](https://github.com/gql-go/graphql/issues/182))

### 2. Building blocks

- Executable custom directives, built on field middleware. ([#13](https://github.com/gql-go/graphql/issues/13))
- The information a resolver needs reachable in one call: arguments of
  directives applied to the field, argument definitions, the operation
  type. ([#175](https://github.com/gql-go/graphql/issues/175))
- Middleware around the execution of an operation, to run it inside a
  transaction or replace its result. ([#520](https://github.com/gql-go/graphql/issues/520))
- A context of its own for each event of a subscription. ([#521](https://github.com/gql-go/graphql/issues/521))
- A schema built from an introspection result, to print a remote schema,
  compare it and validate documents against it. ([#523](https://github.com/gql-go/graphql/issues/523))
- Declarative authorization, with guards on fields and object types. ([#537](https://github.com/gql-go/graphql/issues/537))
- An analysis stage that sees the planned operation with its coerced
  variables. ([#542](https://github.com/gql-go/graphql/issues/542))
- Directives applied to schema definitions in code, and printed in the
  SDL. ([#543](https://github.com/gql-go/graphql/issues/543))
- The data resolved so far returned when an execution reaches its
  deadline. ([#545](https://github.com/gql-go/graphql/issues/545))
- Arguments and input fields marked as secret, with helpers that keep their
  values out of logs. ([#663](https://github.com/gql-go/graphql/issues/663))
- The document and schema utilities that tools need, such as separating
  operations and extending a schema. ([#548](https://github.com/gql-go/graphql/issues/548))
- Hooks that change fields and types while a schema is built. ([#550](https://github.com/gql-go/graphql/issues/550))

### 3. Security

- Query cost analysis, with a cost per field. ([#21](https://github.com/gql-go/graphql/issues/21))
- Persisted and trusted documents: execute only operations registered in
  advance, identified by hash. ([#22](https://github.com/gql-go/graphql/issues/22))
- Parts of the schema hidden per request, in validation and introspection. ([#75](https://github.com/gql-go/graphql/issues/75))
- A limit on the number of fields of an operation. ([#519](https://github.com/gql-go/graphql/issues/519))
- More opt-in limits (directives, repeated fields, document size, result
  size) and a preset with a report-only mode. ([#544](https://github.com/gql-go/graphql/issues/544))
- An option to limit the size of the request body, in `gql-go/handler`. ([handler#47](https://github.com/gql-go/handler/issues/47))

### 4. Specification catch-up

September 2026 edition:

- Directives on directive definitions, including `@deprecated`, and directive
  extensions. ([#328](https://github.com/gql-go/graphql/issues/328))
- Empty selection sets. ([#329](https://github.com/gql-go/graphql/issues/329))

Introspection for these features includes `includeDeprecated`, `isDeprecated`
and `deprecationReason` on directives.

Divergences from the specification:

- The result of a request error has no `data` entry. ([#559](https://github.com/gql-go/graphql/issues/559))
- An option for the fields of a response to follow the order of the request. ([#560](https://github.com/gql-go/graphql/issues/560))
- Decide which opt-in behaviours, such as the specification's coercion of
  `null` and errors without an empty `locations`, become the default. ([#233](https://github.com/gql-go/graphql/issues/233))

- A conformance suite ported from the `graphql-js` tests, to measure and
  protect specification compliance. ([#32](https://github.com/gql-go/graphql/issues/32))

### 5. Performance

- Cheaper concurrent resolvers on fields that do not block. ([#528](https://github.com/gql-go/graphql/issues/528))
- The data of a result already encoded as JSON, as an opt-in. ([#610](https://github.com/gql-go/graphql/issues/610))

### 6. Go ergonomics

- Typed channels returned by `Subscribe` stream their events. ([#151](https://github.com/gql-go/graphql/issues/151))
- A typed `Subscribe` for `TypedField`. ([#208](https://github.com/gql-go/graphql/issues/208))
- Text decoded into the value of a database null type whose `Scan` rejects
  it, as for a date literal. ([#263](https://github.com/gql-go/graphql/issues/263))
- Page size limits, extra fields and keyset helpers for connections and
  pages. ([#535](https://github.com/gql-go/graphql/issues/535))
- `LoadMany`, keyed and grouped fetch functions and statistics for
  `Loader`. ([#536](https://github.com/gql-go/graphql/issues/536))
- Validation of arguments and input fields before the resolver runs. ([#538](https://github.com/gql-go/graphql/issues/538))
- Unions, interfaces and `oneOf` inputs derived from Go types. ([#539](https://github.com/gql-go/graphql/issues/539))
- Expected errors returned as data, from Go error types. ([#540](https://github.com/gql-go/graphql/issues/540))
- The `Node` interface, the `node` and `nodes` fields and typed global
  IDs. ([#541](https://github.com/gql-go/graphql/issues/541))
- Utilities for testing a schema and its resolvers. ([#547](https://github.com/gql-go/graphql/issues/547))
- In-process topics for subscriptions. ([#549](https://github.com/gql-go/graphql/issues/549))
- Order and filter inputs derived from Go structs. ([#551](https://github.com/gql-go/graphql/issues/551))
- The common scalars: a guide for `UUID` and `Decimal`, and scalars for a
  calendar date and a time of day. ([#690](https://github.com/gql-go/graphql/issues/690))

### 7. Ecosystem

- HTTP transport, in [`gql-go/handler`](https://github.com/gql-go/handler):
  the GraphQL over HTTP specification (`application/graphql-response+json`
  and status codes), `graphql-transport-ws`, server-sent events and
  persisted queries. ([handler#4](https://github.com/gql-go/handler/issues/4))
- Apollo Federation v2 subgraph support. ([#41](https://github.com/gql-go/graphql/issues/41))
- Ready stores for the response cache, such as Redis and Memcached, in a
  module of its own. ([#689](https://github.com/gql-go/graphql/issues/689))
- Panics and server errors reported to an error tracking service, in a
  module of its own. ([#691](https://github.com/gql-go/graphql/issues/691))
- A schema served to AI agents through the Model Context Protocol, in a
  module of its own. ([#692](https://github.com/gql-go/graphql/issues/692))
- `@defer` and `@stream`, once the proposal is stable. ([#43](https://github.com/gql-go/graphql/issues/43))
- A current GraphiQL with a request header editor, in `gql-go/handler`. In
  the next release. ([handler#13](https://github.com/gql-go/handler/issues/13))
- File uploads with multipart requests, in `gql-go/handler`. ([handler#15](https://github.com/gql-go/handler/issues/15))
- The raw body of form-urlencoded requests available to `RootObjectFn`, in
  `gql-go/handler`. ([handler#31](https://github.com/gql-go/handler/issues/31))
- Connection controls for the WebSocket transport (init payload,
  keep-alive, limits), in `gql-go/handler`. ([handler#46](https://github.com/gql-go/handler/issues/46))
- A decision on the legacy `graphql-ws` WebSocket subprotocol, in
  `gql-go/handler`. ([handler#45](https://github.com/gql-go/handler/issues/45))
- Operational controls in `gql-go/handler`: timeout, concurrency cap,
  preflight for queries, batches and HTTP caching. ([handler#49](https://github.com/gql-go/handler/issues/49))

### 8. Documentation

- Doc comments for every exported symbol. ([#46](https://github.com/gql-go/graphql/issues/46))
- Examples of using the library with third-party packages, such as an HTTP
  framework or a storage library, without depending on them. ([#256](https://github.com/gql-go/graphql/issues/256))
- A guide for logging each request with `log/slog`. ([#693](https://github.com/gql-go/graphql/issues/693))

## Contributing

This project only works as a community effort, and help is welcome at every
level:

- **Report** a bug or a difference from the specification.
- **Tell us what you need** from the roadmap, or what is missing from it.
- **Bring over your pull request.** If you have one open on the original
  repository, open it here and it will be reviewed.
- **Review** open pull requests.
- **Become a maintainer.** Regular contributors are invited to join the
  organization; the goal is for this project never to depend on a single person.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the guidelines.

## License

[MIT](LICENSE), the same as the original project.

The Go gopher in the banner was designed by [Renée French](https://reneefrench.blogspot.com/)
and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
