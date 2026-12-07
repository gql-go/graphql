---
title: Upgrading between releases
description: "Every behaviour change in each release of gql-go/graphql and gql-go/handler: who is affected, what changed and how to adjust the code."
linkTitle: Upgrading
weight: 2
---

Each release keeps the API of the previous one: code that compiles keeps
compiling. Behaviour can change when a release fixes a bug, such as a panic, a
race, a result that changed between runs or output that was not valid GraphQL.
This page lists every such change that code which worked with the previous
release can observe, by release, with who is affected and how to adjust. New
features that you enable through configuration change nothing until you enable
them; they are described in the guide of their topic.

To upgrade, read the sections of every release after the one you use, up to the
one you are moving to. A release that is not listed has no behaviour changes.
Coming from `graphql-go/graphql`, start at `v0.9.0`, after the
[migration guide]({{< relref "migrating" >}}).

## Next release

Changes merged and not released yet.

### Lists built from maps are sorted by name

**Who is affected:** code that depends on the order of `Enum.Values`,
`FieldDefinition.Args`, `Directive.Args` or `Schema.PossibleTypes`; snapshot
tests of an introspection result; and interfaces resolved through `IsTypeOf`
where more than one type's `IsTypeOf` can return `true` for the same value.

**What changed:** these lists were built from Go maps, so their order changed
from one run of the program to the next. They are sorted by name, as are the
types of the schema, the fields of an interface and the input fields of an
input object in introspection. Default type resolution tries `IsTypeOf` in the
order of `Schema.PossibleTypes`: the implementations known to `NewSchema`
sorted by name, followed by those added with `AppendType`. When several names
of an enum or of a field's arguments are invalid, the error is always about
the first one by name
([#228](https://github.com/gql-go/graphql/pull/228)).

**How to adjust:** update introspection snapshots once. If a value matched more
than one `IsTypeOf`, the type it resolved to depended on the run; make each
`IsTypeOf` match only its own values, or decide in one place with `ResolveType`:

```go
mediaType := graphql.NewInterface(graphql.InterfaceConfig{
	Name: "Media",
	ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
		switch p.Value.(type) {
		case *Book:
			return bookType
		case *Movie:
			return movieType
		}
		return nil
	},
	Fields: graphql.Fields{ /* ... */ },
})
```

### Locations after comments with multibyte characters

**Who is affected:** code that reads `Loc.Start` and `Loc.End` of AST nodes, or
the line and column of syntax errors, for documents with a comment that
contains non-ASCII characters, such as `# ação`.

**What changed:** such a comment shifted every location after it, because the
lexer counted its characters instead of its bytes. In `{ #é\n foo }`, `foo`
was at `6-9`, and slicing the source with it gave `" fo"`; it is at `7-10`.
A syntax error right after such a comment is reported at its line and column,
where it could be on the wrong column or line before
([#177](https://github.com/gql-go/graphql/pull/177)).

**How to adjust:** remove any correction applied to those offsets.

### `ArgsAs` and `TypedField` decode through `sql.Scanner` and `encoding.TextUnmarshaler`

**Who is affected:** code that expected `ArgsAs`, or `NewSchema` with a
`TypedField`, to fail for a field whose type implements `sql.Scanner` or
`encoding.TextUnmarshaler`, such as `sql.NullString` or `time.Time`.

**What changed:** those fields failed with an error such as
`string does not fit sql.NullString`. They decode through `Scan` or
`UnmarshalText`. Every value that decoded before decodes the same way
([#230](https://github.com/gql-go/graphql/pull/230)).

**How to adjust:** nothing, unless you relied on the error; see
[Resolve functions]({{< relref "resolvers/resolve-functions" >}}).

## v0.14.0

### Input object fields with an invalid name are rejected

**Who is affected:** schemas with an input object field whose name is not a
valid GraphQL name, such as `first-name`.

**What changed:** `NewSchema` and `AppendType` return an error, as for an
object field with such a name. Before, the field was left out of the type
without an error, so no client could use it
([#209](https://github.com/gql-go/graphql/pull/209)).

**How to adjust:** rename the field to a valid name, such as `firstName`.

### A failed `AppendType` leaves the schema as it was

**Who is affected:** code that ignores the error of `Schema.AppendType`.

**What changed:** before, the rejected type, and the types it refers to, stayed
in the schema: `Schema.Type` and introspection returned them, a corrected type
with the same name was rejected as a duplicate, and appending the same type
again could return no error. A rejected type is no longer added
([#204](https://github.com/gql-go/graphql/pull/204)).

**How to adjust:** check the error:

```go
if err := schema.AppendType(bookType); err != nil {
	return fmt.Errorf("append Book: %w", err)
}
```

### `AppendType` during another `AppendType` returns an error

**Who is affected:** code that calls `Schema.AppendType` from the fields thunk
of a type being appended.

**What changed:** the inner call returns `ErrAppendTypeInProgress` and adds
nothing. Before, it could recurse until the stack overflowed, leave the schema
inconsistent when the outer call failed, or, for types without interfaces,
succeed; that case fails too
([#210](https://github.com/gql-go/graphql/pull/210)).

**How to adjust:** append the type after the outer `AppendType` returns:

```go
if err := schema.AppendType(authorType); err != nil {
	return err
}
// Not from authorType's fields thunk:
if err := schema.AppendType(bookType); err != nil {
	return err
}
```

### Possible types are computed when the schema is built

**Who is affected:** schemas that add implementations of an interface with
`AppendType`, and code that calls `Schema.IsPossibleType` with different unions
or interfaces that share a name.

**What changed:** an object type added with `AppendType` is a possible type of
its interfaces even when an interface was already checked before the call;
such a value could fail with `Runtime Object type "X" is not a possible type
for "Y".` Each `AppendType` also listed the earlier implementations again in
`PossibleTypes` and in introspection; they are listed once. `IsPossibleType`
answers for the union or interface it is given, where it cached answers by type
name ([#180](https://github.com/gql-go/graphql/pull/180)).

**How to adjust:** remove any deduplication of `PossibleTypes`.

### Normalized plan cache keys cover the whole document

**Who is affected:** applications that use `PlanCacheOptions.Normalize`.

**What changed:** queries that differ in a directive, in a variable's default
value, in a string inside a fragment, or in fragments and operations that the
executed operation does not use get separate plans. Before, they could share
one, and the second query ran with the first one's plan or validation result
([#184](https://github.com/gql-go/graphql/pull/184),
[#185](https://github.com/gql-go/graphql/pull/185)).

**How to adjust:** nothing; the cache may hold more entries than before.

### Subscriptions end when their context is cancelled

**Who is affected:** code that cancels the context of `ExecuteSubscription`
and stops reading its channel, or that keeps reading after cancelling.

**What changed:** once its `Subscribe` function has returned, a cancelled
subscription stops sending, closes its channel and ends, even if nothing reads
the channel. Before, it blocked forever on a result nobody read. Results can
still be delivered around the cancellation to a reader that is still reading,
and one computed then may be dropped instead
([#191](https://github.com/gql-go/graphql/pull/191)).

**How to adjust:** let `Subscribe` return when its context is done, so that the
subscription can end.

### A `Subscribe` that panics with a non-error value reports it

**Who is affected:** `Subscribe` functions that panic with a value that is not
an `error`, such as `panic("closed")`.

**What changed:** the stream receives a result with the panic as its error.
Before, it closed without a result
([#172](https://github.com/gql-go/graphql/pull/172)).

**How to adjust:** nothing; handle the error result as for an `error` panic.

### Panics in `ParseLiteral` are reported as errors

**Who is affected:** custom scalars whose `ParseLiteral` panics.

**What changed:** the panic no longer crashes `Do`, `ValidateDocument`,
`PlanCache.Get` or `Execute`. Validation reports the value as invalid, with the
panic's message. `Execute` on a document that was not validated fails the field
whose literal argument panicked, or the whole request when the panic is in a
variable's default value
([#194](https://github.com/gql-go/graphql/pull/194)).

**How to adjust:** remove any `recover` around these calls that existed only
for this case.

### Fragments on unknown types are skipped by `Execute`

**Who is affected:** code that runs `Execute` on documents it has not
validated.

**What changed:** a fragment whose type condition names a type the schema does
not have, such as `... on Unknown { id }`, is skipped. Before, `Execute`
panicked ([#196](https://github.com/gql-go/graphql/pull/196)).

**How to adjust:** validate documents before executing them.

### `ArgumentState` for single values given as lists and for nil pointers

**Who is affected:** resolvers that call `ResolveParams.ArgumentState`.

**What changed:** a single value given where the schema declares a list, such
as `tags: "x"` for `[String]`, is found at index 0, where `p.Args` holds it;
`p.ArgumentState("tags", 0)` reported `ArgumentOmitted`
([#198](https://github.com/gql-go/graphql/pull/198)). A variable sent as a nil
pointer, such as `(*string)(nil)` in `VariableValues`, is `ArgumentNull`, as it
reaches `p.Args`; it was `ArgumentSet`
([#201](https://github.com/gql-go/graphql/pull/201)).

**How to adjust:** nothing; the states match `p.Args`.

### Extension hooks: non-error panics and an unset context

**Who is affected:** extensions whose hooks panic with a value that is not an
`error`, and requests run without `Params.Context` or `ExecuteParams.Context`.

**What changed:** a hook that panics with a non-error value is reported as an
error named after the hook, such as `trace.Init: boom`; before, it panicked
again and left `graphql.Do`
([#173](https://github.com/gql-go/graphql/pull/173)). Without a context, the
hooks receive `context.Background()`, as resolvers do; they received `nil`, on
which `context.WithValue` panics
([#174](https://github.com/gql-go/graphql/pull/174)).

**How to adjust:** remove nil checks on the context in hooks, if you added them
for this case.

### Strict serialization corrects enum values of another Go type

**Who is affected:** schemas that use `SerializationReport` or
`SerializationStrict` and return enum values with another Go type than the one
in their `Value`, such as a `string` for a value of a named string type.

**What changed:** such a value converts to the enum value when exactly one
matches, and is reported as `corrected`; strict mode returns its name. Before,
it was `invalid`, and strict mode failed the field. The lenient default does
not change ([#211](https://github.com/gql-go/graphql/pull/211)).

**How to adjust:** in `SerializationConfig.OnInvalidValue`, expect these
values with the kind `SerializationCorrected` instead of
`SerializationInvalid`.

### Names after a byte order mark are lexed once

**Who is affected:** documents that start with a byte order mark.

**What changed:** the lexer resumed inside a name that follows the mark, so
`query { a b }` preceded by a mark was read as `query ry { a b }`, and a mark before a
selection repeated part of the field name. It resumes after the name
([#187](https://github.com/gql-go/graphql/pull/187)).

**How to adjust:** nothing.

## v0.12.2

### Resolvers see the context returned by `ExecutionDidStart`

**Who is affected:** extensions that put values in the context in
`ExecutionDidStart` and read them in `ResolveFieldDidStart`, resolvers,
`IsTypeOf` or `ResolveType`.

**What changed:** those functions receive that context again, as in
`graphql-go/graphql` `v0.8.1`. From `v0.9.0` to `v0.12.1` they received the
caller's context, and only `GetResult` saw the values
([#146](https://github.com/gql-go/graphql/pull/146)).

**How to adjust:** remove any workaround that passed those values another way.

### Unions without members parse

**Who is affected:** code that parses SDL with `union U` and no members.

**What changed:** it parses, as the specification allows, and prints back the
same way. It was a syntax error
([#77](https://github.com/gql-go/graphql/pull/77)).

**How to adjust:** nothing.

## v0.12.1

### `@include` and `@skip` on repeated selections

**Who is affected:** documents that select the same field or fragment more than
once, with `@include` or `@skip` that depend on variables on only some of the
selections.

**What changed:** each selection is evaluated on its own, as in
`graphql-go/graphql` `v0.8.1`. From `v0.9.0` to `v0.12.0`, repeated selections
took the condition of the first one: with `$show: false`,
`book { title @include(if: $show) title }` left `title` out, and
`book { title } book @include(if: $show) { pages }` included `pages`
([#109](https://github.com/gql-go/graphql/pull/109)).

**How to adjust:** nothing; responses match the document again.

## v0.12.0

### The `null` literal is accepted

**Who is affected:** clients that send `null` as an argument or input field
value, and code that relied on such documents failing.

**What changed:** `null` is accepted, as in the specification, where it was a
syntax error. Unless `Coercion` is enabled, an explicit `null` reaches the
resolver as an omitted value does
([#100](https://github.com/gql-go/graphql/pull/100)).

**How to adjust:** nothing; to tell `null` from omitted, see
[Null and omitted arguments]({{< relref "schema/objects-and-fields#null-and-omitted-arguments" >}}).

## v0.11.0

### Descriptions print as valid SDL

**Who is affected:** code that prints schemas whose descriptions contain `"""`
or end in a quote or a backslash.

**What changed:** the printer escapes them, so the SDL parses back to the same
text. It printed SDL that did not parse
([#81](https://github.com/gql-go/graphql/pull/81)).

**How to adjust:** nothing.

## v0.9.0

The first release of this module: everything merged into `graphql-go/graphql`
after `v0.8.1` and never released, with the query planner that runs `Execute`.

### Cyclic fragment spreads are a validation error

**Who is affected:** documents with fragments that spread each other, such as
`fragment A on Dog { ...B }` and `fragment B on Dog { ...A }`.

**What changed:** validation reports the cycle. It recursed until the stack
overflowed.

**How to adjust:** nothing.

### Regressions fixed in later releases

The query planner changed two behaviours of `v0.8.1` by mistake: `@include` and
`@skip` on repeated selections, fixed in [`v0.12.1`](#v0121), and the context
returned by `ExecutionDidStart`, fixed in [`v0.12.2`](#v0122). Upgrade to
`v0.12.2` or later instead of `v0.9.0` to `v0.12.1` if you depend on either.

## gql-go/handler v0.4.1 and v0.3.2

### Mutations require a POST with a JSON or GraphQL body

**Who is affected:** clients that send mutations in a `GET` request or a form
body.

**What changed:** mutations run only from a `POST` with an `application/json`
or `application/graphql` body. `graphql-go/handler` ran them from `GET`
requests and form bodies too, which allowed cross-site request forgery with
cookie authentication
([GHSA-4gfj-j6mf-x2mh](https://github.com/gql-go/handler/security/advisories/GHSA-4gfj-j6mf-x2mh)).

**How to adjust:** send mutations as a `POST` with JSON; see
[Serving over HTTP]({{< relref "http/serving-over-http#gql-gohandler" >}}).
