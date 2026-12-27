package integration_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/gql-go/graphql"
)

// argsResolver is a source that resolves its own fields.
type argsResolver struct {
	resolve graphql.FieldResolveFn
}

func (r argsResolver) Resolve(p graphql.ResolveParams) (interface{}, error) { return r.resolve(p) }

// Whatever receives the arguments of a field without arguments gets a map
// that is empty, not nil, and its own to change.
func TestResolveParams_ArgsOfAFieldWithoutArguments(t *testing.T) {
	// kept are the maps of the calls, as a resolver may keep them.
	var kept []map[string]interface{}
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		if p.Args == nil || len(p.Args) != 0 {
			t.Errorf("Args = %#v, want an empty map", p.Args)
		}
		p.Args["call"] = len(kept)
		kept = append(kept, p.Args)
		return "v", nil
	}
	batch := func(batched []graphql.ResolveParams) []graphql.BatchResult {
		results := make([]graphql.BatchResult, len(batched))
		for i, p := range batched {
			results[i].Value, results[i].Err = resolve(p)
		}
		return results
	}
	item := func(field graphql.Field) *graphql.Object {
		field.Type = graphql.String
		return graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{"a": &field, "b": &field}})
	}
	list := func(source interface{}, object *graphql.Object, config graphql.SchemaConfig) graphql.Schema {
		config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": {Type: graphql.NewList(object), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []interface{}{source, source}, nil
			}},
		}})
		return mustSchema(t, config)
	}
	source := map[string]interface{}{"a": "v", "b": "v"}
	for name, schema := range map[string]graphql.Schema{
		"resolver":                    list(source, item(graphql.Field{Resolve: resolve}), graphql.SchemaConfig{}),
		"batch resolver":              list(source, item(graphql.Field{BatchResolve: batch}), graphql.SchemaConfig{}),
		"FieldResolver":               list(argsResolver{resolve}, item(graphql.Field{}), graphql.SchemaConfig{}),
		"pointer to a FieldResolver":  list(&argsResolver{resolve}, item(graphql.Field{}), graphql.SchemaConfig{}),
		"default resolver of its own": list(source, item(graphql.Field{}), graphql.SchemaConfig{DefaultResolver: graphql.DefaultResolverConfig{Resolve: resolve}}),
		"middleware": list(source, item(graphql.Field{}), graphql.SchemaConfig{FieldMiddleware: []graphql.FieldMiddleware{
			func(parent *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
				if parent.Name() != "Item" {
					return next, nil
				}
				return resolve, nil
			},
		}}),
	} {
		t.Run(name, func(t *testing.T) {
			kept = nil
			cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
			for range 2 {
				result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { a b } }`, PlanCache: cache})
				if got := dataJSON(t, result); got != `{"items":[{"a":"v","b":"v"},{"a":"v","b":"v"}]}` || len(result.Errors) > 0 {
					t.Errorf("data = %s, errors = %v", got, result.Errors)
				}
			}
			if len(kept) != 8 {
				t.Errorf("%d calls, want 8", len(kept))
			}
			for i, args := range kept {
				if len(args) != 1 || args["call"] != i {
					t.Errorf("the map of call %d holds %v, want only its own number", i, args)
				}
			}
		})
	}
}

type executorAuthor struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type executorPost struct {
	ID     int             `json:"id"`
	Title  string          `json:"title"`
	Author *executorAuthor `json:"author"`
}

type executorUser struct {
	ID     int             `json:"id"`
	Name   string          `json:"name"`
	Email  string          `json:"email"`
	Active bool            `json:"active"`
	Score  float64         `json:"score"`
	City   string          `json:"city"`
	Posts  []*executorPost `json:"posts"`
}

// executorSchema serves 100 users with 5 posts each, whose fields the
// default resolver reads.
func executorSchema(t testing.TB) graphql.Schema {
	author := graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{
		"id": {Type: graphql.Int}, "name": {Type: graphql.String},
	}})
	post := graphql.NewObject(graphql.ObjectConfig{Name: "Post", Fields: graphql.Fields{
		"id": {Type: graphql.Int}, "title": {Type: graphql.String}, "author": {Type: author},
	}})
	user := graphql.NewObject(graphql.ObjectConfig{Name: "User", Fields: graphql.Fields{
		"id": {Type: graphql.Int}, "name": {Type: graphql.String}, "email": {Type: graphql.String},
		"active": {Type: graphql.Boolean}, "score": {Type: graphql.Float}, "city": {Type: graphql.String},
		"posts": {
			Type: graphql.NewList(post), Args: graphql.FieldConfigArgument{"first": {Type: graphql.Int}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Source.(*executorUser).Posts, nil },
		},
	}})
	users := make([]*executorUser, 100)
	for i := range users {
		users[i] = &executorUser{ID: i, Name: fmt.Sprint("user ", i), Email: "u@example.com", Active: true, Score: 1.5, City: "c"}
		for j := range 5 {
			users[i].Posts = append(users[i].Posts, &executorPost{ID: j, Title: "t", Author: &executorAuthor{ID: j, Name: "n"}})
		}
	}
	return mustSchema(t, graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"user": {
			Type: user, Args: graphql.FieldConfigArgument{"id": {Type: graphql.Int}},
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return users[0], nil },
		},
		"users": {Type: graphql.NewList(user), Resolve: func(graphql.ResolveParams) (interface{}, error) { return users, nil }},
	}})})
}

// The default resolver reads the fields of structs by their json tag, of
// types that hold a null included.
func TestDo_ValuesOfDefaultResolvedFields(t *testing.T) {
	type item struct {
		Name    string         `json:"full_name"`
		Total   int            `json:"count"`
		Share   float64        `json:"ratio"`
		Comment *string        `json:"note"`
		Present sql.NullString `json:"set"`
		Absent  sql.NullString `json:"not_set"`
	}
	schema := mustSchema(t, graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {
			Type: graphql.NewList(graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
				"full_name": {Type: graphql.String}, "count": {Type: graphql.Int}, "ratio": {Type: graphql.Float},
				"note": {Type: graphql.String}, "set": {Type: nullStringScalar}, "not_set": {Type: nullStringScalar},
			}})),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []item{{Name: "a", Total: 100_000, Share: 1.5, Present: sql.NullString{String: "s", Valid: true}}}, nil
			},
		},
	}})})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { full_name count ratio note set not_set } }`})
	want := `{"items":[{"count":100000,"full_name":"a","not_set":null,"note":null,"ratio":1.5,"set":"value:s"}]}`
	if got := dataJSON(t, result); got != want || len(result.Errors) > 0 {
		t.Errorf("data = %s, errors = %v; want %s", got, result.Errors, want)
	}
}

// A scalar of the application that panics for a plain Go value fails only its
// field or its list item, next to scalars of the library that take the value
// as it is.
func TestDo_ScalarPanicsForAPlainValue(t *testing.T) {
	picky := graphql.NewScalar(graphql.ScalarConfig{Name: "Picky", Serialize: func(value interface{}) interface{} {
		if value == "bad" {
			panic("bad value")
		}
		return value
	}})
	values := func(graphql.ResolveParams) (interface{}, error) { return []interface{}{"good", "bad", "good"}, nil }
	schema := mustSchema(t, graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"one":    {Type: picky, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "bad", nil }},
		"many":   {Type: graphql.NewList(picky), Resolve: values},
		"strict": {Type: graphql.NewList(graphql.NewNonNull(picky)), Resolve: values},
		"text":   {Type: graphql.NewList(graphql.String), Resolve: values},
	}})})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ one many strict text }`})
	if got := dataJSON(t, result); got != `{"many":["good",null,"good"],"one":null,"strict":null,"text":["good","bad","good"]}` {
		t.Errorf("data = %s", got)
	}
	paths := make([]string, len(result.Errors))
	for i, err := range result.Errors {
		paths[i] = fmt.Sprintf("%v %s", err.Path, err.Message)
	}
	want := []string{"[one] bad value", "[many 1] bad value", "[strict 1] bad value"}
	if !slices.Equal(paths, want) {
		t.Errorf("errors = %q, want %q", paths, want)
	}
}

// A field that the default resolver reads from a struct costs one
// allocation, that of its value as an interface.
func TestDo_AllocationsOfADefaultResolvedField(t *testing.T) {
	schema := executorSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	measure := func(query string) float64 {
		return testing.AllocsPerRun(20, func() {
			if result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, PlanCache: cache}); len(result.Errors) > 0 {
				t.Fatal(result.Errors)
			}
		})
	}
	one, four := measure(`{ users { name } }`), measure(`{ users { name email city score } }`)
	if perField := (four - one) / 300; perField > 1.1 {
		t.Errorf("%.2f allocations for each field, want 1", perField)
	}
}

// BenchmarkExecutor measures requests that a plan cache serves, alone and
// with the encoding of the result.
func BenchmarkExecutor(b *testing.B) {
	schema := executorSchema(b)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for _, d := range []struct{ name, query string }{
		{"Small", `query Q($id: Int) { user(id: $id) { id name posts(first: 5) { id title } } }`},
		{"List", `{ users { id name email active score city } }`},
		{"Nested", `{ users { id name posts { id title author { id name } } } }`},
	} {
		params := graphql.Params{Schema: schema, RequestString: d.query, PlanCache: cache, VariableValues: map[string]interface{}{"id": 1}}
		b.Run(d.name+"/do", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if result := graphql.Do(params); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
		b.Run(d.name+"/json", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				result := graphql.Do(params)
				if len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
				if _, err := json.Marshal(result); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
