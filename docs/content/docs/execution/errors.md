---
title: Errors
description: "How GraphQL errors reach the response in Go: request and field errors, error codes in extensions, the original error and an error presenter that masks internal details."
weight: 3
---

A response can carry errors next to its data. This page shows which errors
reach the response and how, how to give clients a machine-readable error code,
how to reach the error a resolver returned, and how to keep internal details
out of responses; the [complete program](#complete-program) is at the end.

## Request errors and field errors

| Error | When | `data` | `path` |
|-------|------|--------|--------|
| Syntax | The document does not parse. | `null` | none |
| Validation | The document does not fit the schema. | `null` | none |
| Variables | A variable is missing or invalid. | `null` | none |
| Field | A resolver returned an error or panicked, or a value could not be completed. | the rest of the data | the field's path |

A request error stops the request before any resolver runs. A field error makes
its field `null` and leaves the other fields alone; when the field is non-null,
the `null` moves up to the nearest nullable parent, as described in
[Lists and non-null]({{< relref "../schema/objects-and-fields#lists-and-non-null" >}}).
When that happens, the errors raised before the failure are kept, and the
fields of the same parent that come after the failing one are not resolved, as
the specification allows. With
[concurrent resolvers]({{< relref "../resolvers/concurrent-resolvers" >}}), they
may have started already; those whose results were not collected yet are not
waited for, so their errors are not reported.

## Kinds of error

`Kind()` (`v0.21.0`) tells where an error of a result comes from, without
matching its message:

| `gqlerrors` constant | The error |
|----------------------|-----------|
| `KindSyntax`     | The document does not parse. |
| `KindValidation` | A validation rule reported it. |
| `KindOperation`  | The operation cannot be selected: none, an unknown or ambiguous name, or a root type that the schema does not have. |
| `KindVariables`  | The values of the variables do not fit their types. |
| `KindResolver`   | A resolver, a batch resolver, a `Subscribe` function or the fetch function of a loader returned it. |
| `KindPanic`      | The application's code panicked: a resolver, or a function of a scalar. |
| `KindExecution`  | The library raised it for a field, such as a `null` in a non-null field or a value that a type cannot represent. |
| `KindContext`    | The context of the request was cancelled, or its deadline passed. |
| `KindUnknown`    | Built by hand, or reported by the hook of an [extension]({{< relref "extensions" >}}). |

`Kind().IsRequestError()` is true for the first four, which end the request
before any resolver runs. For a validation error, `Rule()` returns the name of
the rule, such as `FieldsOnCorrectTypeRule`; see
[Names of the rules]({{< relref "validation#names-of-the-rules" >}}). A server
can use them to log only what is not the client's to fix:

```go
for _, err := range result.Errors {
	if !err.Kind().IsRequestError() {
		log.Printf("%v: %v", err.Path, err.Cause())
	}
}
```

The kind is that of this result: an error from a nested `graphql.Do` that a
resolver returns is `KindResolver`. The [error presenter](#presenting-errors)
receives errors with their kind, and so do the hooks of the extensions that
receive the errors of validation or a result; the hook that ends parsing gets the
error of the parser itself. The kind does not appear in the response. A document rejected for its size keeps the kind
of the stage that rejected it, and matches `gqlerrors.ErrLimit`; see
[Parser limits]({{< relref "do-and-execute#parser-limits" >}}). The error that
`parser.Parse` or `graphql.PlanQuery` returns is not in a result, so it has no
kind.

## FormattedError

`result.Errors` is a slice of `gqlerrors.FormattedError`, which encodes to the
error format of the specification:

| Field        | JSON         | Content |
|--------------|--------------|---------|
| `Message`    | `message`    | The error's message. |
| `Locations`  | `locations`  | Where in the document the error is, as line and column. An empty list for errors without a location, such as an unknown operation name; left out with [`ResultJSON`](#formattederror). |
| `Path`       | `path`       | For a field error, the response keys and list indexes that lead to the field. Omitted otherwise. |
| `Extensions` | `extensions` | Extra data for clients, such as an error code. Omitted when empty. |

`Message` and `Locations` can be changed before the result is sent, which is how
an [error presenter](#presenting-errors) works.

The specification leaves `locations` out of an error that has none, as
`graphql-js` does; `json.Marshal(result)` writes an empty list instead, or
`null` for a `FormattedError` built with nil `Locations`. To send the errors in the
form of the specification, encode `graphql.ResultJSON(result)` (`v0.20.0`)
instead of `result`. It encodes the same data, errors and extensions, and leaves
`locations` out of each error that has none:

```go
result := graphql.Do(params)
body, err := json.Marshal(graphql.ResultJSON(result))
// {"data":null,"errors":[{"message":"Unknown operation named \"Missing\"."}]}
```

## Error codes with extensions

An error that implements `gqlerrors.ExtendedError`, by having an
`Extensions() map[string]interface{}` method, adds those values to the error's
`extensions` in the response. Clients can then act on a code instead of parsing
messages:

```go
// CodedError is an error meant for clients. Its code appears in the
// response's extensions, because it implements gqlerrors.ExtendedError.
type CodedError struct {
	Code    string
	Message string
}

func (e *CodedError) Error() string { return e.Message }

func (e *CodedError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": e.Code}
}
```

```json
{
  "message": "no such book",
  "locations": [{ "line": 3, "column": 3 }],
  "path": ["missing"],
  "extensions": { "code": "NOT_FOUND" }
}
```

This works for an error returned by a resolver, for one a resolver panics
with, and for one returned by the function of a
[concurrent resolver]({{< relref "../resolvers/concurrent-resolvers" >}})
(`v0.16.0`). A `gqlerrors.FormattedError` with `Extensions`, returned or
panicked with, keeps them too (`v0.16.0`), and so does an error wrapped with
`fmt.Errorf("loading: %w", err)` or joined with `errors.Join` (`v0.16.0`):
the response gets the extensions of the outermost error in the chain that has
some.

`graphql.WithExtensions` (`v0.21.0`) adds extensions to any error, without a
type of its own:

```go
return nil, graphql.WithExtensions(err, map[string]interface{}{"code": "NOT_FOUND"})
```

The message stays that of `err`, and `errors.Is` and `errors.As` see through it.
The extensions are merged with those that `err` already reports, and win for a
key in both.

### Codes for every error

`graphql.ErrorCodes` (`v0.21.0`) is an [error presenter](#presenting-errors)
that gives a `code` to each error that has none, from its [kind](#kinds-of-error):

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:          queryType,
	ErrorPresenter: graphql.ErrorCodes,
})
```

| `extensions.code` | Error |
|-------------------|-------|
| `GRAPHQL_PARSE_FAILED` | Syntax |
| `GRAPHQL_VALIDATION_FAILED` | Validation |
| `OPERATION_RESOLUTION_FAILURE` | Operation |
| `BAD_USER_INPUT` | Variables |
| `DOCUMENT_LIMIT_EXCEEDED` | One of those four that matches `gqlerrors.ErrLimit` |
| `REQUEST_CANCELLED` | Context |
| `INTERNAL_SERVER_ERROR` | Every other |

The codes are constants of the package, such as `graphql.ErrorCodeBadUserInput`.
The specification defines no codes. For other names, write a presenter that
reads `Kind()`.

## Reaching the original error

`result.ErrorsJoined()` (`v0.12.0`) joins the errors into one `error` whose
chain reaches the errors the resolvers returned, so `errors.Is` and `errors.As`
work across the whole response:

```go
fmt.Println("database down:", errors.Is(result.ErrorsJoined(), errDatabase))
```

For a single error, `Cause()` (`v0.16.0`) returns the error the resolver
returned or panicked with, without the located and formatted errors the
executor wraps it in, so `errors.As` reaches the application's errors through
their own wrapping:

```go
var coded *CodedError
if errors.As(result.Errors[0].Cause(), &coded) {
	fmt.Println("code:", coded.Code)
}
```

For an error the library raised itself, such as a validation error, `Cause()`
returns the located error the library built. The `gqlerrors` types do not
unwrap, so `errors.Is` and `errors.As` on a `FormattedError` match only the
error itself, as they always have; `Cause()` is the way past it. The one
exception is the errors of the document limits (`v0.18.0`), which `errors.Is`
matches with their sentinels, such as `gqlerrors.ErrLimit`; see
[Parser limits]({{< relref "do-and-execute#parser-limits" >}}).

## Hiding internal errors

The message of an error that a resolver returns, or of a runtime panic, goes to
the client as it is, and can reveal internal details such as an address or a
query. `graphql.MaskErrors` (`v0.21.0`) is an [error presenter](#presenting-errors)
that shows clients only what is meant for them. Set it in a service whose
clients are not your own team:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query: queryType,
	ErrorPresenter: graphql.MaskErrors(graphql.MaskErrorsConfig{
		Hidden: func(ctx context.Context, err gqlerrors.FormattedError) {
			log.Printf("%v: %v", err.Path, err.Message)
		},
	}),
})
```

A resolver says what clients may read with a client error:

```go
user, err := store.User(ctx, id)
if errors.Is(err, sql.ErrNoRows) {
	return nil, graphql.NewClientError("user not found")
}
if errors.Is(err, errTimeout) {
	// Hidden does not receive a client error, so log it here.
	log.Printf("user %v: %v", id, err)
	return nil, graphql.WrapClientError(err, "try again in a minute")
}
return user, err // clients read "Internal server error"
```

An error type of your own is one too when it has a `ClientMessage() string`
method, as `graphql.ClientError` describes. Only that message reaches the
client, not the text of the errors around it, whether they wrap it with `%w` or
join it.

| Error | What clients see |
|-------|------------------|
| A client error, returned or from a panic | Its client message, with its extensions |
| Syntax, validation, operation, variables and context | The message, without the text of a panic of a scalar in it |
| Raised by the library for a field, naming only the schema and the request, such as a `null` in a non-null field | The message |
| Raised by the library for a field, when it may describe a value or your code, such as a value that a type cannot represent | `Internal server error` |
| Any other: from a resolver, a panic, or the hook of an extension | `Internal server error` |

A hidden error keeps its `path` and `locations` and loses its `extensions`, and
so does one that only loses the text of a panic.
`Hidden` receives it before, and `Cause()` still reaches the original.
`Message` replaces the fixed text.

With `PanicsOnly: true` it hides only what comes from a panic, in a resolver, a
scalar or the hook of an extension, and leaves the errors that resolvers return
as they are. An error of `KindUnknown` counts as a panic, so an extension that
adds an error of its own to a result builds it with
`gqlerrors.FormatError(graphql.NewClientError(message))`.

Run it before other presenters, since a client error keeps its `extensions`,
with what an earlier presenter put there. `graphql.ErrorCodes` after it gives a
[code](#codes-for-every-error) to the hidden errors too:

```go
ErrorPresenter: graphql.ErrorPresenters(graphql.MaskErrors(config), graphql.ErrorCodes),
```

The `FormatErrorFn` of
[gql-go/handler]({{< relref "../integrations/serving-over-http" >}}) receives the
original error and replaces what a presenter returned, so use one or the other.

## Reporting panics

A panic in a resolver becomes an error of the result, so the request goes on and
nothing appears in the logs. `SchemaConfig.PanicHandler` (`v0.21.0`) is told
about each one, with its stack:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query: queryType,
	PanicHandler: func(ctx context.Context, p graphql.PanicInfo) {
		log.Printf("panic at %v: %v\n%s", p.Path, p.Value, p.Stack)
	},
})
```

It receives the panics of your code during the execution of a request: those of
resolvers, batch resolvers and `Subscribe` functions, of the functions that
resolvers return, of the fetch function of a loader, of field middleware, of
`ResolveType` and `IsTypeOf`, and of a scalar's `Serialize` and `ParseValue`. They
are the errors of [`KindPanic`](#kinds-of-error), but for a scalar that panics in
[`Selection.Args`]({{< relref "../resolvers/selections" >}}), which gives the
resolver an error without the text of the panic. It does not receive the errors
that resolvers return, unless a method of the error panics, the panics in the hooks of
[extensions]({{< relref "extensions" >}}), or a `ParseLiteral` that panics in
validation, which is how a scalar rejects a literal.

- **Once for each panic.** A batch resolver or a fetch that panics fails several
  fields and is reported once, with the path of the first of them. `Path` is nil
  outside a field, as for the `ParseValue` of a variable before the fields run.
- **Possibly several at once**, when resolvers are
  [concurrent]({{< relref "../resolvers/concurrent-resolvers" >}}), so it must be
  safe for concurrent use. The execution waits for it, so keep it short. It may
  run after `graphql.Do` returned, for a resolver still running when the context
  ended or when the failure of another field discarded its result; set
  `WaitForResolvers` to rule that out.
- **Without effect on the response.** A panic in the handler is ignored, and so is a
  `t.Fatal` that ends its goroutine. Do not change what `Value` points to: the
  error of the response is made from it. To keep the message of a panic from
  clients, use [`MaskErrors`](#hiding-internal-errors).

A call can replace the handler with its own, in the `PanicHandler` field of
`graphql.Params` or `graphql.ExecuteParams`.

## Presenting errors

An error presenter (`v0.16.0`) rewrites each error before the client sees it.
[`MaskErrors`](#hiding-internal-errors) and
[`ErrorCodes`](#codes-for-every-error) are ready ones; write your own for another
policy.
`SchemaConfig.ErrorPresenter` is a function that receives each error of a
result, already formatted, with the context of the call, and returns the error
the client gets:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:          queryType,
	ErrorPresenter: presentError,
})
```

It runs on every result of the schema, from `graphql.Do`, `graphql.Execute`,
`graphql.ExecutePlan` and each event of a subscription, and on errors of every
origin: parsing, validation, variables, resolvers and extensions. A call can
replace it with its own, in the `ErrorPresenter` field of `graphql.Params` or
`graphql.ExecuteParams`. A panic in the presenter leaves the error as it came.
The errors it returns keep their original error, so `result.ErrorsJoined()`
and `Cause()` still work after presenting, unless it builds a new
`FormattedError`. `graphql.ErrorPresenters(first, second)` (`v0.21.0`) returns a
presenter that applies several in order. See the
[example](https://pkg.go.dev/github.com/gql-go/graphql#ErrorPresenter) on
pkg.go.dev.

This presenter masks internal errors:

```go
// presentError is the schema's error presenter. A client error keeps only its
// own message and code; an error in the client's request is kept; every
// other error becomes "internal error", without extensions, after being
// logged.
func presentError(_ context.Context, e gqlerrors.FormattedError) gqlerrors.FormattedError {
	var coded *CodedError
	switch {
	case errors.As(e.Cause(), &coded):
		// Drop the messages of any errors that wrap it.
		e.Message = coded.Message
		e.Extensions = coded.Extensions()
	case e.Kind().IsRequestError():
		// Kept: it describes the client's request.
	default:
		log.Printf("internal error at %v: %v", e.Path, e.Message)
		e.Message = "internal error"
		e.Extensions = nil
	}
	return e
}
```

It applies three rules:

- **Client errors** keep only the `CodedError`'s own message and code. When a
  resolver wraps one, for example `fmt.Errorf("query reviews on replica-3: %w",
  err)`, the wrapper's message is dropped.
- **Errors in the client's request** (syntax, validation, operation and variable
  errors) are kept. `Kind().IsRequestError()` (`v0.21.0`) tells them from the
  others, those that a resolver returns included, whatever their type.
- **Everything else** becomes `internal error`, without extensions, and the real
  message goes to your logs. That includes errors such as a cancelled context or
  a panic in an extension's hook.

## Building errors

`gqlerrors.NewFormattedError(message)` makes a `FormattedError` from a message,
and `gqlerrors.FormatError(err)` and `gqlerrors.FormatErrors(errs...)` convert Go
errors, which is useful when your own code, such as an HTTP handler, needs to
answer with errors in the same format.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// CodedError is an error meant for clients. Its code appears in the
// response's extensions, because it implements gqlerrors.ExtendedError.
type CodedError struct {
	Code    string
	Message string
}

func (e *CodedError) Error() string { return e.Message }

func (e *CodedError) Extensions() map[string]interface{} {
	return map[string]interface{}{"code": e.Code}
}

var errDatabase = errors.New("connection refused: db:5432")

var books = map[string]string{"1": "A Wizard of Earthsea"}

func newSchema() (graphql.Schema, error) {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
			"sales": &graphql.Field{
				Type: graphql.Int,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return nil, &CodedError{Code: "FORBIDDEN", Message: "sales are private"}
				},
			},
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
					title, ok := books[p.Args["id"].(string)]
					if !ok {
						return nil, &CodedError{Code: "NOT_FOUND", Message: "no such book"}
					}
					return map[string]interface{}{"title": title}, nil
				},
			},
			"reviews": &graphql.Field{
				Type: graphql.NewList(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					err := &CodedError{Code: "UNAVAILABLE", Message: "reviews are unavailable"}
					return nil, fmt.Errorf("query reviews on replica-3: %w", err)
				},
			},
			"stock": &graphql.Field{
				Type: graphql.Int,
				// A concurrent resolver: the error comes from the returned
				// function.
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) {
						return nil, &CodedError{Code: "UNAVAILABLE", Message: "stock is unavailable"}
					}, nil
				},
			},
			"bestsellers": &graphql.Field{
				Type: graphql.NewList(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return nil, fmt.Errorf("loading bestsellers: %w", errDatabase)
				},
			},
		},
	})
	return graphql.NewSchema(graphql.SchemaConfig{
		Query:          queryType,
		ErrorPresenter: presentError,
	})
}

// presentError is the schema's error presenter. A client error keeps only its
// own message and code; an error in the client's request is kept; every
// other error becomes "internal error", without extensions, after being
// logged.
func presentError(_ context.Context, e gqlerrors.FormattedError) gqlerrors.FormattedError {
	var coded *CodedError
	switch {
	case errors.As(e.Cause(), &coded):
		// Drop the messages of any errors that wrap it.
		e.Message = coded.Message
		e.Extensions = coded.Extensions()
	case e.Kind().IsRequestError():
		// Kept: it describes the client's request.
	default:
		log.Printf("internal error at %v: %v", e.Path, e.Message)
		e.Message = "internal error"
		e.Extensions = nil
	}
	return e
}

func main() {
	log.SetFlags(0)
	schema, err := newSchema()
	if err != nil {
		log.Fatal(err)
	}
	query := `{
  found: book(id: "1") { title sales }
  missing: book(id: "9") { title }
  reviews
  stock
  bestsellers
}`
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})

	// ErrorsJoined reaches the errors the resolvers returned, also after
	// presenting.
	fmt.Println("database down:", errors.Is(result.ErrorsJoined(), errDatabase))

	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}
```

{{% /details %}}

Running it logs the masked error:

```text
internal error at [bestsellers]: loading bestsellers: connection refused: db:5432
```

and prints:

```text
database down: true
{
  "data": {
    "bestsellers": null,
    "found": {
      "sales": null,
      "title": "A Wizard of Earthsea"
    },
    "missing": null,
    "reviews": null,
    "stock": null
  },
  "errors": [
    {
      "message": "sales are private",
      "locations": [
        {
          "line": 2,
          "column": 32
        }
      ],
      "path": [
        "found",
        "sales"
      ],
      "extensions": {
        "code": "FORBIDDEN"
      }
    },
    {
      "message": "no such book",
      "locations": [
        {
          "line": 3,
          "column": 3
        }
      ],
      "path": [
        "missing"
      ],
      "extensions": {
        "code": "NOT_FOUND"
      }
    },
    {
      "message": "reviews are unavailable",
      "locations": [
        {
          "line": 4,
          "column": 3
        }
      ],
      "path": [
        "reviews"
      ],
      "extensions": {
        "code": "UNAVAILABLE"
      }
    },
    {
      "message": "internal error",
      "locations": [
        {
          "line": 6,
          "column": 3
        }
      ],
      "path": [
        "bestsellers"
      ]
    },
    {
      "message": "stock is unavailable",
      "locations": [
        {
          "line": 5,
          "column": 3
        }
      ],
      "path": [
        "stock"
      ],
      "extensions": {
        "code": "UNAVAILABLE"
      }
    }
  ]
}
```
