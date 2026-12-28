---
title: Selected fields
description: "Look ahead in a Go GraphQL resolver: read the fields requested below the current one, with aliases, fragments and arguments resolved, to load only the columns a query needs."
weight: 5
---

A resolver that loads a row usually reads every column, also when the query
asks for one. `ResolveParams.Selections` (`v0.21.0`) returns the fields that
the operation selects below the field being resolved, so that it loads only
those:

```go
"books": &graphql.Field{
	Type: graphql.NewList(bookType),
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		columns := []string{"id"}
		for _, s := range p.Selections() {
			read, _ := graphql.MetadataValue[[]string](s.Definition().Metadata, "columns")
			columns = append(columns, read...)
		}
		return loadBooks(p.Context, columns)
	},
},
```

Each field states in its [`Metadata`]({{< relref "../schema/metadata" >}}) the
columns that its resolver reads. A computed field, which matches no column,
states those that it is made from:

```go
"fullName": &graphql.Field{
	Type:     graphql.String,
	Metadata: graphql.NewMetadata(map[string]interface{}{"columns": []string{"first_name", "last_name"}}),
	Resolve:  fullName,
},
```

The [example of `ResolveParams.Selections`](https://pkg.go.dev/github.com/gql-go/graphql#example-ResolveParams.Selections)
is complete and runs.

Fragments are merged, `@skip` and `@include` are applied with the variables of
the request, and `__typename` is left out, since no data stands behind it.
Nothing is computed for a resolver that does not call it. In a
[typed field]({{< relref "resolve-functions" >}}), call `p.Params.Selections`.

## What a selection tells

| Method          | Returns |
|-----------------|---------|
| `Name()`        | The name of the field in the schema. |
| `ResponseKey()` | Its alias, or its name without one. |
| `Definition()`  | The `*FieldDefinition`, with its type and [`Metadata`]({{< relref "../schema/metadata" >}}). |
| `Args()`        | Its arguments, with variables and defaults applied, or an error when `CoercionSpec` rejects a value, such as a null for a non-null type, or a scalar panics. |
| `Selections()`  | The fields selected below it. |
| `Lookup(path)`  | The selections at the end of a path below it. |

A field selected twice with different aliases is two selections, each with its
own arguments: `recent: reviews(first: 5) all: reviews(first: 50)` needs two
loads.

`graphql.SelectionArgsAs` decodes the arguments into a struct, as
[`ArgsAs`]({{< relref "resolve-functions#typed-arguments-and-sources" >}}) does
for those of the field being resolved:

```go
for _, s := range p.Lookup("reviews") {
	args, err := graphql.SelectionArgsAs[ReviewArgs](s)
	// load the reviews with args.First
}
```

The arguments are those before any
[field middleware]({{< relref "field-middleware" >}}). When middleware changes
them, such as to cap `first`, a resolver that loads ahead applies the same rule.

Do not key what you load by `ResponseKey` alone: two selections that `Lookup`
finds in different places, or on different types, may have the same key and other
arguments.

## Deeper levels

`Lookup` takes one field name for each level. In a connection, the rows are two
levels down, and the count is worth a query only when it is selected:

```go
nodes := p.Lookup("edges", "node")
withTotal := len(p.Lookup("totalCount")) > 0
```

It returns a list, since a field may be selected under several aliases. Read the
columns of all of them.

Code that walks every level, instead of the ones it needs, may meet a query whose
fragments expand to far more fields than it writes. Below interfaces and unions,
the resolvers of a request may look ahead at 100,000 selections; past them
`Selections` panics with an error, which fails the field. Read every level
you need before starting a goroutine of your own, or recover in it.

## Interfaces and unions

What is selected below an interface or a union depends on the type of each
value. Without arguments, `Selections` returns the fields selected for any type,
so a resolver that does not tell the types apart may load too much, but misses
no field. Each field has the definition of the type it is selected on: the
interface, or the object type of a fragment.

With the names of object types, it returns only the fields that apply to them,
with the definitions of those types:

```go
photoColumns := columnsOf(p.Selections("Photo"))
videoColumns := columnsOf(p.Selections("Video"))
```

`Lookup` always follows the fields selected for any type. To look below one type,
start from `Selections` with its name. Pass the names of the types also when the
fields of the object types have `Metadata`, default values or arguments that
those of the interface do not.

## When the parent did not load it

The look-ahead is an optimization, and the resolver of a child should not depend
on it: another field may return the same type without loading ahead. Let the
child use what its parent loaded, and otherwise load it through a
[loader]({{< relref "loaders" >}}):

```go
"author": &graphql.Field{
	Type: authorType,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		book := p.Source.(*Book)
		if book.Author != nil {
			return book.Author, nil
		}
		return authors.Load(p, book.AuthorID)
	},
},
```

The calls of a [batch resolver]({{< relref "batch-resolvers" >}}) may come from
different places of the query, as in `{ a: book { author { name } } b: book { author { bio } } }`,
so collect the columns of every call and not only of the first. In a unit test, a
`ResolveParams` built by hand answers from its `Info`: `FieldASTs`, `ReturnType`,
`Schema`, `Fragments` and `VariableValues`.
