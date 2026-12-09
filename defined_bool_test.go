package graphql_test

import (
	"context"
	"database/sql/driver"
	"encoding/json"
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
