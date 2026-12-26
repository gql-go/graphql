---
title: Scalars and enums from Go types
description: "Map Go types to custom scalars and enums in derived types with ConfigureType: ready types, or scalars and enums derived from the Go type."
url: /docs/schema/scalars-from-types/
weight: 4
next: /docs/resolvers
---

A Go type with a meaning of its own, such as an amount in cents, a point
written as text or a status, can map to a custom scalar or enum in every type
that [`ObjectOf`]({{< relref "objects-from-structs" >}}),
[`InputOf` and `ArgsOf`]({{< relref "inputs-from-structs" >}}) derive
(`v0.15.0`). `graphql.ConfigureType` gives the registry the scalar or enum of
the Go type, ready or derived from it, and every field of that type uses it.
The [complete program](#complete-program) is at the end.

```go
type Money int64

reg := graphql.NewTypeRegistry()
graphql.ConfigureType[Money](reg, graphql.ScalarOfConfig{Description: "An amount in cents."})
```

A field of type `Money` is then of the scalar `Money`, instead of `Int`, in
objects, inputs and arguments, also behind a pointer, in a list, in an
`Optional` and as the value of a database null type, such as `sql.Null[Money]`.

## Ready scalars and enums

A scalar written with
[`graphql.NewScalar`]({{< relref "../schema/custom-scalars" >}}) or an enum written
with [`graphql.NewEnum` or `graphql.TypedEnum`]({{< relref "../schema/enums" >}}) is
given as is:

```go
graphql.ConfigureType[time.Time](reg, graphql.ScalarOfConfig{Scalar: dateScalar})
graphql.ConfigureType[Status](reg, graphql.EnumOfConfig[Status]{Enum: statusEnum})
```

The library's `Int64`, `Uint64`, `JSON` and `JSONObject`
([64-bit integers and JSON]({{< relref "../schema/custom-scalars#64-bit-integers-and-json" >}}),
`v0.20.0`) are ready scalars too. Once configured, every `int64` field is an
`Int64` instead of an `Int`, and a map field, which has no GraphQL type of its
own, is a `JSONObject`:

```go
graphql.ConfigureType[int64](reg, graphql.ScalarOfConfig{Scalar: graphql.Int64})
graphql.ConfigureType[uint64](reg, graphql.ScalarOfConfig{Scalar: graphql.Uint64})
graphql.ConfigureType[map[string]interface{}](reg, graphql.ScalarOfConfig{Scalar: graphql.JSONObject})
```

A ready type has its own name and description, so `Name` and `Description`
stay empty. An enum from `TypedEnum[T]`, whose values are of a Go type, must
have the configured Go type as `T`; it is also the way to give each value a
description or a deprecation.

## Derived scalars

Without a ready scalar, the scalar is derived from the Go type, named after it
unless `Name` gives another name:

| Go type | Values |
|---------|--------|
| a type with `MarshalText` and `UnmarshalText`, such as `Point` | strings, through those methods |
| a type defined from a string, boolean, integer or float type, such as `type Money int64` | those of the built-in scalar of its kind, converted to the Go type: an integer type takes the signed 32-bit values of `Int` |

A value that does not fit, such as `300` for a type defined from `int8`, or a
string that `UnmarshalText` rejects, is an error in the operation, and a value
whose `MarshalText` fails serializes as null. Any other type needs a ready
scalar.

## Derived enums

Without a ready enum, `Values` maps the names of the enum to values of the Go
type, which the compiler checks:

```go
graphql.ConfigureType[Status](reg, graphql.EnumOfConfig[Status]{
	Values: map[string]Status{"OPEN": Open, "CLOSED": Closed},
})
```

The Go type must be comparable, so that a value finds its name.

## Which types, and when

Any Go type can be configured, `time.Time` and types defined from basic types
included, so `time.Time` can be a `Date` instead of a `DateTime`. An
`Optional`, and a database null type without a ready scalar, only make a field
optional, so they are refused; the type of their value is configured instead.

A database null type can have a scalar of its own when the scalar is ready,
which keeps the names that older schemas, and the operations of their
clients, use for them, such as `NullString` or `NullUUID`:

```go
graphql.ConfigureType[sql.NullString](reg, graphql.ScalarOfConfig{Scalar: nullStringScalar})
```

The field stays nullable, and the scalar's `Serialize` receives the field's
value as it is declared, the null type itself, valid or not, as the default
resolver gives it to schemas written by hand. `ArgsAs` decodes what the
scalar's `ParseValue` and `ParseLiteral` return: a value of the null type is
stored as it is, and another value, such as the plain string that many such
scalars return for a literal, goes through the null type's `Scan`, as for any
[argument]({{< relref "../resolvers/resolve-functions#typed-arguments-and-sources" >}}).
A scalar derived for a null type, or an enum, is refused: only a ready scalar
says how a null value is written.

As for [nested object types]({{< relref "objects-from-structs#configuring-nested-types" >}}),
a type is configured once, before the types with fields of that type are
derived. A configuration given afterwards is refused and makes those types
invalid, and a type configured as a scalar or enum is not derived as an
object or input object type.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// Money is an amount in cents.
type Money int64

// Point is written as "lat,lng".
type Point struct{ Lat, Lng float64 }

func (p Point) MarshalText() ([]byte, error) {
	return []byte(fmt.Sprintf("%g,%g", p.Lat, p.Lng)), nil
}

func (p *Point) UnmarshalText(text []byte) error {
	_, err := fmt.Sscanf(string(text), "%g,%g", &p.Lat, &p.Lng)
	return err
}

type Status string

const (
	Open   Status = "open"
	Closed Status = "closed"
)

type Store struct {
	Name     string
	Location Point
	Status   Status
	MinOrder Money
	OpenedOn time.Time
}

type MoveArgs struct {
	To Point `gql:"name:to"`
}

func main() {
	reg := graphql.NewTypeRegistry()
	for _, err := range []error{
		graphql.ConfigureType[Money](reg, graphql.ScalarOfConfig{Description: "An amount in cents."}),
		graphql.ConfigureType[Point](reg, graphql.ScalarOfConfig{}),
		graphql.ConfigureType[Status](reg, graphql.EnumOfConfig[Status]{
			Values: map[string]Status{"OPEN": Open, "CLOSED": Closed},
		}),
		graphql.ConfigureType[time.Time](reg, graphql.ScalarOfConfig{Scalar: dateScalar}),
	} {
		if err != nil {
			log.Fatal(err)
		}
	}

	store := &Store{
		Name:     "Downtown",
		Location: Point{45.52, -122.68},
		Status:   Open,
		MinOrder: 1500,
		OpenedOn: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
	}
	storeType := graphql.ObjectOf[Store](reg, graphql.ObjectOfConfig{})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"store": &graphql.Field{
					Type:    storeType,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return store, nil },
				},
			},
		}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name: "Mutation",
			Fields: graphql.Fields{
				"moveStore": &graphql.Field{
					Type: storeType,
					Args: graphql.ArgsOf[MoveArgs](reg),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						args, err := graphql.ArgsAs[MoveArgs](p)
						if err != nil {
							return nil, err
						}
						store.Location = args.To
						return store, nil
					},
				},
			},
		}),
	})
	if err != nil {
		log.Fatal(err)
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation {
		moveStore(to: "45.5,-122.6") { name location status minOrder openedOn }
	}`})
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}

// dateScalar writes a time.Time as a date only.
var dateScalar = graphql.NewScalar(graphql.ScalarConfig{
	Name: "Date",
	Serialize: func(value interface{}) interface{} {
		if t, ok := value.(time.Time); ok {
			return t.Format(time.DateOnly)
		}
		return nil
	},
	ParseValue: func(value interface{}) interface{} {
		if s, ok := value.(string); ok {
			return parseDate(s)
		}
		return nil
	},
	ParseLiteral: func(valueAST ast.Value) interface{} {
		if s, ok := valueAST.(*ast.StringValue); ok {
			return parseDate(s.Value)
		}
		return nil
	},
})

func parseDate(s string) interface{} {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil
	}
	return t
}
```

{{% /details %}}

`Store` has the fields `location: Point!`, `status: Status!`,
`minOrder: Money!` and `openedOn: Date!`, and the argument `to` of
`moveStore` is a `Point!`. Running it prints:

```json
{
  "data": {
    "moveStore": {
      "location": "45.5,-122.6",
      "minOrder": 1500,
      "name": "Downtown",
      "openedOn": "2026-03-01",
      "status": "OPEN"
    }
  }
}
```
