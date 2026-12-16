package ast_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
)

// The constructors of schema coordinates set the kind, also for a nil
// argument, and the nodes report it and their location.
func TestSchemaCoordinateNodes(t *testing.T) {
	loc := &ast.Location{Start: 1, End: 2}
	for _, tc := range []struct {
		built, empty ast.SchemaCoordinate
		kind         string
	}{
		{ast.NewTypeCoordinate(&ast.TypeCoordinate{Loc: loc}), ast.NewTypeCoordinate(nil), kinds.TypeCoordinate},
		{ast.NewMemberCoordinate(&ast.MemberCoordinate{Loc: loc}), ast.NewMemberCoordinate(nil), kinds.MemberCoordinate},
		{ast.NewArgumentCoordinate(&ast.ArgumentCoordinate{Loc: loc}), ast.NewArgumentCoordinate(nil), kinds.ArgumentCoordinate},
		{ast.NewDirectiveCoordinate(&ast.DirectiveCoordinate{Loc: loc}), ast.NewDirectiveCoordinate(nil), kinds.DirectiveCoordinate},
		{ast.NewDirectiveArgumentCoordinate(&ast.DirectiveArgumentCoordinate{Loc: loc}), ast.NewDirectiveArgumentCoordinate(nil), kinds.DirectiveArgumentCoordinate},
	} {
		if tc.built.GetKind() != tc.kind || tc.built.GetLoc() != loc || tc.empty.GetKind() != tc.kind || tc.empty.GetLoc() != nil {
			t.Errorf("%s: %+v, %+v", tc.kind, tc.built, tc.empty)
		}
	}
}
