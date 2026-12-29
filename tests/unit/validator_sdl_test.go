package unit_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

func TestValidateSDLCustomRule(t *testing.T) {
	document, err := parser.ParseSDL(parser.ParseParams{Source: `type Query { x: Int @deprecated }`})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	rule := func(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Directive: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
					called = true
					if context.Directive() != nil || context.InputType() != nil {
						t.Error("SDL rule received executable type information")
					}
					return visitor.ActionNoChange, nil
				}},
			},
		}}
	}
	if result := graphql.ValidateSDL(nil, document, []graphql.ValidationRuleFn{rule}); !result.IsValid || !called {
		t.Fatalf("custom rule was not applied: %+v", result)
	}
}

func TestValidateSDLTypePositionsAndLiterals(t *testing.T) {
	for _, tc := range []struct{ sdl, message string }{
		{`type Query { x(arg: Int = "bad"): Int }`, "Invalid default value"},
		{`directive @tag(count: Int) on OBJECT type Query @tag(count: "bad") { x: Int }`, `Invalid value for directive "@tag"`},
		{`directive @tag on ARGUMENT_DEFINITION input X { x: Int @tag } type Query { x(arg: X): Int }`, "may not be used on INPUT_FIELD_DEFINITION"},
		{`directive @tag on OBJECT type Query @tag { x: Int } extend type Query @tag`, "can only be used once"},
		{`input X { x: Int } type Query { x: X }`, "must have an output type"},
		{`union X = Int type Query { x: X }`, "member must have an object type"},
		{`input X { a: Int b: Int } extend input X @oneOf type Query { x(arg: X = {a: 1, b: 2}): Int }`, "requires one field"},
	} {
		document, err := parser.ParseSDL(parser.ParseParams{Source: tc.sdl})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.ValidateSDL(nil, document, nil)
		if result.IsValid || len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, tc.message) {
			t.Errorf("expected error containing %q, got %v", tc.message, result.Errors)
		}
	}
}

func TestValidateSDLExtensionConflictsWithSchemaField(t *testing.T) {
	schema, err := graphql.BuildSchema(`type Query { x: Int }`, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	document, err := parser.ParseSDL(parser.ParseParams{Source: `extend type Query { x: Int }`})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateSDL(&schema, document, nil)
	if result.IsValid || len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "already exists in the schema") {
		t.Fatalf("unexpected validation result: %+v", result)
	}
}

func TestValidateSDLNilDocument(t *testing.T) {
	result := graphql.ValidateSDL(nil, nil, nil)
	if result.IsValid || len(result.Errors) != 1 || result.Errors[0].Message != "Must provide document" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestValidateSDLExtendedEnumsAndSchemaDirectives(t *testing.T) {
	// Standalone enum extension used in default value.
	doc, err := parser.ParseSDL(parser.ParseParams{Source: `
		enum Color { RED }
		extend enum Color { BLUE }
		type Query { c(color: Color = BLUE): Color }
	`})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.ValidateSDL(nil, doc, nil); !result.IsValid {
		t.Fatalf("expected valid SDL with extended enum default, got %v", result.Errors)
	}

	// Schema with input, enum, interface, union, directive, query/mutation/subscription.
	baseSchema, err := graphql.BuildSchema(`
		directive @filter(f: Filter, list: [Color!]) on OBJECT | FIELD_DEFINITION
		enum Color { RED }
		input Filter { a: Int, c: Color = RED }
		interface Node { id: ID! }
		type Item implements Node { id: ID! }
		union Search = Item
		type Query { item: Item }
		type Mutation { ok: Boolean }
		type Subscription { tick: Int }
	`, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Valid extension using extended input field and extended enum value in a schema directive.
	extDoc, err := parser.ParseSDL(parser.ParseParams{Source: `
		extend enum Color { BLUE }
		extend input Filter { b: String }
		extend type Query @filter(f: { a: 1, b: "x", c: BLUE }, list: [BLUE]) {
			extra(f: Filter = { a: 1, b: "x", c: BLUE }): Search
		}
	`})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.ValidateSDL(&baseSchema, extDoc, nil); !result.IsValid {
		t.Fatalf("expected valid extension SDL, got %v", result.Errors)
	}

	// Extension conflicts with existing schema types, roots, and directives.
	for _, tc := range []struct {
		name string
		sdl  string
		want string
	}{
		{"redefine schema", `schema { query: Query }`, "Cannot define a new schema within a schema extension."},
		{"redefine roots", `extend schema { query: Query mutation: Mutation subscription: Subscription }`, "already defined in the schema"},
		{"redefine type", `type Item { id: ID! }`, "already exists in the schema"},
		{"extend missing type", `extend type Missing { x: Int }`, `Cannot extend type "Missing"`},
		{"wrong extension kind input object", `extend input Item { x: Int }`, `Cannot extend non-input object type "Item"`},
		{"redefine schema directive", `directive @filter(x: Int) on OBJECT extend type Query @filter(f: { a: 1 }) { y: Int }`, `already exists in the schema`},
		{"invalid schema directive arg", `extend type Query @filter(f: { a: "bad" }) { y: Int }`, `Invalid value for directive "@filter"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := parser.ParseSDL(parser.ParseParams{Source: tc.sdl})
			if err != nil {
				t.Fatal(err)
			}
			res := graphql.ValidateSDL(&baseSchema, d, nil)
			if res.IsValid || !strings.Contains(res.Errors[0].Message, tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, res.Errors)
			}
		})
	}
}

type dummyASTType struct{}

func (dummyASTType) GetKind() string       { return "Dummy" }
func (dummyASTType) GetLoc() *ast.Location { return nil }
func (dummyASTType) String() string        { return "Dummy" }

func TestValidateSDLAdditionalRulesAndEdgeCases(t *testing.T) {
	hasError := func(res graphql.ValidationResult, want string) bool {
		for _, e := range res.Errors {
			if strings.Contains(e.Message, want) {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct {
		name string
		sdl  string
		want string
	}{
		{"duplicate type name", `type A { x: Int } type A { y: Int }`, `There can be only one type named "A"`},
		{"duplicate schema def", `schema { query: Q } schema { query: Q } type Q { x: Int }`, "Must provide only one schema definition"},
		{"duplicate root op", `schema { query: Q query: Q } type Q { x: Int }`, "There can be only one query type"},
		{"duplicate argument", `type Query { f(a: Int, a: Int): Int }`, `Argument "Query.f(a:)" can only be defined once`},
		{"implements non-interface", `type Query implements Int { x: Int }`, "must have an interface type"},
		{"unknown directive", `type Query @nope { x: Int }`, `Unknown directive "@nope"`},
		{"unknown directive arg", `type Query @deprecated(nope: 1) { x: Int }`, `Unknown argument "nope" on directive "@deprecated"`},
		{"required list directive arg", `directive @d(a: [Int]!) on OBJECT type Query @d { x: Int }`, `of type "[Int]!" is required`},
		{"non-input default type", `type Query { f(x: Query = 1): Int }`, "must have an input type"},
		{"list type name in error", `type Query { f(x: [Query]): Int }`, "must have an input type"},
		{"extend missing enum with literal", `extend enum Missing { A } type Query { f(x: Int = 1): Int }`, `Cannot extend type "Missing"`},
		{"duplicate directive location", `directive @d on FIELD | FIELD type Query { x: Int }`, `Directive "@d" location "FIELD" can only be defined once.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := parser.ParseSDL(parser.ParseParams{Source: tc.sdl})
			if err != nil {
				t.Fatal(err)
			}
			res := graphql.ValidateSDL(nil, doc, nil)
			if res.IsValid || !hasError(res, tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, res.Errors)
			}
		})
	}

	// Variable inside SDL directive (parsed with legacy parser.Parse).
	varDoc, err := parser.Parse(parser.ParseParams{Source: `directive @tag(x: Int) on OBJECT type Query @tag(x: $v) { a: Int }`})
	if err != nil {
		t.Fatal(err)
	}
	if res := graphql.ValidateSDL(nil, varDoc, nil); res.IsValid || !hasError(res, "cannot contain variables") {
		t.Fatalf("expected variable error, got %v", res.Errors)
	}

	// Non-circular default error must not poison def.visiting for subsequent literals.
	visitDoc, err := parser.ParseSDL(parser.ParseParams{Source: `input A { x: Int = "bad" } type Query { q(ok: A = { x: 1 }, a: A = {}, b: A = {}): Int }`})
	if err != nil {
		t.Fatal(err)
	}
	visitRes := graphql.ValidateSDL(nil, visitDoc, nil)
	if visitRes.IsValid || !hasError(visitRes, "expected a literal of type Int") {
		t.Fatalf("expected literal type error, got %v", visitRes.Errors)
	}
	for _, e := range visitRes.Errors {
		if strings.Contains(e.Message, "circular") {
			t.Fatalf("unexpected false circular default error: %v", visitRes.Errors)
		}
	}

	// Invalid field or oneOf default must not drop subsequent valid input fields.
	for _, tc := range []struct {
		sdl     string
		wantErr string
	}{
		{`input In { bad: Query, good: Int } type Query { f(x: In = { good: 1 }): Int }`, "must have an input type"},
		{`input In @oneOf { a: Int = 1, b: String } type Query { f(x: In = { b: "ok" }): Int }`, ""},
	} {
		doc, err := parser.ParseSDL(parser.ParseParams{Source: tc.sdl})
		if err != nil {
			t.Fatal(err)
		}
		res := graphql.ValidateSDL(nil, doc, nil)
		if tc.wantErr != "" && !hasError(res, tc.wantErr) {
			t.Fatalf("expected error containing %q, got %v", tc.wantErr, res.Errors)
		}
		for _, e := range res.Errors {
			if strings.Contains(e.Message, "unknown input field") {
				t.Fatalf("valid field was dropped: %v", res.Errors)
			}
		}
	}

	// Synthetic AST nodes with missing optional names/definitions do not panic.
	synthDoc := ast.NewDocument(&ast.Document{
		Definitions: []ast.Node{
			ast.NewTypeExtensionDefinition(&ast.TypeExtensionDefinition{Definition: nil}),
			ast.NewDirectiveDefinition(&ast.DirectiveDefinition{Name: nil}),
			ast.NewDirectiveDefinition(&ast.DirectiveDefinition{
				Name: ast.NewName(&ast.Name{Value: "nilArg"}),
				Arguments: []*ast.InputValueDefinition{
					ast.NewInputValueDefinition(&ast.InputValueDefinition{
						Name: ast.NewName(&ast.Name{Value: "a"}),
						Type: ast.NewNonNull(&ast.NonNull{Type: dummyASTType{}}),
					}),
					ast.NewInputValueDefinition(&ast.InputValueDefinition{
						Name: ast.NewName(&ast.Name{Value: "b"}),
						Type: ast.NewNamed(&ast.Named{Name: ast.NewName(&ast.Name{Value: "Int"})}),
					}),
				},
			}),
			ast.NewObjectDefinition(&ast.ObjectDefinition{
				Name: nil,
				Directives: []*ast.Directive{
					ast.NewDirective(&ast.Directive{
						Name: ast.NewName(&ast.Name{Value: "nilArg"}),
						Arguments: []*ast.Argument{
							ast.NewArgument(&ast.Argument{Name: ast.NewName(&ast.Name{Value: "b"}), Value: nil}),
						},
					}),
				},
				Fields: []*ast.FieldDefinition{
					ast.NewFieldDefinition(&ast.FieldDefinition{
						Name:      nil,
						Type:      dummyASTType{},
						Arguments: []*ast.InputValueDefinition{ast.NewInputValueDefinition(&ast.InputValueDefinition{Name: nil, Type: nil})},
					}),
				},
			}),
		},
	})
	_ = graphql.ValidateSDL(nil, synthDoc, nil)
}

func TestValidateSDLErrorLimits(t *testing.T) {
	// Exercise context.aborted exits across SDL rules (>100 errors).
	cases := []string{
		strings.Repeat("{ a } ", 105),
		"type Query { " + strings.Repeat("a: Int ", 105) + " }",
		"interface I { " + strings.Repeat("a: Int ", 105) + " }",
		"input In { " + strings.Repeat("a: Int ", 105) + " }",
		"enum E { " + strings.Repeat("A ", 105) + " }",
		"type Query { f(" + strings.Repeat("a: Int ", 105) + "): Int }",
		"schema { " + strings.Repeat("query: Query ", 105) + " } type Query { a: Int }",
		"directive @d on " + strings.Repeat("NOPE | ", 104) + "NOPE",
		strings.Repeat("type A { x: Int } ", 105),
		"union U = " + strings.Repeat("Int | ", 104) + "Int",
		"directive @d(a: Int) on OBJECT type Query @d(" + func() string {
			var b strings.Builder
			for i := range 105 {
				fmt.Fprintf(&b, "x%d: 1 ", i)
			}
			return b.String()
		}() + ") { a: Int }",
		"directive @d(" + func() string {
			var b strings.Builder
			for i := range 105 {
				fmt.Fprintf(&b, "x%d: Int! ", i)
			}
			return b.String()
		}() + ") on OBJECT type Query @d { a: Int }",
		"directive @d(" + func() string {
			var b strings.Builder
			for i := range 105 {
				fmt.Fprintf(&b, "x%d: Int ", i)
			}
			return b.String()
		}() + ") on OBJECT type Query @d(" + func() string {
			var b strings.Builder
			for i := range 105 {
				fmt.Fprintf(&b, "x%d: \"bad\" ", i)
			}
			return b.String()
		}() + ") { a: Int }",
	}
	for i, sdl := range cases {
		doc, err := parser.ParseSDL(parser.ParseParams{Source: sdl})
		if err != nil {
			t.Fatalf("case %d parse failed: %v", i, err)
		}
		res := graphql.ValidateSDL(nil, doc, nil)
		if res.IsValid || len(res.Errors) != 101 || !strings.Contains(res.Errors[100].Message, "Validation aborted") {
			t.Fatalf("case %d expected 100 errors plus abort sentinel, got %d errors: %v", i, len(res.Errors), res.Errors)
		}
	}
}

// A node without a name is reported with its kind, once for each, also when no
// default value or directive makes the rules build the types.
func TestValidateSDL_ReportsNodesWithoutAName(t *testing.T) {
	doc, err := parser.ParseSDL(parser.ParseParams{Source: `
		directive @tag on ENUM | OBJECT
		type Query { a: Color }
		enum Color { RED BLUE }`})
	if err != nil {
		t.Fatal(err)
	}
	directive := doc.Definitions[0].(*ast.DirectiveDefinition)
	directive.Locations[1] = nil
	query := doc.Definitions[1].(*ast.ObjectDefinition)
	query.Fields[0].Name = nil
	color := doc.Definitions[2].(*ast.EnumDefinition)
	color.Values[0].Name = nil
	color.Values[1].Name = nil
	result := graphql.ValidateSDL(nil, doc, nil)
	var messages []string
	for _, err := range result.Errors {
		messages = append(messages, err.Message)
	}
	want := []string{
		`Directive "@tag" has a location without a name.`,
		"FieldDefinition has no name.",
		"EnumValueDefinition has no name.",
		"EnumValueDefinition has no name.",
	}
	if !reflect.DeepEqual(messages, want) {
		t.Errorf("errors = %q, want %q", messages, want)
	}
	if locations := result.Errors[1].Locations; len(locations) != 1 || locations[0].Line != 3 {
		t.Errorf("locations = %v, want the line of the field", locations)
	}
}

// The nodes without a name count for the limit of errors.
func TestValidateSDL_NodesWithoutANameUpToTheLimit(t *testing.T) {
	for _, c := range []struct {
		directive, enum string
		remove          func(doc *ast.Document)
		want            string
	}{
		{"ENUM", strings.Repeat("A ", 300), func(doc *ast.Document) {
			for _, value := range doc.Definitions[2].(*ast.EnumDefinition).Values {
				value.Name = nil
			}
		}, "EnumValueDefinition has no name."},
		{strings.Repeat("| ENUM ", 300), "A", func(doc *ast.Document) {
			clear(doc.Definitions[0].(*ast.DirectiveDefinition).Locations)
		}, `Directive "@tag" has a location without a name.`},
	} {
		doc, err := parser.ParseSDL(parser.ParseParams{Source: "directive @tag on " + c.directive + " type Query { a: Color } enum Color { " + c.enum + "}"})
		if err != nil {
			t.Fatal(err)
		}
		c.remove(doc)
		result := graphql.ValidateSDL(nil, doc, nil)
		if len(result.Errors) != 101 {
			t.Fatalf("%d errors, want 100 and the one of the limit", len(result.Errors))
		}
		for _, err := range result.Errors[:100] {
			if err.Message != c.want {
				t.Fatalf("error %q, want %q", err.Message, c.want)
			}
		}
	}
}
