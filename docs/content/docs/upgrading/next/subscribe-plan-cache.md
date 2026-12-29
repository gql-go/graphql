### Subscribe uses Params.PlanCache

**Who is affected:** programs that set `Params.PlanCache`, with a cache whose
`Normalize` option is on, in the parameters of `graphql.Subscribe`, and whose
resolvers read the nodes of the document in `ResolveInfo`.

**What changed:** `Subscribe` ignored the cache. It now shares the document and
the plan of a request between its subscriptions. With `Normalize`, as in
`graphql.Do`, the literals of the arguments are variables in `ResolveInfo`, and
requests that differ only in layout have the locations of the first one, also in
the errors of their resolvers. `p.Args` does not change, and
`Params.ValidationRules` still run for each subscription.

**How to adjust:** nothing, unless a resolver depends on those nodes. Read the
arguments from `p.Args`, or leave `PlanCache` out of the parameters of `Subscribe`
to keep the old behaviour.

See [In graphql.Subscribe]({{< relref "/docs/execution/query-plans#in-graphqlsubscribe" >}}).
