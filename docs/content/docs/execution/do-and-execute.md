---
title: Do and Execute
description: "Run GraphQL requests in Go with graphql.Do, or parse and validate a document once and run it many times with graphql.Execute."
weight: 1
---

`graphql.Do` takes a request as text and returns a `*graphql.Result`.
`graphql.Execute` takes a document that is already parsed, which lets you parse
and validate it once and run it many times. This page covers both; the
[complete program](#complete-program) is at the end.

## Do

```go
result := graphql.Do(graphql.Params{
	Schema:         schema,
	RequestString:  document,
	OperationName:  "BookTitle",
	VariableValues: map[string]interface{}{"id": "1"},
})
```

| Field            | Content |
|------------------|---------|
| `Schema`         | The schema to run against. |
| `RequestString`  | The GraphQL document, as sent by the client. |
| `OperationName`  | Which operation to run, when the document has more than one. |
| `VariableValues` | The values of the operation's variables, usually decoded from JSON. |
| `RequestExtensions` | The `extensions` of the request (`v0.21.0`); see [Request extensions](#request-extensions). |
| `Root` | An optional root value of any Go type; takes precedence over `RootObject` when non-nil (`v0.19.0`). |
| `RootObject`     | The `Source` of the root fields; see [Root value](#root-value). |
| `Context`        | The request's context; see [Context]({{< relref "../resolvers/context" >}}). |
| `ValidationRules` | Rules validated with the specified ones (`v0.17.0`); see [Adding rules]({{< relref "validation#adding-rules" >}}). |
| `ParseOptions`   | Options for parsing `RequestString`; see [Parser limits](#parser-limits). |
| `ValidationOptions` | Limits of validating `RequestString` (`v0.17.0`), see [Validation limits]({{< relref "validation#validation-limits" >}}), and whether its errors suggest names of the schema, see [Hiding the schema]({{< relref "validation#hiding-the-schema" >}}). |

`Do` parses the document, validates it with the
[specified rules](https://pkg.go.dev/github.com/gql-go/graphql#SpecifiedRules),
and executes the operation. A failure in parsing, in validation or in the
variables stops the request before any resolver runs: `data` is `null` and
`errors` explains why. A failure inside a resolver makes its field `null`, and
the rest of `data` is returned with it; when the field is non-null, the `null`
moves up to the nearest nullable parent, which is `data` itself for a root
field.

## Parser limits

`Do` parses documents of any size, nested up to 1000 levels. `ParseOptions`
(`v0.17.0`) sets both limits before validation or execution start:

```go
result := graphql.Do(graphql.Params{
	Schema:        schema,
	RequestString: document,
	ParseOptions: parser.ParseOptions{
		MaxTokens: 10000,
		MaxDepth:  64,
	},
})
```

`MaxTokens` counts the document's tokens, such as names, punctuation and
values, but not comments. `MaxDepth` counts the nesting of selection sets,
list and object values, and list types, together. `{ books { title } }`
has a depth of 2 and 6 tokens. A document over either limit stops at the token
that crosses it, with a syntax error and no `data`:

```text
Syntax Error GraphQL request (1:16) Document contains more than 64 levels of nesting. Parsing aborted.
```

A `MaxTokens` of zero has no limit. A `MaxDepth` of zero allows
[`parser.DefaultMaxDepth`](https://pkg.go.dev/github.com/gql-go/graphql/language/parser#DefaultMaxDepth),
1000 levels, and a negative one removes the limit. Parsing comes before
validation, so these limits stop an oversized document before any rule walks
it, and the depth limit also bounds the parser's recursion. `Subscribe` takes
the same field, and
[`PlanCacheOptions`]({{< relref "query-plans#plan-cache" >}}) has its own.

Each limit error matches a sentinel with `errors.Is` (`v0.18.0`), so that a
server can tell a document that is too large or too costly from one that is
malformed or invalid without comparing messages: `parser.ErrMaxTokens`,
`parser.ErrMaxDepth`, and, for the [validation limits]({{< relref "validation#validation-limits" >}}),
`graphql.ErrMaxMergedFields`, `graphql.ErrMaxFragmentVisits` (`v0.21.0`) and
`graphql.ErrMaxErrors`; the
[depth and alias rules]({{< relref "validation#limits-and-introspection" >}})
have `graphql.ErrMaxOperationDepth` and `graphql.ErrMaxAliases` (`v0.21.0`). All
of them match `gqlerrors.ErrLimit`. They match the error `parser.Parse` returns and each
`FormattedError` in `Result.Errors` or `PlanResult.Errors`, a cached result
included:

```go
result := graphql.Do(params)
for _, err := range result.Errors {
	if len(err.Path) == 0 && errors.Is(err, gqlerrors.ErrLimit) {
		// The document went past a limit: answer it without logging it.
	}
}
```

The errors keep their message, location and cause, so an
[error presenter]({{< relref "errors#presenting-errors" >}}) classifies them as
it did before; the parser limits, `MaxMergedFields` and `MaxFragmentVisits`
are errors of the client's document, without an original error. A field error also matches when its resolver
returned such an error, for example from its own call to `parser.Parse`. The
check on `Path` above leaves it out only when the resolver wraps the error,
as in `fmt.Errorf("parsing the filter: %w", err)`: a `*gqlerrors.Error`
returned as it is reaches `Result.Errors` unchanged, without the field's
`Path`, so wrap the errors of `parser.Parse` in a resolver.
`errors.Is` matches only errors that wrap `gqlerrors.ErrLimit`, such as these
sentinels, through the `gqlerrors` types; any
other error a `FormattedError` was built from is reached with `Cause` or
`Result.ErrorsJoined`, as before.

Fragments can nest an operation deeper than its text: a fragment adds the
levels of its selections where it is spread. An operation nested deeper than
1000 levels once its fragments are expanded, counting each level of fields
and each fragment spread or inline fragment nested within a level, fails
before execution, in validation or planning, with `Operation is nested deeper
than 1000 levels, counting fragment spreads.` and no `data`, whatever
`ParseOptions` says. Below a field
of an interface or union type, which is planned for each type the request
meets, the error is a field error of that field. A lower limit on the depth
of the selections a query reaches is a validation rule; see
[Adding rules]({{< relref "validation#adding-rules" >}}).

Fragments can also make an operation select far more than its text. The same
selections are planned once, however many places have them, such as aliases that
select only `...BookFields`. Where a fragment is spread next to other selections,
or with a directive, it is planned again, and planning stops once this adds more
than 100,000 fields and fragments (`v0.20.2` and `v0.9.8`) to those that the
document has. The
operation fails as one nested too deep does, with `Repeated fragments add more
than 100000 fields and fragments to the operation; it is too costly to plan.`
This limit is
fixed. A response can still be as large as the operation selects where resolvers
return data for all of it; limit the depth with
[`MaxDepthRule`]({{< relref "validation#limits-and-introspection" >}}).

## Operations

A document can hold several named operations. `OperationName` selects one; it
can be left out only when there is a single operation:

```text
Must provide operation name if query contains multiple operations.
Unknown operation named "C".
```

## Variables

`VariableValues` holds the variables as Go values, usually the `variables` object
of an HTTP request decoded with `encoding/json`. They are coerced to the types
the operation declares before execution, and a missing required variable stops
the request:

```text
Variable "$n" of required type "String!" was not provided.
```

Coercion is more lenient than the specification by default: for example, the
number `3` given for a `String!` variable reaches the resolver as `"3"`. With
[`CoercionSpec`]({{< relref "../schema/objects-and-fields#null-and-omitted-arguments" >}}),
such a value is rejected (`v0.21.0`).

## Request extensions

Besides the document, the operation name and the variables, a request may carry
`extensions`, a map for what the protocol does not define, such as the hash of a
persisted document or a flag that asks for a trace. Pass it as
`RequestExtensions` (`v0.21.0`), in `Params` or in `ExecuteParams`:

```go
result := graphql.Do(graphql.Params{
	Schema:            schema,
	RequestString:     request.Query,
	OperationName:     request.OperationName,
	VariableValues:    request.Variables,
	RequestExtensions: request.Extensions,
})
```

The library does not interpret it. Resolvers and field middleware read it from
`p.Info.RequestExtensions`, and an extension of the schema in `Init` or
`ResolveFieldDidStart`. The whole request shares the map, so do not change it. It
comes from the client: check it like any other input.

{{< callout type="warning" >}}
It does not enter the key of a [response cache]({{< relref "response-cache" >}}).
When it changes what a resolver returns, separate the responses with
[a scope]({{< relref "response-cache#requests-with-extensions" >}}), or a request
may receive the response of another.
{{< /callout >}}

For the other direction, see
[Adding to the response from a resolver]({{< relref "extensions#adding-to-the-response-from-a-resolver" >}}).

## Root value

The `Source` of the root fields is `Root` when non-nil, otherwise `RootObject`,
in `Do` and in `Subscribe`, with or without a plan cache. `Root` accepts any Go
value, including a struct or pointer (`v0.19.0`). A typed nil pointer is a
supplied root value; an unset or nil `Root` uses `RootObject`. Use the root for
values that every root resolver may need:

```go
graphql.Do(graphql.Params{
	Schema:        schema,
	RequestString: `{ library }`,
	RootObject:    map[string]interface{}{"library": "Roke"},
})
```

Without `Root` or `RootObject`, root resolvers receive a nil `map[string]interface{}`
from `Do`: reading from it works, but assigning a key panics. Pass an
initialized map when resolvers write to it. (`Execute` without `Root` passes an
empty map.)
For values that depend on the request, such as the signed-in user, the
[context]({{< relref "../resolvers/context" >}}) is usually a better place.

## The result

| Field        | Content |
|--------------|---------|
| `Data`       | The response data, a `map[string]interface{}`, or `nil`. |
| `Errors`     | The errors, as `gqlerrors.FormattedError` values with message, locations and path. Omitted from the JSON when empty. |
| `Extensions` | Values added by [extensions](https://pkg.go.dev/github.com/gql-go/graphql#Extension) and [by resolvers]({{< relref "extensions#adding-to-the-response-from-a-resolver" >}}). Omitted from the JSON when empty. |

`result.HasErrors()` tells whether there are errors, and `result.ErrorsJoined()`
(`v0.12.0`) combines them into one Go `error` that works with `errors.Is` and
`errors.As`, down to the errors your resolvers returned. The result encodes to
the JSON shape of the specification with `encoding/json`, so an HTTP handler can
write it as it is.

## Execute

`graphql.Execute` runs a parsed document. It is the way to parse and validate a
document once, for example a document that clients send again and again, and to
run it with different variables:

```go
// prepare parses and validates a document once, so that it can be executed
// many times.
func prepare(schema graphql.Schema, query string) (*ast.Document, error) {
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		return nil, err
	}
	if result := graphql.ValidateDocument(&schema, doc, nil); !result.IsValid {
		return nil, fmt.Errorf("invalid document: %v", result.Errors)
	}
	return doc, nil
}
```

```go
doc, err := prepare(schema, `query ($id: ID!) { book(id: $id) { id title } }`)
if err != nil {
	log.Fatal(err)
}
result := graphql.Execute(graphql.ExecuteParams{
	Schema: schema,
	AST:    doc,
	Args:   map[string]interface{}{"id": "2"},
})
```

`ExecuteParams` names some fields differently from `Params`: `Args` holds the
variables and `Root` the root value.

**`Execute` does not validate.** Validate the document before executing it, as
`prepare` does. An invalid document is executed as far as possible, with
results that depend on the error: a field that does not exist is left out of
`data` without an error, as is a fragment on a type the schema does not have
(`v0.14.0`), and a required argument that is missing reaches the
resolver as `nil`, so `p.Args["id"].(string)` panics and the field fails with
`interface conversion: interface {} is nil, not string`.

`ValidateDocument(&schema, doc, nil)` uses the specified rules. A non-empty list
replaces them rather than adding to them: to add a check, pass
`append(graphql.SpecifiedRules, myRule)`.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

type Book struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

var books = map[string]*Book{
	"1": {ID: "1", Title: "A Wizard of Earthsea"},
	"2": {ID: "2", Title: "The Tombs of Atuan"},
}

func newSchema() (graphql.Schema, error) {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id":    &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
			"title": &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"book": &graphql.Field{
				Type: bookType,
				Args: graphql.FieldConfigArgument{
					"id": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return books[p.Args["id"].(string)], nil
				},
			},
			"library": &graphql.Field{
				Type: graphql.String,
				// The root Source is the RootObject given to Do or Execute.
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Source.(map[string]interface{})["library"], nil
				},
			},
		},
	})
	return graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
}

// prepare parses and validates a document once, so that it can be executed
// many times.
func prepare(schema graphql.Schema, query string) (*ast.Document, error) {
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		return nil, err
	}
	if result := graphql.ValidateDocument(&schema, doc, nil); !result.IsValid {
		return nil, fmt.Errorf("invalid document: %v", result.Errors)
	}
	return doc, nil
}

func printResult(result *graphql.Result) {
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
}

func main() {
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}

	// Do: parse, validate and execute in one call.
	document := `
query BookTitle($id: ID!) { book(id: $id) { title } }
query Library { library }`
	printResult(graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  document,
		OperationName:  "BookTitle",
		VariableValues: map[string]interface{}{"id": "1"},
	}))
	printResult(graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: document,
		OperationName: "Library",
		RootObject:    map[string]interface{}{"library": "Roke"},
	}))

	// Execute: a document parsed and validated once, run with new variables.
	doc, err := prepare(schema, `query ($id: ID!) { book(id: $id) { id title } }`)
	if err != nil {
		log.Fatal(err)
	}
	for _, id := range []string{"1", "2", "3"} {
		printResult(graphql.Execute(graphql.ExecuteParams{
			Schema: schema,
			AST:    doc,
			Args:   map[string]interface{}{"id": id},
		}))
	}

	// An invalid document is rejected by prepare, before any execution.
	if _, err := prepare(schema, `{ book(id: "1") { isbn } }`); err != nil {
		fmt.Println(err)
	}
}
```

{{% /details %}}

Running it prints the two operations run with `Do`, the prepared document run
three times with `Execute` (there is no book `3`), and the error for an invalid
document:

```text
{"data":{"book":{"title":"A Wizard of Earthsea"}}}
{"data":{"library":"Roke"}}
{"data":{"book":{"id":"1","title":"A Wizard of Earthsea"}}}
{"data":{"book":{"id":"2","title":"The Tombs of Atuan"}}}
{"data":{"book":null}}
invalid document: [Cannot query field "isbn" on type "Book".]
```
