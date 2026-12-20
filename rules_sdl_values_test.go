package graphql

import "testing"

func TestRulesSDLValuesRebindFallback(t *testing.T) {
	b := newSDLSchemaBuilder()
	custom := NewScalar(ScalarConfig{Name: "Unregistered", Serialize: sdlSerializeScalar})
	if got := b.rebindInputType(custom); got != custom {
		t.Fatalf("expected original scalar when unregistered, got %v", got)
	}
}
