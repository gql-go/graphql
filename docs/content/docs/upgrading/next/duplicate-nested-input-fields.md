### Duplicate fields in a nested input object are rejected

**Who is affected:** clients that send a document with two fields of the same
name in an input object inside another one, in a list or not. That includes the
default value of a variable and an object literal of a scalar, such as `JSON` or
one of your own. Applications whose SDL has such a value, in a default or in the
argument of a directive, are affected too: `ValidateSDL` and `BuildSchema`
return an error for it.

**What changed:** `UniqueInputFieldNamesRule` checks input objects at any
depth, as the specification and `graphql-js` do. Before, it checked only the
outermost one, and an input object, `JSON` or `JSONObject` took the last of the
nested fields, without an error ([#618](https://github.com/gql-go/graphql/issues/618)):

```graphql
{
  books(filter: {author: {name: "Ann", name: "Bob"}}) { title }
}
```

```text
There can be only one input field named "name".
```

The values sent in the variables of a request are not affected, since only the
document is validated.

**How to adjust:** keep one field of each name. For an input object, `JSON` and
`JSONObject`, that is the last one, since the others were ignored. A scalar of
your own whose `ParseLiteral` reads repeated names needs another form for them,
such as a list.
