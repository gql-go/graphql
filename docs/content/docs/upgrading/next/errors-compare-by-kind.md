### Errors of a result compare by their kind too

**Who is affected:** code, usually a test, that compares a
`gqlerrors.FormattedError` of a result, or the whole `Result`, with
`reflect.DeepEqual` against an error it built by hand.

**What changed:** an error of a result records its
[kind and rule]({{< relref "/docs/execution/errors#kinds-of-error" >}}) in
unexported fields, which `reflect.DeepEqual` compares, so it differs from an
error built by hand with the same message, locations and path. The JSON of the
response and the exported fields are the same.

**How to adjust:** compare the JSON of the results, or the exported fields:

```go
got := result.Errors[0]
if got.Message != want.Message || !reflect.DeepEqual(got.Path, want.Path) {
	t.Errorf("got %v, want %v", got, want)
}
```
