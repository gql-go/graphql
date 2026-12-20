package graphql

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

type unknownSDLDef struct {
	ast.TypeDefinition
}

func (unknownSDLDef) GetName() *ast.Name               { return ast.NewName(&ast.Name{Value: "X"}) }
func (unknownSDLDef) GetDescription() *ast.StringValue { return nil }

func TestBuildSDLSchemaInternalErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		sdl  string
		want string
	}{
		{"non-input field in input object", `type Q { a: Int } input In { x: Q }`, "must have an input type"},
		{"non-input field arg", `type Q { a(x: Q): Int }`, "must have an input type"},
		{"non-interface implements", `type A { x: Int } type Q implements A { x: Int }`, "can only implement interface types"},
		{"non-output field type", `input In { a: Int } type Q { x: In }`, "must have an output type"},
		{"non-object union member", `scalar S union U = S type Q { u: U }`, "must be an object type"},
		{"non-object explicit root", `scalar S schema { query: S }`, "must be an object type"},
		{"reserved type name", `type Int { x: Int } type Q { a: Int }`, `cannot define reserved type "Int"`},
		{"missing required input field", `input A { a: Int! } type Q { f(x: A = {}): Int }`, "required input field A.a was not provided"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := parser.ParseSDL(parser.ParseParams{Source: tc.sdl})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := buildSDLSchema(doc, BuildSchemaOptions{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}

	b := newSDLSchemaBuilder()
	if got := b.declare(unknownSDLDef{}, BuildSchemaOptions{}); got != nil {
		t.Fatalf("expected nil for unknown definition, got %v", got)
	}
	if got := b.resolveType(nil); got != nil {
		t.Fatalf("expected nil for nil AST type, got %v", got)
	}
}
