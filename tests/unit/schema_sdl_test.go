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
		`type Book { title: String } type Film { director: String } union Result = Book | Film type Query { result: Result }`,
		graphql.BuildSchemaOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		root map[string]interface{}
		want map[string]interface{}
	}{
		{"book", map[string]interface{}{"__typename": "Book", "title": "GraphQL"}, map[string]interface{}{"title": "GraphQL"}},
		{"film", map[string]interface{}{"__typename": "Film", "director": "Wachowski"}, map[string]interface{}{"director": "Wachowski"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := graphql.Do(graphql.Params{
				Schema: schema, RequestString: `{ result { ... on Book { title } ... on Film { director } } }`,
				RootObject: map[string]interface{}{"result": tc.root},
			})
			want := &graphql.Result{Data: map[string]interface{}{"result": tc.want}}
			if !testutil.EqualResults(want, result) {
				t.Fatalf("unexpected execution result: %v", testutil.Diff(want, result))
			}
		})
	}
}

func TestBuildSchemaCustomScalarDefaults(t *testing.T) {
	schema, err := graphql.BuildSchema(
		`scalar Decimal directive @d(value: Decimal) on OBJECT type Query @d(value: 1e309) { decimal(value: Decimal = 1e309): String }`,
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
		{"empty object braces", `type Query {}`, "Unexpected empty"},
		{"empty object", `type Query`, "fields"},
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

	intro := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		q: __type(name: "Query") { fields { args { name defaultValue } } }
		f: __type(name: "Filter") { inputFields { name defaultValue } }
	}`})
	wantIntro := &graphql.Result{Data: map[string]interface{}{
		"q": map[string]interface{}{"fields": []interface{}{map[string]interface{}{
			"args": []interface{}{
				map[string]interface{}{"name": "filter", "defaultValue": "{name: null}"},
				map[string]interface{}{"name": "name", "defaultValue": "null"},
			},
		}}},
		"f": map[string]interface{}{"inputFields": []interface{}{
			map[string]interface{}{"name": "name", "defaultValue": "null"},
		}},
	}}
	if !testutil.EqualResults(wantIntro, intro) {
		t.Fatalf("unexpected introspection result: %v", testutil.Diff(wantIntro, intro))
	}
	if got, err := graphql.InputValueType.Fields()["isDeprecated"].Resolve(graphql.ResolveParams{}); err != nil || got != false {
		t.Fatalf("unexpected nil-source isDeprecated: %v, %v", got, err)
	}
}

func TestBuildSchemaFallbackScalarLiteralsAndValues(t *testing.T) {
	schema, err := graphql.BuildSchema(`
		scalar Any
		type Query {
			s(v: Any = "hi"): Any
			b(v: Any = true): Any
			e(v: Any = FOO): Any
			i(v: Any = 42): Any
			big(v: Any = 99999999999999999999999999999): Any
			f(v: Any = 1.5): Any
			l(v: Any = [1, "a"]): Any
			o(v: Any = { a: 1 }): Any
			v(v: Any): Any
		}
	`, graphql.BuildSchemaOptions{
		Fields: map[string]map[string]graphql.SDLFieldResolver{"Query": {
			"f": {Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil }},
			"v": {Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["v"], nil }},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query($x: Any) { f v(v: $x) }`,
		VariableValues: map[string]interface{}{"x": 2.5},
	})
	want := &graphql.Result{Data: map[string]interface{}{"f": 1.5, "v": 2.5}}
	if !testutil.EqualResults(want, res) {
		t.Fatalf("unexpected result: %v", testutil.Diff(want, res))
	}
	anyScalar := schema.Type("Any").(*graphql.Scalar)
	if got := anyScalar.ParseLiteral(&ast.FloatValue{Value: "1e309"}); got != nil {
		t.Fatalf("expected nil for overflow float, got %v", got)
	}
	if got := anyScalar.ParseLiteral(&ast.Variable{Name: ast.NewName(&ast.Name{Value: "x"})}); got != nil {
		t.Fatalf("expected nil for variable literal, got %v", got)
	}
}

func TestBuildSchemaInputObjectLiteralsAndErrors(t *testing.T) {
	// Populated object literal, list literal, and cached checkInputFields across two args.
	schema, err := graphql.BuildSchema(`
		input Item { a: Int! b: String = "def" c: String = null }
		type Query {
			items(first: Item = { a: 1 }, second: Item = { a: 2, b: "x" }, list: [Int] = [1, 2]): Int
		}
	`, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if schema.QueryType() == nil {
		t.Fatal("missing query type")
	}

	for _, tc := range []struct {
		name string
		sdl  string
		want string
	}{
		{"null for non-null", `type Query { f(x: Int! = null): Int }`, "expected Int!, found null"},
		{"list element error", `type Query { f(x: [Int] = [1, "bad"]): Int }`, "expected a literal of type Int"},
		{"unknown input field", `input A { a: Int } type Query { f(x: A = { b: 1 }): Int }`, "unknown input field A.b"},
		{"input field literal error", `input A { a: Int } type Query { f(x: A = { a: "bad" }): Int }`, "expected a literal of type Int"},
		{"oneOf null field", `input A @oneOf { a: Int } type Query { f(x: A = { a: null }): Int }`, "must not be null"},
		{"missing required input field", `input A { a: Int! } type Query { f(x: A = {}): Int }`, "required input field A.a was not provided"},
		{"built-in scalar collision", `type Int { x: Int } type Query { a: Int }`, `Cannot define built-in scalar "Int"`},
		{"reserved enum value", `enum E { true } type Query { e: E }`, `cannot be named "true"`},
		{"duplicate interface", `interface I { a: Int } type Query implements I & I { a: Int }`, "can implement I only once"},
		{"duplicate interface on interface", `interface I { a: Int } interface J implements I & I { a: Int } type Query { a: Int }`, "can implement I only once"},
		{"duplicate union member", `type A { a: Int } union U = A | A type Query { u: U }`, "can include A only once"},
		{"non-distinct roots", `schema { query: Q mutation: Q } type Q { a: Int }`, "must be distinct"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := graphql.BuildSchema(tc.sdl, graphql.BuildSchemaOptions{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestBuildSchemaOptionsAndResolverErrors(t *testing.T) {
	// Built-in scalar redeclaration and Subscription root + IsTypeOf fallback.
	type book struct{ Title string }
	schema, err := graphql.BuildSchema(`
		scalar Int
		schema { query: Query subscription: Sub }
		type Book { title: String }
		union Result = Book
		type Query { result: Result }
		type Sub { tick: Int }
	`, graphql.BuildSchemaOptions{
		IsTypeOf: map[string]graphql.IsTypeOfFn{
			"Book": func(p graphql.IsTypeOfParams) bool {
				_, ok := p.Value.(book)
				return ok
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if schema.SubscriptionType().Name() != "Sub" {
		t.Fatalf("unexpected subscription root: %v", schema.SubscriptionType())
	}
	res := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ result { ... on Book { title } } }`,
		RootObject:    map[string]interface{}{"result": book{Title: "Go"}},
	})
	want := &graphql.Result{Data: map[string]interface{}{"result": map[string]interface{}{"title": "Go"}}}
	if !testutil.EqualResults(want, res) {
		t.Fatalf("unexpected result: %v", testutil.Diff(want, res))
	}

	// Custom scalar panicking in ParseLiteral, rejecting input/arg/directive defaults, and invalid ScalarConfig.
	panicScalar := graphql.ScalarConfig{
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { panic("boom") },
	}
	rejectScalar := graphql.ScalarConfig{
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	}
	for _, tc := range []struct {
		name string
		sdl  string
		opts graphql.BuildSchemaOptions
		want string
	}{
		{"unknown object in Fields", `type Query { x: Int }`, graphql.BuildSchemaOptions{Fields: map[string]map[string]graphql.SDLFieldResolver{"Missing": {}}}, `unknown object "Missing"`},
		{"introspection object in Fields", `type Query { x: Int }`, graphql.BuildSchemaOptions{Fields: map[string]map[string]graphql.SDLFieldResolver{"__Schema": {}}}, `unknown object "__Schema"`},
		{"unknown field in Fields", `type Query { x: Int }`, graphql.BuildSchemaOptions{Fields: map[string]map[string]graphql.SDLFieldResolver{"Query": {"nope": {}}}}, `unknown field Query.nope`},
		{"unknown ResolveTypes", `type Query { x: Int }`, graphql.BuildSchemaOptions{ResolveTypes: map[string]graphql.ResolveTypeFn{"Query": func(graphql.ResolveTypeParams) *graphql.Object { return nil }}}, `unknown interface or union "Query"`},
		{"unknown IsTypeOf", `type Query { x: Int }`, graphql.BuildSchemaOptions{IsTypeOf: map[string]graphql.IsTypeOfFn{"__Schema": func(graphql.IsTypeOfParams) bool { return false }}}, `unknown object "__Schema"`},
		{"unknown Scalars", `type Query { x: Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"Missing": rejectScalar}}, `unknown custom scalar "Missing"`},
		{"builtin in Scalars", `type Query { x: Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"Int": rejectScalar}}, `unknown custom scalar "Int"`},
		{"invalid ScalarConfig", `scalar S type Query { x: S }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"S": {}}}, "serialize"},
		{"panic in ParseLiteral", `scalar S type Query { x(a: S = "v"): Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"S": panicScalar}}, "boom"},
		{"input default rejected by custom scalar", `scalar S input In { a: S = "v" } type Query { x(i: In): Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"S": rejectScalar}}, "default value of In.a"},
		{"nested input default rejected by custom scalar", `scalar S input A { b: B = {} } input B { s: S = "v" } type Query { x(a: A): Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"S": rejectScalar}}, "default value of B.s"},
		{"interface field arg default rejected by custom scalar", `scalar S interface I { f(a: S = "v"): Int } type Query { x: Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"S": rejectScalar}}, "default value of I.f(a:)"},
		{"directive arg default rejected by custom scalar", `scalar S directive @d(a: S = "v") on OBJECT type Query { x: Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"S": rejectScalar}}, "default value of @d(a:)"},
		{"applied directive arg rejected by custom scalar", `scalar S directive @d(a: S) on OBJECT type Query @d(a: "v") { x: Int }`, graphql.BuildSchemaOptions{Scalars: map[string]graphql.ScalarConfig{"S": rejectScalar}}, "directive @d(a:)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := graphql.BuildSchema(tc.sdl, tc.opts); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
