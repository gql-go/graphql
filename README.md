![gql-go/graphql: code-first GraphQL for Go](.github/banner.webp)

# graphql

[![CI](https://github.com/gql-go/graphql/actions/workflows/ci.yml/badge.svg)](https://github.com/gql-go/graphql/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/gql-go/graphql?sort=semver)](https://github.com/gql-go/graphql/releases/latest)
[![Coverage](https://codecov.io/gh/gql-go/graphql/graph/badge.svg)](https://codecov.io/gh/gql-go/graphql)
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
April 2023, fixes merged since then have not been released, and the GraphQL
specification has moved on by two editions. Pull requests for long-requested
features have been open for years.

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
- each release is first published as a release candidate, such as
  `v0.15.0-rc.1`, that you can try on your code before the release, as
  described in
  [Release candidates](https://gql-go.github.io/graphql/docs/upgrading/#release-candidates).

[Why some behaviour changes](https://gql-go.github.io/graphql/docs/migrating/#why-some-behaviour-changes)
explains where the line is drawn and why.

## Getting started

```bash
go get github.com/gql-go/graphql
```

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

More examples are in [`examples/`](examples/).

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

### Serialization: report, then strict

By default, values are serialized as in the original library, which hides
mistakes: `"12.50"` returned for an `Int` field becomes `12`, an unknown enum
value or an `Int` outside 32 bits becomes `null`, a valid `sql.NullInt64`
becomes `null`, and a `time.Time` in a `String` field uses the `fmt` format. The
`Serialization` option of the schema changes that for the built-in scalars and
enums:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query: queryType,
	Serialization: graphql.SerializationConfig{
		Mode: graphql.SerializationReport,
		OnInvalidValue: func(ctx context.Context, e graphql.SerializationError) {
			log.Printf("%s %s.%s at %v: %s", e.Kind, e.ParentType, e.FieldName, e.Path, e.Message)
		},
	},
})
```

- `SerializationStrict` serializes as the GraphQL specification and `graphql-js`
  do. Values are unwrapped first (a `driver.Valuer` becomes its value; for
  `String` and `ID`, an `encoding.TextMarshaler` or `fmt.Stringer` becomes its
  text). A value with a valid serialization returns it; a value without one
  becomes a field error, such as `Int cannot represent non-integer value:
  "12.50"`.
- `SerializationReport` returns exactly the default result and calls
  `OnInvalidValue` wherever strict mode would respond differently, with a
  `Kind`: `invalid` (strict returns a field error) or `corrected` (strict returns
  another value, in `StrictResult`).

Enabling strict mode can change responses that are accepted today: dates
become RFC 3339, and values that come out as `null` or wrong today return their
value. Run report mode first, review the `corrected` and `invalid` events, and
only then switch to strict. Custom scalars are not checked.

## What is supported today

- **Operations:** queries, mutations and subscriptions (`Do`, `Execute`,
  `Subscribe`).
- **Type system:** objects, interfaces, unions, enums, input objects, lists and
  non-null, defined in Go code.
- **Scalars:** `Int`, `Float`, `String`, `Boolean`, `ID` and `DateTime`, plus
  custom scalars.
- **Directives:** `@include`, `@skip` and `@deprecated`; custom directives can be
  declared in the schema.
- **Introspection.**
- **Validation:** the rules of the specification, plus custom rules through
  `ValidateDocument`.
- **Language tools:** lexer, parser, printer and visitor for queries and schema
  definition language (`language/`).
- **Resolvers:** `context.Context` propagation, a default resolver for structs
  and maps, lazily defined fields for circular types, and resolvers that return
  a function to run concurrently.
- **Null arguments:** the `null` literal, `ResolveParams.ArgumentState` to tell
  an explicit `null` from an omitted argument, and the opt-in `Coercion` option
  to receive explicit `null` values in `Args` as the specification does (see
  [Null and omitted arguments](https://gql-go.github.io/graphql/docs/schema/objects-and-fields/#null-and-omitted-arguments)).
- **Typed resolvers:** `TypedField` for a resolver that receives its source
  and arguments with their Go types, checked against the schema by
  `NewSchema`; `ArgsAs` and `SourceAs` for the same inside an ordinary
  resolver, `Optional` fields that tell `null` from omitted, and `TypedEnum`
  for an enum whose values share one Go type (see
  [Typed fields](https://gql-go.github.io/graphql/docs/resolvers/resolve-functions/#typed-fields)).
- **Extensions:** hooks around parsing, validation, execution and field
  resolution.
- **Query plans:** `PlanQuery`, `ExecutePlan` and `PlanCache`, to reuse the
  planning work of a repeated operation.

## Roadmap

Everything below is planned as an additive, backward-compatible change. The order
inside each group is the intended priority; it will change with feedback. Each
item links to its issue: comment there if it matters to you or before starting
work on it. The [Roadmap project](https://github.com/orgs/gql-go/projects/1)
shows what is free to pick up and what is in progress. Bugs are not listed here:
they are issues with the
[`bug` label](https://github.com/gql-go/graphql/issues?q=is%3Aissue+is%3Aopen+label%3Abug),
fixed in the next release.

### 1. Correctness

- [x] Distinguish an explicit `null` argument from an omitted one. ([#6](https://github.com/gql-go/graphql/issues/6))
- [x] Strict serialization: an enum or scalar value that cannot be serialized
      (including an `Int` outside 32 bits) becomes a field error instead of a
      silent `null`. ([#7](https://github.com/gql-go/graphql/issues/7))
- [ ] Scalars can report a serialization error, through a serialize function
      that returns one. ([#8](https://github.com/gql-go/graphql/issues/8))
- [ ] Strict default resolver: a field it cannot find on the source becomes an
      error instead of a silent `null`. ([#9](https://github.com/gql-go/graphql/issues/9))
- [ ] Coercion of variables and default values aligned with the current
      specification, including a single value passed to a list argument through
      a variable. ([#10](https://github.com/gql-go/graphql/issues/10))
- [x] Enum serialization that recognizes a value of another Go type with the
      same underlying value, in report and strict modes. ([#88](https://github.com/gql-go/graphql/issues/88))
- [ ] Mutation fields whose resolvers return a function run serially, in
      document order, as the specification requires. ([#102](https://github.com/gql-go/graphql/issues/102))
- [ ] A resolver that returns a value and an error yields `null` for the field,
      as the specification requires. ([#125](https://github.com/gql-go/graphql/issues/125))
- [ ] A failing non-null field keeps the errors of its sibling fields. ([#126](https://github.com/gql-go/graphql/issues/126))
- [ ] A cancelled mutation returns the fields that ran, instead of `null`. ([#239](https://github.com/gql-go/graphql/issues/239))
- [ ] An option to skip a field's resolver when an extension's
      `ResolveFieldDidStart` fails. ([#182](https://github.com/gql-go/graphql/issues/182))

### 2. Building blocks

- [x] Metadata on types, fields and arguments, the equivalent of `extensions` in
      `graphql-js`. ([#11](https://github.com/gql-go/graphql/issues/11))
- [ ] Field middleware: a chain around every resolver, registered on the schema. ([#12](https://github.com/gql-go/graphql/issues/12))
- [ ] Executable custom directives, built on field middleware. ([#13](https://github.com/gql-go/graphql/issues/13))
- [ ] Structured errors: first-class `extensions` and a hook to present or mask
      errors. ([#14](https://github.com/gql-go/graphql/issues/14))
- [ ] Selection look-ahead: a simple API for a resolver to see which fields were
      requested below it, enough for an ORM to load only those. ([#15](https://github.com/gql-go/graphql/issues/15))
- [ ] Access to the parent field's arguments from a child resolver. ([#16](https://github.com/gql-go/graphql/issues/16))
- [ ] Custom validation rules in `Do`, so adding a rule no longer means
      rewriting the parse-validate-execute pipeline. ([#17](https://github.com/gql-go/graphql/issues/17))
- [ ] A hook to observe panics recovered in resolvers, for logging, metrics and
      crash reporting. ([#67](https://github.com/gql-go/graphql/issues/67))
- [ ] The information a resolver needs reachable in one call: arguments of
      directives applied to the field, argument definitions, the operation
      type. ([#175](https://github.com/gql-go/graphql/issues/175))

### 3. Security

- [ ] Parser limits: maximum tokens and nesting depth. ([#18](https://github.com/gql-go/graphql/issues/18))
- [ ] Validation limits: a cap on reported errors. ([#19](https://github.com/gql-go/graphql/issues/19))
- [ ] Ready-made rules: maximum depth, maximum aliases, disable introspection. ([#20](https://github.com/gql-go/graphql/issues/20))
- [ ] Query cost analysis, with a cost per field. ([#21](https://github.com/gql-go/graphql/issues/21))
- [ ] Persisted and trusted documents: execute only operations registered in
      advance, identified by hash. ([#22](https://github.com/gql-go/graphql/issues/22))
- [ ] An option to keep panic details out of the errors sent to clients. ([#73](https://github.com/gql-go/graphql/issues/73))
- [ ] An option to disable field suggestions in validation errors. ([#74](https://github.com/gql-go/graphql/issues/74))
- [ ] Parts of the schema hidden per request, in validation and introspection. ([#75](https://github.com/gql-go/graphql/issues/75))

### 4. Specification catch-up

October 2021 edition:

- [ ] Interfaces implementing interfaces. ([#23](https://github.com/gql-go/graphql/issues/23))
- [ ] Repeatable directives. ([#24](https://github.com/gql-go/graphql/issues/24))
- [ ] `@specifiedBy` on custom scalars. ([#25](https://github.com/gql-go/graphql/issues/25))
- [ ] Description on the schema definition. ([#26](https://github.com/gql-go/graphql/issues/26))

September 2025 edition:

- [ ] `@oneOf` input objects. ([#27](https://github.com/gql-go/graphql/issues/27))
- [ ] `@deprecated` on arguments and input fields. ([#28](https://github.com/gql-go/graphql/issues/28))
- [ ] Schema coordinates. ([#29](https://github.com/gql-go/graphql/issues/29))
- [ ] Descriptions on executable documents. ([#30](https://github.com/gql-go/graphql/issues/30))
- [ ] Full Unicode support in the lexer. ([#31](https://github.com/gql-go/graphql/issues/31))

Introspection for all of the above (`isRepeatable`, `specifiedByURL`, `isOneOf`,
`includeDeprecated` on arguments and input fields).

Divergences from the specification:

- [ ] Non-null arguments and input fields that have a default value are optional. ([#59](https://github.com/gql-go/graphql/issues/59))
- [ ] Union definitions without members, and type definitions without a field
      list. ([#63](https://github.com/gql-go/graphql/issues/63), [#117](https://github.com/gql-go/graphql/issues/117))
- [ ] `NewSchema` checks that arguments and input fields use input types and
      that fields use output types. ([#101](https://github.com/gql-go/graphql/issues/101))
- [ ] Errors without a location leave out `locations`. ([#120](https://github.com/gql-go/graphql/issues/120))
- [ ] Errors from a subscription's `Subscribe` function carry the field's
      location and path. ([#149](https://github.com/gql-go/graphql/issues/149))
- [ ] Validation of the single root field rule for subscriptions. ([#150](https://github.com/gql-go/graphql/issues/150))
- [ ] Validation of the executable definitions rule. ([#155](https://github.com/gql-go/graphql/issues/155))
- [ ] Decide which opt-in behaviours, such as the specification's coercion of
      `null`, become the default. ([#233](https://github.com/gql-go/graphql/issues/233))
- [x] `NewSchema` rejects input objects that reference themselves through
      non-null fields only. ([#242](https://github.com/gql-go/graphql/issues/242))

- [ ] A conformance suite ported from the `graphql-js` tests, to measure and
      protect specification compliance. ([#32](https://github.com/gql-go/graphql/issues/32))

### 5. Performance

- [ ] Document cache in `Do`: parse and validate a repeated operation once,
      building on `PlanCache`. ([#33](https://github.com/gql-go/graphql/issues/33))
- [ ] Batching (DataLoader) dispatched by the executor. ([#34](https://github.com/gql-go/graphql/issues/34))
- [ ] Opt-in parallel execution of sibling fields. ([#35](https://github.com/gql-go/graphql/issues/35))
- [ ] Fewer allocations and less reflection in the default resolver and in list
      completion. ([#36](https://github.com/gql-go/graphql/issues/36))
- [ ] `ResolveInfo` kept off the heap in the planned executor. ([#121](https://github.com/gql-go/graphql/issues/121))
- [ ] Fewer allocations in the parser. ([#122](https://github.com/gql-go/graphql/issues/122))
- [ ] `PlanCache` fingerprints computed without allocating. ([#123](https://github.com/gql-go/graphql/issues/123))

### 6. Go ergonomics

- [x] `Result.ErrorsJoined`: the errors of a result as one `error`, for
      `errors.Is` and `errors.As`. ([#71](https://github.com/gql-go/graphql/issues/71))
- [x] Generic helpers: arguments decoded into a typed struct, typed sources,
      enums bound to a Go type. ([#37](https://github.com/gql-go/graphql/issues/37))
- [ ] Built-in `JSON` and `Int64` scalars, and a companion package with common
      ones (`UUID`, `Decimal`, `Date`). ([#38](https://github.com/gql-go/graphql/issues/38))
- [x] Derive object types, input types and arguments from Go structs and their
      tags, in the `graphql` package. ([#39](https://github.com/gql-go/graphql/issues/39))
- [x] Create, update and patch inputs derived from one struct, with the fields
      each operation gave. ([#251](https://github.com/gql-go/graphql/issues/251))
- [x] An option for the default resolver to find fields promoted from embedded
      structs. ([#68](https://github.com/gql-go/graphql/issues/68))
- [ ] An option to serialize values that implement `encoding.TextMarshaler`
      through `MarshalText`. ([#69](https://github.com/gql-go/graphql/issues/69))
- [ ] Any value as the root in `Do`, not only a map. ([#70](https://github.com/gql-go/graphql/issues/70))
- [ ] Typed channels returned by `Subscribe` stream their events. ([#151](https://github.com/gql-go/graphql/issues/151))
- [ ] A typed `Subscribe` for `TypedField`. ([#208](https://github.com/gql-go/graphql/issues/208))
- [ ] Text decoded into the value of a database null type whose `Scan` rejects
      it, as for a date literal. ([#263](https://github.com/gql-go/graphql/issues/263))

### 7. Ecosystem

- [ ] Schema utilities: print a schema as SDL, build a schema from SDL, and
      detect breaking changes between two schemas. ([#40](https://github.com/gql-go/graphql/issues/40))
- [ ] HTTP transport, in [`gql-go/handler`](https://github.com/gql-go/handler):
      the GraphQL over HTTP specification (`application/graphql-response+json`
      and status codes), `graphql-transport-ws`, server-sent events and
      persisted queries. ([handler#4](https://github.com/gql-go/handler/issues/4))
- [ ] Apollo Federation v2 subgraph support. ([#41](https://github.com/gql-go/graphql/issues/41))
- [ ] OpenTelemetry instrumentation. ([#42](https://github.com/gql-go/graphql/issues/42))
- [ ] `@defer` and `@stream`, once the proposal is stable. ([#43](https://github.com/gql-go/graphql/issues/43))
- [ ] A current GraphiQL with a request header editor, in `gql-go/handler`. ([handler#13](https://github.com/gql-go/handler/issues/13))
- [ ] File uploads with multipart requests, in `gql-go/handler`. ([handler#15](https://github.com/gql-go/handler/issues/15))
- [ ] The raw body of form-urlencoded requests available to `RootObjectFn`, in
      `gql-go/handler`. ([handler#31](https://github.com/gql-go/handler/issues/31))

### 8. Documentation

- [x] Guides on the [documentation site](https://gql-go.github.io/graphql/) for
      every part of the library, including serving it over HTTP. ([#93](https://github.com/gql-go/graphql/issues/93))
- [ ] Doc comments for every exported symbol, and Go examples instead of the
      JavaScript ones in `definition.go`. ([#46](https://github.com/gql-go/graphql/issues/46), [#45](https://github.com/gql-go/graphql/issues/45))
- [ ] Examples of using the library with third-party packages, such as an HTTP
      framework or a storage library, without depending on them. ([#256](https://github.com/gql-go/graphql/issues/256))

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
