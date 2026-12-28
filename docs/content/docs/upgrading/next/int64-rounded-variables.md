### The error of a rounded Int64 variable names the variable

**Who is affected:** clients and tests that compare the whole message of the
error for a number of 2^53 or more in a variable of type `Int64` or `Uint64`.

**What changed:** the message starts with the name of the variable and its
value, as for any other invalid variable, and tells the field or list item in
which the number is. The error has the location of the variable, and lists such
numbers up to the limit of 50 messages for a variable, not only the first one.
Before, it was only the second line, without a location
([#620](https://github.com/gql-go/graphql/issues/620)):

```text
Variable "$id" got invalid value 9007199254740992.
Int64 cannot represent 9007199254740992 exactly as a number; send it as a string
```

**How to adjust:** look for the text of the second line in the message instead
of comparing the whole message.
