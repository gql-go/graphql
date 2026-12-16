package parser

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
)

// Directives after a variable's type and default value parse into
// VariableDefinition.Directives, which is nil when there are none.
func TestParseVariableDirectives(t *testing.T) {
	doc, err := Parse(ParseParams{Source: `query Q($a: Int = 1 @d(x: 2) @e, $b: String) { f }`})
	if err != nil {
		t.Fatal(err)
	}
	defs := doc.Definitions[0].(*ast.OperationDefinition).VariableDefinitions
	if defs[0].Directives == nil || len(*defs[0].Directives) != 2 ||
		(*defs[0].Directives)[0].Name.Value != "d" || (*defs[0].Directives)[1].Name.Value != "e" {
		t.Errorf("$a: %v", defs[0].Directives)
	}
	if value, ok := defs[0].DefaultValue.(*ast.IntValue); !ok || value.Value != "1" {
		t.Errorf("$a default value: %#v", defs[0].DefaultValue)
	}
	if defs[1].Directives != nil {
		t.Errorf("$b: %v", *defs[1].Directives)
	}
	if _, err := Parse(ParseParams{Source: `query ($a: Int @) { f }`}); err == nil || !strings.Contains(err.Error(), "Expected Name") {
		t.Errorf("malformed directive: %v", err)
	}
	// Their arguments are constant, as graphql-js parses them, and the
	// directives of fields keep taking variables.
	if _, err := Parse(ParseParams{Source: `query ($a: Int @v(x: $zz)) { f }`}); err == nil || !strings.Contains(err.Error(), "(1:22) Unexpected $") {
		t.Errorf("variable in a constant directive: %v", err)
	}
	if _, err := Parse(ParseParams{Source: `query ($a: Int @v(x: [1, {y: "z"}])) { f @v(x: $a) }`}); err != nil {
		t.Errorf("constant arguments: %v", err)
	}
}
