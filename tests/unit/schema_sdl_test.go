package unit_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/testutil"
)

func TestBuildSchema(t *testing.T) {
	const sdl = `
		"Root description"
		schema { query: Root }
		directive @tag(value: String!) repeatable on | OBJECT
		scalar Date
		extend scalar Date @specifiedBy(url: "https://example.com/date")
		interface Node
		extend interface Node { id: ID! }
		type Book implements Node @tag(value: "primary") @tag(value: "book") { id: ID! }
		extend type Book { title: String! }
		type Film { title: String }
		union Media = Book
		extend union Media = Film
		enum Format { PRINT }
		extend enum Format { DIGITAL @deprecated }
		input Options { format: Format = PRINT }
		extend input Options { aliases: [String!] = "default" }
		type Root { media(options: Options = {}): [Media!]! }
	`
	schema, err := graphql.BuildSchema(sdl, graphql.BuildSchemaOptions{
		Fields: map[string]map[string]graphql.SDLFieldResolver{
			"Root": {
				"media": {Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return []interface{}{map[string]interface{}{"title": p.Args["options"].(map[string]interface{})["aliases"].([]interface{})[0]}}, nil
				}},
			},
		},
		ResolveTypes: map[string]graphql.ResolveTypeFn{
			"Media": func(p graphql.ResolveTypeParams) *graphql.Object {
				return p.Info.Schema.Type("Book").(*graphql.Object)
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if schema.Description() != "Root description" || schema.Type("Date").(*graphql.Scalar).SpecifiedByURL() != "https://example.com/date" {
		t.Fatalf("schema metadata was lost")
	}
	if !schema.Directive("tag").IsRepeatable || !schema.IsPossibleType(schema.Type("Media").(*graphql.Union), schema.Type("Film").(*graphql.Object)) {
		t.Fatal("directive repeatability or union extension was lost")
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ media { ... on Book { title } } }`})
	want := &graphql.Result{Data: map[string]interface{}{
		"media": []interface{}{map[string]interface{}{"title": "default"}},
	}}
	if !testutil.EqualResults(want, result) {
		t.Fatalf("unexpected execution result: %v", testutil.Diff(want, result))
	}
}

func TestBuildSchemaRootExtension(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`schema { query: Read }
		extend schema { mutation: Write }
		type Read { x: Int }
		type Write { y: Int }`,
		graphql.BuildSchemaOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if schema.QueryType().Name() != "Read" || schema.MutationType().Name() != "Write" {
		t.Fatalf("unexpected roots %v and %v", schema.QueryType(), schema.MutationType())
	}
}

func TestBuildSchemaSpecifiedDirectiveDefinition(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`directive @deprecated repeatable on FIELD_DEFINITION
		type Query { x: Int @deprecated @deprecated }`,
		graphql.BuildSchemaOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !schema.Directive("deprecated").IsRepeatable {
		t.Fatal("explicit directive definition was lost")
	}
}

func TestBuildSchemaDefaultTypeResolver(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`type Book { title: String } union Result = Book type Query { result: Result }`,
		graphql.BuildSchemaOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: `{ result { ... on Book { title } } }`,
		RootObject: map[string]interface{}{"result": map[string]interface{}{"__typename": "Book", "title": "GraphQL"}},
	})
	want := &graphql.Result{Data: map[string]interface{}{"result": map[string]interface{}{"title": "GraphQL"}}}
	if !testutil.EqualResults(want, result) {
		t.Fatalf("unexpected execution result: %v", testutil.Diff(want, result))
	}
}

func TestBuildSchemaCustomScalarDefaults(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`scalar Decimal type Query { decimal(value: Decimal = 1e309): String }`,
		graphql.BuildSchemaOptions{
			Scalars: map[string]graphql.ScalarConfig{"Decimal": {
				Serialize:  func(value interface{}) interface{} { return value },
				ParseValue: func(value interface{}) interface{} { return value },
				ParseLiteral: func(node ast.Value) interface{} {
					if value, ok := node.(*ast.FloatValue); ok {
						return value.Value
					}
					return nil
				},
			}},
			Fields: map[string]map[string]graphql.SDLFieldResolver{"Query": {
				"decimal": {Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Args["value"], nil
				}},
			}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ decimal }`})
	want := &graphql.Result{Data: map[string]interface{}{"decimal": "1e309"}}
	if !testutil.EqualResults(want, result) {
		t.Fatalf("unexpected execution result: %v", testutil.Diff(want, result))
	}
}

func TestBuildSchemaFallbackScalarSerialization(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`scalar Value type Query { compound: Value infinite: Value string: Value }`,
		graphql.BuildSchemaOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: `{ compound infinite string }`,
		RootObject: map[string]interface{}{
			"compound": map[string]interface{}{"a": 1}, "infinite": math.Inf(1), "string": "text",
		},
	})
	if _, err := json.Marshal(result); err != nil {
		t.Fatal(err)
	}
	want := &graphql.Result{Data: map[string]interface{}{"compound": nil, "infinite": nil, "string": "text"}}
	if !testutil.EqualResults(want, result) {
		t.Fatalf("unexpected execution result: %v", testutil.Diff(want, result))
	}
}

func TestBuildSchemaInvalid(t *testing.T) {
	for _, tc := range []struct {
		name string
		sdl  string
		want string
	}{
		{"executable definitions", `type Query { x: Int } { x }`, "cannot contain executable definitions"},
		{"duplicate directive", `directive @tag on OBJECT directive @tag on FIELD type Query { x: Int }`, "one directive named"},
		{"duplicate extension field", `type Query { x: Int } extend type Query { x: String }`, "can only be defined once"},
		{"empty object extension", `type Query { x: Int } extend type Query {}`, "Unexpected empty"},
		{"empty object", `type Query {}`, "fields"},
		{"empty interface", `type Query { x: Empty } interface Empty`, "fields"},
		{"empty input object", `type Query { x(arg: Empty): Int } input Empty`, "fields"},
		{"empty union", `type Query { x: Empty } union Empty`, "Union"},
		{"duplicate enum extension value", `type Query { x: E } enum E { A } extend enum E { A }`, "can only be defined once"},
		{"wrong extension kind", `type Query { x: Int } extend enum Query { A }`, "Cannot extend non-enum"},
		{"unknown type", `type Query { x: Missing }`, `Unknown type "Missing"`},
		{"wrong input type", `type Query { x(x: Query): Int }`, "must have an input type"},
		{"non-object implicit root", `type Query { x: Int } scalar Mutation`, "implicit schema root Mutation must be an object type"},
		{"reserved field name", `type Query { __private: String }`, "reserved by GraphQL introspection"},
		{"wrong directive location", `type Query @include(if: true) { x: Int }`, "may not be used on OBJECT"},
		{"unknown directive location", `directive @tag on NOWHERE type Query { x: Int }`, "Unknown directive location"},
		{"required directive argument", `scalar Date @specifiedBy type Query { x: Date }`, `"url" of type "String!" is required`},
		{"invalid directive argument", `scalar Date @specifiedBy(url: 12) type Query { x: Date }`, `Invalid value for directive "@specifiedBy"`},
		{"invalid default", `type Query { x(n: Int = "bad"): Int }`, "expected a literal of type Int"},
		{"invalid oneOf default", `input X @oneOf { a: Int = null } type Query { x(x: X): Int }`, "cannot have a default value"},
		{"circular default", `input X { x: X = {} } type Query { x(x: X): Int }`, "has a circular default value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := graphql.BuildSchema(tc.sdl, graphql.BuildSchemaOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestBuildSchemaDeprecation(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`input Filter { name: String @deprecated(reason: "") }
		type Query { count(filter: Filter @deprecated(reason: null)): Int @deprecated(reason: null) }`,
		graphql.BuildSchemaOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		root: __type(name: "Query") {
			fields(includeDeprecated: true) {
				isDeprecated deprecationReason
				args(includeDeprecated: true) { isDeprecated deprecationReason }
			}
		}
		filter: __type(name: "Filter") {
			inputFields(includeDeprecated: true) { isDeprecated deprecationReason }
		}
	}`})
	want := &graphql.Result{Data: map[string]interface{}{
		"root": map[string]interface{}{"fields": []interface{}{map[string]interface{}{
			"isDeprecated": true, "deprecationReason": nil,
			"args": []interface{}{map[string]interface{}{"isDeprecated": true, "deprecationReason": nil}},
		}}},
		"filter": map[string]interface{}{"inputFields": []interface{}{
			map[string]interface{}{"isDeprecated": true, "deprecationReason": ""},
		}},
	}}
	if !testutil.EqualResults(want, result) {
		t.Fatalf("unexpected execution result: %v", testutil.Diff(want, result))
	}
}

func TestBuildSchemaNullDefaults(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`input Filter { name: String = null }
		type Query { count(name: String = null, filter: Filter = {}): Int }`,
		graphql.BuildSchemaOptions{
			Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
			Fields: map[string]map[string]graphql.SDLFieldResolver{"Query": {
				"count": {Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					filter := p.Args["filter"].(map[string]interface{})
					name, namePresent := p.Args["name"]
					field, fieldPresent := filter["name"]
					if !namePresent || name != nil || !fieldPresent || field != nil {
						t.Errorf("explicit null defaults were not preserved: %#v", p.Args)
					}
					return len(p.Args) + len(filter), nil
				}},
			}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ count }`})
	want := &graphql.Result{Data: map[string]interface{}{"count": 3}}
	if !testutil.EqualResults(want, result) {
		t.Fatalf("unexpected execution result: %v", testutil.Diff(want, result))
	}
}
