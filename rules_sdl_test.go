package graphql

import "testing"

func TestRulesSDLInternalHelpers(t *testing.T) {
	if got := sdlDefinitionKind(nil); got != "" {
		t.Fatalf("expected empty kind for nil type, got %q", got)
	}
}
