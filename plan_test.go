package graphql

import (
	"context"
	"reflect"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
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

func TestHoldsFunc(t *testing.T) {
	fn := func() interface{} { return nil }
	wide := make([]interface{}, 1000)
	for i := range wide {
		wide[i] = map[string]interface{}{"a": []interface{}{i}}
	}
	withFunc := append(append([]interface{}{}, wide...), map[string]interface{}{"b": []interface{}{1, fn}})
	cases := []struct {
		name  string
		value interface{}
		want  bool
	}{
		{"nil", nil, false},
		{"string", "s", false},
		{"func", fn, true},
		{"other func", func() {}, false},
		{"empty map", map[string]interface{}{}, false},
		{"map with func", map[string]interface{}{"a": 1, "b": fn}, true},
		{"list with func", []interface{}{1, fn}, true},
		{"wide without func", wide, false},
		{"wide with func last", withFunc, true},
		{"deep", map[string]interface{}{"a": []interface{}{map[string]interface{}{"b": []interface{}{fn}}}}, true},
	}
	for _, c := range cases {
		if got := holdsFunc(c.value); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// Walking a wide map allocates nothing per entry.
func TestHoldsFunc_WideMapAllocations(t *testing.T) {
	wide := map[string]interface{}{}
	for i := range 100 {
		wide[string(rune('a'+i%26))+string(rune('0'+i/26))] = i
	}
	value := []interface{}{wide}
	if n := testing.AllocsPerRun(10, func() { holdsFunc(value) }); n > 5 {
		t.Errorf("%v allocations", n)
	}
	// A walk that skipped wide maps would also allocate little, so the
	// result must show that the walk entered the wide map.
	withFunc := map[string]interface{}{}
	for i := range 100 {
		withFunc[string(rune('a'+i%26))+string(rune('0'+i/26))] = i
	}
	withFunc["z9"] = func() interface{} { return nil }
	if !holdsFunc([]interface{}{withFunc}) {
		t.Error("function in a wide map not found")
	}
}

func TestPlanSelectionSet_NilSelectionSet(t *testing.T) {
	queryType := NewObject(ObjectConfig{
		Name:   "Query",
		Fields: Fields{"a": &Field{Type: String}},
	})
	schema, err := NewSchema(SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	p := &Plan{schema: &schema}
	if sp := p.planSelectionSet(queryType, nil, nil, nil); sp != nil {
		t.Errorf("expected no plan for a nil selection set, got %#v", sp)
	}
}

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

func TestCompletePlannedValue_UnknownType(t *testing.T) {
	// NewSchema and AddFieldConfig reject a field type that is none of the
	// GraphQL types, so the field is put in the config directly; completing
	// a value of such a field is a field error.
	queryType := NewObject(ObjectConfig{
		Name: "Query",
		Fields: Fields{
			"a": &Field{Type: String},
		},
	})
	schema, err := NewSchema(SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	fields := queryType.typeConfig.Fields.(Fields)
	queryType.fields.change(func() {
		fields["s"] = &Field{
			Type: unknownOutput{},
			Resolve: func(p ResolveParams) (interface{}, error) {
				return "ok", nil
			},
		}
	})
	doc, err := parser.Parse(parser.ParseParams{Source: `{ s }`})
	if err != nil {
		t.Fatal(err)
	}
	result := Execute(ExecuteParams{Schema: schema, AST: doc})
	if !reflect.DeepEqual(result.Data, map[string]interface{}{"s": nil}) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
	if len(result.Errors) != 1 || result.Errors[0].Message != `Cannot complete value of unexpected type "Unknown."` {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
}

// unknownOutput is an Output that is none of the GraphQL types.
type unknownOutput struct{}

func (unknownOutput) Name() string        { return "Unknown" }
func (unknownOutput) Description() string { return "" }
func (unknownOutput) String() string      { return "Unknown" }
func (unknownOutput) Error() error        { return nil }
