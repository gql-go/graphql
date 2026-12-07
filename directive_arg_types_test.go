package graphql_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

func TestNewSchema_IncludesTheTypesOfDirectiveArguments(t *testing.T) {
	caseEnum := graphql.NewEnum(graphql.EnumConfig{Name: "Case", Values: graphql.EnumValueConfigMap{
		"UPPER": {Value: "upper"}, "LOWER": {Value: "lower"},
	}})
	options := graphql.NewInputObject(graphql.InputObjectConfig{Name: "FormatOptions", Fields: graphql.InputObjectConfigFieldMap{
		"case": {Type: caseEnum},
	}})
	format := graphql.NewDirective(graphql.DirectiveConfig{
		Name:      "format",
		Locations: []string{graphql.DirectiveLocationField},
		Args: graphql.FieldConfigArgument{
			"length":  {Type: graphql.NewNonNull(graphql.Int)},
			"options": {Type: options},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return "Earthsea", nil
			}},
		}}),
		Directives: append(graphql.SpecifiedDirectives, format),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Int", "FormatOptions", "Case"} {
		if schema.Type(name) == nil {
			t.Errorf("Schema.Type(%q) = nil, want the directive argument type", name)
		}
	}

	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query ($n: Int!, $o: FormatOptions) { title @format(length: $n, options: $o) }`,
		VariableValues: map[string]interface{}{"n": 5, "o": map[string]interface{}{"case": "UPPER"}},
	})
	if len(result.Errors) != 0 {
		t.Errorf("variables of directive argument types: errors %v", result.Errors)
	}

	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __schema { types { name } } }`})
	var names []string
	for _, ty := range result.Data.(map[string]interface{})["__schema"].(map[string]interface{})["types"].([]interface{}) {
		names = append(names, ty.(map[string]interface{})["name"].(string))
	}
	listed := strings.Join(names, ",")
	for _, name := range []string{"Int", "FormatOptions", "Case"} {
		if !strings.Contains(","+listed+",", ","+name+",") {
			t.Errorf("introspection types %v do not list %s", names, name)
		}
	}
}

func TestNewSchema_RejectsADirectiveArgumentTypeWithATakenName(t *testing.T) {
	other := graphql.NewEnum(graphql.EnumConfig{Name: "Case", Values: graphql.EnumValueConfigMap{"A": {}}})
	directiveCase := graphql.NewEnum(graphql.EnumConfig{Name: "Case", Values: graphql.EnumValueConfigMap{"B": {}}})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"c": &graphql.Field{Type: other},
		}}),
		Directives: append(graphql.SpecifiedDirectives, graphql.NewDirective(graphql.DirectiveConfig{
			Name:      "d",
			Locations: []string{graphql.DirectiveLocationField},
			Args:      graphql.FieldConfigArgument{"c": {Type: directiveCase}},
		})),
	})
	if err == nil || !strings.Contains(err.Error(), "Case") {
		t.Errorf("NewSchema error = %v, want one about the duplicate type Case", err)
	}
}
