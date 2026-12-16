package parser

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
)

// Descriptions before an operation, a fragment and a variable definition
// parse into their Description, and the node's location starts with it.
func TestParseExecutableDescriptions(t *testing.T) {
	source := `"Op" query Q("The id." $id: ID, $n: Int) { f }
"""Frag""" fragment F on T { f }
query { f }`
	doc, err := Parse(ParseParams{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	op := doc.Definitions[0].(*ast.OperationDefinition)
	if op.Description == nil || op.Description.Value != "Op" || op.Loc.Start != 0 {
		t.Errorf("operation: %v at %d", op.Description, op.Loc.Start)
	}
	id, n := op.VariableDefinitions[0], op.VariableDefinitions[1]
	if id.Description == nil || id.Description.Value != "The id." || id.Loc.Start != strings.Index(source, `"The id."`) {
		t.Errorf("$id: %v at %d", id.Description, id.Loc.Start)
	}
	if n.Description != nil {
		t.Errorf("$n: %v", n.Description)
	}
	fragment := doc.Definitions[1].(*ast.FragmentDefinition)
	if fragment.Description == nil || fragment.Description.Value != "Frag" || fragment.Loc.Start != strings.Index(source, `"""Frag"""`) {
		t.Errorf("fragment: %v at %d", fragment.Description, fragment.Loc.Start)
	}
	if shorthand := doc.Definitions[2].(*ast.OperationDefinition); shorthand.Description != nil {
		t.Errorf("query without a description: %v", shorthand.Description)
	}
}

// A shorthand query cannot have a description, as in graphql-js.
func TestParseExecutableDescriptions_Shorthand(t *testing.T) {
	_, err := Parse(ParseParams{Source: `{ a } "d" { f }`})
	if err == nil || !strings.Contains(err.Error(), "(1:7) Unexpected description, descriptions are not supported on shorthand queries.") {
		t.Errorf("got %v", err)
	}
	for _, source := range []string{`"d" query`, `"d" fragment F on T { f } "e"`, `query ("d") { f }`} {
		if _, err := Parse(ParseParams{Source: source}); err == nil {
			t.Errorf("%s: parsed", source)
		}
	}
}
