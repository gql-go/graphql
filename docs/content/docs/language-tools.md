---
title: Language tools
description: "Parse, walk, rewrite and print GraphQL documents in Go with the parser, visitor and printer packages."
weight: 8
prev: /docs/integrations/opentelemetry
next: /docs/migrating
---

The packages under `language/` work on GraphQL documents without executing
them: they parse text into a syntax tree, walk and rewrite the tree, and print
it back as text. They are what the library itself uses, and they serve tools
such as linters, document registries, code generators and query rewriting.
This page shows each one; the [complete program](#complete-program) combines
them.

| Package | Use |
|---------|-----|
| `language/lexer` | Reads tokens from a source. |
| `language/location` | Converts a position in a source to a line and column. |
| `language/parser` | Parses a document, or a single value, into a tree. |
| `language/ast` | The node types of the tree, such as `ast.Document`, `ast.OperationDefinition` and `ast.Field`. |
| `language/kinds` | Names for each kind of node, such as `kinds.Field`. |
| `language/source` | The text being parsed, with the name used in error messages. |
| `language/printer` | Prints a tree as text. |
| `language/visitor` | Walks a tree, and rewrites it. |

## Parsing

`parser.Parse` takes the document as a string, or as a `*source.Source` that
also names it:

```go
// parse parses a document, naming it after the file it came from so that
// syntax errors say where they are.
func parse(name, body string) (*ast.Document, error) {
	return parser.Parse(parser.ParseParams{
		Source: source.NewSource(&source.Source{Body: []byte(body), Name: name}),
	})
}
```

A syntax error is a `*gqlerrors.Error`, whose `Locations` give the line and
column, and whose message names the source and shows the line:

```text
Syntax Error broken.graphql (1:18) Expected Name, found EOF

1: { books { title }
                    ^
```

Without a name, the message says `GraphQL`; `graphql.Do` names its source
`GraphQL request`.

Each node records its span (`Start`, `End`) and a pointer to the source in
`Loc`. Both offsets can differ from byte offsets for names after a byte
order mark. See [Tokens and locations](#tokens-and-locations).
`ParseOptions{NoLocation: true}` leaves `Loc`
out, and `NoSource: true` keeps the offsets without the source; both save memory
when the positions are not needed.

`ParseOptions` also bounds the input (`v0.17.0`): `MaxTokens` limits the
number of tokens, comments not included, and `MaxDepth` the nesting of
selection sets, list and object values, and list types. A document over a limit is a syntax error at the token that
crosses it, such as `Document contains more than 64 levels of nesting. Parsing
aborted.`, and the parser stops there. A `MaxTokens` of zero has no limit; a
`MaxDepth` of zero allows `parser.DefaultMaxDepth`, 1000 levels, and a negative
one has no limit. The error matches `parser.ErrMaxTokens` or
`parser.ErrMaxDepth` with `errors.Is`, and both match `gqlerrors.ErrLimit`
(`v0.18.0`). Use them for
documents that come from clients; `graphql.Do` takes them in
[`Params.ParseOptions`]({{< relref "execution/do-and-execute#parser-limits" >}}).

Strings and block strings take any Unicode character, including those
outside the Basic Multilingual Plane, such as emoji. A string escapes a
character as `\u` and four hex digits, as `\u{...}` with one to eight
(`v0.19.0`), as in `"\u{1F600}"`, or as a surrogate pair, `"\uD83D\uDE00"`,
as JSON does (`v0.19.0`); an escaped surrogate that is not part of a pair is a
syntax error.

`parser.ParseValue` parses a single value, such as `{a: [1, "two", $v]}`, into an
`ast.Value`.

The parser also reads the type system language (SDL): `type`, `interface`,
`schema` and the other definitions parse into their own nodes, and print back.
To validate SDL, build a schema from it or print a schema as SDL (`v0.19.0`),
see [Validating SDL]({{< relref "execution/validation#validating-sdl" >}}),
[Build a schema from SDL]({{< relref "schema/dynamic-schemas#build-a-schema-from-sdl" >}})
and [Print the schema as SDL]({{< relref "schema/inspecting-a-schema#print-the-schema-as-sdl" >}}).

## Tokens and locations

For a tool that only needs token positions, call `lexer.Lex` once per
source. Each call to the returned function with `0` advances from the end
of the last token. Stop at `lexer.EOF` or the first error.

```go
src := source.NewSource(&source.Source{
	Name: "books.graphql",
	Body: []byte("{\n  books { title }\n}"),
})
next := lexer.Lex(src)
for {
	token, err := next(0)
	if err != nil {
		log.Fatal(err)
	}
	if token.Kind == lexer.EOF {
		break
	}
	if token.Kind == lexer.NAME {
		pos := location.GetLocation(src, token.Start)
		fmt.Printf("%s:%d:%d %s\n", src.Name, pos.Line, pos.Column, token.Value)
	}
}
```

```text
books.graphql:2:3 books
books.graphql:2:11 title
```

Line and column numbers start at one. This example uses ASCII without a
byte order mark. `location.GetLocation` expects a byte offset. A name
immediately after a UTF-8 byte order mark and whitespace can have a
`Start` and `End` that count the mark as one position instead of three bytes. For
files with a leading mark, strip it before creating the source and use
that same source for the lookup.

Tokenization alone cannot tell an
alias from a field name. Use the parser when the role of a name matters.

## The tree

`ast.Document` holds a list of `Definitions`; each node has a `GetKind()` method
that returns one of the names in `language/kinds`, and code usually switches on
the node's type:

```go
for _, def := range doc.Definitions {
	switch def := def.(type) {
	case *ast.OperationDefinition:
		// def.Operation is "query", "mutation" or "subscription";
		// def.SelectionSet holds its fields.
	case *ast.FragmentDefinition:
		// def.Name.Value, def.TypeCondition, def.SelectionSet
	}
}
```

Selections are `*ast.Field`, `*ast.FragmentSpread` or `*ast.InlineFragment`. The
same tree is what resolvers see in `p.Info.FieldASTs`, and what
[validation rules]({{< relref "execution/validation#writing-a-rule" >}}) walk.

An operation, a fragment and a variable definition may have a description
(`v0.19.0`), as in the September 2025 edition of the specification, in their
`Description` field, nil when there is none:

```graphql
"""Lists the books of an author."""
query Books("The author's id." $id: ID!) { ...BookList }

"Fields shown in every list." fragment BookList on Query { books(author: $id) { title } }
```

Validation and execution ignore descriptions. A shorthand query, `{ ... }`,
cannot have one: the parser reports
`Unexpected description, descriptions are not supported on shorthand queries.`

## Printing

`printer.Print` returns the text of a node, as an `interface{}` that holds a
`string`. Printing formats the document in a standard way: two-space
indentation, one selection per line, and no comments, since the parser drops
them:

```go
text := printer.Print(doc).(string)
```

`Print` returns `nil` for a node it cannot print, such as a field without a
name, where `graphql-js` throws, rather than a stand-in for the node. Trees from
the parser always print, so the assertion above is safe for them; for a tree
built by hand, check the result with `s, ok := printer.Print(n).(string)`.
`Print` does not validate the tree: a value that is not valid GraphQL, such as
an `IntValue` of `01`, is printed as given.

Descriptions print as block strings, or as strings with escapes when a block
string would change them once parsed again, such as one with leading or
trailing blank lines, common indentation, a carriage return or a control
character, as `graphql-js` does (`v0.16.0`). An empty description prints as
`""` (`v0.18.0`). A printed document parses back to the same descriptions. A schema definition takes a description too, as
`"""The API""" schema { query: Query }` (`v0.18.0`), in
`ast.SchemaDefinition.Description`. Descriptions of operations, fragments and
variable definitions print before them, and when a variable definition has
one, the variable definitions print one per line (`v0.19.0`).

## Visiting

`visitor.Visit` walks a tree depth first and calls your functions for the nodes
it enters and leaves. `KindFuncMap` maps a kind to its functions: `Kind` or
`Enter` when the walk enters a node of that kind, `Leave` when it leaves it.
`Enter` and `Leave` on `VisitorOptions` itself are called for the other nodes:
for a kind listed in `KindFuncMap`, its own functions replace the generic ones,
even the one it leaves out, so an entry with only `Leave` means that nodes of
that kind get no `Enter` call at all.

Each function returns an action:

| Action | Effect |
|--------|--------|
| `visitor.ActionNoChange` | Go on. |
| `visitor.ActionSkip` | Do not visit this node's children (on enter). |
| `visitor.ActionBreak` | Stop the walk. |
| `visitor.ActionUpdate` | Replace the node with the returned value; `nil` removes it. |

With `CopyOnEdit` set in `VisitorOptions` (`v0.16.0`), `Visit` leaves the tree
it is given unchanged and returns a new tree with the updates applied, or the
tree itself when no function returned `ActionUpdate`, as `visit` does in
`graphql-js`. Without it, `Visit` applies the updates to the tree it is given
too, and returns `nil` when there are none; a document shared with a cache or
other requests then changes with it. After `ActionBreak`, updates still pending
at that point are not applied; with `CopyOnEdit`, `Visit` then returns the tree
it was given. This helper adds `__typename` where it is missing:

```go
// withTypename returns a copy of doc with __typename in every selection set
// that does not already use that response key, so that clients can tell the
// type of each object, as client caches do. doc is not changed.
func withTypename(doc *ast.Document) *ast.Document {
	return visitor.Visit(doc, &visitor.VisitorOptions{
		CopyOnEdit: true,
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.SelectionSet: {
				Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					set := p.Node.(*ast.SelectionSet)
					for _, sel := range set.Selections {
						f, ok := sel.(*ast.Field)
						if !ok {
							continue
						}
						// Skip sets that already use the response key,
						// even as an alias of another field.
						key := f.Name.Value
						if f.Alias != nil {
							key = f.Alias.Value
						}
						if key == "__typename" {
							return visitor.ActionNoChange, nil
						}
					}
					selections := append(append([]ast.Selection{}, set.Selections...),
						ast.NewField(&ast.Field{Name: ast.NewName(&ast.Name{Value: "__typename"})}))
					return visitor.ActionUpdate, ast.NewSelectionSet(&ast.SelectionSet{Selections: selections})
				},
			},
		},
	}, nil).(*ast.Document)
}
```

A rewrite can turn a valid document into an invalid one: removing fields can
leave an empty selection set, which does not parse, or a variable that is no
longer used, which validation rejects. Validate the result against the schema
before sending or executing it. Even adding a field can conflict: the helper
skips a selection set that already uses the `__typename` response key, but an
alias of that name inside a fragment still clashes with the field it adds
around the fragment.

### Combine visitors

`VisitInParallel` lets several visitors share a single walk. It calls
them in order on each node in the same goroutine. For example, count the
field selections and collect their names in separate visitors.

```go
doc, err := parser.Parse(parser.ParseParams{Source: "{ books { title } }"})
if err != nil {
	log.Fatal(err)
}
count := 0
var names []string
counter := &visitor.VisitorOptions{
	Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
		if _, ok := p.Node.(*ast.Field); ok {
			count++
		}
		return visitor.ActionNoChange, nil
	},
}
collector := &visitor.VisitorOptions{
	Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
		if field, ok := p.Node.(*ast.Field); ok {
			names = append(names, field.Name.Value)
		}
		return visitor.ActionNoChange, nil
	},
}
visitor.Visit(doc, visitor.VisitInParallel(counter, collector), nil)
fmt.Println(count, names) // 2 [books title]
```

Create a fresh `VisitInParallel` wrapper for each walk. It remembers
which visitors stopped, so reusing the wrapper after `ActionBreak` would
leave those visitors out of the next walk.

On entry, `ActionSkip` skips the subtree for that visitor alone and
`ActionBreak` stops that visitor. If one returns `ActionUpdate`, later
visitors miss that entry. When another pass needs to see the rewritten
document, run it separately on the result.

## Redacted text and signatures

A document may hold what a user typed, in its strings and numbers, so its text
does not belong in logs and traces as it is. Two functions (`v0.21.0`) print a
parsed document without those values:

```go
doc, err := parser.Parse(parser.ParseParams{Source: `
  query Search($first: Int = 10) {
    b: books(title: "dune", first: $first, order: DESC, in: {year: 1965}) { id title }
    a: version
  }`})
if err != nil {
	log.Fatal(err)
}
fmt.Println(graphql.RedactLiterals(doc))
signature, err := graphql.OperationSignature(doc, "Search")
fmt.Println(signature, err)
```

```text
query Search($first: Int = 0) {
  b: books(title: "", first: $first, order: DESC, in: {}) {
    id
    title
  }
  a: version
}
query Search($first:Int=0){books(first:$first,in:{},order:DESC,title:""){id title} version} <nil>
```

Both replace the same literals, and what they print for a request still parses:

| Literal | Printed as |
|---------|------------|
| Int, Float | `0` |
| String, block string | `""` |
| List | `[]` |
| Input object | `{}` |
| Enum value, Boolean, `null`, variable | unchanged |

Enum values and booleans stay, since they tell different requests apart, such
as `order: ASC` from `order: DESC`. Comments, descriptions and definitions that
are not executable, such as those of types, are left out.

- `graphql.RedactLiterals` is for people: every operation and fragment of the
  document in its order, with aliases, selections and arguments as written.
- `graphql.OperationSignature` is for grouping the requests of one operation,
  such as in a metric or as the key of a report. It prints the operation that
  the name selects, then the fragments it uses, sorted by name. It leaves out
  the aliases, and sorts the fields, then the fragment spreads, then the inline
  fragments of each selection set, the arguments and the variables, each by
  name, and what has the same name by its own text. Directives keep their
  order. Requests that differ only in the values replaced, in aliases, in the
  order of what is sorted, in layout or in definitions that are not used have
  the same signature. That holds for requests that are valid: arguments or
  variables that repeat a name, which validation rejects, keep their order. The short form `{ a }` is printed as `query{a}`.

Hash the signature to get a short key. That does not limit how many keys there
are: clients choose the names of their operations and what they select, so as a
metric label keep to the signatures of the operations you know, and count the
others together. The signature of an operation does not
change between versions of the library: stored data depends on it.

Neither text is safe to record whatever the client is. Both keep the names of
the operation, of its variables and of the fragments, which a client chooses,
and the first keeps the aliases too. A client that writes a value into one of
those names, such as an operation named after a user, has it in both texts.

## Schema coordinates

A schema coordinate names an element of a schema in one string (`v0.19.0`),
as in the September 2025 edition of the specification:

| Coordinate | Names |
|------------|-------|
| `Book` | a type |
| `Book.title` | a field, an input field or an enum value |
| `Query.books(author:)` | an argument of a field |
| `@deprecated` | a directive |
| `@deprecated(reason:)` | an argument of a directive |

`parser.ParseSchemaCoordinate` parses one into an `ast.SchemaCoordinate`, one
of `*ast.TypeCoordinate`, `*ast.MemberCoordinate`, `*ast.ArgumentCoordinate`,
`*ast.DirectiveCoordinate` and `*ast.DirectiveArgumentCoordinate`, which
`printer.Print` prints back. A coordinate has no spaces, commas or comments.

`graphql.ResolveSchemaCoordinate` finds the element in a schema, as
`resolveSchemaCoordinate` does in `graphql-js`:

```go
element, err := graphql.ResolveSchemaCoordinate(&schema, "Query.books(author:)")
if err != nil {
	return err
}
if element == nil {
	return fmt.Errorf("Query.books has no author argument")
}
fmt.Println(element.Kind, element.Field.Name, element.Argument.Name())
// FieldArgument books author
```

The result's `Kind` tells which of its fields are set. It is `nil` when the
element does not exist, and the error is set when the coordinate is not valid
or what would hold the element does not exist, as for `Unknown.field`:
`Expected "Unknown" to be defined as a type in the schema.` Meta-fields, such
as `Query.__typename`, are not fields of their type and resolve to `nil`.
`graphql.ResolveASTSchemaCoordinate` does the same for a parsed coordinate.

## Type information

To know the schema types at each point of a document, wrap the visitor with a
`TypeInfo` from the `graphql` package. During the walk it tracks the parent type
(`ParentType`), the field's definition (`FieldDef`), its type (`Type`), and the
input type, argument and directive being visited (`InputType`, `Argument`,
`Directive`):

```go
// fieldTypes lists every field a document selects, with the type that
// declares it and the type it returns.
func fieldTypes(schema *graphql.Schema, doc *ast.Document) []string {
	var out []string
	info := graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: schema})
	visitor.Visit(doc, visitor.VisitWithTypeInfo(info, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					field := p.Node.(*ast.Field)
					if def := info.FieldDef(); def != nil {
						out = append(out, fmt.Sprintf("%s.%s: %s", info.ParentType(), field.Name.Value, def.Type))
					}
					return visitor.ActionNoChange, nil
				},
			},
		},
	}), nil)
	return out
}
```

A field that the schema does not have has no definition, so `FieldDef` returns
`nil`; validation reports it.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"fmt"
	"log"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/source"
	"github.com/gql-go/graphql/language/visitor"
)

// parse parses a document, naming it after the file it came from so that
// syntax errors say where they are.
func parse(name, body string) (*ast.Document, error) {
	return parser.Parse(parser.ParseParams{
		Source: source.NewSource(&source.Source{Body: []byte(body), Name: name}),
	})
}

// fieldTypes lists every field a document selects, with the type that
// declares it and the type it returns.
func fieldTypes(schema *graphql.Schema, doc *ast.Document) []string {
	var out []string
	info := graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: schema})
	visitor.Visit(doc, visitor.VisitWithTypeInfo(info, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					field := p.Node.(*ast.Field)
					if def := info.FieldDef(); def != nil {
						out = append(out, fmt.Sprintf("%s.%s: %s", info.ParentType(), field.Name.Value, def.Type))
					}
					return visitor.ActionNoChange, nil
				},
			},
		},
	}), nil)
	return out
}

// withTypename returns a copy of doc with __typename in every selection set
// that does not already use that response key, so that clients can tell the
// type of each object, as client caches do. doc is not changed.
func withTypename(doc *ast.Document) *ast.Document {
	return visitor.Visit(doc, &visitor.VisitorOptions{
		CopyOnEdit: true,
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.SelectionSet: {
				Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					set := p.Node.(*ast.SelectionSet)
					for _, sel := range set.Selections {
						f, ok := sel.(*ast.Field)
						if !ok {
							continue
						}
						// Skip sets that already use the response key,
						// even as an alias of another field.
						key := f.Name.Value
						if f.Alias != nil {
							key = f.Alias.Value
						}
						if key == "__typename" {
							return visitor.ActionNoChange, nil
						}
					}
					selections := append(append([]ast.Selection{}, set.Selections...),
						ast.NewField(&ast.Field{Name: ast.NewName(&ast.Name{Value: "__typename"})}))
					return visitor.ActionUpdate, ast.NewSelectionSet(&ast.SelectionSet{Selections: selections})
				},
			},
		},
	}, nil).(*ast.Document)
}

func main() {
	authorType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Author",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title":  &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
			"author": &graphql.Field{Type: authorType},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"books": &graphql.Field{Type: graphql.NewList(bookType)},
			},
		}),
	})
	if err != nil {
		log.Fatal(err)
	}

	doc, err := parse("books.graphql", `
		query Books { books { ...BookFields } }
		fragment BookFields on Book { title author { name } }`)
	if err != nil {
		log.Fatal(err)
	}

	for _, line := range fieldTypes(&schema, doc) {
		fmt.Println(line)
	}
	fmt.Println()
	fmt.Print(printer.Print(withTypename(doc)))
	fmt.Println()

	_, err = parse("broken.graphql", `{ books { title }`)
	fmt.Println(err)
}
```

{{% /details %}}

The program lists the fields of a document with their types, prints the
document with `__typename` added, and shows a syntax error from a named source:

```text
Query.books: [Book]
Book.title: String!
Book.author: Author
Author.name: String

query Books {
  books {
    ...BookFields
    __typename
  }
  __typename
}

fragment BookFields on Book {
  title
  author {
    name
    __typename
  }
  __typename
}

Syntax Error broken.graphql (1:18) Expected Name, found EOF

1: { books { title }
                    ^
```
