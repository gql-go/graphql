package graphql_test

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"testing"

	"github.com/gql-go/graphql"
)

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
		"codes":     {Type: graphql.NewList(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []dnCode{1, 2}, nil }},
		"ratio":     {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return ratio, nil }},
		"ratioPtr":  {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return &ratio, nil }},
		"codeFloat": {Type: graphql.Float, Resolve: func(graphql.ResolveParams) (interface{}, error) { return code, nil }},
		"bound": {Type: graphql.NewObject(graphql.ObjectConfig{Name: "Bound", Fields: graphql.BindFields(bound{})}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return bound{Codes: []dnCode{3}, Counts: []dnCount{4}}, nil
			}},
	}
	want := `{"data":{"bound":{"codes":[3],"counts":[4]},"code":7,"codeFloat":7,"codeNil":null,"codePtr":7,"codes":[1,2],"count":9,"inf":null,"nan":null,"ratio":0.5,"ratioPtr":0.5,"single":2147483520,"singleBig":null,"tooBig":null}}`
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
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ code codePtr codeNil count tooBig single singleBig inf nan codes ratio ratioPtr codeFloat bound { codes counts } }`})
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
		if mode == graphql.SerializationReport && !slices.Equal(paths, []string{"inf", "nan", "singleBig", "tooBig"}) {
			t.Errorf("reports %v", paths)
		}
	}
}
