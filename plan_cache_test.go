package graphql

import (
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
)

// A copy of cached errors can be changed at any depth without changing the
// cached ones.
func TestCopyErrors_Nested(t *testing.T) {
	cached := []gqlerrors.FormattedError{{
		Message:    "m",
		Extensions: map[string]interface{}{"a": map[string]interface{}{"b": []interface{}{1}}},
	}}
	own := copyErrors(cached)
	inner := own[0].Extensions["a"].(map[string]interface{})
	inner["b"].([]interface{})[0] = 2
	inner["c"] = 3
	got := cached[0].Extensions["a"].(map[string]interface{})
	if len(got) != 1 || got["b"].([]interface{})[0] != 1 {
		t.Errorf("cached extensions changed: %v", got)
	}
	if copyErrors(nil) != nil || copyErrors([]gqlerrors.FormattedError{{}})[0].Extensions != nil {
		t.Error("nil not kept")
	}
}

// An entry stored with the schema generation taken before AppendType, as a
// miss that ran while the schema changed stores it, is not reused after.
func TestPlanCache_StoreKeepsGenerationOfTheWork(t *testing.T) {
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{"a": {Type: String}}})})
	if err != nil {
		t.Fatal(err)
	}
	cache := NewPlanCache(PlanCacheOptions{})
	before := schemaGeneration(&schema)
	if err := schema.AppendType(NewObject(ObjectConfig{Name: "Extra", Fields: Fields{"b": {Type: String}}})); err != nil {
		t.Fatal(err)
	}
	key := planCacheKey{query: "{ a }"}
	cache.store(before, key, PlanResult{})
	if _, ok := cache.lookup(schemaGeneration(&schema), key, func(PlanResult) bool { return true }); ok {
		t.Error("entry from before AppendType reused")
	}
}
