package graphql_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

var statusEnum = graphql.NewEnum(graphql.EnumConfig{
	Name: "Status",
	Values: graphql.EnumValueConfigMap{
		"ACTIVE": &graphql.EnumValueConfig{Value: "active"},
	},
})

type sendStatus string

type sendKind string

type level int

// sendStatusEnum is a TypedEnum, whose values all have the Go type sendStatus.
var sendStatusEnum = graphql.TypedEnum(graphql.TypedEnumConfig[sendStatus]{
	Name:   "SendStatus",
	Values: map[string]graphql.TypedEnumValue[sendStatus]{"SENT": {Value: "SENT"}},
})

// sharedEnum is a TypedEnum whose two names share one value.
var sharedEnum = graphql.TypedEnum(graphql.TypedEnumConfig[sendStatus]{
	Name:   "Shared",
	Values: map[string]graphql.TypedEnumValue[sendStatus]{"SENT": {Value: "SENT"}, "DISPATCHED": {Value: "SENT"}},
})

var levelEnum = graphql.TypedEnum(graphql.TypedEnumConfig[level]{
	Name:   "Level",
	Values: map[string]graphql.TypedEnumValue[level]{"HIGH": {Value: 2}},
})

// mixedEnum is an ordinary enum with values of two named string types; a
// plain string "x" could stand for either.
var mixedEnum = graphql.NewEnum(graphql.EnumConfig{
	Name: "Mixed",
	Values: graphql.EnumValueConfigMap{
		"A": &graphql.EnumValueConfig{Value: sendStatus("x")},
		"B": &graphql.EnumValueConfig{Value: sendKind("x")},
		"C": &graphql.EnumValueConfig{Value: sendStatus("y")},
	},
})

var sendNoneString = "SENT"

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
			if len(rec.errors) != 1 || rec.errors[0].Kind != graphql.SerializationInvalid || rec.errors[0].StrictResult != nil {
				t.Fatalf("callback errors = %+v, want one invalid without a strict result", rec.errors)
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
			if len(rec.errors) != 1 || rec.errors[0].Message != tc.message || rec.errors[0].Kind != graphql.SerializationInvalid {
				t.Fatalf("callback errors = %+v, want one invalid with message %q", rec.errors, tc.message)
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
		{graphql.Float, float32(1.5), float32(1.5)},
		{graphql.String, "a", "a"},
		{graphql.String, 1, "1"},
		{graphql.String, true, "true"},
		{graphql.String, 1.5, "1.5"},
		{graphql.String, uint8(3), "3"},
		{graphql.String, 0.0, "0"},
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
		Kind:          graphql.SerializationInvalid,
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

// testUUID has the method set of github.com/google/uuid.UUID.
type testUUID [16]byte

func (u testUUID) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:])
}
func (u testUUID) MarshalText() ([]byte, error) { return []byte(u.String()), nil }
func (u testUUID) Value() (driver.Value, error) { return u.String(), nil }

// testJSONText has the method set of github.com/jmoiron/sqlx/types.JSONText.
type testJSONText []byte

func (j testJSONText) String() string               { return string(j) }
func (j testJSONText) Value() (driver.Value, error) { return []byte(j), nil }

// differingLeafValues covers values whose lenient and strict results can
// differ. The sql.Null* types are what null-wrapper packages such as
// github.com/guregu/null build on, with the same driver.Valuer behaviour. The
// rule: there is a callback exactly when the strict result differs from the
// lenient one.
var differingLeafValues = []struct {
	name  string
	typ   graphql.Output
	value interface{}
	// lenient is the result of lenient and report modes; skipped when
	// anyLenient is set (a pointer address).
	lenient    interface{}
	anyLenient bool
	// kind is zero when strict mode agrees with lenient mode.
	kind    graphql.SerializationErrorKind
	strict  interface{}
	message string
}{
	{name: "uuid", typ: graphql.String,
		value:   testUUID{0x5e, 0x5e, 0x5e, 0x5e, 0, 0, 0x40, 0, 0x80, 0, 0, 0, 0, 0, 0, 1},
		lenient: "5e5e5e5e-0000-4000-8000-000000000001"},
	{name: "JSON text", typ: graphql.String, value: testJSONText(`{"a":1}`), lenient: `{"a":1}`},
	{name: "time", typ: graphql.String, value: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
		lenient: "2026-11-30 10:00:00 +0000 UTC", kind: graphql.SerializationCorrected, strict: "2026-11-30T10:00:00Z",
		message: `String value changes from "2026-11-30 10:00:00 +0000 UTC" to "2026-11-30T10:00:00Z"`},
	{name: "valid NullString", typ: graphql.String, value: sql.NullString{String: "ABC", Valid: true},
		lenient: "{ABC true}", kind: graphql.SerializationCorrected, strict: "ABC",
		message: `String value changes from "{ABC true}" to "ABC"`},
	{name: "invalid NullString", typ: graphql.String, value: sql.NullString{},
		lenient: "{ false}", kind: graphql.SerializationCorrected, strict: nil,
		message: `String value changes from "{ false}" to null`},
	{name: "valid NullBool", typ: graphql.Boolean, value: sql.NullBool{Bool: true, Valid: true},
		lenient: false, kind: graphql.SerializationCorrected, strict: true,
		message: "Boolean value changes from false to true"},
	{name: "invalid NullBool", typ: graphql.Boolean, value: sql.NullBool{},
		lenient: false, kind: graphql.SerializationCorrected, strict: nil,
		message: "Boolean value changes from false to null"},
	{name: "valid NullFloat64", typ: graphql.Float, value: sql.NullFloat64{Float64: 1.5, Valid: true},
		lenient: nil, kind: graphql.SerializationCorrected, strict: 1.5,
		message: "Float value changes from null to 1.5"},
	{name: "invalid NullFloat64", typ: graphql.Float, value: sql.NullFloat64{}, lenient: nil},
	{name: "valid NullInt64", typ: graphql.Int, value: sql.NullInt64{Int64: 3, Valid: true},
		lenient: nil, kind: graphql.SerializationCorrected, strict: 3,
		message: "Int value changes from null to 3"},
	{name: "invalid NullInt64", typ: graphql.Int, value: sql.NullInt64{}, lenient: nil},
	{name: "fraction for Int", typ: graphql.Int, value: 4.5,
		lenient: 4, kind: graphql.SerializationInvalid, message: "Int cannot represent non-integer value: 4.5"},
	{name: "int64 out of range", typ: graphql.Int, value: int64(5_000_000_000),
		lenient: nil, kind: graphql.SerializationInvalid,
		message: "Int cannot represent non 32-bit signed integer value: 5000000000"},
	{name: "empty string for Int", typ: graphql.Int, value: "",
		lenient: nil, kind: graphql.SerializationInvalid, message: `Int cannot represent non-integer value: ""`},
	{name: "empty string for Float", typ: graphql.Float, value: "",
		lenient: nil, kind: graphql.SerializationInvalid, message: `Float cannot represent non numeric value: ""`},
	{name: "enum with invalid NullString", typ: statusEnum, value: sql.NullString{}, lenient: nil},
	{name: "enum with valid NullString", typ: statusEnum, value: sql.NullString{String: "active", Valid: true},
		lenient: nil, kind: graphql.SerializationCorrected, strict: "ACTIVE",
		message: `Enum "Status" value changes from null to "ACTIVE"`},
	{name: "typed enum given its own type", typ: sendStatusEnum, value: sendStatus("SENT"), lenient: "SENT"},
	{name: "typed enum given a string", typ: sendStatusEnum, value: "SENT",
		lenient: nil, kind: graphql.SerializationCorrected, strict: "SENT",
		message: `Enum "SendStatus" value changes from null to "SENT"`},
	{name: "typed enum given a pointer to a string", typ: sendStatusEnum, value: &sendNoneString,
		lenient: nil, kind: graphql.SerializationCorrected, strict: "SENT",
		message: `Enum "SendStatus" value changes from null to "SENT"`},
	{name: "typed enum given a valid NullString", typ: sendStatusEnum, value: sql.NullString{String: "SENT", Valid: true},
		lenient: nil, kind: graphql.SerializationCorrected, strict: "SENT",
		message: `Enum "SendStatus" value changes from null to "SENT"`},
	{name: "typed enum given an invalid NullString", typ: sendStatusEnum, value: sql.NullString{}, lenient: nil},
	{name: "typed enum given a string that is no value", typ: sendStatusEnum, value: "LOST",
		lenient: nil, kind: graphql.SerializationInvalid, message: `Enum "SendStatus" cannot represent value: "LOST"`},
	{name: "typed enum given another named string type", typ: sendStatusEnum, value: sendKind("SENT"),
		lenient: nil, kind: graphql.SerializationCorrected, strict: "SENT",
		message: `Enum "SendStatus" value changes from null to "SENT"`},
	{name: "typed enum with a shared value given a string", typ: sharedEnum, value: "SENT",
		lenient: nil, kind: graphql.SerializationInvalid,
		message: `Enum "Shared" cannot represent value: "SENT" (ambiguous: DISPATCHED, SENT)`},
	{name: "typed int enum given an int", typ: levelEnum, value: 2,
		lenient: nil, kind: graphql.SerializationCorrected, strict: "HIGH",
		message: `Enum "Level" value changes from null to "HIGH"`},
	{name: "typed int enum given an int64", typ: levelEnum, value: int64(2),
		lenient: nil, kind: graphql.SerializationInvalid, message: `Enum "Level" cannot represent value: 2`},
	{name: "typed int enum given a string", typ: levelEnum, value: "2",
		lenient: nil, kind: graphql.SerializationInvalid, message: `Enum "Level" cannot represent value: "2"`},
	{name: "enum given a string for one value", typ: mixedEnum, value: "y",
		lenient: nil, kind: graphql.SerializationCorrected, strict: "C",
		message: `Enum "Mixed" value changes from null to "C"`},
	{name: "enum given a string for two values", typ: mixedEnum, value: "x",
		lenient: nil, kind: graphql.SerializationInvalid,
		message: `Enum "Mixed" cannot represent value: "x" (ambiguous: A, B)`},
	{name: "enum given a string for no value", typ: mixedEnum, value: "z",
		lenient: nil, kind: graphql.SerializationInvalid, message: `Enum "Mixed" cannot represent value: "z"`},
	{name: "enum given its own value", typ: mixedEnum, value: sendKind("x"), lenient: "B"},
	{name: "named int type", typ: graphql.Int, value: myInt(7),
		lenient: nil, kind: graphql.SerializationCorrected, strict: 7, message: "Int value changes from null to 7"},
	{name: "named bool type", typ: graphql.Boolean, value: flag(true),
		lenient: false, kind: graphql.SerializationCorrected, strict: true,
		message: "Boolean value changes from false to true"},
	{name: "uintptr for Boolean", typ: graphql.Boolean, value: uintptr(1),
		lenient: false, kind: graphql.SerializationCorrected, strict: true,
		message: "Boolean value changes from false to true"},
	{name: "pointer to int for String", typ: graphql.String, value: &pointedSeven,
		anyLenient: true, kind: graphql.SerializationCorrected, strict: "7"},
	{name: "pointer to int for ID", typ: graphql.ID, value: &pointedSeven,
		anyLenient: true, kind: graphql.SerializationCorrected, strict: "7"},
	{name: "large float for String", typ: graphql.String, value: 1e8,
		lenient: "1e+08", kind: graphql.SerializationCorrected, strict: "100000000",
		message: `String value changes from "1e+08" to "100000000"`},
	{name: "tiny float for String", typ: graphql.String, value: 1.5e-7,
		lenient: "1.5e-07", kind: graphql.SerializationCorrected, strict: "1.5e-7",
		message: `String value changes from "1.5e-07" to "1.5e-7"`},
	{name: "huge float for String", typ: graphql.String, value: 1e21, lenient: "1e+21"},
	{name: "Valuer of a time without text methods", typ: graphql.String,
		value: timeValuer{at: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)},
		// fmt prints the internals of the unexported time.Time field.
		lenient: "{{0 63931629600 <nil>}}", kind: graphql.SerializationCorrected, strict: "2026-11-30T10:00:00Z",
		message: `String value changes from "{{0 63931629600 <nil>}}" to "2026-11-30T10:00:00Z"`},
}

// timeValuer has only Value(), which returns a time.Time.
type timeValuer struct{ at time.Time }

func (v timeValuer) Value() (driver.Value, error) { return v.at, nil }

// statusValue is a named enum value type that implements driver.Valuer.
type statusValue string

func (s statusValue) Value() (driver.Value, error) { return string(s), nil }

func TestSerializationEnumKeepsIdentityMatches(t *testing.T) {
	enum := graphql.NewEnum(graphql.EnumConfig{
		Name:   "TypedStatus",
		Values: graphql.EnumValueConfigMap{"ACTIVE": &graphql.EnumValueConfig{Value: statusValue("active")}},
	})
	for _, mode := range []graphql.SerializationMode{graphql.SerializationReport, graphql.SerializationStrict} {
		rec := &recorder{}
		schema := leafSchema(t, mode, rec, enum, statusValue("active"))
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
		if got := result.Data.(map[string]interface{})["v"]; got != "ACTIVE" || len(result.Errors) != 0 || len(rec.errors) != 0 {
			t.Fatalf("mode %d: v = %#v, errors = %v, callback = %+v", mode, got, result.Errors, rec.errors)
		}
	}
}

func TestSerializationDifferingValues(t *testing.T) {
	modes := []graphql.SerializationMode{graphql.SerializationLenient, graphql.SerializationReport, graphql.SerializationStrict}
	for _, tc := range differingLeafValues {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range modes {
				rec := &recorder{}
				schema := leafSchema(t, mode, rec, tc.typ, tc.value)
				result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
				got := result.Data.(map[string]interface{})["v"]

				want, checkWant, wantErrors, wantCallbacks := tc.lenient, !tc.anyLenient, 0, 0
				if mode != graphql.SerializationLenient && tc.kind != 0 {
					wantCallbacks = 1
				}
				if mode == graphql.SerializationStrict {
					switch tc.kind {
					case graphql.SerializationInvalid:
						want, checkWant, wantErrors = nil, true, 1
					case graphql.SerializationCorrected:
						want, checkWant = tc.strict, true
					}
				}
				if checkWant && !reflect.DeepEqual(got, want) {
					t.Errorf("mode %d: v = %#v, want %#v", mode, got, want)
				}
				if len(result.Errors) != wantErrors {
					t.Errorf("mode %d: errors = %v, want %d", mode, result.Errors, wantErrors)
				}
				if len(rec.errors) != wantCallbacks {
					t.Fatalf("mode %d: callback errors = %+v, want %d", mode, rec.errors, wantCallbacks)
				}
				if wantCallbacks == 0 {
					continue
				}
				e := rec.errors[0]
				if e.Kind != tc.kind || !reflect.DeepEqual(e.StrictResult, tc.strict) {
					t.Errorf("mode %d: kind = %v, strict result = %#v; want %v, %#v", mode, e.Kind, e.StrictResult, tc.kind, tc.strict)
				}
				if !tc.anyLenient && (e.Message != tc.message || !reflect.DeepEqual(e.LenientResult, tc.lenient)) {
					t.Errorf("mode %d: message = %q, lenient result = %#v; want %q, %#v", mode, e.Message, e.LenientResult, tc.message, tc.lenient)
				}
			}
		})
	}
}

func TestSerializationErrorKindString(t *testing.T) {
	for kind, want := range map[graphql.SerializationErrorKind]string{
		graphql.SerializationInvalid:   "invalid",
		graphql.SerializationCorrected: "corrected",
		0:                              "SerializationErrorKind(0)",
	} {
		if got := kind.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", kind, got, want)
		}
	}
}

type stringerOnly struct{}

func (stringerOnly) String() string { return "from String" }

// valuerOfTime returns a non-primitive driver value, so unwrapping falls back
// to MarshalText of the original value, as graphql-js falls back from valueOf
// to toJSON.
type valuerOfTime struct{ time.Time }

func (v valuerOfTime) Value() (driver.Value, error) { return v.Time, nil }

type failingMarshaler struct{}

func (failingMarshaler) MarshalText() ([]byte, error) { return nil, fmt.Errorf("broken") }

func TestSerializationUnwrapPrecedence(t *testing.T) {
	rec := &recorder{}
	schema := leafSchema(t, graphql.SerializationStrict, rec, graphql.String, stringerOnly{})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
	if got := result.Data.(map[string]interface{})["v"]; got != "from String" || len(result.Errors) != 0 || len(rec.errors) != 0 {
		t.Fatalf("Stringer: v = %#v, errors = %v, callback = %+v", got, result.Errors, rec.errors)
	}

	rec = &recorder{}
	value := valuerOfTime{time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)}
	schema = leafSchema(t, graphql.SerializationReport, rec, graphql.String, value)
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
	// MarshalText gives RFC 3339, which differs from the lenient fmt result.
	if len(rec.errors) != 1 || rec.errors[0].Kind != graphql.SerializationCorrected || rec.errors[0].StrictResult != "2026-11-30T10:00:00Z" {
		t.Fatalf("Valuer of time: callback = %+v", rec.errors)
	}
}

type failingValuer struct{}

func (failingValuer) Value() (driver.Value, error) { return nil, fmt.Errorf("broken") }

type panickingMarshaler struct{}

func (panickingMarshaler) MarshalText() ([]byte, error) { panic("broken") }

func TestSerializationReportsFailingUnwrap(t *testing.T) {
	for _, value := range []interface{}{failingValuer{}, panickingMarshaler{}, failingMarshaler{}} {
		rec := &recorder{}
		schema := leafSchema(t, graphql.SerializationStrict, rec, graphql.String, value)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ v }`})
		if len(result.Errors) != 1 || len(rec.errors) != 1 {
			t.Fatalf("%T: errors = %v, callback = %+v, want one each", value, result.Errors, rec.errors)
		}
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
