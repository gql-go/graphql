---
title: Next release
description: "Behaviour changes merged into gql-go/graphql and not released yet."
weight: 1
---

Changes merged and not released yet. Before a release, they move to the page
of its minor version.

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
