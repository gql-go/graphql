package ast_test

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
)

func TestNullValue(t *testing.T) {
	loc := &ast.Location{Start: 1, End: 5}
	for _, v := range []*ast.NullValue{ast.NewNullValue(nil), ast.NewNullValue(&ast.NullValue{Loc: loc})} {
		if v.GetKind() != kinds.NullValue {
			t.Errorf("GetKind = %q", v.GetKind())
		}
		if v.GetValue() != nil {
			t.Errorf("GetValue = %v, want nil", v.GetValue())
		}
	}
	if got := ast.NewNullValue(&ast.NullValue{Loc: loc}).GetLoc(); got != loc {
		t.Errorf("GetLoc = %v, want %v", got, loc)
	}
}
