package graphql

import (
	"errors"
	"testing"
)

// Outside an execution, as when a test calls the resolver that field
// middleware was given, a call of a batch field is resolved alone.
func TestBatchResolverOutsideAnExecution(t *testing.T) {
	failed := errors.New("failed")
	cases := []struct {
		name      string
		resolve   BatchResolveFn
		wantValue interface{}
		wantErr   string
		wantPanic interface{}
	}{
		{"a value", func(calls []ResolveParams) []BatchResult {
			return []BatchResult{{Value: calls[0].Source}}
		}, "source", "", nil},
		{"an error", func([]ResolveParams) []BatchResult {
			return []BatchResult{{Value: "kept", Err: failed}}
		}, "kept", "failed", nil},
		{"another number of results", func([]ResolveParams) []BatchResult {
			return nil
		}, nil, "graphql: BatchResolve of Query.field returned 0 results for 1 calls", nil},
		{"a panic", func([]ResolveParams) []BatchResult {
			panic("panicked")
		}, nil, "", "panicked"},
	}
	parent := NewObject(ObjectConfig{Name: "Query", Fields: Fields{"field": {Type: String}}})
	for _, c := range cases {
		resolve := batchResolver(&FieldDefinition{Name: "field", BatchResolve: c.resolve})
		func() {
			defer func() {
				if r := recover(); r != c.wantPanic {
					t.Errorf("%s: panicked with %v, want %v", c.name, r, c.wantPanic)
				}
			}()
			value, err := resolve(ResolveParams{Source: "source", Info: ResolveInfo{ParentType: parent}})
			if value != c.wantValue || (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Errorf("%s: resolved to %v, %v; want %v, %q", c.name, value, err, c.wantValue, c.wantErr)
			}
		}()
	}
}
