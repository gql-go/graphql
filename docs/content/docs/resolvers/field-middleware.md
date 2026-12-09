---
title: Field middleware
description: "Wrap GraphQL resolvers in Go with field middleware registered on the schema: authorization that fails closed, argument rewriting and logging."
weight: 5
---

Field middleware (`v0.16.0`) wraps the resolvers of a schema in one place,
for concerns that cross many fields, such as authorization, logging or
rewriting arguments, instead of wrapping each resolver by hand. A middleware
is a `graphql.FieldMiddleware`, registered in `SchemaConfig.FieldMiddleware`:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:           queryType,
	Mutation:        mutationType,
	FieldMiddleware: []graphql.FieldMiddleware{Authorize, Log},
})
```

## How a middleware works

```go
type FieldMiddleware func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error)
```

`NewSchema` calls each middleware once for every field of the schema, with the
field's parent type and definition and `next`, the resolver it wraps: the
field's own, the default resolver for a field without one, or the next
middleware. The middleware returns the function that runs for every
resolution of the field instead of `next`:

- **Returning `next`** leaves the field as it is, at no cost: a middleware
  decides there which fields it wraps.
- **Its configuration is read once**, from the field's `Metadata` and its
  parent type's, when the schema is built.
- **Returning an error**, or panicking, makes `NewSchema` fail with it, so a
  misconfigured field, such as one with a misspelled role, stops the
  application at start-up rather than failing on a request.

The function it returns gets the same `ResolveParams` as the resolver. It may
change them before it calls `next`, return a value or an error without calling
it, or change the result of `next`.

The first middleware in the list is the outermost: with `Authorize, Log`, a
call goes through `Authorize`, then `Log`, then the resolver.

## Authorization that fails closed

An authorization middleware should wrap every field that needs protecting and
let through only those marked as public. Wrapping only the fields that ask for
a check leaves any field nobody marked open, with no error. Here every root
field is checked, and each one must be public or name a role:

```go
func Authorize(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
	if parent.Name() != "Query" && parent.Name() != "Mutation" {
		return next, nil // nested fields are reached through a root field
	}
	if public, _ := graphql.MetadataValue[bool](field.Metadata, "public"); public {
		return next, nil
	}
	role, ok := graphql.MetadataValue[string](field.Metadata, "role")
	if !ok {
		return nil, fmt.Errorf("no role and not public")
	}
	return func(p graphql.ResolveParams) (interface{}, error) {
		if !hasRole(p.Context, role) {
			return nil, errForbidden // the resolver does not run
		}
		return next(p)
	}, nil
}
```

The fields declare what the middleware reads in their `Metadata`:

```go
"orders": &graphql.Field{
	Type:     graphql.NewList(orderType),
	Metadata: graphql.NewMetadata(map[string]interface{}{"role": "sales"}),
	Resolve:  ordersResolver,
},
```

A middleware for logging or metrics can do the opposite and wrap only the
fields it is interested in, since a field it leaves out only misses a line.

## Rewriting arguments

A middleware runs before the resolver reads its arguments, so it can change
`p.Args` for it. A [`TypedField`]({{< relref "resolve-functions#typed-fields" >}})
decodes its arguments inside its resolver, so it gets the changed ones, and so
does [`ArgsAsGiven`]({{< relref "../schema/inputs-from-structs#fields-a-patch-gave" >}}).
Here a secret argument is encrypted and the plain one removed, so that it never
reaches the resolver or an error message:

```go
func EncryptSecret(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
	name, ok := graphql.MetadataValue[string](field.Metadata, "secret")
	if !ok {
		return next, nil
	}
	return func(p graphql.ResolveParams) (interface{}, error) {
		if plain, ok := p.Args[name+"Plain"].(string); ok {
			p.Args[name] = encrypt(plain)
			delete(p.Args, name+"Plain")
		}
		return next(p)
	}, nil
}
```

## Logging

```go
func Log(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
	if parent.Name() != "Mutation" {
		return next, nil
	}
	return func(p graphql.ResolveParams) (interface{}, error) {
		start := time.Now()
		result, err := next(p)
		slog.InfoContext(p.Context, "mutation", "field", field.Name, "took", time.Since(start), "err", err)
		return result, err
	}, nil
}
```

## What is wrapped

- **Every field of the schema's own types,** with its resolver or the default
  one, on every execution path: `graphql.Do`, `Execute` and `ExecutePlan`.
- **Not the introspection fields:** `__typename`, `__schema`, `__type` and the
  fields of the introspection types. To limit introspection, use a
  [validation rule]({{< relref "../validation#writing-a-rule" >}}).
- **For a subscription, `Resolve`,** which runs once for each event. The
  `Subscribe` function, which opens the stream, is not wrapped.

The [extension]({{< relref "../execution/extensions" >}}) hook `ResolveFieldDidStart` runs
before the middleware, and the function it returns after it. A panic in the
function a middleware returns becomes an error of the field, as for a
resolver.

## Fields added later

`Schema.AppendType` wraps the fields of the types it adds, and fails, leaving
the schema as it was, when a middleware returns an error for one of them. A
field that `Object.AddFieldConfig` adds after `NewSchema` does not go through
the schema: it is wrapped the first time it is resolved, and an error of a
middleware there is an error of that field instead. Add fields before
`NewSchema`, or with `AppendType`, to have their errors at start-up.
