package graphql_test

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"math"
	"slices"
	"testing"

	"github.com/gql-go/graphql"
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
