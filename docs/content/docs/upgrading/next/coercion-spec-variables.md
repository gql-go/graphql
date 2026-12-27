### CoercionSpec rejects variables of another JSON type

**Who is affected:** schemas with `Coercion.Mode` set to `CoercionSpec`, when
clients send a variable of a built-in scalar with a value of another JSON type,
such as `"3"` or `3.5` for an `Int`, `3` for a `String` or `1` for a `Boolean`,
or send `null` for a variable that a `@skip` or `@include` directive uses. The
default mode, `CoercionLegacy`, does not change. With `CoercionReport`,
`OnDifference` receives these values too.

**What changed:** the request is rejected before any resolver runs. For a value
of another JSON type, that is what the specification and `graphql-js` do.
Before, the value was converted, and the directive received the default of the
variable, as in the default mode.

```text
Variable "$pages" got invalid value "3".
Expected type "Int", found "3".
```

The directives are checked before the execution, where `graphql-js` evaluates
them as it goes and a `null` variable below a nullable field fails that field
only. So the whole request is rejected here, also when the directive is in a
selection that the execution would not reach, such as below a field that
resolves to `null`, to an empty list or to an error, or in a fragment on another
type than the one of the object. The directives on another spread of a fragment
count too, as in the `CollectFields` of the specification.

**How to adjust:**

- Before upgrading a schema in spec mode to production, run it for a while with
  `CoercionReport`: `OnDifference` tells the requests that would be rejected,
  with the new kind `CoercionValueRejected`, or `CoercionNullRejected` for the
  directives, and the name of the variable in the new field `Variable`. It also
  keeps the legacy values in `p.Args`, so do it where the resolvers accept them.
- Fix the clients that send them. Until then, `CoercionLegacy` keeps the old
  behaviour, with its other rules.
- An `OnDifference` that reads `Path` or `FieldName` handles an empty one: it is
  empty when `Variable` is set.
