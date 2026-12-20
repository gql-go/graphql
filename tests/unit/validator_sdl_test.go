package unit_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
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
