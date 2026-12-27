### Errors of MaxDepthRule and MaxAliasesRule match ErrLimit

**Who is affected:** code that uses `graphql.MaxDepthRule` or
`graphql.MaxAliasesRule` and checks errors with
`errors.Is(err, gqlerrors.ErrLimit)`.

**What changed:** the errors of the two rules match `gqlerrors.ErrLimit`, as
those of the other document limits do, and the new sentinels
`graphql.ErrMaxOperationDepth` and `graphql.ErrMaxAliases`. Before, they matched
neither.

**How to adjust:** nothing, unless the code must treat these errors apart from
the other limits: check the sentinel of the rule first.
