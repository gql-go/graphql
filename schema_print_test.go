package graphql

import "testing"

func TestPrintSchemaTypeUnknown(t *testing.T) {
	if got := printSchemaType(NewList(String)); got != nil {
		t.Fatalf("expected nil for non-named type, got %v", got)
	}
}
