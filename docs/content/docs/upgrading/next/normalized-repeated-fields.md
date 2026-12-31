### A normalizing plan cache accepts a field repeated with the same argument

**Who is affected:** applications with a `PlanCache` whose `Normalize` option is
on, or with a `ResponseCache` and no `PlanCache`, which normalizes too.

**What changed:** a request that selects a field more than once with the same
literal argument, such as `{ id(x: 1) id(x: 1) }`, directly or through fragments,
gives its data, as without a cache. Before, it was rejected with
`Fields "id" conflict because they have differing arguments`
([#681](https://github.com/gql-go/graphql/issues/681)). A request that is not
valid gets the errors it has without a cache, which may name a value where they
named a variable of the cache, such as `$__pcv0`.

**How to adjust:** nothing, unless a test compares those errors. Such requests do
not share a plan with others that differ in a literal; see
[Normalization]({{< relref "/docs/execution/query-plans#normalization" >}}).
