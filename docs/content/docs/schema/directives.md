---
title: Directives
description: "Use the built-in GraphQL directives such as @include, and declare, validate and act on custom directives in Go."
weight: 6
---

A directive annotates part of a query, such as `@include(if: $withPages)` on a
field, and changes how it is executed. The library runs the directives of the
specification itself; custom directives can be declared and validated, and your
resolvers decide what they do. This page adds both to the catalogue; the
[complete program](#complete-program) is at the end.

## Built-in directives

| Directive     | Where | Effect |
|---------------|-------|--------|
| `@include(if: Boolean!)` | fields, fragment spreads, inline fragments | Keeps the selection only when `if` is `true`. |
| `@skip(if: Boolean!)`    | fields, fragment spreads, inline fragments | Removes the selection when `if` is `true`. |
| `@deprecated(reason: String)` | field definitions, arguments and input fields (`v0.19.0`), enum values | Marks part of the schema as deprecated. |
| `@specifiedBy(url: String!)` | scalars | Links a custom scalar to the specification of its format (`v0.18.0`). |
| `@oneOf` | input objects | Makes an input object take exactly one of its fields (`v0.19.0`). |

`@include` and `@skip` are usually driven by variables, so one document serves
several cases:

```graphql
query ($withPages: Boolean!) {
  book { title pages @include(if: $withPages) }
}
```

A field with both is kept only if `@include` is `true` and `@skip` is `false`.
A removed field is absent from the response, not `null`, and its resolver does
not run.

`@deprecated` belongs to the schema rather than to queries. In Go code it is the
`DeprecationReason` of a field, argument, input field or enum value, which
introspection reports; see
[Objects and fields]({{< relref "objects-and-fields" >}}) and
[Enums]({{< relref "enums" >}}).
`@specifiedBy` belongs to the schema too: in Go code it is the
`SpecifiedByURL` of a scalar; see
[Custom scalars]({{< relref "custom-scalars" >}}). So does `@oneOf`, which is
the `IsOneOf` of an input object; see
[Input objects]({{< relref "input-objects#oneof-input-objects" >}}).

## Declaring a directive

`graphql.NewDirective` declares a directive with its locations and arguments:

```go
var truncateDirective = graphql.NewDirective(graphql.DirectiveConfig{
	Name:        "truncate",
	Description: "Cuts a string field to at most length characters.",
	Locations:   []string{graphql.DirectiveLocationField},
	Args: graphql.FieldConfigArgument{
		"length": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.Int)},
	},
})
```

The schema lists it in `Directives`. That list replaces the built-in one rather
than adding to it, so include `graphql.SpecifiedDirectives`:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:      queryType,
	Directives: append(graphql.SpecifiedDirectives, truncateDirective),
})
```

Without it, `@include` and `@skip` stop working: `Unknown directive "skip".`
Each name appears once in the list; `NewSchema` rejects a second directive
with the same name, such as one of your own named like a built-in one
(`v0.18.0`).

Validation then checks every use of the directive against its declaration:

```text
Unknown directive "upper".
Directive "truncate" may not be used on QUERY.
Directive "@truncate" argument "length" of type "Int!" is required but not provided.
Argument "length" has invalid value "5".
Expected type "Int", found "5".
```

A directive appears at most once at each location: `title @truncate(length:
5) @truncate(length: 3)` fails with `The directive "@truncate" can only be
used once at this location.` (`v0.18.0`). One meant to repeat, such as a tag
or a rule applied several times, is declared repeatable (`v0.18.0`), as
`repeatable` does in SDL:

```go
var tagDirective = graphql.NewDirective(graphql.DirectiveConfig{
	Name:         "tag",
	Locations:    []string{graphql.DirectiveLocationField, graphql.DirectiveLocationVariableDefinition},
	Args:         graphql.FieldConfigArgument{"name": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)}},
	IsRepeatable: true,
})
```

Then `title @tag(name: "a") @tag(name: "b")` validates, and the resolver
finds both in `Info.FieldASTs`, in the order of the document.

Introspection lists the directive with its locations and arguments, and
whether it is repeatable in `isRepeatable`, so tools such as GraphiQL offer it.

The types of the directive's arguments are part of the schema, even when no
field uses them, so a variable can pass the argument:
`query ($n: Int!) { title @truncate(length: $n) }` (`v0.15.0`; before, such a
type had to be listed in `SchemaConfig.Types`).

A directive declared on `DirectiveLocationVariableDefinition`, as `tag` is
above, goes on a variable of an operation, after its type and default value:
`query ($n: Int = 10 @tag(name: "limit")) { ... }` (`v0.18.0`). The executor
leaves it in the document, in the variable definition's `Directives`.

The `DirectiveLocation` constants also include schema locations, such as
`DirectiveLocationFieldDefinition`. A schema built in Go code has no syntax to
attach a directive to a type or field, so these locations only declare the
directive for introspection.

## Acting on a custom directive

The executor does not run custom directives: it validates them and leaves them
in the query. A resolver can find them in `p.Info.FieldASTs`, the AST nodes of
the field being resolved. Their arguments are AST values as written, so the
resolver converts literals itself and looks variables up in
`p.Info.VariableValues`:

```go
func directiveArgs(p graphql.ResolveParams, name string) (map[string]interface{}, bool) {
	for _, field := range p.Info.FieldASTs {
		for _, d := range field.Directives {
			if d.Name.Value != name {
				continue
			}
			args := map[string]interface{}{}
			for _, arg := range d.Arguments {
				switch v := arg.Value.(type) {
				case *ast.Variable:
					args[arg.Name.Value] = p.Info.VariableValues[v.Name.Value]
				case *ast.IntValue:
					n, err := strconv.Atoi(v.Value)
					if err != nil {
						return nil, false
					}
					args[arg.Name.Value] = n
				default:
					args[arg.Name.Value] = v.GetValue()
				}
			}
			return args, true
		}
	}
	return nil, false
}
```

`*ast.IntValue` holds the digits as a string, hence the conversion. The helper
covers the `Int`, `String` and `Boolean` arguments this example uses; other
types need their own cases.

This works for directives on fields. A directive on a fragment spread or inline
fragment is not on the field's AST node, so a resolver does not see it.

A field selected more than once keeps or drops each selection on its own, so
`p.Info.FieldASTs` holds only the selections the request includes. Releases
`v0.9.0` to `v0.12.0` applied only the first selection's `@include` or `@skip`,
which could drop a field or pass excluded selections to the resolver; this is
fixed in `v0.12.1` ([#107](https://github.com/gql-go/graphql/issues/107)).

Running custom directives in the executor, through field middleware, is on the
roadmap ([#12](https://github.com/gql-go/graphql/issues/12),
[#13](https://github.com/gql-go/graphql/issues/13)).

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strconv"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

type Book struct {
	Title string `json:"title"`
	Pages int    `json:"pages"`
}

var book = &Book{Title: "The Left Hand of Darkness", Pages: 286}

// truncateDirective asks for a string field to be cut to a maximum length.
var truncateDirective = graphql.NewDirective(graphql.DirectiveConfig{
	Name:        "truncate",
	Description: "Cuts a string field to at most length characters.",
	Locations:   []string{graphql.DirectiveLocationField},
	Args: graphql.FieldConfigArgument{
		"length": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.Int)},
	},
})

// directiveArgs returns the arguments of the named directive on the field being
// resolved, with variables replaced by their values. It handles the argument
// types this program uses: Int, String and Boolean.
func directiveArgs(p graphql.ResolveParams, name string) (map[string]interface{}, bool) {
	for _, field := range p.Info.FieldASTs {
		for _, d := range field.Directives {
			if d.Name.Value != name {
				continue
			}
			args := map[string]interface{}{}
			for _, arg := range d.Arguments {
				switch v := arg.Value.(type) {
				case *ast.Variable:
					args[arg.Name.Value] = p.Info.VariableValues[v.Name.Value]
				case *ast.IntValue:
					n, err := strconv.Atoi(v.Value)
					if err != nil {
						return nil, false
					}
					args[arg.Name.Value] = n
				default:
					args[arg.Name.Value] = v.GetValue()
				}
			}
			return args, true
		}
	}
	return nil, false
}

func newSchema() (graphql.Schema, error) {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title": &graphql.Field{
				Type: graphql.NewNonNull(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					title := p.Source.(*Book).Title
					if args, ok := directiveArgs(p, "truncate"); ok {
						if n, ok := args["length"].(int); ok && n >= 0 {
							if runes := []rune(title); n < len(runes) {
								title = string(runes[:n])
							}
						}
					}
					return title, nil
				},
			},
			"pages": &graphql.Field{Type: graphql.Int},
		},
	})

	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"book": &graphql.Field{
				Type: bookType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return book, nil
				},
			},
		},
	})

	return graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		// Directives replaces the built-in list, so it must include it.
		Directives: append(graphql.SpecifiedDirectives, truncateDirective),
	})
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}
	query := `query ($withPages: Boolean!, $short: Int!) {
  full: book { title pages @include(if: $withPages) }
  short: book { title @truncate(length: $short) }
  shorter: book { title @truncate(length: 3) pages @skip(if: true) }
}`
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  query,
		VariableValues: map[string]interface{}{"withPages": false, "short": 8},
	})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}
```

{{% /details %}}

`full`, `short` and `shorter` are aliases of the same field with different
directives. `$withPages` is `false`, so `pages` is left out of `full`. Running
the program prints:

```json
{
  "data": {
    "full": {
      "title": "The Left Hand of Darkness"
    },
    "short": {
      "title": "The Left"
    },
    "shorter": {
      "title": "The"
    }
  }
}
```
