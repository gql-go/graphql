package graphql_test

import (
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
)

type integerSlices struct {
	Int16s  []int16  `json:"int16s"`
	Uints   []uint   `json:"uints"`
	Uint8s  []uint8  `json:"uint8s"`
	Uint16s []uint16 `json:"uint16s"`
	Uint32s []uint32 `json:"uint32s"`
	Uint64s []uint64 `json:"uint64s"`
	Small   int16    `json:"small"`
	Count   uint     `json:"count"`
}

func TestBindFields_IntegerSlices(t *testing.T) {
	fields := graphql.BindFields(integerSlices{})
	for _, name := range []string{"int16s", "uints", "uint8s", "uint16s", "uint32s", "uint64s"} {
		f, ok := fields[name]
		if !ok {
			t.Fatalf("no field %s", name)
		}
		if got := f.Type.String(); got != "[Int]" {
			t.Errorf("%s: type %s, want [Int]", name, got)
		}
	}
	// Non-slice fields of these types keep their current mapping.
	for _, name := range []string{"small", "count"} {
		if got := fields[name].Type.String(); got != "String" {
			t.Errorf("%s: type %s, want String", name, got)
		}
	}

	source := integerSlices{
		Int16s: []int16{-1, 2}, Uints: []uint{3}, Uint8s: []uint8{4}, Uint16s: []uint16{5},
		Uint32s: []uint32{6}, Uint64s: []uint64{7},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{"value": &graphql.Field{
			Type:    graphql.NewObject(graphql.ObjectConfig{Name: "IntegerSlices", Fields: fields}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return source, nil },
		}},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ value { int16s uints uint8s uint16s uint32s uint64s } }`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	want := map[string]interface{}{"value": map[string]interface{}{
		"int16s": []interface{}{-1, 2}, "uints": []interface{}{3}, "uint8s": []interface{}{4},
		"uint16s": []interface{}{5}, "uint32s": []interface{}{6}, "uint64s": []interface{}{7},
	}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data = %#v, want %#v", result.Data, want)
	}
}
