### Subscribe uses Params.PlanCache

**Who is affected:** programs that set `Params.PlanCache` in the parameters of
`graphql.Subscribe`, and whose validation rules or resolvers change the nodes of
the document, or read them in `ResolveInfo` with a cache whose `Normalize` option
is on.

**What changed:** `Subscribe` ignored the cache. It now shares the document and
the plan of a request between its subscriptions, as `graphql.Do` does, so a
change to a node reaches the others. With `Normalize`, the literals of the
arguments are variables in `ResolveInfo`, and requests that differ only in
layout have the locations of the first one, also in the errors of their
resolvers. `p.Args` does not change, and `Params.ValidationRules` still run for
each subscription.

**How to adjust:** nothing, unless a rule or a resolver depends on those nodes.
Copy a node before changing it and read the arguments from `p.Args`, or leave
`PlanCache` out of the parameters of `Subscribe` to keep the old behaviour.

See [In graphql.Subscribe]({{< relref "/docs/execution/query-plans#in-graphqlsubscribe" >}}).
