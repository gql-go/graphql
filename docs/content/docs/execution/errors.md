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
When that happens, the fields of the same parent that come after the failing
one are not resolved, and their errors are not reported
([#126](https://github.com/gql-go/graphql/issues/126)).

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
resolver returns is `KindResolver`. It is set before the hooks of the
extensions and the [error presenter](#presenting-errors) receive the error, and
does not appear in the response. A document rejected for its size keeps the kind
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

## Presenting errors

The message of an error a resolver returns, or of a runtime panic such as a nil
map assignment, goes to the client as it is, and can reveal internal details.
An error presenter (`v0.16.0`) rewrites each error before the client sees it.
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
// own message and code; an error in the client's document is kept; every
// other error becomes "internal error", without extensions, after being
// logged.
func presentError(_ context.Context, e gqlerrors.FormattedError) gqlerrors.FormattedError {
	var coded *CodedError
	switch {
	case errors.As(e.Cause(), &coded):
		// Drop the messages of any errors that wrap it.
		e.Message = coded.Message
		e.Extensions = coded.Extensions()
	case isDocumentError(e):
		// Kept: it describes the client's document.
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
- **Errors in the client's document** (syntax, validation and variable errors)
  are kept. The library raises them without wrapping another error, while an
  error from a resolver wraps the error it returned, even one built with
  `graphql.NewLocatedError`; that tells them apart more reliably than a missing
  path. The exception is a resolver that builds a `gqlerrors.Error` without an
  original error itself, which this check keeps, so do not build internal
  errors that way:

  ```go
  // isDocumentError reports whether the library raised e for the client's
  // document: a syntax, validation or variable error, which wraps no other
  // error. Errors from resolvers wrap the error they returned, unless a resolver
  // builds a gqlerrors.Error without one itself.
  func isDocumentError(e gqlerrors.FormattedError) bool {
  	located, ok := e.OriginalError().(*gqlerrors.Error)
  	return ok && located.OriginalError == nil
  }
  ```

- **Everything else** becomes `internal error`, without extensions, and the real
  message goes to your logs. That includes errors such as a cancelled context or
  a panic in an extension's hook, and also the operation selection errors
  (`Unknown operation named "C".`), which the library returns as plain errors
  that cannot be told apart from internal ones. To give clients those messages,
  check `OperationName` against the document's operations before calling
  `graphql.Do`.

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

// isDocumentError reports whether the library raised e for the client's
// document: a syntax, validation or variable error, which wraps no other
// error. Errors from resolvers wrap the error they returned, unless a resolver
// builds a gqlerrors.Error without one itself.
func isDocumentError(e gqlerrors.FormattedError) bool {
	located, ok := e.OriginalError().(*gqlerrors.Error)
	return ok && located.OriginalError == nil
}

// presentError is the schema's error presenter. A client error keeps only its
// own message and code; an error in the client's document is kept; every
// other error becomes "internal error", without extensions, after being
// logged.
func presentError(_ context.Context, e gqlerrors.FormattedError) gqlerrors.FormattedError {
	var coded *CodedError
	switch {
	case errors.As(e.Cause(), &coded):
		// Drop the messages of any errors that wrap it.
		e.Message = coded.Message
		e.Extensions = coded.Extensions()
	case isDocumentError(e):
		// Kept: it describes the client's document.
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
