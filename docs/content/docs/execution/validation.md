---
title: Validation
description: "Validate GraphQL documents against a schema in Go with the rules of the specification, and write validation rules of your own."
url: /docs/validation/
weight: 2
---

Validation checks a document against the schema before it runs: that the fields
exist, that arguments have the right types, that fragments are used, and so on.
`graphql.Do` validates every request with the rules of the specification. This
page shows what those rules cover, how to validate a document yourself, and how
to write and add rules of your own; the [complete program](#complete-program)
adds limits on depth and aliases, turns introspection off and hides suggestions.

## The specified rules

`graphql.SpecifiedRules` holds the 28 rules that `graphql.Do` applies. A
document that breaks one of them is not executed: the response has `data: null`
and an error for every problem found, with its location and, for misspelled
names, a suggestion:

```json
{"message":"Cannot query field \"nme\" on type \"Author\". Did you mean \"name\"?","locations":[{"line":1,"column":12}]}
```

Validation reports the first 100 problems it finds (`v0.17.0`), as
`graphql-js` does, and then stops with one more error saying so; see
[Validation limits](#validation-limits) to change the cap. Suggestions name
fields and types of the schema;
[Hiding the schema](#hiding-the-schema) tells how to turn them off.

`ExecutableDefinitionsRule` (`v0.19.0`) limits executable documents to
operations and fragments. It reports type system definitions and extensions
before execution.

`UniqueDirectivesPerLocationRule` (`v0.18.0`) rejects a directive used twice
at one location, such as `title @include(if: true) @include(if: false)`, with
`The directive "@include" can only be used once at this location.`

`SingleFieldSubscriptionsRule` (`v0.19.0`) rejects a subscription that selects
more than one root field, such as `subscription S { a b }`, with
`Subscription "S" must select only one top level field.`, one that selects
none, or a root field of introspection such as `__typename`, and `@skip` or
`@include` on its root selections, as the September 2025 edition of the
specification requires.

`MaxIntrospectionDepthRule` (applied since `v0.19.2` and
`v0.9.6`, exported in `v0.20.0`) rejects a query of `__schema` or
`__type` that nests three lists among `fields`, `interfaces`, `possibleTypes`
and `inputFields`, with `Maximum introspection depth exceeded`. It is not in the
specification: `graphql-js` applies it by default too, since each such list
multiplies the size of the answer. The queries of tools such as GraphiQL nest
one.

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
[`graphql.Execute`]({{< relref "do-and-execute#execute" >}}), which
does not validate, or to check documents ahead of time, for example when you
register the operations a client may send.

## Validating SDL

`graphql.ValidateSDL` (`v0.19.0`) takes a document from `parser.ParseSDL`. Pass
a nil schema for a standalone document, or a schema to validate additions
to it. With a nil or empty rule list it uses `graphql.SpecifiedSDLRules`.
For example, `UniqueDirectiveNamesRule` reports both repeated directive
definitions and definitions that conflict with directives of the schema.

`graphql.BuildSchema` uses these rules before it constructs a schema.
See [Build a schema from SDL]({{< relref "../schema/dynamic-schemas#build-a-schema-from-sdl" >}}).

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

Each visit function of a rule gets the ancestors of its node in
`p.Ancestors`, as a copy shared with the other rules that get one at that
node, which costs as much as the node is deep and adds up over a deeply
nested document. A rule that reads the ancestors
only during the call, and keeps none of them, sets `ShareAncestors: true` in
its `VisitorOptions` and gets a view of the walk's stack instead, for free,
as the library's rules do; validation honours it since `v0.16.3`.

Validation asks each rule, at every node, for its function for that kind of
node, so that a rule may add or replace its visit functions during the visit.
A rule that never does sets `FixedVisitFuncs: true` in its `VisitorOptions`
(`v0.18.0`), and its functions are found once for each kind instead, as those
of the library's rules are. Validation honours it only for a rule that also
sets `ShareAncestors: true` and no [`Name`](#names-of-the-rules).

### Names of the rules

`Rule()` (`v0.21.0`) returns the name of the rule that reported a validation
error, so that a metric or a presenter can tell them apart without matching the
message:

```go
result := graphql.ValidateDocument(&schema, doc, rules)
for _, err := range result.Errors {
	fmt.Println(err.Rule(), err.Message) // FieldsOnCorrectTypeRule Cannot query field ...
}
```

A rule of the library has the name of its function. Your own declares it in
`Name`, and the errors of a rule without one have an empty name:

```go
return &graphql.ValidationRuleInstance{Name: "NoIntrospectionRule", VisitorOpts: opts}
```

### Follow fragments and variable uses

A rule that checks an operation needs to account for selections in named
fragments. Given a schema whose query root is `Query` with a `books` field,
consider a variable used only in a fragment.

```graphql
query Catalogue($show: Boolean!) {
  ...Titles
}
fragment Titles on Query {
  books @include(if: $show) { title }
}
```

Use the `ctx` supplied to the rule. In an operation callback, pass the
`*ast.OperationDefinition` to a helper like this one.

```go
func describeUses(ctx *graphql.ValidationContext, op *ast.OperationDefinition) {
	fmt.Println(len(ctx.VariableUsages(op)))
	for _, fragment := range ctx.RecursivelyReferencedFragments(op) {
		fmt.Println(fragment.Name.Value)
	}
	for _, use := range ctx.RecursiveVariableUsages(op) {
		fmt.Println(use.Node.Name.Value, use.Type)
	}
}
```

In a document of several operations, `RecursivelyReferencedFragments` and
`RecursiveVariableUsages` count toward the
[limit on visits to fragments](#validation-limits), the first with the names of
the fragments instead of those of variables. Past it they report the
error themselves, which makes the document invalid, and return an incomplete
list.

This prints `0`, `Titles` and `show Boolean!` on separate lines.
`VariableUsages` counts uses within the given definition, excluding the
variable declaration. `RecursiveVariableUsages` includes uses in reachable
fragments. Each use records the expected input type at that position,
which can be `nil` while validating an invalid document.

`ctx.FragmentSpreads(op.SelectionSet)` finds spread nodes even under fields
and inline fragments. It stops at a named spread. Resolve its name with
`ctx.Fragment(name)`, which returns `nil` for a missing definition, or use
`RecursivelyReferencedFragments` to follow the whole chain once per
fragment name. Treat the returned slices as read-only.

For a standalone analysis of a parsed document, create a fresh context for
that document and reuse the same helper.

```go
info := graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: &schema})
ctx := graphql.NewValidationContext(&schema, doc, info)
for _, def := range doc.Definitions {
	if op, ok := def.(*ast.OperationDefinition); ok {
		describeUses(ctx, op)
	}
}
```

Creating the context does not run validation or advance the type information
through the document. Use `ValidateDocument` to run rules and read the
current field or parent type in their callbacks. `VisitUsingRules` is an
internal helper exposed for testing.

## Adding rules

`graphql.Do` and `graphql.Subscribe` take rules of your own in
`Params.ValidationRules` (`v0.17.0`). They validate the document together with
the specified rules, and a document any of them rejects is not executed:

```go
// rules are added to the specified rules.
var rules = []graphql.ValidationRuleFn{graphql.MaxDepthRule(3)}

result := graphql.Do(graphql.Params{
	Schema:          schema,
	RequestString:   request,
	ValidationRules: rules,
})
```

All the rules walk the document together, so their errors come roughly in
the order of the document. No element of the slice may be nil.

Define the slice once, as above. With
[`Params.PlanCache`]({{< relref "query-plans#plan-cache" >}}), an entry is
reused only by calls that pass the same slice, since functions cannot be
compared, and the request is cached as it is, without
[normalization]({{< relref "query-plans#normalization" >}}), so that rules
that read literals see them. A slice built for each request is validated
every time. Change neither the slice nor its backing array after using it,
appending to a shared prefix included: calls could then reuse what other
rules accepted or rejected. A query keeps one entry, so calls with different
rules replace each other's; use a cache for each set of rules. A hit does not
run the rules again, so a rule used with a cache must decide from the document
and the schema alone, not from state that changes between requests, such as
the caller's role; check that in a resolver or a
[field middleware]({{< relref "../resolvers/field-middleware" >}}) instead.

That is for `graphql.Do`. `graphql.Subscribe` runs your rules for each
subscription, [with a cache]({{< relref "query-plans#in-graphqlsubscribe" >}})
too (`v0.21.0`), and does not keep what they decide.

`graphql.ValidateDocument` takes the whole list instead, for a document you
run with `graphql.Execute`. To keep the specified rules there, copy them
before appending, so that `graphql.SpecifiedRules` itself never changes:

```go
all := append(append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...), rules...)
result := graphql.ValidateDocument(&schema, doc, all)
```

## Limits and introspection

Three rules (`v0.17.0`) keep a public endpoint from running documents that cost
too much or ask for the schema; add them to the specified rules as above:

| Rule | Rejects | Error |
|------|---------|-------|
| `graphql.MaxDepthRule(n)` | An operation whose fields nest more than `n` levels, fragments followed. `{ author { books { title } } }` is three levels deep; fragment spreads and inline fragments add no level of their own. | `Operation is nested more than 3 levels deep.`, at the first field past the limit, or at the fragment spread that leads to it. |
| `graphql.MaxAliasesRule(n)` | An operation with more than `n` aliases once its fragments are expanded: a fragment with five aliases spread ten times counts fifty. | `Operation has more than 2 aliases.`, at the operation. |
| `graphql.NoSchemaIntrospectionRule` | The fields of introspection types, such as `__schema` and `__type`; `__typename` stays allowed. | `GraphQL introspection has been disabled, but the requested query contained the field "__schema".`, for each such field. |

The errors of the depth and alias rules match `gqlerrors.ErrLimit` with
`errors.Is` (`v0.21.0`), and `graphql.ErrMaxOperationDepth` and
`graphql.ErrMaxAliases`.

The depth and alias rules check every operation of the document, measure
each fragment once and stop counting past their limit, so their work grows
with the size of the document. Turning introspection off also stops tools such as GraphiQL from
reading the schema from the endpoint.

These limits are the application's choice. Whatever the rules, the parser
stops at 1000 levels of nesting and planning rejects operations deeper than
1000 levels, which keeps deep documents from exhausting the stack; see
[Parser limits]({{< relref "do-and-execute#parser-limits" >}}).
Query cost analysis ([#21](https://github.com/gql-go/graphql/issues/21)) is on
the roadmap.

### Deprecated elements

A field, argument, input field or enum value with a `DeprecationReason` keeps
working. `graphql.NoDeprecatedRule` (`v0.21.0`) rejects the documents that use
one, as to check the operations of a client before the element is removed:

```go
result := graphql.Do(graphql.Params{
	Schema:          schema,
	RequestString:   document,
	ValidationRules: []graphql.ValidationRuleFn{graphql.NoDeprecatedRule},
})
```

It reports each use, with the reason:

```text
The field Book.isbn10 is deprecated. Use isbn.
Field "Query.books" argument "genre" is deprecated. Use genres.
The input field BookFilter.year is deprecated. Use published.
The enum value "Format.AUDIOBOOK" is deprecated. Audiobooks are no longer sold.
```

The rule reads the document alone. It reports a literal in the default value of a
variable, but not the values that a request sends in its variables: an operation
that takes a whole `BookFilter` as a variable can set `year` without an error. Nor
does it report a default value declared in the schema. A field is deprecated on
the type it is selected on, so one deprecated only in an interface is reported
when it is selected on the interface, and not on an object that implements it.

The errors carry the name of the rule, `NoDeprecatedRule`, which `Rule` of
[`gqlerrors.FormattedError`](https://pkg.go.dev/github.com/gql-go/graphql/gqlerrors#FormattedError.Rule)
returns, so that an application can tell them from those of an invalid document.

### Hiding the schema

Turning introspection off is not enough to hide a schema: an error for a
misspelled name suggests the names close to it, so that guesses find the others.
`ValidationOptions.HideSuggestions` (`v0.21.0`) leaves the suggestions out of the
errors for unknown fields, arguments and types:

```go
result := graphql.Do(graphql.Params{
	Schema:            schema,
	RequestString:     document,
	ValidationRules:   []graphql.ValidationRuleFn{graphql.NoSchemaIntrospectionRule},
	ValidationOptions: graphql.ValidationOptions{HideSuggestions: true},
})
```

```json
{"message":"Cannot query field \"nme\" on type \"Author\".","locations":[{"line":1,"column":12}]}
```

Set it wherever requests are validated: in the `Params` of `Do` and of
`Subscribe`, in `graphql.PlanCacheOptions` for `PlanCache.Get`, and in
`graphql.ValidateDocumentWithOptions`. An error still tells whether a name
exists, and names the type it was looked up on, so this makes a schema harder to
discover and does not protect its data: check permissions in the resolvers.

## Validation limits

Validation itself has limits (`v0.16.2` and `v0.9.3`), on by default, so that a document
written to be costly to validate cannot keep a server busy. The rule that
requires fields of the same response name to be mergeable,
`OverlappingFieldsCanBeMergedRule`, merges the selections of fields that share
a response name instead of comparing every pair of them. Its work grows when
the same selection is merged in many places, such as a fragment of many fields
spread under many aliases, so it stops after examining
`graphql.DefaultMaxMergedFields` fields and fragment spreads, counting each
selection once for the shapes of its fields, once for their names and
arguments, and again each time it is merged with others. The document is
rejected with one error, at the operation or fragment it was checking:

```text
Validating the document examines more than 1000000 fields; it is too costly to validate.
```

When the fields cannot be merged, the rule compares pairs of them to report
each conflict, and stops after 100,000 steps in the document: each pair of
fields compared, each fragment reached against a set of fields or another
fragment, and each response name walked when comparing two sets of fields
counts as one. An
operation or fragment left without an error then reports one conflict, or,
when none was found, the document is rejected with
`Document has too many fields of the same response name to compare; it is too
costly to validate.` This bound is fixed.

The rules on variables check each operation of a document against the variables
of every fragment it reaches, so their work grows when many operations reach
the same fragments. Fragments that lead to no variable are visited once for
the document. The others are counted for each operation, with the fragments they
spread, the variables they use and one more for each 100 characters of the names
of these variables, and the document is rejected past
`graphql.DefaultMaxFragmentVisits`, 1,000,000 (`v0.20.1` and `v0.9.7`). A
document of one operation is not limited:

```text
Validating the operations of the document visits its fragments more than 1000000 times; it is too costly to validate.
```

Validation also stops after `graphql.DefaultMaxErrors`, 100, errors
(`v0.17.0`), as `graphql-js` does, so that a small document cannot produce a
response of megabytes; the last error then reads `Too many validation errors,
error limit reached. Validation aborted.`

Real documents stay far below these limits. `ValidationOptions` (`v0.17.0`)
sets the merged fields with `MaxMergedFields`, the visits to fragments with
`MaxFragmentVisits` (`v0.21.0`; the limit is fixed before it) and the errors
with `MaxErrors`, in `graphql.Params` for `Do` and `Subscribe`, in
`graphql.PlanCacheOptions` for `PlanCache.Get`, and in
`graphql.ValidateDocumentWithOptions`; zero keeps the default, a negative
value removes the limit, and `graphql.NoValidationLimits()` removes them all, for
documents from trusted sources only. `errors.Is` tells these errors apart
(`v0.18.0`): the merged fields error matches `graphql.ErrMaxMergedFields`,
the one of the fragments `graphql.ErrMaxFragmentVisits` (`v0.21.0`),
the last error past `MaxErrors` matches `graphql.ErrMaxErrors`, the errors
before it keep their own identity, and all these sentinels match
`gqlerrors.ErrLimit`, as the [parser limits]({{< relref "do-and-execute#parser-limits" >}}) do:

```go
result := graphql.Do(graphql.Params{
	Schema:            schema,
	RequestString:     document,
	ValidationOptions: graphql.ValidationOptions{MaxMergedFields: 500000},
})
```

With `Params.PlanCache`, an entry is reused only by requests with the same
`ValidationOptions` as the request that validated it. `HideSuggestions` counts
only for an entry with validation errors.

## Cost

Without a cache, `graphql.Do` parses and validates every request, even when
clients send the same document again and again. With
[`Params.PlanCache`]({{< relref "query-plans#in-graphqldo" >}}) (`v0.17.0`),
a repeated document is validated and planned once, and later requests reuse
the result.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
)

// rules are added to the specified rules: limits on depth and aliases and a
// ban on introspection.
var rules = []graphql.ValidationRuleFn{
	graphql.MaxDepthRule(3),
	graphql.MaxAliasesRule(2),
	graphql.NoSchemaIntrospectionRule,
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
		result := graphql.Do(graphql.Params{
			Schema:            schema,
			RequestString:     request,
			ValidationRules:   rules,
			ValidationOptions: graphql.ValidationOptions{HideSuggestions: true},
		})
		out, _ := json.Marshal(result)
		fmt.Println(string(out))
	}
}
```

{{% /details %}}

The program runs six requests through `graphql.Do`, with a depth limit of three and an
alias limit of two: one within the limits, one four levels deep, one four
levels deep through fragments, one with three aliases, one that asks for the
schema, and one with a misspelled field, which the specified rules reject without
a suggestion:

```text
{"data":{"author":{"books":[{"title":"A Wizard of Earthsea"}],"name":"Ursula K. Le Guin"}}}
{"data":null,"errors":[{"message":"Operation is nested more than 3 levels deep.","locations":[{"line":1,"column":29}]}]}
{"data":null,"errors":[{"message":"Operation is nested more than 3 levels deep.","locations":[{"line":1,"column":3}]}]}
{"data":null,"errors":[{"message":"Operation has more than 2 aliases.","locations":[{"line":1,"column":1}]}]}
{"data":null,"errors":[{"message":"GraphQL introspection has been disabled, but the requested query contained the field \"__schema\".","locations":[{"line":1,"column":3}]},{"message":"GraphQL introspection has been disabled, but the requested query contained the field \"queryType\".","locations":[{"line":1,"column":14}]}]}
{"data":null,"errors":[{"message":"Cannot query field \"nme\" on type \"Author\".","locations":[{"line":1,"column":12}]}]}
```
