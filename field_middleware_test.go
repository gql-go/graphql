package graphql

import "testing"

// A type that AppendType rejects after its fields were wrapped, here for an
// interface it does not implement, leaves no wrapped resolver behind.
func TestFieldMiddleware_RejectedAppendLeavesNothing(t *testing.T) {
	wrapAll := func(_ *Object, _ *FieldDefinition, next FieldResolveFn) (FieldResolveFn, error) {
		return func(p ResolveParams) (interface{}, error) { return next(p) }, nil
	}
	schema, err := NewSchema(SchemaConfig{
		Query:           NewObject(ObjectConfig{Name: "Query", Fields: Fields{"x": {Type: String}}}),
		FieldMiddleware: []FieldMiddleware{wrapAll},
	})
	if err != nil {
		t.Fatal(err)
	}
	before := len(schema.fieldMiddleware().built)
	named := NewInterface(InterfaceConfig{Name: "Named", Fields: Fields{"name": {Type: String}}})
	bad := NewObject(ObjectConfig{Name: "Bad", Interfaces: []*Interface{named}, Fields: Fields{"other": {Type: String}}})
	if err := schema.AppendType(bad); err == nil {
		t.Fatal("a type that does not implement its interface must be refused")
	}
	if after := len(schema.fieldMiddleware().built); after != before {
		t.Errorf("wrapped resolvers: %d before, %d after a rejected AppendType", before, after)
	}
}
