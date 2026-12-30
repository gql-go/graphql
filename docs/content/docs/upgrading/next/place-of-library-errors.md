### Every error of a field has its path

**Who is affected:** clients, tests and error presenters that read the `path` or
the `locations` of an error whose resolver returned, or panicked with, a
`*gqlerrors.Error` without a path, such as one made with `gqlerrors.NewError`,
`graphql.NewLocatedError` or `parser.Parse`. Also those that read the error of a
`Subscribe` function that panicked.

**What changed:** the error has the path of the field that failed, and the
locations of the field when it has none of its own, as in `graphql-js` and as
errors of other types do:

```json
{"message": "not found", "locations": [{"line": 1, "column": 11}], "path": ["items", 0, "bad"]}
```

Before, it had no `path`, so a client could not tell which field it was about
([#677](https://github.com/gql-go/graphql/issues/677)). An error with a path of
its own keeps it. `OriginalError()` and `Cause()` return the same error as before,
which is not changed.

**How to adjust:** update tests that compare the whole error. Code that takes an
error without a `path` for one of the request, not of a field, uses
`Kind().IsRequestError()` instead.
