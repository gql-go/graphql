### Subscribe uses Params.PlanCache

**Who is affected:** programs that set `Params.PlanCache` in the parameters of
`graphql.Subscribe`.

**What changed:** `Subscribe` ignored the cache, and validated each request. It
now uses it as `graphql.Do` does: a request seen before is not validated again,
so the rules in `Params.ValidationRules` run only for the first one, and with
`Normalize` the resolvers see the literals of the arguments as variables in
`ResolveInfo`. The results are the same.

**How to adjust:** nothing, unless a validation rule decides from something other
than the document and the schema, such as the role of the user. Check that in
the `Subscribe` function of the field, or leave `PlanCache` out of the parameters
of `Subscribe` to keep the old behaviour.

See [In graphql.Subscribe]({{< relref "/docs/execution/query-plans#in-graphqlsubscribe" >}}).
