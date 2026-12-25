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

// A batch call that field middleware keeps does not keep the calls of its
// batch once their parts have run.
func TestKeptBatchCallDropsTheCalls(t *testing.T) {
	var kept []interface{}
	book := NewObject(ObjectConfig{Name: "Book", Fields: Fields{
		"title": &Field{
			Type:     String,
			MaxBatch: 1,
			BatchResolve: func(calls []ResolveParams) []BatchResult {
				results := make([]BatchResult, len(calls))
				for i, call := range calls {
					results[i].Value = call.Source
				}
				return results
			},
		},
	}})
	schema, err := NewSchema(SchemaConfig{
		Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
			"books": &Field{Type: NewList(book), Resolve: func(ResolveParams) (interface{}, error) {
				return []string{"dune", "emma"}, nil
			}},
		}}),
		FieldMiddleware: []FieldMiddleware{func(_ *Object, field *FieldDefinition, next FieldResolveFn) (FieldResolveFn, error) {
			if field.Name != "title" {
				return next, nil
			}
			return func(p ResolveParams) (interface{}, error) {
				v, err := next(p)
				kept = append(kept, v)
				return v, err
			}, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := Do(Params{Schema: schema, RequestString: `{ books { title } }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if len(kept) == 0 {
		t.Fatal("no batch call kept")
	}
	for _, v := range kept {
		call := v.(*batchCall)
		for i := range call.batch.parts {
			if call.batch.parts[i].calls != nil {
				t.Errorf("part %d keeps %d calls", i, len(call.batch.parts[i].calls))
			}
		}
	}
}
