### A subscription is planned once

**Who is affected:** programs that replace a field of a type with
`Object.AddFieldConfig` while a subscription that selects it is running.

**What changed:** the operation of a subscription is planned for its first
event, and the next events use the same plan. Before, it was planned for each
event, so the event after `AddFieldConfig` used the new field, with its
resolver. The subscription keeps the old one now. The results are otherwise the
same, and each event takes less time and memory.

**How to adjust:** nothing, when the fields are set before the schema is used.
To change what a field does while subscriptions run, decide it in the resolver:

```go
"price": &graphql.Field{
	Type: graphql.Float,
	Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		return currentPricing().Price(p)
	},
},
```

A subscription that starts after the change uses the new field, and so does a
running one after `Schema.AppendType`, which makes it plan again.

See [Subscriptions]({{< relref "/docs/execution/subscriptions" >}}).
