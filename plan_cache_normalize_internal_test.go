package graphql

import (
	"testing"

	"github.com/gql-go/graphql/language/ast"
)

// otherInput is an input type that variableValue does not know.
type otherInput struct{}

func (otherInput) Name() string        { return "Other" }
func (otherInput) Description() string { return "" }
func (otherInput) String() string      { return "Other" }
func (otherInput) Error() error        { return nil }

// A literal of an input type that variableValue does not know is not
// extracted.
func TestVariableValue_OtherInput(t *testing.T) {
	if _, ok := variableValue(ast.NewStringValue(&ast.StringValue{Value: "x"}), otherInput{}); ok {
		t.Error("extracted a value of an unknown input type")
	}
}
