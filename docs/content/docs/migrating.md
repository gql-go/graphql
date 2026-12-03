---
title: Migrating from graphql-go
description: "Move from graphql-go/graphql to gql-go/graphql by changing the module path: the steps, what stays the same, what is new and the fixes that change output."
linkTitle: Migrating from graphql-go
weight: 2
---

`github.com/gql-go/graphql` continues
[`github.com/graphql-go/graphql`](https://github.com/graphql-go/graphql) from its
last release, `v0.8.1`. The package name and the API are the same: migrating is a
change of module path, and code written for `v0.8.1` keeps compiling and behaving
the same way.

## Before you start

- **Go version.** Releases from `v0.10.0` require Go 1.27 or newer. With the
  default `GOTOOLCHAIN=auto`, the `go` command downloads it when needed. If you
  cannot upgrade Go yet, use `v0.9.x`, which builds with Go 1.21 and receives
  security fixes for the period stated in the
  [security policy](https://github.com/gql-go/.github/blob/master/SECURITY.md).
- **Move every import together.** `github.com/graphql-go/graphql` and
  `github.com/gql-go/graphql` are different modules, so their types are
  different types: a schema built with one cannot be passed to code that
  imports the other. Migrate all packages in your module at once, and use
  [`github.com/gql-go/handler`](https://github.com/gql-go/handler) in place of
  `github.com/graphql-go/handler`. A third-party package that imports
  `graphql-go/graphql` has to move too before it can work with your schema.

## Steps

1. Replace the import paths in your Go files. On Linux and macOS:

   ```sh
   grep -rl --null --include='*.go' 'github.com/graphql-go/' . |
     xargs -0 perl -pi -e 's#github\.com/graphql-go/(graphql|handler)\b#github.com/gql-go/$1#g'
   ```

   Or use your editor's search and replace:

   ```text
   github.com/graphql-go/graphql  ->  github.com/gql-go/graphql
   github.com/graphql-go/handler  ->  github.com/gql-go/handler
   ```

2. Add the new modules and drop the old ones from `go.mod`. With Go 1.27 or
   newer:

   ```sh
   go get github.com/gql-go/graphql@latest
   go get github.com/gql-go/handler@latest   # if you use the handler
   go mod tidy
   ```

   `go get` raises the `go` directive of your module to 1.27 if it is lower.

   To stay on Go 1.21, use the `v0.9` line of the library and the `v0.3` line
   of the handler, which build with it:

   ```sh
   go get github.com/gql-go/graphql@v0.9
   go get github.com/gql-go/handler@v0.3     # if you use the handler
   go mod tidy
   ```

   If your module has a `vendor` directory, update it after `go mod tidy` with
   `go mod vendor`, or `GOWORK=off go mod vendor` when the module is part of a
   workspace. A workspace that vendors at its root uses `go work vendor`
   (Go 1.22 or newer).

3. Build and run your tests:

   ```sh
   go build ./...
   go test ./...
   ```

## What stays the same

The API of `v0.8.1` is kept as it is: no exported symbol is removed or changed,
and the inherited test suite runs unmodified in CI. This includes usage that is
not formally documented but that production code depends on, such as
`DefaultResolveFn` resolving struct fields by their `json` tag, `ResolveParams`
and `ResolveInfo` built by hand, `Schema.AppendType` after `NewSchema`, and
panics in resolvers turned into field errors.

New behaviour is opt-in: it is enabled through configuration, and the default
stays as it was. The exception is a security fix that cannot be made safe as an
option; see [Security fixes that change behaviour](#security-fixes-that-change-behaviour).

Before enabling a report mode in production, consider how much it will log.
With `Coercion` in report mode, every explicit `null` sent for an argument or
input field that has a `DefaultValue` is reported as `null defaulted`. In a
schema that gives most arguments a default, that can be nearly every mutation.
Filter by `Kind`, by field, or sample the calls in `OnDifference`. If all you
need is to tell `null` from omitted in a few resolvers, `ResolveParams.ArgumentState`
does that in the default mode, with nothing to log. See
[Null and omitted arguments]({{< relref "schema/objects-and-fields.md#null-and-omitted-arguments" >}}).

## What is new

| Version   | Change |
|-----------|--------|
| `v0.9.0`  | Everything merged into `graphql-go/graphql` after `v0.8.1` and never released, including query plans and a plan cache (`PlanQuery`, `ExecutePlan`, `PlanCache`). |
| `v0.10.0` | Go 1.27 is the minimum version. No API or behaviour change. |
| `v0.11.0` | `SchemaConfig.Serialization`, an opt-in mode that reports or rejects values that cannot be serialized to the built-in scalars and enums. |
| `v0.12.0` | The `null` literal, `ResolveParams.ArgumentState` to tell an explicit `null` from an omitted argument, and `SchemaConfig.Coercion`, an opt-in mode that reports or keeps explicit `null` values in `ResolveParams.Args`. |
| `v0.13.0` | `Metadata` on every schema element, the equivalent of `extensions` in `graphql-js`: values the application attaches to types, fields and arguments, not exposed in introspection. |
| `v0.14.0` | `TypedField`, `ArgsAs`, `SourceAs` and `Optional`: resolvers that receive the source and the arguments with their Go types instead of asserting them, with the arguments struct checked against the schema by `NewSchema`. `TypedEnum`: an enum whose values all have one Go type. In the report and strict serialization modes, an enum value returned with another Go type of the same kind is corrected instead of invalid when it converts to exactly one enum value. |
| `v0.15.0` | `SchemaConfig.FieldContext`, an opt-in mode that applies the context returned by an extension's `ResolveFieldDidStart` to that field and its sub-fields only. |

The [release notes](https://github.com/gql-go/graphql/releases) list every change
and credit their authors.

## Fixes that change output

These fixes change output in cases that were broken before. They are not behind an
option, because no valid result changes:

- A document with cyclic fragment spreads (`fragment A on Dog { ...B }`,
  `fragment B on Dog { ...A }`) no longer makes validation recurse until the
  stack overflows; the cycle is reported as a validation error (`v0.9.0`).
- The schema printer writes descriptions that contain `"""` or end in a quote or
  backslash as valid SDL that parses back to the same text (`v0.11.0`).
- The `null` literal is accepted, as in the specification, instead of being a
  syntax error. Unless `Coercion` is enabled, an explicit `null` reaches the
  resolver as an omitted value does (`v0.12.0`).
- A union definition without members, `union U`, parses as the specification
  allows, instead of being a syntax error, and prints back the same way
  (`v0.12.2`).
- An object type added with `Schema.AppendType` is a possible type of its
  interfaces even when an interface was already checked before the call.
  Before, such a value could fail with `Runtime Object type "X" is not a
  possible type for "Y".` Each `AppendType` also listed the earlier
  implementations of an interface again, in `PossibleTypes` and in the
  `possibleTypes` of introspection; they are listed once, and a rejected
  `AppendType` no longer adds its types to them (`v0.14.0`).
- `Schema.IsPossibleType` answers for the union or interface it is given.
  Before, it cached answers by type name, so a different union or interface
  with the same name could get another type's answer, depending on the order
  of the calls (`v0.14.0`).
- With `PlanCacheOptions.Normalize`, queries that differ in a directive, in a
  variable's default value, in a literal string inside a fragment, or in
  fragments and operations the executed operation does not use get separate
  plans. Before, they could share one, and the second query ran with the first
  one's plan or validation result, returning its fields, its default, its
  arguments or its validation errors (`v0.14.0`).
- A subscription whose context is cancelled no longer blocks forever on a
  result nobody reads: once its `Subscribe` function has returned, it stops
  sending, closes its channel and ends, even if nothing reads the channel.
  Results can still be delivered around the cancellation to a reader that is
  still reading, and one computed then may be dropped instead (`v0.14.0`).
- A custom scalar whose `ParseLiteral` panics no longer crashes `Do`,
  `ValidateDocument`, `PlanCache.Get` or `Execute`. Validation reports the
  value as invalid, with the panic's message. `Execute` on a document that was
  not validated fails the field whose literal argument panicked, or the whole
  request when the panic is in a variable's default value (`v0.14.0`).
- `Execute` on a document that was not validated no longer panics on a
  fragment whose type condition names a type the schema does not have, such as
  `... on Unknown { id }`; the fragment is skipped (`v0.14.0`).
- `ResolveParams.ArgumentState` finds a single value given where the schema
  declares a list, such as `tags: "x"` for `[String]`, at index 0, where
  `p.Args` holds it. Before, `p.ArgumentState("tags", 0)` and any path through
  the index reported `ArgumentOmitted` (`v0.14.0`).
- `ResolveParams.ArgumentState` reports a variable sent as a nil pointer, such
  as `(*string)(nil)` in `VariableValues`, as `ArgumentNull`, which is how it
  reaches `p.Args`. Before, it reported `ArgumentSet` (`v0.14.0`).
- The first requests that use an enum concurrently no longer race on its
  internal lookup tables, which the race detector reported for a schema shared
  across goroutines (`v0.14.0`).
- A `Schema.AppendType` that returns an error leaves the schema as it was.
  Before, the rejected type, and the types it refers to, stayed in the schema:
  `Schema.Type` and introspection returned them, a corrected type with the
  same name was rejected as a duplicate, and appending the same type again
  could return no error (`v0.14.0`).
- An input object field whose name is not a valid GraphQL name, such as
  `first-name`, makes `NewSchema` and `AppendType` return an error, as an
  object field with such a name does. Before, the field was left out of the
  type without an error, so no client could use it (`v0.14.0`).
- `Schema.AppendType` called while another `AppendType` is in progress on the
  same schema, as from the fields thunk of a type being appended, returns
  `ErrAppendTypeInProgress` and adds nothing, whatever the type. Before, it
  could recurse until the stack overflowed, leave the schema inconsistent
  when the outer call failed, or, for types without interfaces, succeed;
  that last case now fails too. Append the type after the outer
  `AppendType` returns, outside the thunk (`v0.14.0`).

## Security fixes that change behaviour

- **`gql-go/handler` `v0.4.1` and `v0.3.2`**: mutations run only from a `POST`
  with an `application/json` or `application/graphql` body. `graphql-go/handler`
  ran them from `GET` requests and form bodies too, which allowed cross-site
  request forgery with cookie authentication
  ([GHSA-4gfj-j6mf-x2mh](https://github.com/gql-go/handler/security/advisories/GHSA-4gfj-j6mf-x2mh)).
  Clients that send mutations that way must send them as `POST` with JSON; see
  [Serving over HTTP]({{< relref "http/serving-over-http#gql-gohandler" >}}).

## Older versions

The tags `v0.4.18` to `v0.8.1` in this repository are inherited from
`graphql-go/graphql` and declare that module path. They are retracted: `go get`
warns about them and `go list -m -versions` hides them. To use those versions,
keep importing `github.com/graphql-go/graphql`.
