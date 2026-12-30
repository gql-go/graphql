package integration_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

// A document built or edited in Go may leave out a name, which the parser
// never does: whichever it is, validation does not panic.
func TestValidateDocument_WithoutAName(t *testing.T) {
	events, err := graphql.BuildSchema("type Query { a: Int } type Subscription { a(n: Int): Int b: Int }", graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rules := append(append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...),
		graphql.MaxDepthRule(20), graphql.MaxAliasesRule(20), graphql.NoSchemaIntrospectionRule, graphql.NoDeprecatedRule)
	// With a rule of the application, the rules run in visitor.Visit.
	custom := append([]graphql.ValidationRuleFn{func(*graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{}}
	}}, rules...)
	for _, c := range []struct {
		title  string
		names  int
		schema *graphql.Schema
		query  string
	}{
		{"query", 58, testutil.TestSchema, `
			query Q($a: Int = 1, $c: ComplexInput = {requiredField: true}, $if: Boolean = true) @onQuery {
				dog { alias: name @include(if: $if) ...F isHousetrained(atOtherHomes: true) }
				complicatedArgs { intArgField(intArg: $a) complexArgField(complexArg: {requiredField: true, intField: $a}) }
				other: complicatedArgs { other: complexArgField(complexArg: $c) }
				human(id: "1") { ... on Human @skip(if: false) { name } }
				__type(name: "Dog") { fields { type { fields { name } } } }
			}
			fragment F on Dog { name name ...G }
			fragment G on Dog { doesKnowCommand(dogCommand: SIT) }
			subscription S { a: dog { name } }`},
		{"subscription", 22, &events, `
			subscription S($n: Int) { a(n: $n) ...F ... on Subscription { c: b @include(if: true) } }
			fragment F on Subscription { a(n: $n) ...G }
			fragment G on Subscription { d: b }`},
	} {
		parse := func() *ast.Document {
			doc, err := parser.Parse(parser.ParseParams{Source: c.query})
			if err != nil {
				t.Fatal(err)
			}
			return doc
		}
		withoutEachName(t, c.title+", specified rules", c.names, parse, func(doc *ast.Document) { graphql.ValidateDocument(c.schema, doc, nil) })
		withoutEachName(t, c.title+", rules with limits", c.names, parse, func(doc *ast.Document) { graphql.ValidateDocument(c.schema, doc, rules) })
		withoutEachName(t, c.title+", a rule of the application", c.names, parse, func(doc *ast.Document) { graphql.ValidateDocument(c.schema, doc, custom) })
	}
}

// The same for a type system document, alone and as the extension of a schema,
// where the missing name is an error.
func TestValidateSDL_WithoutAName(t *testing.T) {
	const definitions = `
		"A directive." directive @tag(name: String = "a", in: In = {a: 1}) repeatable on OBJECT | ENUM_VALUE | INPUT_FIELD_DEFINITION | ARGUMENT_DEFINITION | SCALAR
		schema { query: Query mutation: Mutation }
		scalar Date @specifiedBy(url: "https://example.com")
		interface Node { id(a: Int): ID }
		interface Named implements Node { id(a: Int): ID name: String }
		type Query implements Node & Named @tag(name: "q", in: {a: 2, b: [RED]}) { id(a: Int): ID name: String @deprecated(reason: "x") f(x: In = {a: 1, b: [BLUE]} @tag): [Result!]! }
		type Mutation { a: Date }
		union Result = Query | Mutation
		enum Color { RED @tag(name: "r") BLUE @deprecated }
		input In { a: Int = 1 @tag b: [Color!] = [RED] c: In }`
	const extensions = `
		extend schema { subscription: Subscription }
		type Subscription { a: Int }
		extend scalar Date @tag(name: "d")
		extend interface Node { more: Int }
		extend type Query @tag { more: Int other(x: In = {a: 3}): Int }
		extend type Mutation implements Extra { extra: Int }
		interface Extra { extra: Int }
		extend union Result = Subscription
		extend enum Color { GREEN }
		extend input In { d: Color = GREEN }`
	schema, err := graphql.BuildSchema(definitions, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		title  string
		names  int
		schema *graphql.Schema
		sdl    string
	}{
		{"definitions", 72, nil, definitions},
		{"definitions and extensions", 105, nil, definitions + extensions},
		{"extensions of a schema", 33, &schema, extensions},
	} {
		withoutEachName(t, c.title, c.names, func() *ast.Document {
			doc, err := parser.ParseSDL(parser.ParseParams{Source: c.sdl})
			if err != nil {
				t.Fatal(err)
			}
			return doc
		}, func(doc *ast.Document) {
			// The uses of what lost its name may give other errors too.
			reported := 0
			result := graphql.ValidateSDL(c.schema, doc, nil)
			for _, err := range result.Errors {
				if strings.HasSuffix(err.Message, " has no name.") || strings.HasSuffix(err.Message, " has a location without a name.") {
					reported++
				}
			}
			if reported != 1 {
				t.Errorf("%s: errors = %v, want one for the missing name", c.title, result.Errors)
			}
		})
	}
}

// withoutEachName calls validate with the document of parse without one of its
// names, for each of the want names in it, and fails for a panic.
func withoutEachName(t *testing.T, title string, want int, parse func() *ast.Document, validate func(*ast.Document)) {
	t.Helper()
	total := len(namesOf(reflect.ValueOf(parse()), nil))
	if total != want {
		t.Fatalf("%s: found %d names in the document, want %d", title, total, want)
	}
	for i := range total {
		doc := parse()
		removed := namesOf(reflect.ValueOf(doc), nil)[i]
		name := removed.Interface().(*ast.Name)
		removed.SetZero()
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: without the name %q at %d: panic: %v", title, name.Value, name.Loc.Start, r)
				}
			}()
			validate(doc)
		}()
	}
}

// namesOf appends the fields of type *ast.Name that v holds to names.
func namesOf(v reflect.Value, names []reflect.Value) []reflect.Value {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return names
		}
		if _, isName := v.Interface().(*ast.Name); isName && v.Kind() == reflect.Pointer {
			return append(names, v)
		}
		if _, isLocation := v.Interface().(*ast.Location); isLocation {
			return names
		}
		return namesOf(v.Elem(), names)
	case reflect.Slice:
		for i := range v.Len() {
			names = namesOf(v.Index(i), names)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			names = namesOf(v.Field(i), names)
		}
	}
	return names
}
