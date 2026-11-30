package graphql_test

import (
	"context"
	"math"
	"reflect"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

var statusEnum = graphql.NewEnum(graphql.EnumConfig{
	Name: "Status",
	Values: graphql.EnumValueConfigMap{
		"ACTIVE": &graphql.EnumValueConfig{Value: "active"},
	},
})

type myInt int

type flag bool

var pointedSeven = 7

type recorder struct {
	mu     sync.Mutex
	errors []graphql.SerializationError
	ctxs   []context.Context
}

func (r *recorder) record(ctx context.Context, e graphql.SerializationError) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, e)
	r.ctxs = append(r.ctxs, ctx)
}

func leafSchema(t *testing.T, mode graphql.SerializationMode, rec *recorder, fieldType graphql.Output, value interface{}) graphql.Schema {
	t.Helper()
	config := graphql.SerializationConfig{Mode: mode}
	if rec != nil {
		config.OnInvalidValue = rec.record
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"v": &graphql.Field{
					Type: fieldType,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return value, nil
					},
				},
			},
		}),
		Serialization: config,
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

var invalidLeafValues = []struct {
	name    string
	typ     graphql.Output
	value   interface{}
	message string
}{
	{"Int/non-integer string", graphql.Int, "12.50", `Int cannot represent non-integer value: "12.50"`},
	{"Int/non-numeric string", graphql.Int, "abc", `Int cannot represent non-integer value: "abc"`},
	{"Int/fraction", graphql.Int, 1.5, `Int cannot represent non-integer value: 1.5`},
	{"Int/NaN", graphql.Int, math.NaN(), `Int cannot represent non-integer value: NaN`},
	{"Int/int64 out of range", graphql.Int, int64(5000000000), `Int cannot represent non 32-bit signed integer value: 5000000000`},
	{"Int/float out of range", graphql.Int, 1e10, `Int cannot represent non 32-bit signed integer value: 1e+10`},
	{"Int/uint64 out of range", graphql.Int, uint64(math.MaxInt32 + 1), `Int cannot represent non 32-bit signed integer value: 2147483648`},
	{"Int/struct", graphql.Int, struct{ A int }{1}, `Int cannot represent non-integer value: {1}`},
	{"Int/named type", graphql.Int, myInt(7), `Int cannot represent value: 7`},
	{"Float/infinity", graphql.Float, math.Inf(1), `Float cannot represent non numeric value: +Inf`},
	{"Float/non-numeric string", graphql.Float, "abc", `Float cannot represent non numeric value: "abc"`},
	{"Float/struct", graphql.Float, struct{}{}, `Float cannot represent non numeric value: {}`},
	{"String/struct", graphql.String, struct{ A int }{1}, `String cannot represent value: {1}`},
	{"String/slice", graphql.String, []int{1}, `String cannot represent value: [1]`},
	{"String/infinity", graphql.String, math.Inf(-1), `String cannot represent value: -Inf`},
	{"Boolean/string", graphql.Boolean, "true", `Boolean cannot represent a non boolean value: "true"`},
	{"Boolean/struct", graphql.Boolean, struct{}{}, `Boolean cannot represent a non boolean value: {}`},
	{"Boolean/NaN", graphql.Boolean, math.NaN(), `Boolean cannot represent a non boolean value: NaN`},
	{"ID/fraction", graphql.ID, 1.5, `ID cannot represent value: 1.5`},
	{"ID/boolean", graphql.ID, true, `ID cannot represent value: true`},
	{"Enum/unknown value", statusEnum, "archived", `Enum "Status" cannot represent value: "archived"`},
	{"Enum/unhashable value", statusEnum, []int{1}, `Enum "Status" cannot represent value: [1]`},
	{"Int/hexadecimal float string", graphql.Int, "0x1p2", `Int cannot represent non-integer value: "0x1p2"`},
	{"Float/hexadecimal float string", graphql.Float, "0x1p2", `Float cannot represent non numeric value: "0x1p2"`},
	{"String/pointer to int", graphql.String, &pointedSeven, `String cannot represent value: 7`},
	{"ID/pointer to int", graphql.ID, &pointedSeven, `ID cannot represent value: 7`},
	{"Boolean/named type", graphql.Boolean, flag(true), `Boolean cannot represent value: true`},
	{"Boolean/uintptr", graphql.Boolean, uintptr(1), `Boolean cannot represent value: 1`},
}

func TestSerializationStrictReportsFieldErrors(t *testing.T) {
	for _, tc := range invalidLeafValues {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recorder{}
			schema := leafSchema(t, graphql.SerializationStrict, rec, tc.typ, tc.value)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
			if got := result.Data.(map[string]interface{})["v"]; got != nil {
				t.Fatalf("v = %#v, want null", got)
			}
			if len(result.Errors) != 1 {
				t.Fatalf("errors = %v, want one", result.Errors)
			}
			if got := result.Errors[0].Message; got != tc.message {
				t.Fatalf("message = %q, want %q", got, tc.message)
			}
			if got := result.Errors[0].Path; !reflect.DeepEqual(got, []interface{}{"v"}) {
				t.Fatalf("path = %v, want [v]", got)
			}
			if len(result.Errors[0].Locations) != 1 {
				t.Fatalf("locations = %v, want one", result.Errors[0].Locations)
			}
			if len(rec.errors) != 1 {
				t.Fatalf("callback called %d times, want 1", len(rec.errors))
			}
		})
	}
}

func TestSerializationReportKeepsLenientResult(t *testing.T) {
	for _, tc := range invalidLeafValues {
		t.Run(tc.name, func(t *testing.T) {
			lenient := graphql.Do(graphql.Params{
				Schema:        leafSchema(t, graphql.SerializationLenient, nil, tc.typ, tc.value),
				RequestString: `{ v }`,
			})
			rec := &recorder{}
			report := graphql.Do(graphql.Params{
				Schema:        leafSchema(t, graphql.SerializationReport, rec, tc.typ, tc.value),
				RequestString: `{ v }`,
			})
			if !reflect.DeepEqual(report, lenient) {
				t.Fatalf("report result = %#v, want lenient result %#v", report, lenient)
			}
			if len(rec.errors) != 1 || rec.errors[0].Message != tc.message {
				t.Fatalf("callback errors = %+v, want one with message %q", rec.errors, tc.message)
			}
		})
	}
}

func TestSerializationLenientDoesNotCallCallback(t *testing.T) {
	for _, tc := range invalidLeafValues {
		rec := &recorder{}
		graphql.Do(graphql.Params{
			Schema:        leafSchema(t, graphql.SerializationLenient, rec, tc.typ, tc.value),
			RequestString: `{ v }`,
		})
		if len(rec.errors) != 0 {
			t.Fatalf("%s: callback called in lenient mode: %+v", tc.name, rec.errors)
		}
	}
}

func TestSerializationStrictAcceptsValidValues(t *testing.T) {
	seven := 7
	cases := []struct {
		typ   graphql.Output
		value interface{}
		want  interface{}
	}{
		{graphql.Int, 7, 7},
		{graphql.Int, &seven, 7},
		{graphql.Int, int64(-5), -5},
		{graphql.Int, uint8(1), 1},
		{graphql.Int, 3.0, 3},
		{graphql.Int, "12", 12},
		{graphql.Int, true, 1},
		{graphql.Int, false, 0},
		{graphql.Float, 1.5, 1.5},
		{graphql.Float, 2, 2.0},
		{graphql.Float, "1.5", 1.5},
		{graphql.Float, true, 1.0},
		{graphql.String, "a", "a"},
		{graphql.String, 1, "1"},
		{graphql.String, true, "true"},
		{graphql.String, 1.5, "1.5"},
		{graphql.Boolean, true, true},
		{graphql.Boolean, 0, false},
		{graphql.Boolean, 1.5, true},
		{graphql.ID, "x", "x"},
		{graphql.ID, 7, "7"},
		{graphql.ID, 7.0, "7"},
		{statusEnum, "active", "ACTIVE"},
	}
	for _, tc := range cases {
		rec := &recorder{}
		schema := leafSchema(t, graphql.SerializationStrict, rec, tc.typ, tc.value)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
		if len(result.Errors) != 0 || len(rec.errors) != 0 {
			t.Fatalf("%v %#v: errors = %v, callback = %+v", tc.typ, tc.value, result.Errors, rec.errors)
		}
		if got := result.Data.(map[string]interface{})["v"]; !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%v %#v: v = %#v, want %#v", tc.typ, tc.value, got, tc.want)
		}
	}
}

func TestSerializationErrorContent(t *testing.T) {
	type ctxKey struct{}
	rec := &recorder{}
	schema := leafSchema(t, graphql.SerializationReport, rec, graphql.Int, "12.50")
	ctx := context.WithValue(context.Background(), ctxKey{}, "request-1")
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`, Context: ctx})

	want := graphql.SerializationError{
		Path:          []interface{}{"v"},
		ParentType:    "Query",
		FieldName:     "v",
		Type:          "Int",
		Value:         "12.50",
		Message:       `Int cannot represent non-integer value: "12.50"`,
		LenientResult: 12,
	}
	if len(rec.errors) != 1 || !reflect.DeepEqual(rec.errors[0], want) {
		t.Fatalf("callback errors = %+v, want %+v", rec.errors, want)
	}
	if rec.ctxs[0].Value(ctxKey{}) != "request-1" {
		t.Fatal("callback did not receive the request context")
	}
	if rec.errors[0].Error() != want.Message {
		t.Fatalf("Error() = %q, want %q", rec.errors[0].Error(), want.Message)
	}
}

func TestSerializationStrictInLists(t *testing.T) {
	rec := &recorder{}
	schema := leafSchema(t, graphql.SerializationStrict, rec, graphql.NewList(graphql.Int), []interface{}{1, "x", 3})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
	if got := result.Data.(map[string]interface{})["v"]; !reflect.DeepEqual(got, []interface{}{1, nil, 3}) {
		t.Fatalf("v = %#v, want [1 null 3]", got)
	}
	if len(result.Errors) != 1 || !reflect.DeepEqual(result.Errors[0].Path, []interface{}{"v", 1}) {
		t.Fatalf("errors = %+v, want one at [v 1]", result.Errors)
	}
	if len(rec.errors) != 1 || !reflect.DeepEqual(rec.errors[0].Path, []interface{}{"v", 1}) {
		t.Fatalf("callback errors = %+v, want one at [v 1]", rec.errors)
	}
}

func TestSerializationStrictPropagatesThroughNonNull(t *testing.T) {
	product := graphql.NewObject(graphql.ObjectConfig{
		Name: "Product",
		Fields: graphql.Fields{
			"price": &graphql.Field{Type: graphql.NewNonNull(graphql.Int)},
			"name":  &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"product": &graphql.Field{
					Type: product,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return map[string]interface{}{"price": "12.50", "name": "pen"}, nil
					},
				},
			},
		}),
		Serialization: graphql.SerializationConfig{Mode: graphql.SerializationStrict},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ product { price name } }`})
	if got := result.Data.(map[string]interface{})["product"]; got != nil {
		t.Fatalf("product = %#v, want null", got)
	}
	if len(result.Errors) != 1 || !reflect.DeepEqual(result.Errors[0].Path, []interface{}{"product", "price"}) {
		t.Fatalf("errors = %+v, want one at [product price]", result.Errors)
	}
}

func TestSerializationStrictWithExecutePlan(t *testing.T) {
	rec := &recorder{}
	schema := leafSchema(t, graphql.SerializationStrict, rec, graphql.Int, "12.50")
	doc, err := parser.Parse(parser.ParseParams{Source: `{ v }`})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema, AST: doc})
	if len(result.Errors) != 1 || result.Errors[0].Message != `Int cannot represent non-integer value: "12.50"` {
		t.Fatalf("errors = %+v", result.Errors)
	}
	if len(rec.errors) != 1 {
		t.Fatalf("callback called %d times, want 1", len(rec.errors))
	}
}

func TestSerializationIgnoresCustomScalars(t *testing.T) {
	custom := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Custom",
		Serialize: func(value interface{}) interface{} { return nil },
	})
	rec := &recorder{}
	schema := leafSchema(t, graphql.SerializationStrict, rec, custom, "anything")
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
	if len(result.Errors) != 0 || len(rec.errors) != 0 {
		t.Fatalf("errors = %v, callback = %+v; custom scalars are not checked", result.Errors, rec.errors)
	}
	if got := result.Data.(map[string]interface{})["v"]; got != nil {
		t.Fatalf("v = %#v, want null", got)
	}
}

func TestSerializationStrictKeepsNullResults(t *testing.T) {
	object := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Thing",
		Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	rec := &recorder{}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"scalar": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return nil, nil }},
				"object": &graphql.Field{Type: object, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return nil, nil }},
			},
		}),
		Serialization: graphql.SerializationConfig{Mode: graphql.SerializationStrict, OnInvalidValue: rec.record},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ scalar object { name } }`})
	want := map[string]interface{}{"scalar": nil, "object": nil}
	if len(result.Errors) != 0 || len(rec.errors) != 0 || !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("data = %#v, errors = %v, callback = %+v; want nulls without errors", result.Data, result.Errors, rec.errors)
	}
}

func TestSerializationCallbackWithoutContext(t *testing.T) {
	rec := &recorder{}
	schema := leafSchema(t, graphql.SerializationReport, rec, graphql.Int, "12.50")
	doc, err := parser.Parse(parser.ParseParams{Source: `{ v }`})
	if err != nil {
		t.Fatal(err)
	}
	graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	if len(rec.ctxs) != 1 || rec.ctxs[0] == nil {
		t.Fatalf("callback contexts = %v, want one non-nil context", rec.ctxs)
	}
}

func benchmarkSerialization(b *testing.B, mode graphql.SerializationMode) {
	values := make([]interface{}, 1000)
	for i := range values {
		values[i] = i
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"v": &graphql.Field{
					Type: graphql.NewList(graphql.Int),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return values, nil
					},
				},
			},
		}),
		Serialization: graphql.SerializationConfig{Mode: mode},
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
	}
}

func BenchmarkSerializationLenient(b *testing.B) {
	benchmarkSerialization(b, graphql.SerializationLenient)
}
func BenchmarkSerializationStrict(b *testing.B) {
	benchmarkSerialization(b, graphql.SerializationStrict)
}
