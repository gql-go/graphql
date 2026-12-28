### Extensions are told the end of a field that panics

**Who is affected:** applications with an `Extension` whose
`ResolveFieldDidStart` returns a finish function that does more than nothing, and
two extensions registered with the same `Name()`.

**What changed:** when a resolver, or the field middleware around it, panics, the
finish function of the field is called with a nil value and an error for the
panic, whose kind is `gqlerrors.KindPanic`. The same holds when the context of the
request ends during `ResolveFieldDidStart`, with the error of the context, and for
a resolver that calls `runtime.Goexit`. Before, the function was not called, so a
span started for the field never ended
([#615](https://github.com/gql-go/graphql/issues/615)). The finish functions of a
field also run in the order in which the extensions were registered, instead of a
random one, and both run when two extensions have one name.

**How to adjust:** nothing, for a finish function that handles an error. One that
counts resolver errors now counts panics too; to tell them apart:

```go
var formatted gqlerrors.FormattedError
if errors.As(err, &formatted) && formatted.Kind() == gqlerrors.KindPanic {
	// The resolver panicked.
}
```
