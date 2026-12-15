package graphql

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
)

func TestPlanFragmentMatches_NameFallback(t *testing.T) {
	itemType := NewObject(ObjectConfig{
		Name:   "Item",
		Fields: Fields{"name": &Field{Type: String}},
	})
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{
		Name:   "Query",
		Fields: Fields{"item": &Field{Type: itemType}},
	})})
	if err != nil {
		t.Fatal(err)
	}
	condition := ast.NewNamed(&ast.Named{Name: ast.NewName(&ast.Name{Value: "Item"})})

	// A distinct instance with the same name fails pointer equality, so
	// only the name comparison can match it.
	sameName := NewObject(ObjectConfig{
		Name:   "Item",
		Fields: Fields{"name": &Field{Type: String}},
	})
	if !planFragmentMatches(schema, condition, sameName) {
		t.Error("expected a type with the same name to match")
	}
	otherName := NewObject(ObjectConfig{
		Name:   "Other",
		Fields: Fields{"name": &Field{Type: String}},
	})
	if planFragmentMatches(schema, condition, otherName) {
		t.Error("expected a type with another name not to match")
	}
}

func TestValueHasVariables_Nil(t *testing.T) {
	if valueHasVariables(nil) {
		t.Error("expected a nil value to hold no variable")
	}
}
