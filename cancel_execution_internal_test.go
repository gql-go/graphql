package graphql

import (
	"context"
	"reflect"
	"testing"

	"github.com/gql-go/graphql/language/parser"
)

// When the result wins the race with the cancellation in ExecutePlan, the
// fields that were skipped must not look resolved: each fails with the
// context's error and its path, and null propagates as for any field error.
func TestExecution_SkippedFieldsReportTheContextError(t *testing.T) {
	called := false
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{
		Name: "Query",
		Fields: Fields{
			"nullable": &Field{Type: String, Resolve: func(ResolveParams) (interface{}, error) {
				called = true
				return "x", nil
			}},
			"required": &Field{Type: NewNonNull(String), Resolve: func(ResolveParams) (interface{}, error) {
				called = true
				return "x", nil
			}},
		},
	})})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ nullable }`})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	eCtx := &executionContext{Schema: schema, Context: ctx, callerContext: ctx, plan: plan}
	root, err := plan.rootFor(nil)
	if err != nil {
		t.Fatal(err)
	}
	data := executePlannedSelection(eCtx, root, nil, plan.rootType, nil)

	if called {
		t.Error("a resolver ran after the context was done")
	}
	if want := map[string]interface{}{"nullable": nil}; !reflect.DeepEqual(data, want) {
		t.Errorf("data = %v, want %v", data, want)
	}
	if len(eCtx.Errors) != 1 || eCtx.Errors[0].Message != context.Canceled.Error() ||
		!reflect.DeepEqual(eCtx.Errors[0].Path, []interface{}{"nullable"}) {
		t.Errorf("errors = %+v, want the context's error at [nullable]", eCtx.Errors)
	}
}

// An execution context built outside ExecutePlan has no caller context, and
// its fields run as before.
func TestExecution_NoCallerContextDoesNotStop(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("stopIfCallerDone panicked without a caller context: %v", r)
		}
	}()
	(&executionContext{}).stopIfCallerDone()
}
