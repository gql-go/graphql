package graphql

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"
)

type definedString string

// A value that isPlainValue accepts is what the generic completion returns
// for it, with every serialization mode and without an event; the others are
// left to it.
func TestIsPlainValue(t *testing.T) {
	text, big := "text", int64(math.MaxInt32)+1
	custom := NewScalar(ScalarConfig{Name: "Custom", Serialize: func(interface{}) interface{} { return "custom" }})
	enum := NewEnum(EnumConfig{Name: "Color", Values: EnumValueConfigMap{"RED": {Value: "red"}}})
	object := NewObject(ObjectConfig{Name: "Object", Fields: Fields{"a": {Type: String}}})
	types := []Type{String, ID, Int, Float, Boolean, DateTime, Int64, custom, enum, NewList(String), object}
	plain := map[Type][]interface{}{
		String:  {"", "text", "\x00\xff<>"},
		ID:      {"", "text", "\x00\xff<>"},
		Int:     {0, -1, math.MaxInt32, math.MinInt32},
		Float:   {0.0, -1.5, math.MaxFloat64, math.SmallestNonzeroFloat64},
		Boolean: {true, false},
	}
	for range 200 {
		plain[Int] = append(plain[Int], int(int32(rand.Uint32())))
		plain[Float] = append(plain[Float], rand.NormFloat64())
	}
	others := []interface{}{
		nil, &text, (*string)(nil), definedString("text"), int8(1), int64(1), uint(1), float32(1.5), math.NaN(), math.Inf(1), math.Inf(-1),
		func() interface{} { return "text" }, []interface{}{"text"}, map[string]interface{}{"a": "text"}, struct{}{},
	}
	if int64(int(big)) == big {
		others = append(others, int(big), int(-big-1))
	}

	for _, typ := range types {
		accepted := map[interface{}]bool{}
		for _, value := range plain[typ] {
			accepted[value] = true
			for _, of := range []Type{typ, NewNonNull(typ)} {
				if !isPlainValue(of, value) {
					t.Errorf("%v: %#v is not plain", of, value)
				}
				for _, mode := range []SerializationMode{SerializationLenient, SerializationReport, SerializationStrict} {
					if got := completeAs(t, of, value, mode); got != value {
						t.Errorf("%v, mode %v: %#v completes as %#v", of, mode, value, got)
					}
				}
			}
		}
		for _, values := range plain {
			for _, value := range values {
				if !accepted[value] && isPlainValue(typ, value) {
					t.Errorf("%v: %#v is taken for plain", typ, value)
				}
			}
		}
		for _, value := range others {
			if isPlainValue(typ, value) {
				t.Errorf("%v: %#v is taken for plain", typ, value)
			}
		}
	}
}

// completeAs completes value with the generic path, and fails the test when
// that reports the value to OnInvalidValue.
func completeAs(t *testing.T, typ Type, value interface{}, mode SerializationMode) interface{} {
	t.Helper()
	schema, err := NewSchema(SchemaConfig{
		Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{"a": {Type: String}}}),
		Serialization: SerializationConfig{Mode: mode, OnInvalidValue: func(_ context.Context, e SerializationError) {
			t.Errorf("%v: %#v is reported: %s", typ, value, e.Message)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	eCtx := &executionContext{Schema: schema, Context: context.Background()}
	return completePlannedValue(eCtx, typ, &fieldPlan{}, ResolveInfo{FieldName: "a", ParentType: schema.QueryType()}, &ResponsePath{Key: "a"}, value)
}
