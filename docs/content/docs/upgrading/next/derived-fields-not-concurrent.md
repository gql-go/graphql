### Fields derived from structs do not run in goroutines

**Who is affected:** schemas with `ConcurrencyConfig.Resolvers` and types from
`ObjectOf` or fields from `BindFields`.

**What changed:** a field that the library derived from a struct field is read
on the goroutine of the execution, like one of the default resolver. Before,
each of them ran in a goroutine of its own and counted for `MaxPerRequest` and
`MaxTotal`. The data is the same, without the cost of the goroutines. A field
whose `Resolve` you gave or replaced is concurrent as before, and so is a
derived one that a field middleware wraps.

**How to adjust:** nothing, unless reading a field calls a method of yours,
`Value` or `MarshalText`, that waits for something or that relied on `MaxTotal`
to not run in two requests at once. Set the concurrency of that field before
the first request:

```go
object.Fields()["total"].Concurrency = graphql.FieldConcurrencyOn
```

See [Concurrent resolvers]({{< relref "/docs/resolvers/concurrent-resolvers#concurrency-in-the-schema" >}}).
