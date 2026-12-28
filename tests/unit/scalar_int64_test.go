package unit_test

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// scalarEcho runs query, with variables as a request body carries them,
// against a field named echo that returns its argument v of type scalar. It
// returns the response and what the resolver received.
func scalarEcho(t *testing.T, scalar *graphql.Scalar, query, variables string) (string, interface{}) {
	t.Helper()
	var received interface{}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"echo": {
				Type: scalar,
				Args: graphql.FieldConfigArgument{"v": {Type: scalar}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					received = p.Args["v"]
					return received, nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]interface{}
	if variables != "" {
		if err := json.Unmarshal([]byte(variables), &values); err != nil {
			t.Fatal(err)
		}
	}
	out, err := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query, VariableValues: values}))
	if err != nil {
		t.Fatal(err)
	}
	return string(out), received
}

func TestInt64_Input(t *testing.T) {
	const (
		int64Var  = `query($v: Int64) { echo(v: $v) }`
		uint64Var = `query($v: Uint64) { echo(v: $v) }`
	)
	cases := []struct {
		name             string
		scalar           *graphql.Scalar
		query, variables string
		want             interface{}
		wantErr          string
	}{
		{"literal max", graphql.Int64, `{ echo(v: 9223372036854775807) }`, "", int64(math.MaxInt64), ""},
		{"literal min", graphql.Int64, `{ echo(v: -9223372036854775808) }`, "", int64(math.MinInt64), ""},
		{"literal string", graphql.Int64, `{ echo(v: "9007199254740993") }`, "", int64(9007199254740993), ""},
		{"literal too large", graphql.Int64, `{ echo(v: 9223372036854775808) }`, "", nil, `Expected type "Int64", found 9223372036854775808.`},
		{"literal float", graphql.Int64, `{ echo(v: 1.0) }`, "", nil, `Expected type "Int64", found 1.0.`},
		{"literal boolean", graphql.Int64, `{ echo(v: true) }`, "", nil, `Expected type "Int64", found true.`},
		{"literal plus sign", graphql.Int64, `{ echo(v: "+5") }`, "", nil, `Expected type "Int64", found "+5".`},
		{"variable", graphql.Int64, int64Var, `{"v": -42}`, int64(-42), ""},
		{"variable largest exact", graphql.Int64, int64Var, `{"v": 9007199254740991}`, int64(9007199254740991), ""},
		{"variable maybe rounded", graphql.Int64, int64Var, `{"v": 9007199254740993}`, nil, "Int64 cannot represent 9007199254740992 exactly as a number; send it as a string"},
		{"variable string", graphql.Int64, int64Var, `{"v": "9007199254740993"}`, int64(9007199254740993), ""},
		{"variable fraction", graphql.Int64, int64Var, `{"v": 1.5}`, nil, `Expected type "Int64", found "1.5".`},
		{"variable text", graphql.Int64, int64Var, `{"v": "1e3"}`, nil, `Expected type "Int64", found "1e3".`},
		{"variable boolean", graphql.Int64, int64Var, `{"v": true}`, nil, `Expected type "Int64", found "true".`},
		{"unsigned literal max", graphql.Uint64, `{ echo(v: 18446744073709551615) }`, "", uint64(math.MaxUint64), ""},
		{"unsigned variable string", graphql.Uint64, uint64Var, `{"v": "18446744073709551615"}`, uint64(math.MaxUint64), ""},
		{"unsigned variable maybe rounded", graphql.Uint64, uint64Var, `{"v": 18446744073709551615}`, nil, "Uint64 cannot represent 18446744073709552000 exactly as a number; send it as a string"},
		{"unsigned literal minus zero", graphql.Uint64, `{ echo(v: -0) }`, "", uint64(0), ""},
		{"unsigned negative", graphql.Uint64, uint64Var, `{"v": -1}`, nil, `Expected type "Uint64", found "-1".`},
		{"variable maybe rounded negative", graphql.Int64, int64Var, `{"v": -9007199254740993}`, nil, "Int64 cannot represent -9007199254740992 exactly as a number; send it as a string"},
		{"variable string negative", graphql.Int64, int64Var, `{"v": "-9007199254740993"}`, int64(-9007199254740993), ""},
		{"variable minus one", graphql.Int64, int64Var, `{"v": -1}`, int64(-1), ""},
		{"variable max", graphql.Int64, int64Var, `{"v": 9223372036854775807}`, nil, "Int64 cannot represent 9223372036854776000 exactly as a number; send it as a string"},
		{"variable min", graphql.Int64, int64Var, `{"v": -9223372036854775808}`, nil, "Int64 cannot represent -9223372036854776000 exactly as a number; send it as a string"},
		{"variable above the range", graphql.Int64, int64Var, `{"v": 9223372036854777856}`, nil, `Expected type "Int64", found "9.223372036854778e+18".`},
		{"variable below the range", graphql.Int64, int64Var, `{"v": -9223372036854777856}`, nil, `Expected type "Int64", found "-9.223372036854778e+18".`},
		{"variable far above the range", graphql.Int64, int64Var, `{"v": 1e30}`, nil, `Expected type "Int64", found "1e+30".`},
		{"unsigned variable maybe rounded at 2^53", graphql.Uint64, uint64Var, `{"v": 9007199254740993}`, nil, "Uint64 cannot represent 9007199254740992 exactly as a number; send it as a string"},
		{"unsigned variable above the range", graphql.Uint64, uint64Var, `{"v": 18446744073709555712}`, nil, `Expected type "Uint64", found "1.8446744073709556e+19".`},
		{"unsigned variable far above the range", graphql.Uint64, uint64Var, `{"v": 1e30}`, nil, `Expected type "Uint64", found "1e+30".`},
		{"unsigned variable large negative", graphql.Uint64, uint64Var, `{"v": -9007199254740993}`, nil, `Expected type "Uint64", found "-9.007199254740992e+15".`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, got := scalarEcho(t, c.scalar, c.query, c.variables)
			var response struct {
				Errors []struct {
					Message   string
					Locations []struct{ Line int }
				}
			}
			if err := json.Unmarshal([]byte(out), &response); err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(c.wantErr, "Expected type") && (len(response.Errors) != 1 || len(response.Errors[0].Locations) != 1) {
				t.Errorf("response %s; want one error with its location", out)
			}
			if c.wantErr == "" {
				if len(response.Errors) != 0 || got != c.want {
					t.Errorf("resolver got %v (%T), response %s; want %v", got, got, out, c.want)
				}
				return
			}
			if len(response.Errors) != 1 || !strings.Contains(response.Errors[0].Message, c.wantErr) || got != nil {
				t.Errorf("resolver got %v, response %s; want the error %q", got, out, c.wantErr)
			}
		})
	}
}

// An infinity is no integer, however large the type.
func TestInt64_InfiniteValue(t *testing.T) {
	for _, scalar := range []*graphql.Scalar{graphql.Int64, graphql.Uint64} {
		for _, value := range []interface{}{math.Inf(1), math.Inf(-1), float32(math.Inf(1))} {
			if got := scalar.ParseValue(value); got != nil {
				t.Errorf("%s.ParseValue(%v) = %v, want nil", scalar.Name(), value, got)
			}
		}
	}
}

// A json.Number, which a decoder with UseNumber gives, is exact.
func TestInt64_JSONNumber(t *testing.T) {
	if got := graphql.Int64.ParseValue(json.Number("9007199254740993")); got != int64(9007199254740993) {
		t.Errorf("got %v (%T)", got, got)
	}
	for text, want := range map[string]interface{}{
		"18446744073709551615": uint64(math.MaxUint64),
		"1.0":                  uint64(1),
		"1e3":                  uint64(1000),
		"-0":                   uint64(0),
		"1.5":                  nil,
		"1.0000000000000001":   nil,
		"18446744073709551616": nil,
		"1e999999999999":       nil,
		"x":                    nil,
	} {
		if got := graphql.Uint64.ParseValue(json.Number(text)); got != want {
			t.Errorf("%s: got %v (%T), want %v", text, got, got, want)
		}
	}
}

// int64Valuer is a driver.Valuer that returns value and err.
type int64Valuer struct {
	value driver.Value
	err   error
}

func (v int64Valuer) Value() (driver.Value, error) { return v.value, v.err }

// int64ValuerID is an integer that a database stores as text.
type int64ValuerID int64

func (id int64ValuerID) Value() (driver.Value, error) { return fmt.Sprintf("id-%d", int64(id)), nil }

// int64ValuerAmount is an amount that a database stores in cents.
type int64ValuerAmount float64

func (a int64ValuerAmount) Value() (driver.Value, error) { return int64(a * 100), nil }

func TestInt64_Serialize(t *testing.T) {
	type userID int64
	five := int32(5)
	resolve := func(scalar *graphql.Scalar, value interface{}) string {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"v": {Type: scalar, Resolve: func(graphql.ResolveParams) (interface{}, error) { return value, nil }},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return typedDo(t, schema, nil, `{ v }`)
	}
	for _, c := range []struct {
		name   string
		scalar *graphql.Scalar
		value  interface{}
		want   string
	}{
		{"max", graphql.Int64, int64(math.MaxInt64), "9223372036854775807"},
		{"defined type", graphql.Int64, userID(7), "7"},
		{"pointer", graphql.Int64, &five, "5"},
		{"nil pointer", graphql.Int64, (*int64)(nil), "null"},
		{"unsigned in range", graphql.Int64, uint64(8), "8"},
		{"whole float", graphql.Int64, 3.0, "3"},
		{"string", graphql.Int64, "9223372036854775807", "9223372036854775807"},
		{"unsigned max", graphql.Uint64, uint64(math.MaxUint64), "18446744073709551615"},
		{"sql.NullInt64", graphql.Int64, sql.NullInt64{Int64: math.MaxInt64, Valid: true}, "9223372036854775807"},
		{"null sql.NullInt64", graphql.Int64, sql.NullInt64{}, "null"},
		{"pointer to sql.NullInt64", graphql.Int64, &sql.NullInt64{Int64: 7, Valid: true}, "7"},
		{"nil pointer to sql.NullInt64", graphql.Int64, (*sql.NullInt64)(nil), "null"},
		{"sql.Null", graphql.Int64, sql.Null[int64]{V: 7, Valid: true}, "7"},
		{"embedded sql.NullInt64", graphql.Uint64, struct{ sql.NullInt64 }{sql.NullInt64{Int64: 7, Valid: true}}, "7"},
		{"sql.NullString", graphql.Uint64, sql.NullString{String: "18446744073709551615", Valid: true}, "18446744073709551615"},
		{"bytes of a driver.Valuer", graphql.Int64, int64Valuer{value: []byte("7")}, "7"},
		{"defined type with a Value method", graphql.Int64, int64ValuerID(7), "7"},
		{"defined float with a Value method", graphql.Int64, int64ValuerAmount(3), "3"},
	} {
		if got, want := resolve(c.scalar, c.value), `{"data":{"v":`+c.want+`}}`; got != want {
			t.Errorf("%s: got %s, want %s", c.name, got, want)
		}
	}
	cyclic := map[string]interface{}{}
	cyclic["self"] = cyclic
	for _, c := range []struct {
		name   string
		scalar *graphql.Scalar
		value  interface{}
		want   string
	}{
		{"out of range", graphql.Int64, uint64(math.MaxUint64), "Int64 cannot represent value: 18446744073709551615"},
		{"negative", graphql.Uint64, -1, "Uint64 cannot represent value: -1"},
		{"fraction", graphql.Int64, 1.5, "Int64 cannot represent value: 1.5"},
		{"rounded float", graphql.Int64, float64(1 << 60), "Int64 cannot represent value: 1152921504606847000"},
		{"rounded float32", graphql.Int64, float32(1 << 24), "Int64 cannot represent value: 16777216"},
		{"infinity", graphql.Int64, math.Inf(1), "Int64 cannot represent value: +Inf"},
		{"contains itself", graphql.Int64, cyclic, "Int64 cannot represent value: a value of type map[string]interface {}"},
		{"boolean", graphql.Int64, true, "Int64 cannot represent value: true"},
		{"text", graphql.Int64, "abc", `Int64 cannot represent value: \"abc\"`},
		{"text in a sql.NullString", graphql.Int64, sql.NullString{String: "abc", Valid: true}, `Int64 cannot represent value: {\"String\":\"abc\",\"Valid\":true}`},
		{"negative sql.NullInt64", graphql.Uint64, sql.NullInt64{Int64: -1, Valid: true}, `Uint64 cannot represent value: {\"Int64\":-1,\"Valid\":true}`},
		{"time in a sql.NullTime", graphql.Int64, sql.NullTime{Valid: true}, `Int64 cannot represent value: {\"Time\":\"0001-01-01T00:00:00Z\",\"Valid\":true}`},
		{"fraction of a defined float with a Value method", graphql.Int64, int64ValuerAmount(3.5), "Int64 cannot represent value: 3.5"},
		{"error of a driver.Valuer", graphql.Int64, int64Valuer{err: errors.New("closed")}, "Int64 cannot represent value: {}"},
	} {
		if got := resolve(c.scalar, c.value); !strings.HasPrefix(got, `{"data":{"v":null},"errors":[{"message":"`+c.want+`"`) {
			t.Errorf("%s: got %s, want the error %s", c.name, got, c.want)
		}
	}
}

// A registry gives the scalars to the Go types configured with them, in
// objects and arguments, and leaves the other integers as Int.
func TestInt64_ConfigureType(t *testing.T) {
	type record struct {
		ID     int64         `json:"id"`
		Parent *int64        `json:"parent"`
		Ref    sql.NullInt64 `json:"ref"`
		Size   uint64        `json:"size"`
		Count  int           `json:"count"`
	}
	type args struct {
		ID   int64   `json:"id"`
		Size *uint64 `json:"size"`
	}
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[int64](reg, graphql.ScalarOfConfig{Scalar: graphql.Int64}); err != nil {
		t.Fatal(err)
	}
	if err := graphql.ConfigureType[uint64](reg, graphql.ScalarOfConfig{Scalar: graphql.Uint64}); err != nil {
		t.Fatal(err)
	}
	object := graphql.ObjectOf[record](reg, graphql.ObjectOfConfig{Name: "Record"})
	for name, want := range map[string]string{"id": "Int64!", "parent": "Int64", "ref": "Int64", "size": "Uint64!", "count": "Int!"} {
		if got := object.Fields()[name].Type.String(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	schema := typedSchema(t, graphql.Fields{"record": {
		Type: object,
		Args: graphql.ArgsOf[args](reg),
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			a, err := graphql.ArgsAs[args](p)
			if err != nil {
				return nil, err
			}
			return record{ID: a.ID, Ref: sql.NullInt64{Int64: a.ID - 1, Valid: true}, Size: *a.Size}, nil
		},
	}})
	got := typedDo(t, schema, nil, `{ record(id: 9223372036854775807, size: "18446744073709551615") { id parent ref size count } }`)
	if want := `{"data":{"record":{"count":0,"id":9223372036854775807,"parent":null,"ref":9223372036854775806,"size":18446744073709551615}}}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A default value that is a driver.Valuer is printed as its integer.
func TestInt64_WrapperAsDefaultValue(t *testing.T) {
	schema := typedSchema(t, graphql.Fields{"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{
		"v": {Type: graphql.Int64, DefaultValue: sql.NullInt64{Int64: 7, Valid: true}},
	}}})
	if sdl := graphql.PrintSchema(schema); !strings.Contains(sdl, "f(v: Int64 = 7): Int") {
		t.Errorf("SDL without the default 7:\n%s", sdl)
	}
	got := typedDo(t, schema, nil, `{ __type(name: "Query") { fields { args { defaultValue } } } }`)
	if want := `{"data":{"__type":{"fields":[{"args":[{"defaultValue":"7"}]}]}}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The error of a number that may be rounded names the variable, its location
// and the part of the value, for each of them, in every coercion mode.
func TestInt64_RoundedVariableNamesItsPlace(t *testing.T) {
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"id":  {Type: graphql.Int64},
		"ids": {Type: graphql.NewList(graphql.Uint64)},
	}})
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionReport, graphql.CoercionSpec} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int64}, "in": {Type: input}}},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Do(graphql.Params{
			Schema:        schema,
			RequestString: `query($a: Int64, $in: Filter) { f(a: $a, in: $in) }`,
			VariableValues: map[string]interface{}{
				"a":  "9007199254740992",
				"in": map[string]interface{}{"id": float64(1 << 53), "ids": []interface{}{1.0, float64(1 << 54)}},
			},
		})
		want := `Variable "$in" got invalid value {"id":9007199254740992,"ids":[1,18014398509481984]}.
In field "id": Int64 cannot represent 9007199254740992 exactly as a number; send it as a string
In field "ids": In element #1: Uint64 cannot represent 18014398509481984 exactly as a number; send it as a string`
		if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != want {
			t.Errorf("mode %v: result = %v, %v; want the error %s", mode, result.Data, result.Errors, want)
			continue
		}
		if locations := result.Errors[0].Locations; len(locations) != 1 || locations[0].Line != 1 || locations[0].Column != 18 {
			t.Errorf("mode %v: locations = %v, want 1:18", mode, locations)
		}
		if result.Errors[0].Kind() != gqlerrors.KindVariables {
			t.Errorf("mode %v: the error is not of KindVariables", mode)
		}
	}
}

// panickingFloat panics when it is written in an error.
type panickingFloat float64

func (panickingFloat) MarshalJSON() ([]byte, error) { panic("no JSON") }

// A panic of the application's code below ParseValue is not an error of the
// variable.
func TestInt64_VariableThatPanics(t *testing.T) {
	schema := typedSchema(t, graphql.Fields{"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"v": {Type: graphql.Int64}}}})
	result := graphql.Do(graphql.Params{
		Schema: schema, RequestString: `query($v: Int64) { f(v: $v) }`,
		VariableValues: map[string]interface{}{"v": panickingFloat(1 << 53)},
	})
	if len(result.Errors) != 1 || result.Errors[0].Message != "no JSON" || result.Errors[0].Kind() != gqlerrors.KindPanic {
		t.Errorf("errors = %v, want the panic alone", result.Errors)
	}
}
