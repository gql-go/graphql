### ValidateSDL reports nodes without a name

**Who is affected:** applications that build or edit a type system document in Go
and give it to `ValidateSDL`. SDL that `parser.ParseSDL` read always has the
names.

**What changed:** a definition, field, argument, enum value, directive or other
node whose `Name` is nil is an error, such as `EnumValueDefinition has no name.`,
and so is a nil location of a directive definition. Before, most of them were
accepted, or made `ValidateSDL` panic when the document had a default value or a
directive with arguments
([#638](https://github.com/gql-go/graphql/issues/638)). The default values and the
arguments of directives are checked once every node has its name.

**How to adjust:** set the `Name` of each node that the error points to. For a
location without a name, set the nil entry of `Locations` in the directive
definition, or remove it.
