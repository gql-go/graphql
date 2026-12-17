package unit_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// ResolveSchemaCoordinate finds each kind of element, returns nil for a
// member that does not exist, and an error when the coordinate is invalid
// or what holds the member does not exist, with graphql-js's messages.
func TestResolveSchemaCoordinate(t *testing.T) {
	color := graphql.NewEnum(graphql.EnumConfig{Name: "Color", Values: graphql.EnumValueConfigMap{"RED": {Value: 1}}})
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{"color": {Type: color}}})
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{
		"id": {Type: graphql.ID, Args: graphql.FieldConfigArgument{"format": {Type: graphql.String}}},
	}})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{"title": {Type: graphql.String}}})
	union := graphql.NewUnion(graphql.UnionConfig{Name: "Any", Types: []*graphql.Object{book}, ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return book }})
	tag := graphql.NewDirective(graphql.DirectiveConfig{Name: "tag", Locations: []string{graphql.DirectiveLocationField}, Args: graphql.FieldConfigArgument{
		"name": {Type: graphql.String},
	}})
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"books": {Type: graphql.String, Args: graphql.FieldConfigArgument{"filter": {Type: filter}}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:      query,
		Types:      []graphql.Type{node, union},
		Directives: append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), tag),
	})
	if err != nil {
		t.Fatal(err)
	}
	describe := func(e *graphql.SchemaElement) string {
		if e == nil {
			return "nil"
		}
		parts := []string{string(e.Kind)}
		if e.Type != nil {
			parts = append(parts, e.Type.Name())
		}
		if e.Field != nil {
			parts = append(parts, "field "+e.Field.Name)
		}
		if e.InputField != nil {
			parts = append(parts, "input field "+e.InputField.Name())
		}
		if e.EnumValue != nil {
			parts = append(parts, "enum value "+e.EnumValue.Name)
		}
		if e.Argument != nil {
			parts = append(parts, "argument "+e.Argument.Name())
		}
		if e.Directive != nil {
			parts = append(parts, "directive "+e.Directive.Name)
		}
		return strings.Join(parts, " ")
	}
	for coordinate, want := range map[string]string{
		"Query":                 "NamedType Query",
		"Unknown":               "nil",
		"__Type":                "NamedType __Type",
		"Query.books":           "Field Query field books",
		"Query.unknown":         "nil",
		"Query.__typename":      "nil",
		"Node.id":               "Field Node field id",
		"Filter.color":          "InputField Filter input field color",
		"Filter.unknown":        "nil",
		"Color.RED":             "EnumValue Color enum value RED",
		"Color.BLUE":            "nil",
		"Query.books(filter:)":  "FieldArgument Query field books argument filter",
		"Node.id(format:)":      "FieldArgument Node field id argument format",
		"Query.books(unknown:)": "nil",
		"@tag":                  "Directive directive tag",
		"@deprecated":           "Directive directive deprecated",
		"@unknown":              "nil",
		"@tag(name:)":           "DirectiveArgument argument name directive tag",
		"@tag(unknown:)":        "nil",
		"Unknown.field":         `error Expected "Unknown" to be defined as a type in the schema.`,
		"String.field":          `error Expected "String" to be an Enum, Input Object, Object or Interface type.`,
		"Any.field":             `error Expected "Any" to be an Enum, Input Object, Object or Interface type.`,
		"Unknown.f(a:)":         `error Expected "Unknown" to be defined as a type in the schema.`,
		"Filter.color(a:)":      `error Expected "Filter" to be an object type or interface type.`,
		"Query.unknown(a:)":     `error Expected "unknown" to exist as a field of type "Query" in the schema.`,
		"@unknown(a:)":          `error Expected "unknown" to be defined as a directive in the schema.`,
		"Query.":                "error Syntax Error GraphQL (1:7) Expected Name, found EOF",
	} {
		element, err := graphql.ResolveSchemaCoordinate(&schema, coordinate)
		got := describe(element)
		if err != nil {
			got = "error " + err.Error()
			if element != nil {
				got += " with an element"
			}
		}
		if strings.HasPrefix(want, "error Syntax") && strings.HasPrefix(got, want) {
			got = want
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", coordinate, got, want)
		}
	}
}

// ResolveASTSchemaCoordinate rejects a nil coordinate or node, and resolves one
// built by hand.
func TestResolveASTSchemaCoordinate_Nil(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.String}}})})
	if err != nil {
		t.Fatal(err)
	}
	for _, coordinate := range []ast.SchemaCoordinate{
		nil,
		(*ast.TypeCoordinate)(nil),
		(*ast.MemberCoordinate)(nil),
		(*ast.ArgumentCoordinate)(nil),
		(*ast.DirectiveCoordinate)(nil),
		(*ast.DirectiveArgumentCoordinate)(nil),
	} {
		if element, err := graphql.ResolveASTSchemaCoordinate(&schema, coordinate); element != nil || err == nil {
			t.Errorf("%T: got %v, %v", coordinate, element, err)
		}
	}
	// A coordinate built by hand without a name names nothing.
	if element, err := graphql.ResolveASTSchemaCoordinate(&schema, ast.NewTypeCoordinate(nil)); element != nil || err != nil {
		t.Errorf("no name: got %v, %v", element, err)
	}
}
