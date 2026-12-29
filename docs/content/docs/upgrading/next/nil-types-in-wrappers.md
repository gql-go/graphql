### A list of a nil type is rejected in SchemaConfig.Types and AppendType

**Who is affected:** applications that give `SchemaConfig.Types` or
`Schema.AppendType` a list or non-null whose inner list or non-null has a nil
type, such as `graphql.NewList(graphql.NewList(nil))`.

**What changed:** `NewSchema` and `AppendType` return an error. Before, they
accepted it, and introspection showed, among the types of the schema, a list
without the type of its items ([#641](https://github.com/gql-go/graphql/issues/641)). A
nil type anywhere else was an error or a panic, and is an error everywhere.

**How to adjust:** set the inner type before it is wrapped, such as a package
variable that another one reads when it is initialized.
