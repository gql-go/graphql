package graphql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

// benchJSONItem is a struct read through its json tags, the most common
// source of DefaultResolveFn.
type benchJSONItem struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	Phone     string  `json:"phone"`
	Street    string  `json:"street"`
	City      string  `json:"city"`
	Country   string  `json:"country"`
	Score     float64 `json:"score"`
	Active    bool    `json:"active"`
	CreatedAt string  `json:"created_at"`
}

// benchGQLItem is a struct read through its gql tags.
type benchGQLItem struct {
	ID        string  `gql:"name:id"`
	Name      string  `gql:"name:name"`
	Email     string  `gql:"name:email"`
	Phone     string  `gql:"name:phone"`
	Street    string  `gql:"name:street"`
	City      string  `gql:"name:city"`
	Country   string  `gql:"name:country"`
	Score     float64 `gql:"name:score"`
	Active    bool    `gql:"name:active"`
	CreatedAt string  `gql:"name:created_at"`
}

func benchDefaultResolve(b *testing.B, source interface{}, field string) {
	b.Helper()
	params := graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: field}}
	b.ReportAllocs()
	for b.Loop() {
		if value, err := graphql.DefaultResolveFn(params); err != nil || value != "x" {
			b.Fatal(value, err)
		}
	}
}

// The last field is the one that costs most to find.
func BenchmarkDefaultResolveFn(b *testing.B) {
	b.Run("json", func(b *testing.B) { benchDefaultResolve(b, &benchJSONItem{CreatedAt: "x"}, "created_at") })
	b.Run("gql", func(b *testing.B) { benchDefaultResolve(b, &benchGQLItem{CreatedAt: "x"}, "created_at") })
	b.Run("name", func(b *testing.B) { benchDefaultResolve(b, &benchJSONItem{CreatedAt: "x"}, "CreatedAt") })
	b.Run("map", func(b *testing.B) {
		benchDefaultResolve(b, map[string]interface{}{"id": "1", "name": "n", "created_at": "x"}, "created_at")
	})
}

// A list of structs resolved by DefaultResolveFn alone.
func BenchmarkDefaultResolveFn_List1K(b *testing.B) {
	items := make([]*benchJSONItem, 1000)
	for i := range items {
		items[i] = &benchJSONItem{ID: fmt.Sprint(i), Name: "n", Email: "e", City: "c", Score: 1, Active: true, CreatedAt: "t"}
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"id":         {Type: graphql.String},
		"name":       {Type: graphql.String},
		"email":      {Type: graphql.String},
		"city":       {Type: graphql.String},
		"score":      {Type: graphql.Float},
		"active":     {Type: graphql.Boolean},
		"created_at": {Type: graphql.String},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {
			Type:    graphql.NewList(item),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return items, nil },
		},
	}})})
	if err != nil {
		b.Fatal(err)
	}
	request := `{ items { id name email city score active created_at } }`
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: request})
	if got := fmt.Sprint(result.Data); !strings.Contains(got, "map[active:true city:c created_at:t email:e id:999 name:n score:1]") {
		b.Fatalf("data %.200s", got)
	}
	b.ReportAllocs()
	for b.Loop() {
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: request}); len(result.Errors) > 0 {
			b.Fatal(result.Errors)
		}
	}
}
