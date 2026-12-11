---
title: Validation
description: "Validate GraphQL documents against a schema in Go with the rules of the specification, and write validation rules of your own."
weight: 7
---

Validation checks a document against the schema before it runs: that the fields
exist, that arguments have the right types, that fragments are used, and so on.
`graphql.Do` validates every request with the rules of the specification. This
page shows what those rules cover, how to validate a document yourself, and how
to write and add rules of your own; the [complete program](#complete-program)
adds limits on depth and aliases and turns introspection off.

## The specified rules

`graphql.SpecifiedRules` holds the 24 rules that `graphql.Do` applies. A
document that breaks one of them is not executed: the response has `data: null`
and an error for every problem found, with its location and, for misspelled
names, a suggestion:

```json
{"message":"Cannot query field \"nme\" on type \"Author\". Did you mean \"name\"?","locations":[{"line":1,"column":12}]}
```

Validation reports every problem it finds, without a limit, and suggestions name
fields and types of the schema. A cap on the number of errors
([#19](https://github.com/gql-go/graphql/issues/19)) and an option to turn
suggestions off ([#74](https://github.com/gql-go/graphql/issues/74)) are on the
roadmap.

Three rules of the specification are not implemented yet, so documents that
break them pass validation:

| Rule | Example | Issue |
|------|---------|-------|
| Executable definitions | `type Foo { a: Int } { book { title } }` passes, and fails later in execution. | [#155](https://github.com/gql-go/graphql/issues/155) |
| Directives are unique per location | `title @include(if: true) @include(if: false)` | [#24](https://github.com/gql-go/graphql/issues/24) |
| Single root field in subscriptions | `subscription { a b }` | [#150](https://github.com/gql-go/graphql/issues/150) |

## Validating a document

`graphql.ValidateDocument` validates a parsed document:

```go
result := graphql.ValidateDocument(&schema, doc, nil)
if !result.IsValid {
	// result.Errors holds the errors, as gqlerrors.FormattedError values.
}
```

With `nil` rules, or an empty list, it uses `graphql.SpecifiedRules`; otherwise
it applies exactly the rules given, in a single walk of the document. Validate
documents yourself when you execute them with
[`graphql.Execute`]({{< relref "execution/do-and-execute#execute" >}}), which
does not validate, or to check documents ahead of time, for example when you
register the operations a client may send.

## Writing a rule

A rule is a `graphql.ValidationRuleFn`: a function that receives a
`*graphql.ValidationContext` and returns the visitor that walks the document. It
is called for every validation, so state kept in its closure belongs to one
document. This rule rejects introspection:

```go
func NoIntrospectionRule(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
	return &graphql.ValidationRuleInstance{
		VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {
					Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
						field := p.Node.(*ast.Field)
						if field.Name.Value == "__schema" || field.Name.Value == "__type" {
							ctx.ReportError(graphql.NewLocatedError(
								"Introspection is disabled.", []ast.Node{field}))
						}
						return visitor.ActionNoChange, nil
					},
				},
			},
		},
	}
}
```

- **`KindFuncMap`** maps a node kind, from the `language/kinds` package, to the
  functions called when the walk enters (`Kind` or `Enter`) and leaves (`Leave`)
  a node of that kind.
- **`ReportError`** records an error. Build it with `graphql.NewLocatedError`
  and the offending nodes, so the error points at them.
- **The context** also gives the schema (`Schema`), a fragment by name
  (`Fragment`), the variables an operation uses (`RecursiveVariableUsages`) and,
  while walking, the type information of the current node: `ParentType`,
  `FieldDef`, `Type`, `Argument`. See
  [`ValidationContext`](https://pkg.go.dev/github.com/gql-go/graphql#ValidationContext).

The library has this rule as `graphql.NoSchemaIntrospectionRule`, described in
[Limits and introspection](#limits-and-introspection); the example shows the
shape of a rule.

All rules walk the document together, so a rule cannot rely on another one
having passed. A rule that follows fragment spreads through `ctx.Fragment`, as a
limit on depth or cost does, has to guard against two kinds of documents that
reach it like any other:

- **Fragment cycles.** It stops at a fragment it is already inside;
  `NoFragmentCyclesRule` reports the cycle.
- **Fragments spread many times.** A document where each fragment spreads the
  next one twice has as many paths as 2 to the power of its fragments. The rule
  computes each fragment's measure once and reuses it, so its work grows with
  the size of the document, not with the number of paths.

`graphql.MaxDepthRule` and `graphql.MaxAliasesRule` do both.

## Adding rules

To keep the specified rules and add your own, copy the list before appending, so
that `graphql.SpecifiedRules` itself never changes:

```go
// rules are the specified rules plus a depth limit. The specified rules are
// copied so that appending never changes graphql.SpecifiedRules.
var rules = append(
	append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...),
	graphql.MaxDepthRule(3),
)
```

`graphql.Do` always uses the specified rules; passing your own is on the roadmap
([#17](https://github.com/gql-go/graphql/issues/17)). Until then, run the three
steps yourself:

```go
// do runs a request like graphql.Do, validating it with rules.
func do(schema graphql.Schema, request string) *graphql.Result {
	doc, err := parser.Parse(parser.ParseParams{
		Source: source.NewSource(&source.Source{Body: []byte(request), Name: "GraphQL request"}),
	})
	if err != nil {
		return &graphql.Result{Errors: gqlerrors.FormatErrors(err)}
	}
	if v := graphql.ValidateDocument(&schema, doc, rules); !v.IsValid {
		return &graphql.Result{Errors: v.Errors}
	}
	return graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
}
```

This keeps the same responses as `graphql.Do` for parse and validation errors.
It does not call the `Init`, parse and validation hooks of
[extensions]({{< relref "execution/extensions" >}}), so execution hooks do not
get the context that `Init` would have returned; `graphql.Execute` calls the
execution hooks as usual.

## Limits and introspection

Three rules (`v0.17.0`) keep a public endpoint from running documents that cost
too much or ask for the schema; add them to the specified rules as above:

| Rule | Rejects | Error |
|------|---------|-------|
| `graphql.MaxDepthRule(n)` | An operation whose fields nest more than `n` levels, fragments followed. `{ author { books { title } } }` is three levels deep; fragment spreads and inline fragments add no level of their own. | `Operation is nested more than 3 levels deep.`, at the first field past the limit, or at the fragment spread that leads to it. |
| `graphql.MaxAliasesRule(n)` | An operation with more than `n` aliases once its fragments are expanded: a fragment with five aliases spread ten times counts fifty. | `Operation has more than 2 aliases.`, at the operation. |
| `graphql.NoSchemaIntrospectionRule` | The fields of introspection types, such as `__schema` and `__type`; `__typename` stays allowed. | `GraphQL introspection has been disabled, but the requested query contained the field "__schema".`, for each such field. |

The depth and alias rules check every operation of the document, measure
each fragment once and stop counting past their limit, so their work grows
with the size of the document. Turning introspection off also stops tools such as GraphiQL from
reading the schema from the endpoint.

These limits are the application's choice. Whatever the rules, the parser
stops at 1000 levels of nesting and planning rejects operations deeper than
1000 levels, which keeps deep documents from exhausting the stack; see
[Parser limits]({{< relref "execution/do-and-execute#parser-limits" >}}).
Query cost analysis ([#21](https://github.com/gql-go/graphql/issues/21)) is on
the roadmap.

## Cost

`graphql.Do` parses and validates every request, even when clients send the
same document again and again. Validating once, when a document is first seen
or registered, and executing the parsed document after that saves the work; a
document cache in `graphql.Do` is on the roadmap
([#33](https://github.com/gql-go/graphql/issues/33)).

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/source"
)

// rules are the specified rules plus limits on depth and aliases and a ban on
// introspection. The specified rules are copied so that appending never
// changes graphql.SpecifiedRules.
var rules = append(
	append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...),
	graphql.MaxDepthRule(3),
	graphql.MaxAliasesRule(2),
	graphql.NoSchemaIntrospectionRule,
)

// do runs a request like graphql.Do, validating it with rules.
func do(schema graphql.Schema, request string) *graphql.Result {
	doc, err := parser.Parse(parser.ParseParams{
		Source: source.NewSource(&source.Source{Body: []byte(request), Name: "GraphQL request"}),
	})
	if err != nil {
		return &graphql.Result{Errors: gqlerrors.FormatErrors(err)}
	}
	if v := graphql.ValidateDocument(&schema, doc, rules); !v.IsValid {
		return &graphql.Result{Errors: v.Errors}
	}
	return graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
}

type Author struct {
	Name  string  `json:"name"`
	Books []*Book `json:"books"`
}

type Book struct {
	Title  string  `json:"title"`
	Author *Author `json:"author"`
}

func main() {
	leGuin := &Author{Name: "Ursula K. Le Guin"}
	leGuin.Books = []*Book{{Title: "A Wizard of Earthsea", Author: leGuin}}

	authorType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Author",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title":  &graphql.Field{Type: graphql.String},
			"author": &graphql.Field{Type: authorType},
		},
	})
	authorType.AddFieldConfig("books", &graphql.Field{Type: graphql.NewList(bookType)})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"author": &graphql.Field{
					Type: authorType,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return leGuin, nil
					},
				},
			},
		}),
	})
	if err != nil {
		log.Fatal(err)
	}

	for _, request := range []string{
		`{ author { name books { title } } }`,
		`{ author { books { author { books { title } } } } }`,
		`{ ...Deep } fragment Deep on Query { author { ...Books } }
		 fragment Books on Author { books { author { books { title } } } }`,
		`{ a: author { name } b: author { name } c: author { name } }`,
		`{ __schema { queryType { name } } }`,
		`{ author { nme } }`,
	} {
		out, _ := json.Marshal(do(schema, request))
		fmt.Println(string(out))
	}
}
```

{{% /details %}}

The program runs six requests through `do`, with a depth limit of three and an
alias limit of two: one within the limits, one four levels deep, one four
levels deep through fragments, one with three aliases, one that asks for the
schema, and one with a misspelled field, which the specified rules reject:

```text
{"data":{"author":{"books":[{"title":"A Wizard of Earthsea"}],"name":"Ursula K. Le Guin"}}}
{"data":null,"errors":[{"message":"Operation is nested more than 3 levels deep.","locations":[{"line":1,"column":29}]}]}
{"data":null,"errors":[{"message":"Operation is nested more than 3 levels deep.","locations":[{"line":1,"column":3}]}]}
{"data":null,"errors":[{"message":"Operation has more than 2 aliases.","locations":[{"line":1,"column":1}]}]}
{"data":null,"errors":[{"message":"GraphQL introspection has been disabled, but the requested query contained the field \"__schema\".","locations":[{"line":1,"column":3}]},{"message":"GraphQL introspection has been disabled, but the requested query contained the field \"queryType\".","locations":[{"line":1,"column":14}]}]}
{"data":null,"errors":[{"message":"Cannot query field \"nme\" on type \"Author\". Did you mean \"name\"?","locations":[{"line":1,"column":12}]}]}
```
