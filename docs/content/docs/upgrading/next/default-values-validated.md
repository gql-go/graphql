### `NewSchema` rejects invalid default values

**Who is affected:** schemas with an argument, an input field or a directive
argument whose `DefaultValue` is not a valid value of its type:

- a value that the scalar does not represent, such as `"abc"` for `Int`;
- a value that is not the `Value` of an enum value, such as the name `"ASC"` or
  the string `"asc"` where the `Value` is `SortOrder("asc")`, or the empty string
  of a string type;
- for an input object, a value that is not a map or a struct, a map with a key
  that the type does not define, a required field that is not set, or a OneOf
  input object without exactly one field set;
- a null item or field where the type is non-null;
- a list, map or struct that contains itself;
- the default of an input field that leaves out a field whose own default leads
  back to it, as `next: Node = {}` in `input Node`.

These apply inside lists and input objects too. In a struct, a nil pointer, slice
or map is null for a nullable field, and leaves out a non-null field or one of a
OneOf input object.
A custom scalar and `DateTime` accept
any value, and a `DefaultValue` of `nil` still means no default.

**What changed:** `NewSchema`, `BuildSchema` and `AppendType` return an error that
lists every such default, as the specification requires a default value to be
valid for its type and `graphql-js` reports
([#468](https://github.com/gql-go/graphql/issues/468)). Before, the schema was
built, resolvers received the invalid value, and `PrintSchema` and introspection
left it out or printed a literal that is not valid for the type:

```text
Query.books(order:) has invalid default value: "asc" is not a value of the enum SortOrder, which has ASC, DESC. Did you mean main.SortOrder("asc"), the value of ASC?
Query.books(where:) has invalid default value at .tags[1]: null is not a value of the non-null type String!.
Correct the default values, or set SchemaConfig.AllowInvalidDefaultValues to build the schema with them
```

**How to adjust:** correct each default that the error lists, or remove it when
the argument has none:

```go
// Before: a string, which is not the Go value of ASC.
"order": {Type: sortOrderType, DefaultValue: "asc"},
// After.
"order": {Type: sortOrderType, DefaultValue: SortOrderAsc},
```

A resolver that compared the argument with the invalid value has to compare it
with the new one. To build the schema as before until the defaults are corrected,
set `AllowInvalidDefaultValues`:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:                     queryType,
	AllowInvalidDefaultValues: true,
})
```
