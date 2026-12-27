### Duplicate fields in a nested input object are rejected

**Who is affected:** clients that send a document with two fields of the same
name in an input object inside another one, in a list or not, or inside a
literal of the `JSON` scalar. SDL with such a value, checked by `ValidateSDL`,
is affected too.

**What changed:** `UniqueInputFieldNamesRule` checks input objects at any
depth, as the specification and `graphql-js` do. Before, it checked only the
outermost one, and the last of the nested fields was used, without an error
([#618](https://github.com/gql-go/graphql/issues/618)):

```graphql
{
  books(filter: {author: {name: "Ann", name: "Bob"}}) { title }
}
```

```text
There can be only one input field named "name".
```

Variables are not affected, since only the document is validated.

**How to adjust:** remove the field that was ignored, which is every one but
the last.
