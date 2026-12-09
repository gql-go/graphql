---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

## Embedded structs follow the rules of `ObjectOf` everywhere

**Who is affected:** code that decodes with `ArgsAs`, or declares a
`TypedField`, with a struct whose embedded structs have fields with the Go
names of other fields; and schemas with the embedded fields option of
`DefaultResolverConfig` whose sources are such structs.

**What changed:** `ArgsAs` and the embedded fields option select the fields
of a struct as `ObjectOf`, `InputOf` and `ArgsOf` do, by their Go names as Go
selects them, so one struct gives the same fields everywhere:

- A field hides the fields with its Go name in the structs it embeds. `ArgsAs`
  failed with `has more than one field for argument "Name"` for `Name` beside
  an embedded `Base` with its own `Name`; the outer `Name` takes the argument.
- Two fields with one Go name at the same depth, as in two embedded structs,
  hide each other. `ArgsAs` failed for them; it leaves them as they are, as
  `ArgsOf` declares no argument for them.
- A field left out by its tags, such as ``Password string `json:"-"` ``, still
  hides the fields with its Go name deeper down, in `ArgsAs` and with the
  embedded fields option, where the deeper field was read before. A field
  with a name in its `graphql` tag is not left out by `json:"-"`: `ArgsAs`
  always read it, and the embedded fields option, which skipped it, reads it.
- The fields of an embedded struct with a name of its own in a tag still hide
  those with their Go names, with the embedded fields option.
- With the embedded fields option, two promoted fields with different Go
  names that both match a GraphQL field's name, such as `Title` tagged
  `json:"label"` and `Label` at different depths, resolve to `null`, where
  the shallower one was read before.

Two fields for one argument after this selection, such as `A` tagged
`graphql:"x"` and `B` tagged `json:"x"`, are still an error in `ArgsAs`, as
they are in `ObjectOf`. The direct fields of the source are still matched
first by the default resolver, by the rules it always had.

**How to adjust:** nothing, unless a struct relied on a deeper field that a
shallower one hides. Fields are selected by Go name before their tags are
read, so changing a tag does not bring the deeper field back; rename one of
the Go fields and keep its GraphQL name with a tag, or decode into a struct
of its own, and resolve an output field with a resolver of its own:

```go
type Args struct {
	Base             // has Name `json:"inner"`
	OuterName string `json:"outer"` // was Name, which hid Base.Name
}
```

## `ArgsAs` and the default resolver read the `gql` tag

**Who is affected:** code with struct fields whose `gql` tag is in the format
of this package, such as `gql:"name:id"`, decoded by `ArgsAs` or a
`TypedField`, or read by the default resolver. A `gql` tag in another format,
such as one used by another library, is ignored and changes nothing.

**What changed:** the `name:` option of the `gql` tag comes before the
`graphql` and `json` tags, as for the types derived by `ObjectOf`, `InputOf`
and `ArgsOf`, so one struct gives the same names everywhere. For `ArgsAs`, the
`gql` options `-` and `noinput` skip a field, and `nooutput` keeps a field
tagged `json:"-"`. A struct with ``UserID int `gql:"name:id"` `` decodes the
`id` argument into `UserID`, where it looked for `userID` before
([#39](https://github.com/gql-go/graphql/issues/39)).

The default resolver, which looks at the fields of a struct in order, takes
the `gql` name as one more name of the field, and returns the first field that
has the GraphQL field's name in any of its names, so with `First` tagged
`gql:"name:first" json:"id"` and a later `Second` tagged `gql:"name:id"`, `id`
resolves to `First`, where `ArgsAs` decodes `id` into `Second`. The default
resolver does not take the `gql` name of a field that the `gql` tag leaves out
of object types, with `-` or `nooutput`.

With the embedded fields option of `DefaultResolverConfig`, a field promoted
through an embedded struct that the `gql` tag leaves out of object types, with
`-` or `nooutput` on the embedded struct or on the field, resolves to `null`,
whatever name it matched, its Go name included; it still hides the fields with
its name deeper down and makes those at its depth ambiguous, as for
`ObjectOf`.

**How to adjust:** nothing, unless a field's `gql` name differs from its
`graphql` or `json` name on purpose, or equals the name of another field,
including the Go name of a field without tags: with `Alternate` tagged
`gql:"name:id"` declared before an untagged `ID`, `id` resolves to
`Alternate`. Remove the `name:` option, or align the names, so that no two
fields of a struct share a name. A field left out of
object types that a schema still declares by hand gets its value from a
resolver of its own:

```go
"token": &graphql.Field{
	Type: graphql.String,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		return p.Source.(*Account).Token, nil
	},
},
```

## Lists built from maps are sorted by name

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

## Locations after comments with multibyte characters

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

## `ArgsAs` and `TypedField` decode through `sql.Scanner` and `encoding.TextUnmarshaler`

**Who is affected:** code that expected `ArgsAs`, or `NewSchema` with a
`TypedField`, to fail for a field whose type implements `sql.Scanner` or
`encoding.TextUnmarshaler`, such as `sql.NullString` or `time.Time`.

**What changed:** those fields failed with an error such as
`string does not fit sql.NullString`. They decode through `Scan` or
`UnmarshalText`. Every value that decoded before decodes the same way
([#230](https://github.com/gql-go/graphql/pull/230)).

**How to adjust:** nothing, unless you relied on the error; see
[Resolve functions]({{< relref "../resolvers/resolve-functions" >}}).

## Introspection prints default values with their type

**Who is affected:** code that reads `__InputValue.defaultValue` from
introspection, such as schema exporters, code generators and snapshot tests,
for arguments or input fields whose default is an enum value, a list, an input
object, a custom scalar or an integer type other than `int`.

**What changed:** `defaultValue` is GraphQL syntax for the argument's type, as
in `graphql-js`. Before, only `int`, `float64`, `bool` and `string` defaults
were printed correctly
([#232](https://github.com/gql-go/graphql/pull/232)):

| Default | Before | After |
|---|---|---|
| Enum value `1` (the `Value` of `RED`) | `1` | `RED` |
| Enum name `"BLUE"` | `"BLUE"` | `BLUE` |
| `[]int{1, 2}` | `"[1 2]"` | `[1, 2]` |
| `map[string]interface{}{"color": 1}` on an input object | `"map[color:1]"` | `{color: RED}` |
| `int64(5)` | `"5"` | `5` |
| `time.Time` on a custom scalar | `"2026-12-07 00:00:00 +0000 UTC"` | what its `Serialize` returns, such as `"2026-12-07"` |

A custom scalar's default prints what its `Serialize` returns, so it can
change even when the old text was a valid literal: a scalar whose `Serialize`
upper-cases a string prints `"abc"` as `"ABC"`. An `ID` default is printed as
given, `7` or `"7"`. A value its type cannot serialize keeps its Go value and is
printed from it: an integer type other than `int` prints as a number, `5`
rather than `"5"`, and an enum value that matches no name, such as `99`, prints
as `99`, which is not a valid enum literal. Check such a default before copying
it into generated schema code.

Introspection calls a custom scalar's `Serialize` to print each of its
defaults, where it was only called for values returned by resolvers. Keep
`Serialize` free of side effects and slow work, as it already had to be for
execution; a panic in it is recovered and the default printed from its Go
value.

**How to adjust:** update introspection snapshots. Code that parsed the old
text to recover the value, such as an enum's internal value, can parse the
literal and let the type convert it:

```go
// Before: "1", the internal value, looked up in the enum by hand.
// After: "RED", a GraphQL enum literal.
valueAST, err := parser.ParseValue(parser.ParseParams{Source: defaultValue})
if err != nil {
	return err
}
value := colorEnum.ParseLiteral(valueAST) // 1
if value == nil {
	return fmt.Errorf("default %s is not a value of %s", defaultValue, colorEnum.Name())
}
```

This gives the value the type maps the literal to, which is the configured
default only when serialization can be reversed: an enum default configured by
its name, `"BLUE"`, parses to its internal value, `2`, and a scalar that
upper-cases strings cannot give back the lowercase original. When you need the
configured value itself, read the argument's `DefaultValue` from the schema in
Go instead of from introspection:

```go
for _, arg := range schema.QueryType().Fields()["books"].Args {
	if arg.Name() == "color" {
		configured := arg.DefaultValue // "BLUE", as given in ArgumentConfig
		_ = configured
	}
}
```

## The context returned by `ResolveFieldDidStart` applies to its field

**Who is affected:** extensions whose `ResolveFieldDidStart` returns a context
with values, such as a span, a deadline or request data, and code that reads
those values in other fields.

**What changed:** the context applies to the field it was returned for: its
resolver, the type resolution of its value and its sub-fields. The next field
starts from its parent's context. Before, it was stored for the rest of the
execution, so every field resolved after it, siblings and other branches
included, saw the values added for earlier fields, a per-field span became the
parent of the next field's, and the chain of contexts grew by one layer per
resolved field ([#145](https://github.com/gql-go/graphql/issues/145)).

**How to adjust:** a value that every field should see belongs in the context
returned by `ExecutionDidStart`, which all fields receive:

```go
func (Tracing) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return context.WithValue(ctx, requestKey{}, newRequestData()), func(*graphql.Result) {}
}
```

To share data between fields, keep it in a structure created there and read it
from each field, as the trace in the
[Extensions guide]({{< relref "../execution/extensions" >}}) does.

## A concurrent resolver's function can return another function

**Who is affected:** resolvers whose returned `func() (interface{}, error)`
returns another such function, such as a wrapper that adds caching or tracing
around a concurrent resolver.

**What changed:** the executor calls the returned functions until it gets a
value, and completes it as the field's value. Before, the inner function was
left in `Result.Data`, so encoding the result as JSON failed for the whole
response ([#137](https://github.com/gql-go/graphql/issues/137)).

**How to adjust:** remove any code that called the inner function to work
around it.

## Execution stops calling resolvers once the context is done

**Who is affected:** code that cancels a request's context, or gives it a
deadline, and relies on the remaining resolvers running anyway, such as a
mutation whose later fields are expected to apply after a timeout.

**What changed:** once the context passed to `graphql.Do` or `Execute` is done,
no further resolver is called: a request whose context was done before the call
runs none, and the fields not yet resolved are not resolved. Before, they all
ran after `graphql.Do` had returned the context's error, so a cancelled
mutation could still apply every field, and a client retrying on the error
applied them again ([#135](https://github.com/gql-go/graphql/issues/135)).
Resolvers that are running when the context ends still finish. The response is
unchanged: `data` is `null` with the context's error, unless the result of
execution wins the race with the cancellation, as it already could; each
skipped field then fails with the context's error, as a field error.

Functions returned by concurrent resolvers that had already started still
run, since they continue that work.

**How to adjust:** when every field of an operation must run even if the client
goes away, execute it with a context detached from the request's, with a
deadline of its own if it needs one:

```go
// The mutation runs to completion even if the client disconnects.
ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
defer cancel()
result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx})
```

Cancelling the request then no longer stops execution; its own deadline, one
minute here, does, and a field error stops it as before, such as an error in a
non-null mutation field, which skips the fields after it.

## `ExecutePlan` runs every extension hook from the plan's schema

**Who is affected:** code that calls `ExecutePlan` without
`ExecuteParams.Schema`, or with a schema other than the one the plan was built
with, on a schema that has extensions.

**What changed:** `ExecutionDidStart`, `ExecutionFinishFunc` and `GetResult`
come from the schema the plan was built with, as `ResolveFieldDidStart` and
execution already did. Before, they came from `ExecuteParams.Schema`, so without
it they did not run and the result had no `extensions`, and with another schema
the two halves came from different extension lists
([#157](https://github.com/gql-go/graphql/issues/157)). `Do` and `Execute`
are not affected.

**How to adjust:** nothing, unless you passed another schema on purpose to
change which extensions run; build the plan with that schema instead.

## The types of directive arguments are part of the schema

**Who is affected:** schemas with a custom directive whose arguments use a type
that no field or `SchemaConfig.Types` uses, such as `Int` or an enum; code that
reads the types of the schema, through `Schema.TypeMap`, `Schema.Type` or
introspection.

**What changed:** `NewSchema` adds the types of directive arguments to the
schema, as `graphql-js` does. Before, they were left out, so a variable of such
a type failed validation with `Unknown type "Int".`, and introspection did not
list the type ([#105](https://github.com/gql-go/graphql/issues/105)). Those
types now appear in `__schema { types }`, and a directive argument type whose
name is already used by a different type makes `NewSchema` return an error, as
two field types with the same name do.

**How to adjust:** remove `SchemaConfig.Types` entries added only to work
around this, and give distinct names to different types that shared one.

## The default resolver skips unexported struct fields

**Who is affected:** fields without a resolver whose source is a struct with an
unexported field that matches the GraphQL field's name, such as `isbn string`
for a field `isbn`.

**What changed:** the default resolver skips unexported fields, as
`encoding/json` does. Before, it tried to read the matching unexported field,
which failed with `reflect.Value.Interface: cannot return value obtained from
unexported field or method` as a field error, even when a later exported field
matched by its tag ([#133](https://github.com/gql-go/graphql/issues/133)). The
field now resolves from the exported field that matches, or is `null` when none
does.

**How to adjust:** export the field, or give an exported field the tag:

```go
type Book struct {
	ISBN string `json:"isbn"`
}
```

## The default resolver reads maps with a named string key type

**Who is affected:** fields without a resolver whose source is a map whose key
is a named string type, such as `map[TranslationKey]string`.

**What changed:** the default resolver converts the field name to the map's key
type before the lookup, so the value is found. Before, the lookup failed with
`reflect.Value.MapIndex: value of type string is not assignable to type
main.TranslationKey` as a field error
([#58](https://github.com/gql-go/graphql/issues/58)).

**How to adjust:** remove resolvers or conversions to `map[string]...` added to
work around it.

## `BindFields` maps slices of `int16` and unsigned integers to `[Int]`

**Who is affected:** code that calls `BindFields` on a struct with a slice of
`int16`, `uint`, `uint8`, `uint16`, `uint32` or `uint64`.

**What changed:** such a slice becomes a `[Int]` field, as slices of `int`,
`int8`, `int32` and `int64` already did. Before, `BindFields` panicked with
`reflect: NumField of non-struct type`
([#65](https://github.com/gql-go/graphql/issues/65)). Fields of those types
that are not slices still map to `String`, as before.

**How to adjust:** nothing; a value of an unsigned type above the 32-bit range
of `Int` is `null`, as for any `Int`.


## `NewSchema` rejects input objects that require themselves

**Who is affected:** schemas with an input object that references itself
through non-null fields only, directly, as `next: NodeInput!` in `NodeInput`,
or through other input objects, as `A.b: B!` and `B.a: A!`.

**What changed:** `NewSchema`, and `AppendType` for the types it adds, return
an error that names the input object and the path of fields, as `graphql-js`
does:
`Cannot reference Input Object "NodeInput" within itself through a series of non-null fields: "next".`
No value can fill such a type, so no operation could give an argument of it
([#242](https://github.com/gql-go/graphql/issues/242)). `InputOf` already
rejected such input objects among the types it derives.

**How to adjust:** make a field on the cycle nullable, or a list, as
`next: NodeInput` or `next: [NodeInput!]!`.

## `Int` and `Float` serialize values of defined numeric types

**Who is affected:** schemas whose `Int` or `Float` fields resolve to a value
of a defined type whose underlying type is an integer or float type, such as
`type Code int` or `type Count uint32`, or to a pointer to one, directly, in a
list, or through `BindFields`; and code that passes such a value as a variable
in `Params.VariableValues`, or calls `Int.ParseValue` or `Float.ParseValue`
with one.

**What changed:** such a value serializes as its underlying value, with the
same range checks, as `encoding/json` encodes it. Before, the default
serialization returned `null` for it without an error, and the report mode
reported the difference
([#248](https://github.com/gql-go/graphql/issues/248)). A value outside the
32-bit range of `Int`, an infinity and NaN are still `null`. As a variable, or
in `ParseValue`, such a value is accepted as its underlying value, where it
was rejected as invalid.

**How to adjust:** nothing, unless a client relied on `null` for those
fields.
