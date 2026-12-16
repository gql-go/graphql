package graphql

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
)

// A definition without a name, as one built by hand may be, is a location
// of its own, and a node without directives has none.
func TestLocationDirectives_Unnamed(t *testing.T) {
	directives := []*ast.Directive{{}}
	if got, name, isSchema := locationDirectives(&ast.ObjectDefinition{Directives: directives}); len(got) != 1 || got[0] != directives[0] || name != "" || isSchema {
		t.Errorf("got %v %q %v", got, name, isSchema)
	}
	if got, name, isSchema := locationDirectives(&ast.Name{}); got != nil || name != "" || isSchema {
		t.Errorf("got %v %q %v", got, name, isSchema)
	}
}
