---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Directives on variable definitions parse

**Who is affected:** code that parses operations with a directive on a
variable definition, such as `query ($a: Int @tag) { ... }`, and code that
snapshots or compares introspection results.

**What changed:** the parser accepts directives after a variable's type and
default value, as the October 2021 edition of the specification allows, into
`ast.VariableDefinition.Directives`; it was a syntax error. Validation checks
them against the new `VARIABLE_DEFINITION` location, which
`__DirectiveLocation` lists, and the printer prints them back
([#343](https://github.com/gql-go/graphql/issues/343)).
`VariableDefinition.Directives` is a pointer to a slice, nil when there are
none, so that `VariableDefinition` stays comparable.

**How to adjust:** update introspection snapshots once.

## The printer keeps empty descriptions

**Who is affected:** code that prints SDL with `printer.Print` whose
definitions, fields, arguments, enum values or input fields have an empty
description, such as `"" scalar S`, and compares the output.

**What changed:** an empty description prints as `""` before the node, as
`graphql-js` prints it, so the printed document parses back with the same
descriptions; it was left out. A field or directive whose arguments include
one with an empty description prints its arguments on separate lines, as for
any other description ([#336](https://github.com/gql-go/graphql/issues/336)).

**How to adjust:** nothing, unless output is compared with a saved copy;
update that copy once.

## `__Type.interfaces` is a list for interfaces, and interfaces can implement others

**Who is affected:** code that snapshots or compares introspection
results, and code that parses SDL with `interface A implements B`.

**What changed:** `__Type.interfaces` lists the interfaces an interface
implements, and is `[]` for one that implements none, as in the October
2021 edition of the specification and in `graphql-js`; it was `null` for
every interface. It is still `null` for scalars, unions, enums and input
objects. The parser accepts `implements` on an interface definition, into
`ast.InterfaceDefinition.Interfaces`, and prints it back; it was a syntax
error ([#23](https://github.com/gql-go/graphql/issues/23)).

**How to adjust:** update introspection snapshots once. Code that reads
`interfaces` of an interface and treats `null` specially can treat an empty
list the same way.

## `NewSchema` checks where input and output types are used

**Who is affected:** a schema with an argument, input object field or
directive argument whose type is an object, interface or union; a directive
argument with no type; a field whose type is an input object; or an enum
with a value named `true`, `false` or `null`. The Go types allow all of these, since `*Object`
satisfies `Input` and `*InputObject` satisfies `Output`.

**What changed:** `NewSchema` and `AppendType` return an error for the first
such type, in name order, with the message `graphql-js` gives, such as `The
type of Query.book(filter:) must be Input Type but got: Book.` or `Enum type
Truth cannot include value: true.`, as the specification requires
([#101](https://github.com/gql-go/graphql/issues/101)). Before, the schema
was built and only queries that reached the type failed; `graphql-js` runs
no query at all against such a schema.

**How to adjust:** use an input object for arguments and input fields, an
object type for fields, and rename the enum value, for example:

```go
"book": &graphql.Field{
	Type: bookType,
	Args: graphql.FieldConfigArgument{
		// was: Type: bookType
		"filter": &graphql.ArgumentConfig{Type: bookFilterInput},
	},
},
```

## Subscriptions require exactly one root field

**Who is affected:** callers of `Subscribe` or `ExecuteSubscription` whose
subscription selects no root field or more than one distinct response name.

**What changed:** both cases now return `Subscription must select exactly one
top level field.` at the selection set. Previously, an empty selection returned
a Go index error, and multiple fields could start a subscription on any one of
them ([#369](https://github.com/gql-go/graphql/issues/369)).

**How to adjust:** use a separate subscription for each root field. If a
subscription is conditional, decide whether to send it before starting it.
Repeated selections with the same response name still count as one field.

## Directive names are unique in a schema

**Who is affected:** a schema whose `SchemaConfig.Directives` lists two
directives with the same name, such as its own `@specifiedBy` next to
`graphql.SpecifiedDirectives`, which includes one.

**What changed:** `NewSchema` returns the error `There can be only one
directive named "@specifiedBy".`, as the specification requires that
directive names be unique. Before, it accepted the schema, introspection
listed both directives, and validation checked arguments against the first
definition and locations against the last
([#339](https://github.com/gql-go/graphql/issues/339)). `graphql-js` rejects
this in SDL but not in a schema built in code.

**How to adjust:** keep one definition of each directive. To replace a
built-in directive with your own, list the others instead of appending
`graphql.SpecifiedDirectives`:

```go
Directives: []*graphql.Directive{
	graphql.IncludeDirective,
	graphql.SkipDirective,
	graphql.DeprecatedDirective,
	mySpecifiedByDirective,
},
```

## `__Directive` has an `isRepeatable` field, and `repeatable` parses

**Who is affected:** code that snapshots or compares full introspection
results, and code that parses SDL with `directive @tag repeatable on ...`.

**What changed:** the `__Directive` introspection type has an `isRepeatable:
Boolean!` field, as in the October 2021 edition of the specification; it is
`false` unless `DirectiveConfig.IsRepeatable` is set. The parser accepts
`repeatable` in a directive definition, into
`ast.DirectiveDefinition.Repeatable`, and prints it back; it was a syntax
error ([#24](https://github.com/gql-go/graphql/issues/24)).

**How to adjust:** update introspection snapshots once.

## A directive used twice at one location fails validation

**Who is affected:** documents that put the same directive twice on one
field, fragment, operation or definition, such as `title @include(if: true)
@include(if: false)` or `@auth(role: "a") @auth(role: "b")`, and code that
ranges over `graphql.SpecifiedRules`.

**What changed:** `UniqueDirectivesPerLocationRule` joins
`graphql.SpecifiedRules`, as the specification's "Directives Are Unique Per
Location" requires and as `graphql-js` does. Such a document fails with
`The directive "@include" can only be used once at this location.`, and is
not executed; before, it was executed, and a resolver saw both directives
in `Info.FieldASTs`. A type definition and its extensions count as one
location. Directives the schema does not define are left to
`KnownDirectivesRule` ([#334](https://github.com/gql-go/graphql/issues/334)).

**How to adjust:** use the directive once, or declare a directive of your own
repeatable with `DirectiveConfig.IsRepeatable`
([#24](https://github.com/gql-go/graphql/issues/24)). A server that has to
accept a built-in directive twice can validate such documents with
`graphql.ValidateDocument` and a copy of `graphql.SpecifiedRules` without
`UniqueDirectivesPerLocationRule`, and run them with `graphql.Execute`, or
`graphql.ExecuteSubscription` for subscriptions; `Params.ValidationRules`
adds rules to the specified ones and cannot remove one.

## `@specifiedBy` is a specified directive

**Who is affected:** code that snapshots or compares full introspection
results or validation errors; code that ranges over
`graphql.SpecifiedDirectives`; and a schema that declares its own
`@specifiedBy` directive next to `graphql.SpecifiedDirectives`.

**What changed:** `graphql.SpecifiedDirectives`, which a schema without
`Directives` uses, includes `SpecifiedByDirective`, `@specifiedBy(url:
String!)` on scalars, as in the October 2021 edition of the specification
and in `graphql-js`. Validation knows it: `scalar UUID @specifiedBy(url:
"...")` in a type system document validates, where it was an unknown
directive, and a query that puts it on a field gets `Directive
"specifiedBy" may not be used on FIELD.` The `__Type` introspection type
has a nullable `specifiedByURL: String` field, set from
`ScalarConfig.SpecifiedByURL`
([#25](https://github.com/gql-go/graphql/issues/25)).

A schema that declares its own `@specifiedBy` and also appends
`graphql.SpecifiedDirectives` has the directive twice, which `NewSchema`
rejects (see "Directive names are unique in a schema").

**How to adjust:** update introspection and validation snapshots once. With
a `@specifiedBy` of your own, remove it and set `ScalarConfig.SpecifiedByURL`
on your scalars; or, to keep your declaration, list the other built-in
directives instead of appending `graphql.SpecifiedDirectives`:

```go
Directives: []*graphql.Directive{
	graphql.IncludeDirective,
	graphql.SkipDirective,
	graphql.DeprecatedDirective,
	mySpecifiedByDirective,
},
```

## A description on the schema definition parses

**Who is affected:** code that parses SDL with a description before the
schema definition, such as `"""The API""" schema { query: Query }`.

**What changed:** it parses, as the October 2021 edition of the
specification allows, into `ast.SchemaDefinition.Description`, and prints
back the same way. It was a syntax error
([#26](https://github.com/gql-go/graphql/issues/26)).

**How to adjust:** nothing.

## `__Schema` has a `description` field

**Who is affected:** code that snapshots or compares full introspection
results, such as schema exporters and snapshot tests.

**What changed:** the `__Schema` introspection type has a nullable
`description: String` field, as in the October 2021 edition of the
specification. It is `null` unless `SchemaConfig.Description` is set
([#26](https://github.com/gql-go/graphql/issues/26)).

**How to adjust:** update introspection snapshots once.

## Conflicts through nested fragments are reported

**Who is affected:** clients that send a document in which a field and a field
of a fragment spread inside another fragment share a response name but cannot
be merged, such as `{ dog { x: name ...A } }` with `fragment A on Dog { ...B }`
and `fragment B on Dog { x: nickname }`.

**What changed:** validation reports the conflict, `Fields "x" conflict
because name and nickname are different fields`, as it already did without
the intermediate fragment and as `graphql-js` does
([#312](https://github.com/gql-go/graphql/issues/312)). Before, such a
document was accepted and the response held only one of the two fields under
`x`.

**How to adjust:** give the fields different aliases, so that the response
holds both.

## `gqlerrors.Error` has an unexported field

**Who is affected:** tests that compare `gqlerrors.Error` values by
reflection, with `go-cmp` or `reflect.DeepEqual`.

**What changed:** `gqlerrors.Error` has an unexported field, which records
the document limit an error reports so that `errors.Is` matches it with
`gqlerrors.ErrLimit` (see [Parser limits]({{< relref "../execution/do-and-execute#parser-limits" >}})).
`cmp.Diff` on two `gqlerrors.Error` values panics on the unexported field,
and `reflect.DeepEqual` between a limit error and one built by hand with the
same exported fields reports false.

**How to adjust:** ignore the unexported fields, as is already needed for
`gqlerrors.FormattedError`:

```go
cmp.Diff(want, got, cmpopts.IgnoreUnexported(gqlerrors.Error{}))
```

## "Did you mean" suggestions are those of `graphql-js`

**Who is affected:** clients or tests that compare the full message of a
validation error that suggests names, such as `Cannot query field "x" on type
"Query". Did you mean ...?`.

**What changed:** which names are suggested follows `graphql-js`: names are
compared without case, a name that differs only in case is the closest, and a
name is suggested when at most about 40% of the input has to change to reach
it ([#326](https://github.com/gql-go/graphql/issues/326)). Before, the
comparison was case-sensitive, did not count a swap of two adjacent
characters as one change, and accepted changes of up to half the longer name,
so long names got suggestions that shared little with them and short ones
fewer. Only the suggestions in the messages change; no document is
accepted or rejected differently.

**How to adjust:** nothing, unless a test expects the old suggestions; update
it to the new message.
