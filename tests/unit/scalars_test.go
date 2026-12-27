package unit_test

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

type dbFlag bool

// Boolean serializes a value of a defined bool type as its underlying value,
// also through a pointer, in a list and in a struct bound with BindFields,
// and report mode sees no difference from strict serialization.
func TestDefinedBools(t *testing.T) {
	on, off := dbFlag(true), dbFlag(false)
	type bound struct {
		Enabled dbFlag   `json:"enabled"`
		Flags   []dbFlag `json:"flags"`
	}
	fields := graphql.Fields{
		"on":     {Type: graphql.Boolean, Resolve: func(graphql.ResolveParams) (interface{}, error) { return on, nil }},
		"off":    {Type: graphql.Boolean, Resolve: func(graphql.ResolveParams) (interface{}, error) { return off, nil }},
		"onPtr":  {Type: graphql.Boolean, Resolve: func(graphql.ResolveParams) (interface{}, error) { return &on, nil }},
		"nilPtr": {Type: graphql.Boolean, Resolve: func(graphql.ResolveParams) (interface{}, error) { return (*dbFlag)(nil), nil }},
		"flags":  {Type: graphql.NewList(graphql.Boolean), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []dbFlag{true, false}, nil }},
		"bound": {Type: graphql.NewObject(graphql.ObjectConfig{Name: "Bound", Fields: graphql.BindFields(bound{})}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return bound{Enabled: true, Flags: []dbFlag{true}}, nil
			}},
	}
	want := `{"data":{"bound":{"enabled":true,"flags":[true]},"flags":[true,false],"nilPtr":null,"off":false,"on":true,"onPtr":true}}`
	for _, mode := range []graphql.SerializationMode{graphql.SerializationLenient, graphql.SerializationReport, graphql.SerializationStrict} {
		var reports []graphql.SerializationError
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
			Serialization: graphql.SerializationConfig{Mode: mode, OnInvalidValue: func(_ context.Context, e graphql.SerializationError) {
				reports = append(reports, e)
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ on off onPtr nilPtr flags bound { enabled flags } }`})
		if out, _ := json.Marshal(result); string(out) != want {
			t.Errorf("mode %d:\ngot  %s\nwant %s", mode, out, want)
		}
		if len(reports) != 0 {
			t.Errorf("mode %d: reports %v, want none", mode, reports)
		}
	}
}

// Direct calls, as for variables given in Go, take defined bools too.
func TestDefinedBools_ParseValue(t *testing.T) {
	on := dbFlag(true)
	for _, tc := range []struct {
		value interface{}
		want  interface{}
	}{
		{dbFlag(true), true},
		{dbFlag(false), false},
		{&on, true},
		{(*dbFlag)(nil), nil},
	} {
		if got := graphql.Boolean.ParseValue(tc.value); got != tc.want {
			t.Errorf("ParseValue(%#v) = %v, want %v", tc.value, got, tc.want)
		}
		if got := graphql.Boolean.Serialize(tc.value); got != tc.want {
			t.Errorf("Serialize(%#v) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

type dbOptionalFlag bool

func (f dbOptionalFlag) Value() (driver.Value, error) {
	if !f {
		return nil, nil
	}
	return true, nil
}

// A defined bool with a Value method is not converted by its kind: it keeps
// the result it had.
func TestDefinedBools_Valuer(t *testing.T) {
	yes := dbOptionalFlag(true)
	for _, value := range []interface{}{yes, &yes} {
		if got := graphql.Boolean.Serialize(value); got != false {
			t.Errorf("Serialize(%v) = %v, want false", value, got)
		}
	}
}

type dnCode int

type dnCount uint32

type dnRatio float32

type dnBig int64

type dnSingle float32

type dnDouble float64

// Int and Float serialize a value of a defined numeric type as its
// underlying value, with the range checks of that value, also in lists,
// through a pointer and in a struct bound with BindFields.
func TestDefinedNumbers(t *testing.T) {
	code, ratio := dnCode(7), dnRatio(0.5)
	type bound struct {
		Codes  []dnCode  `json:"codes"`
		Counts []dnCount `json:"counts"`
	}
	fields := graphql.Fields{
		"code":      {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return code, nil }},
		"codePtr":   {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return &code, nil }},
		"codeNil":   {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return (*dnCode)(nil), nil }},
		"count":     {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return dnCount(9), nil }},
		"tooBig":    {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return dnBig(1 << 40), nil }},
		"single":    {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return dnSingle(2147483520), nil }},
		"singleBig": {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return dnSingle(2147483648), nil }},
		"inf":       {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return dnDouble(math.Inf(1)), nil }},
		"nan":       {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return dnDouble(math.NaN()), nil }},
		"nanInt":    {Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return dnDouble(math.NaN()), nil }},
		"codes":     {Type: graphql.NewList(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []dnCode{1, 2}, nil }},
		"ratio":     {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return ratio, nil }},
		"ratioPtr":  {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return &ratio, nil }},
		"codeFloat": {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return code, nil }},
		"bound": {Type: graphql.NewObject(graphql.ObjectConfig{Name: "Bound", Fields: graphql.BindFields(bound{})}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return bound{Codes: []dnCode{3}, Counts: []dnCount{4}}, nil
			}},
	}
	want := `{"data":{"bound":{"codes":[3],"counts":[4]},"code":7,"codeFloat":7,"codeNil":null,"codePtr":7,"codes":[1,2],"count":9,"inf":null,"nan":null,"nanInt":null,"ratio":0.5,"ratioPtr":0.5,"single":2147483520,"singleBig":null,"tooBig":null}}`
	for _, mode := range []graphql.SerializationMode{graphql.SerializationLenient, graphql.SerializationReport} {
		var reports []graphql.SerializationError
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
			Serialization: graphql.SerializationConfig{Mode: mode, OnInvalidValue: func(_ context.Context, e graphql.SerializationError) {
				reports = append(reports, e)
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ code codePtr codeNil count tooBig single singleBig inf nan nanInt codes ratio ratioPtr codeFloat bound { codes counts } }`})
		if out, _ := json.Marshal(result); string(out) != want {
			t.Errorf("mode %d:\ngot  %s\nwant %s", mode, out, want)
		}
		// Report mode sees no difference from strict serialization but the
		// values without a valid serialization, which both make null.
		var paths []string
		for _, r := range reports {
			paths = append(paths, r.Path[0].(string))
		}
		slices.Sort(paths)
		if mode == graphql.SerializationReport && !slices.Equal(paths, []string{"inf", "nan", "nanInt", "singleBig", "tooBig"}) {
			t.Errorf("reports %v", paths)
		}
	}
}

// Direct calls, as for variables given in Go, take defined numbers too, and
// reject a NaN or an infinity.
func TestDefinedNumbers_ParseValue(t *testing.T) {
	nan := dnDouble(math.NaN())
	for _, tt := range []struct {
		scalar *graphql.Scalar
		value  interface{}
		want   interface{}
	}{
		{graphql.Int, dnCode(7), 7},
		{graphql.Int, &nan, nil},
		{graphql.Int, dnDouble(math.Inf(-1)), nil},
		{graphql.Float, dnCount(3), 3.0},
		{graphql.Float, nan, nil},
	} {
		if got := tt.scalar.ParseValue(tt.value); got != tt.want {
			t.Errorf("%s.ParseValue(%v) = %v, want %v", tt.scalar.Name(), tt.value, got, tt.want)
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["n"], nil }},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `query($n: Int) { echo(n: $n) }`, VariableValues: map[string]interface{}{"n": dnCode(7)}})
	if out, _ := json.Marshal(result); string(out) != `{"data":{"echo":7}}` {
		t.Errorf("variable: %s", out)
	}
}

// dnOptional is a defined number whose Value says that zero is no value.
type dnOptional int64

func (o dnOptional) Value() (driver.Value, error) {
	if o == 0 {
		return nil, nil
	}
	return int64(o), nil
}

// A defined number with a Value method is not converted by its kind: it
// keeps the result it had, and strict serialization reads its Value.
func TestDefinedNumbers_Valuer(t *testing.T) {
	zero, five := dnOptional(0), dnOptional(5)
	for _, value := range []interface{}{zero, &zero, five, &five} {
		if got := graphql.Int.Serialize(value); got != nil {
			t.Errorf("Serialize(%v) = %v, want nil", value, got)
		}
	}
}

func TestTypeSystem_Scalar_ParseValueOutputDateTime(t *testing.T) {
	t1, _ := time.Parse(time.RFC3339, "2017-07-23T03:46:56.647Z")
	tests := []dateTimeSerializationTest{
		{nil, nil},
		{"", nil},
		{(*string)(nil), nil},
		{"2017-07-23", nil},
		{"2017-07-23T03:46:56.647Z", t1},
	}
	for _, test := range tests {
		val := graphql.DateTime.ParseValue(test.Value)
		if val != test.Expected {
			reflectedValue := reflect.ValueOf(test.Value)
			t.Fatalf("failed DateTime.ParseValue(%v(%v)), expected: %v, got %v", reflectedValue.Type(), test.Value, test.Expected, val)
		}
	}
}

func TestTypeSystem_Scalar_ParseLiteralOutputDateTime(t *testing.T) {
	t1, _ := time.Parse(time.RFC3339, "2017-07-23T03:46:56.647Z")
	for name, testCase := range map[string]struct {
		Literal  ast.Value
		Expected interface{}
	}{
		"String": {
			Literal: &ast.StringValue{
				Value: "2017-07-23T03:46:56.647Z",
			},
			Expected: t1,
		},
		"NotAString": {
			Literal:  &ast.IntValue{},
			Expected: nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			parsed := graphql.DateTime.ParseLiteral(testCase.Literal)
			if parsed != testCase.Expected {
				t.Fatalf("failed DateTime.ParseLiteral(%T(%v)), expected: %v, got %v", testCase.Literal, testCase.Literal, parsed, testCase.Expected)
			}
		})
	}
}

type intSerializationTest struct {
	Value    interface{}
	Expected interface{}
}

type float64SerializationTest struct {
	Value    interface{}
	Expected interface{}
}

type stringSerializationTest struct {
	Value    interface{}
	Expected string
}

type dateTimeSerializationTest struct {
	Value    interface{}
	Expected interface{}
}

type boolSerializationTest struct {
	Value    interface{}
	Expected bool
}

func TestTypeSystem_Scalar_SerializesOutputInt(t *testing.T) {
	tests := []intSerializationTest{
		{1, 1},
		{0, 0},
		{-1, -1},
		{float32(0.1), 0},
		{float32(1.1), 1},
		{float32(-1.1), -1},
		{float32(1e5), 100000},
		{float32(math.MaxFloat32), nil},
		{float64(0.1), 0},
		{float64(1.1), 1},
		{float64(-1.1), -1},
		{float64(1e5), 100000},
		{float64(math.MaxFloat32), nil},
		{float64(math.MaxFloat64), nil},
		// Maybe a safe Go/Javascript `int`, but bigger than 2^32, so not
		// representable as a GraphQL Int
		{9876504321, nil},
		{-9876504321, nil},
		// Too big to represent as an Int in Go, JavaScript or GraphQL
		{float64(1e100), nil},
		{float64(-1e100), nil},
		{"-1.1", -1},
		{"one", nil},
		{false, 0},
		{true, 1},
		{int8(1), 1},
		{int16(1), 1},
		{int32(1), 1},
		{int64(1), 1},
		{uint(1), 1},
		// Maybe a safe Go `uint`, but bigger than 2^32, so not
		// representable as a GraphQL Int
		{uint(math.MaxInt32 + 1), nil},
		{uint8(1), 1},
		{uint16(1), 1},
		{uint32(1), 1},
		{uint32(math.MaxUint32), nil},
		{uint64(1), 1},
		{uint64(math.MaxInt32), math.MaxInt32},
		{int64(math.MaxInt32) + int64(1), nil},
		{int64(math.MinInt32) - int64(1), nil},
		{uint64(math.MaxInt64) + uint64(1), nil},
		{byte(127), 127},
		{'世', int('世')},
		// testing types that don't match a value in the array.
		{[]int{}, nil},
	}

	for i, test := range tests {
		val := graphql.Int.Serialize(test.Value)
		if val != test.Expected {
			reflectedTestValue := reflect.ValueOf(test.Value)
			reflectedExpectedValue := reflect.ValueOf(test.Expected)
			reflectedValue := reflect.ValueOf(val)
			t.Fatalf("Failed test #%d - Int.Serialize(%v(%v)), expected: %v(%v), got %v(%v)",
				i, reflectedTestValue.Type(), test.Value,
				reflectedExpectedValue.Type(), test.Expected,
				reflectedValue.Type(), val,
			)
		}
	}
}

func TestTypeSystem_Scalar_SerializesOutputFloat(t *testing.T) {
	tests := []float64SerializationTest{
		{int(1), 1.0},
		{int(0), 0.0},
		{int(-1), -1.0},
		{float32(0.1), float32(0.1)},
		{float32(1.1), float32(1.1)},
		{float32(-1.1), float32(-1.1)},
		{float64(0.1), float64(0.1)},
		{float64(1.1), float64(1.1)},
		{float64(-1.1), float64(-1.1)},
		{"-1.1", -1.1},
		{"one", nil},
		{false, 0.0},
		{true, 1.0},
	}

	for i, test := range tests {
		val := graphql.Float.Serialize(test.Value)
		if val != test.Expected {
			reflectedTestValue := reflect.ValueOf(test.Value)
			reflectedExpectedValue := reflect.ValueOf(test.Expected)
			reflectedValue := reflect.ValueOf(val)
			t.Fatalf("Failed test #%d - Float.Serialize(%v(%v)), expected: %v(%v), got %v(%v)",
				i, reflectedTestValue.Type(), test.Value,
				reflectedExpectedValue.Type(), test.Expected,
				reflectedValue.Type(), val,
			)
		}
	}
}

func TestTypeSystem_Scalar_SerializesOutputStrings(t *testing.T) {
	tests := []stringSerializationTest{
		{"string", "string"},
		{int(1), "1"},
		{float32(-1.1), "-1.1"},
		{float64(-1.1), "-1.1"},
		{true, "true"},
		{false, "false"},
	}

	for _, test := range tests {
		val := graphql.String.Serialize(test.Value)
		if val != test.Expected {
			reflectedValue := reflect.ValueOf(test.Value)
			t.Fatalf("Failed String.Serialize(%v(%v)), expected: %v, got %v", reflectedValue.Type(), test.Value, test.Expected, val)
		}
	}
}

func TestTypeSystem_Scalar_SerializesOutputBoolean(t *testing.T) {
	tests := []boolSerializationTest{
		{"true", true},
		{"false", false},
		{"string", true},
		{"", false},
		{int(1), true},
		{int(0), false},
		{true, true},
		{false, false},
	}

	for _, test := range tests {
		val := graphql.Boolean.Serialize(test.Value)
		if val != test.Expected {
			reflectedValue := reflect.ValueOf(test.Value)
			t.Fatalf("Failed String.Boolean(%v(%v)), expected: %v, got %v", reflectedValue.Type(), test.Value, test.Expected, val)
		}
	}
}

func TestTypeSystem_Scalar_SerializeOutputDateTime(t *testing.T) {
	now := time.Now()
	nowString, err := now.MarshalText()
	if err != nil {
		t.Fatal(err)
	}

	tests := []dateTimeSerializationTest{
		{"string", nil},
		{int(1), nil},
		{float32(-1.1), nil},
		{float64(-1.1), nil},
		{true, nil},
		{false, nil},
		{now, string(nowString)},
		{&now, string(nowString)},
	}

	for _, test := range tests {
		val := graphql.DateTime.Serialize(test.Value)
		if val != test.Expected {
			reflectedValue := reflect.ValueOf(test.Value)
			t.Fatalf("Failed DateTime.Serialize(%v(%v)), expected: %v, got %v", reflectedValue.Type(), test.Value, test.Expected, val)
		}
	}
}

func TestJSONNumberScalarValues(t *testing.T) {
	if got := graphql.Int.Serialize(json.Number("42")); got != 42 {
		t.Errorf("Int.Serialize(json.Number) = %v, want 42", got)
	}
	if got := graphql.Float.Serialize(json.Number("1.5")); got != 1.5 {
		t.Errorf("Float.Serialize(json.Number) = %v, want 1.5", got)
	}
	for _, n := range []json.Number{"2147483648", "-2147483649", "1.5", "NaN"} {
		if got := graphql.Int.Serialize(n); got != nil {
			t.Errorf("Int.Serialize(%q) = %v, want nil", n, got)
		}
	}
	for _, n := range []json.Number{"NaN", "1e999", "0x1p2"} {
		if got := graphql.Float.Serialize(n); got != nil {
			t.Errorf("Float.Serialize(%q) = %v, want nil", n, got)
		}
	}
}

func TestJSONNumberIntExactValue(t *testing.T) {
	for _, test := range []struct {
		in   json.Number
		want interface{}
	}{
		{"1.0", 1},
		{"1e2", 100},
		{"1E+2", 100},
		{"-2.50e1", -25},
		{"-2.55e1", nil},
		{"-25.0e0", -25},
		{"0.0", 0},
		{"-0.0e-99999999999999999999", 0},
		{"0.00123e5", 123},
		{"2147483647.0", 2147483647},
		{"-2147483648e0", -2147483648},
		{"2147483648.0", nil},
		{"1.0000000000000001", nil},
		{"2147483647.00000001", nil},
		{"1e9999999", nil},
		{"1e-9999999", nil},
		{"1e99999999999999999999", nil},
		{"1e10", nil},
		{"0.5", nil},
		{"abc", nil},
		{"", nil},
	} {
		if got := graphql.Int.Serialize(test.in); got != test.want {
			t.Errorf("Int.Serialize(%q) = %v, want %v", test.in, got, test.want)
		}
		if got := graphql.Int.ParseValue(test.in); got != test.want {
			t.Errorf("Int.ParseValue(%q) = %v, want %v", test.in, got, test.want)
		}
	}
}

func TestJSONNumberPointers(t *testing.T) {
	n := json.Number("12")
	f := json.Number("2.5")
	var nilNumber *json.Number
	for _, test := range []struct {
		name string
		got  interface{}
		want interface{}
	}{
		{"Int.Serialize", graphql.Int.Serialize(&n), 12},
		{"Int.ParseValue", graphql.Int.ParseValue(&n), 12},
		{"Int.Serialize nil", graphql.Int.Serialize(nilNumber), nil},
		{"Int.ParseValue nil", graphql.Int.ParseValue(nilNumber), nil},
		{"Float.Serialize", graphql.Float.Serialize(&f), 2.5},
		{"Float.ParseValue", graphql.Float.ParseValue(&f), 2.5},
		{"Float.Serialize nil", graphql.Float.Serialize(nilNumber), nil},
		{"Float.ParseValue nil", graphql.Float.ParseValue(nilNumber), nil},
	} {
		if test.got != test.want {
			t.Errorf("%s = %v, want %v", test.name, test.got, test.want)
		}
	}
}

// TestIntParseLiteralRange parses Int literals at and past the bounds of a
// signed 32-bit integer: past them there is no Int, on any platform.
func TestIntParseLiteralRange(t *testing.T) {
	tests := []struct {
		literal string
		want    interface{}
	}{
		{"2147483647", 2147483647},
		{"-2147483648", -2147483648},
		{"2147483648", nil},
		{"-2147483649", nil},
		{"9223372036854775808", nil},
		{"0", 0},
	}
	for _, test := range tests {
		if got := graphql.Int.ParseLiteral(&ast.IntValue{Value: test.literal}); got != test.want {
			t.Errorf("Int.ParseLiteral(%s) = %#v, want %#v", test.literal, got, test.want)
		}
	}
}

// TestIntLiteralOutOfRangeFailsValidation checks that an argument with an Int
// literal past the 32-bit range fails validation, as a variable with the same
// value fails coercion.
func TestIntLiteralOutOfRangeFailsValidation(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{
				Type: graphql.Int,
				Args: graphql.FieldConfigArgument{"a": &graphql.ArgumentConfig{Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Args["a"], nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ x(a: 2147483647) }"}); len(result.Errors) > 0 ||
		result.Data.(map[string]interface{})["x"] != 2147483647 {
		t.Errorf("the largest Int: %v, %v", result.Data, result.Errors)
	}
	// A plan cache that normalizes keeps the literal in the document, so the
	// first request and the cached one fail validation alike.
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, c := range []*graphql.PlanCache{nil, cache, cache} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ x(a: 2147483648) }", PlanCache: c})
		if result.Data != nil || len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, `Argument "a" has invalid value 2147483648.`) {
			t.Errorf("past the largest Int, cache %v: %v, %v", c != nil, result.Data, result.Errors)
		}
	}
}

// TestIntLiteralOutOfRangeWithoutValidation checks what Execute gives for an
// Int literal past the 32-bit range when the document is not validated: the
// argument takes its default, or is left out of the arguments, with no error.
func TestIntLiteralOutOfRangeWithoutValidation(t *testing.T) {
	got := map[string]interface{}{}
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		a, found := p.Args["a"]
		got[p.Info.FieldName] = []interface{}{a, found}
		return "ok", nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{Type: graphql.String, Resolve: resolve,
				Args: graphql.FieldConfigArgument{"a": &graphql.ArgumentConfig{Type: graphql.Int}}},
			"y": &graphql.Field{Type: graphql.String, Resolve: resolve,
				Args: graphql.FieldConfigArgument{"a": &graphql.ArgumentConfig{Type: graphql.Int, DefaultValue: 7}}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := parser.Parse(parser.ParseParams{Source: "{ x(a: 2147483648) y(a: 2147483648) }"})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
	if len(result.Errors) > 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	want := map[string]interface{}{"x": []interface{}{nil, false}, "y": []interface{}{7, true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("arguments %v, want %v", got, want)
	}
}

// A value that already has the type its scalar serializes to is returned as
// it is, without a copy.
func TestScalars_SerializeWithoutAllocating(t *testing.T) {
	for name, test := range map[string]struct {
		scalar *graphql.Scalar
		value  interface{}
	}{
		"String":  {graphql.String, "text"},
		"ID":      {graphql.ID, "id"},
		"Int":     {graphql.Int, 100_000},
		"Float":   {graphql.Float, 1.5},
		"float32": {graphql.Float, float32(1.5)},
	} {
		if got := test.scalar.Serialize(test.value); got != test.value {
			t.Errorf("%s: %#v, want %#v", name, got, test.value)
		}
		if n := testing.AllocsPerRun(100, func() { test.scalar.Serialize(test.value) }); n != 0 {
			t.Errorf("%s: %v allocations, want none", name, n)
		}
	}
	if strconv.IntSize < 64 {
		return
	}
	for _, value := range []int64{math.MaxInt32 + 1, math.MinInt32 - 1} {
		if got := graphql.Int.Serialize(int(value)); got != nil {
			t.Errorf("Int of %d = %v, want nil", value, got)
		}
	}
}
