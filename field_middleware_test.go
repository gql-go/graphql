package graphql_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

// fmRecorder returns a middleware that records its name, the fields it
// wraps, and each call, and wraps only the fields that wrap accepts.
func fmRecorder(name string, calls *[]string, mu *sync.Mutex, wrap func(*graphql.Object, *graphql.FieldDefinition) bool) graphql.FieldMiddleware {
	return func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if wrap != nil && !wrap(parent, field) {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			mu.Lock()
			*calls = append(*calls, name+">"+parent.Name()+"."+field.Name)
			mu.Unlock()
			result, err := next(p)
			mu.Lock()
			*calls = append(*calls, name+"<"+parent.Name()+"."+field.Name)
			mu.Unlock()
			return result, err
		}, nil
	}
}

func fmDo(t *testing.T, schema graphql.Schema, query string, vars map[string]interface{}) string {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, VariableValues: vars})
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

type fmItem struct {
	Name  string `json:"name"`
	Price int    `json:"price"`
}

func fmItemType() *graphql.Object {
	return graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"name":  {Type: graphql.String},
		"price": {Type: graphql.Int},
	}})
}

// The first middleware is the outermost; a field a middleware does not wrap
// keeps its resolver, and fields without Resolve go through the chain with
// the default resolver.
func TestFieldMiddleware_Order(t *testing.T) {
	var calls []string
	var mu sync.Mutex
	onlyRoot := func(parent *graphql.Object, _ *graphql.FieldDefinition) bool { return parent.Name() == "Query" }
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"item": {Type: fmItemType(), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return fmItem{Name: "pen", Price: 2}, nil
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{
			fmRecorder("outer", &calls, &mu, nil),
			fmRecorder("inner", &calls, &mu, onlyRoot),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, plan := range map[string]bool{"Do": false, "ExecutePlan": true} {
		calls = nil
		var out string
		if plan {
			doc, err := parser.Parse(parser.ParseParams{Source: `{ item { name price } }`})
			if err != nil {
				t.Fatal(err)
			}
			p, err := graphql.PlanQuery(&schema, doc, "")
			if err != nil {
				t.Fatal(err)
			}
			result, _ := json.Marshal(graphql.ExecutePlan(p, graphql.ExecuteParams{Schema: schema, AST: doc}))
			out = string(result)
		} else {
			out = fmDo(t, schema, `{ item { name price } }`, nil)
		}
		if out != `{"data":{"item":{"name":"pen","price":2}}}` {
			t.Errorf("%s: %s", name, out)
		}
		want := []string{
			"outer>Query.item", "inner>Query.item", "inner<Query.item", "outer<Query.item",
			"outer>Item.name", "outer<Item.name", "outer>Item.price", "outer<Item.price",
		}
		if !slices.Equal(calls, want) {
			t.Errorf("%s: calls\n%v\nwant\n%v", name, calls, want)
		}
	}
}

type fmArgs struct {
	ID    string `graphql:"id"`
	Token string `graphql:"token"`
}

// A middleware that rewrites Args runs before a TypedField decodes them, and
// ArgsAsGiven sees the same Args; a refusing middleware stops the call before
// any decoding.
func TestFieldMiddleware_Args(t *testing.T) {
	var typed fmArgs
	var given []string
	decoded := false
	rewrite := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.Name != "typed" && field.Name != "given" {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			if p.Args["id"] == "forbidden" {
				return nil, errors.New("forbidden")
			}
			if plain, ok := p.Args["tokenPlain"]; ok {
				p.Args["token"] = "enc(" + plain.(string) + ")"
				delete(p.Args, "tokenPlain")
			}
			delete(p.Args, "secret")
			return next(p)
		}, nil
	}
	args := graphql.FieldConfigArgument{
		"id":         {Type: graphql.String},
		"token":      {Type: graphql.String},
		"tokenPlain": {Type: graphql.String},
		"secret":     {Type: graphql.String},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"typed": graphql.TypedField(graphql.TypedFieldConfig[interface{}, fmArgs, string]{
				Type: graphql.String,
				Args: args,
				Resolve: func(p graphql.TypedParams[interface{}, fmArgs]) (string, error) {
					decoded = true
					typed = p.Args
					return "ok", nil
				},
			}),
			"given": {Type: graphql.String, Args: args, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				_, g, err := graphql.ArgsAsGiven[fmArgs](p)
				given = g.Paths()
				return "ok", err
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{rewrite},
	})
	if err != nil {
		t.Fatal(err)
	}
	fmDo(t, schema, `{ typed(id: "1", tokenPlain: "s", secret: "x") given(id: "1", tokenPlain: "s", secret: "x") }`, nil)
	if typed != (fmArgs{ID: "1", Token: "enc(s)"}) {
		t.Errorf("typed args %+v", typed)
	}
	if !slices.Equal(given, []string{"ID", "Token"}) {
		t.Errorf("given %v", given)
	}
	decoded = false
	out := fmDo(t, schema, `{ typed(id: "forbidden") }`, nil)
	if decoded || !strings.Contains(out, `"forbidden"`) {
		t.Errorf("refused call: decoded %v, %s", decoded, out)
	}
}

// A middleware reads the Metadata of the field and of its parent type once,
// when the schema is built.
func TestFieldMiddleware_Metadata(t *testing.T) {
	built := 0
	middleware := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		model, _ := graphql.MetadataValue[string](parent.Metadata(), "model")
		label, ok := graphql.MetadataValue[string](field.Metadata, "label")
		if !ok {
			return next, nil
		}
		built++
		return func(p graphql.ResolveParams) (interface{}, error) {
			value, err := next(p)
			return fmt.Sprintf("%s/%s:%v", model, label, value), err
		}, nil
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Metadata: graphql.NewMetadata(map[string]interface{}{"model": "items"}), Fields: graphql.Fields{
		"name":  {Type: graphql.String, Metadata: graphql.NewMetadata(map[string]interface{}{"label": "Name"})},
		"price": {Type: graphql.Int},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"item": {Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) { return fmItem{Name: "pen", Price: 2}, nil }},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{middleware},
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if out := fmDo(t, schema, `{ item { name price } }`, nil); out != `{"data":{"item":{"name":"items/Name:pen","price":2}}}` {
			t.Errorf("got %s", out)
		}
	}
	if built != 1 {
		t.Errorf("the middleware wrapped %d times, want once", built)
	}
}

// One type in two schemas follows the middleware of each.
func TestFieldMiddleware_TwoSchemas(t *testing.T) {
	item := fmItemType()
	newSchema := func(suffix string) graphql.Schema {
		var chain []graphql.FieldMiddleware
		if suffix != "" {
			chain = append(chain, func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
				if field.Name != "name" {
					return next, nil
				}
				return func(p graphql.ResolveParams) (interface{}, error) {
					v, err := next(p)
					return fmt.Sprint(v) + suffix, err
				}, nil
			})
		}
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"item": {Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) { return fmItem{Name: "pen"}, nil }},
			}}),
			FieldMiddleware: chain,
		})
		if err != nil {
			t.Fatal(err)
		}
		return schema
	}
	a, b, plain := newSchema("!"), newSchema("?"), newSchema("")
	for schema, want := range map[*graphql.Schema]string{&a: "pen!", &b: "pen?", &plain: "pen"} {
		if out := fmDo(t, *schema, `{ item { name } }`, nil); out != `{"data":{"item":{"name":"`+want+`"}}}` {
			t.Errorf("got %s, want %s", out, want)
		}
	}
}

// A field added by AppendType is wrapped when it is appended; one added by
// AddFieldConfig after NewSchema is wrapped on first use, once, also when
// many requests use it first at the same time.
func TestFieldMiddleware_LaterFields(t *testing.T) {
	var built atomic.Int32
	middleware := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		built.Add(1)
		if parent.Name() == "Query" && field.Name == "base" {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			v, err := next(p)
			return fmt.Sprint(v) + "+", err
		}, nil
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"base": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "b", nil }},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, FieldMiddleware: []graphql.FieldMiddleware{middleware}})
	if err != nil {
		t.Fatal(err)
	}
	extra := graphql.NewObject(graphql.ObjectConfig{Name: "Extra", Fields: graphql.Fields{
		"x": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "x", nil }},
	}})
	if err := schema.AppendType(extra); err != nil {
		t.Fatal(err)
	}
	if built.Load() != 2 {
		t.Errorf("NewSchema and AppendType wrapped %d fields, want 2", built.Load())
	}

	const n = 20
	for i := range n {
		name := fmt.Sprintf("late%d", i)
		query.AddFieldConfig(name, &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return name, nil }})
	}
	// Fields redefines the type's fields after AddFieldConfig; doing it here
	// keeps that out of the requests, so that they race only on wrapping.
	query.Fields()
	built.Store(0)
	var fields []string
	for i := range n {
		fields = append(fields, fmt.Sprintf("late%d", i))
	}
	request := "{ base " + strings.Join(fields, " ") + " }"
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: request})
			data, _ := result.Data.(map[string]interface{})
			if len(result.Errors) > 0 || data["late3"] != "late3+" || data["base"] != "b" {
				t.Errorf("late fields: %v %v", data, result.Errors)
			}
		}()
	}
	wg.Wait()
	// AddFieldConfig redefines every field of the type, so base is wrapped
	// again with the new ones, once each.
	if built.Load() != n+1 {
		t.Errorf("fields wrapped %d times, want %d", built.Load(), n+1)
	}
}

// An error or a panic of a middleware makes the schema fail to build, and
// AppendType leave it as it was; a field wrapped late fails instead. A panic
// of the function a middleware returns is a field error.
func TestFieldMiddleware_Errors(t *testing.T) {
	failing := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		switch field.Name {
		case "bad":
			return nil, errors.New("unknown role")
		case "panics":
			panic("broken")
		case "nil":
			return nil, nil
		case "boom":
			return func(graphql.ResolveParams) (interface{}, error) { panic("at call") }, nil
		}
		return next, nil
	}
	queryWith := func(name string) *graphql.Object {
		return graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{name: {Type: graphql.String}}})
	}
	for name, want := range map[string]string{
		"bad":    "graphql: field middleware for Query.bad: unknown role",
		"panics": "graphql: field middleware for Query.panics: broken",
		"nil":    "graphql: field middleware for Query.nil: returned no resolver and no error",
	} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryWith(name), FieldMiddleware: []graphql.FieldMiddleware{failing}})
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}

	query := queryWith("ok")
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, FieldMiddleware: []graphql.FieldMiddleware{failing}})
	if err != nil {
		t.Fatal(err)
	}
	appended := graphql.NewObject(graphql.ObjectConfig{Name: "Appended", Fields: graphql.Fields{"bad": {Type: graphql.String}}})
	if err := schema.AppendType(appended); err == nil || !strings.Contains(err.Error(), "Appended.bad: unknown role") {
		t.Errorf("AppendType: %v", err)
	}
	if schema.Type("Appended") != nil {
		t.Error("the refused type must not stay in the schema")
	}
	query.AddFieldConfig("bad", &graphql.Field{Type: graphql.String})
	query.AddFieldConfig("boom", &graphql.Field{Type: graphql.String})
	out := fmDo(t, schema, `{ ok bad boom }`, nil)
	if !strings.Contains(out, `Query.bad: unknown role`) || !strings.Contains(out, `at call`) || !strings.Contains(out, `"ok":null`) {
		t.Errorf("late errors: %s", out)
	}
}

// Authorization fails closed: every root field is wrapped, a field neither
// public nor given a role fails the schema, and a known role is checked on
// each call.
func TestFieldMiddleware_FailClosedAuthorization(t *testing.T) {
	type roleKey struct{}
	// The roots are known by identity, whatever their names.
	var roots []*graphql.Object
	authorize := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if !slices.Contains(roots, parent) {
			return next, nil
		}
		if public, _ := graphql.MetadataValue[bool](field.Metadata, "public"); public {
			return next, nil
		}
		role, ok := graphql.MetadataValue[string](field.Metadata, "role")
		if !ok {
			return nil, errors.New("no role and not public")
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			if p.Context.Value(roleKey{}) != role {
				return nil, errors.New("forbidden")
			}
			return next(p)
		}, nil
	}
	value := func(graphql.ResolveParams) (interface{}, error) { return "v", nil }
	forgottenRoot := graphql.NewObject(graphql.ObjectConfig{Name: "Root", Fields: graphql.Fields{
		"forgotten": {Type: graphql.String, Resolve: value},
	}})
	roots = []*graphql.Object{forgottenRoot}
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:           forgottenRoot,
		FieldMiddleware: []graphql.FieldMiddleware{authorize},
	})
	if err == nil || !strings.Contains(err.Error(), "Root.forgotten: no role and not public") {
		t.Errorf("an unmarked root field must fail the schema: %v", err)
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"open":   {Type: graphql.String, Resolve: value, Metadata: graphql.NewMetadata(map[string]interface{}{"public": true})},
		"admins": {Type: graphql.String, Resolve: value, Metadata: graphql.NewMetadata(map[string]interface{}{"role": "admin"})},
	}})
	roots = []*graphql.Object{query}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:           query,
		FieldMiddleware: []graphql.FieldMiddleware{authorize},
	})
	if err != nil {
		t.Fatal(err)
	}
	for role, want := range map[string]string{"admin": `{"data":{"admins":"v","open":"v"}}`, "guest": `"forbidden"`} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ open admins }`, Context: context.WithValue(context.Background(), roleKey{}, role)})
		out, _ := json.Marshal(result)
		if !strings.Contains(string(out), want) {
			t.Errorf("%s: %s", role, out)
		}
	}
}

// The introspection fields are not wrapped: a middleware never sees
// __typename, __schema, __type or the fields of the introspection types.
func TestFieldMiddleware_Introspection(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	middleware := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		mu.Lock()
		seen = append(seen, parent.Name()+"."+field.Name)
		mu.Unlock()
		return next, nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"item": {Type: fmItemType(), Resolve: func(graphql.ResolveParams) (interface{}, error) { return fmItem{}, nil }},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{middleware},
	})
	if err != nil {
		t.Fatal(err)
	}
	fmDo(t, schema, `{ __typename item { __typename name } __schema { queryType { name } } __type(name: "Item") { name } }`, nil)
	slices.Sort(seen)
	if !slices.Equal(seen, []string{"Item.name", "Item.price", "Query.item"}) {
		t.Errorf("wrapped %v", seen)
	}
}

// fmListSchema returns a query of n objects with width scalar fields each,
// with the middleware given.
func fmListSchema(b *testing.B, n, width int, chain []graphql.FieldMiddleware) (graphql.Schema, string) {
	fields := graphql.Fields{}
	var names []string
	row := map[string]interface{}{}
	for i := range width {
		name := fmt.Sprintf("f%d", i)
		fields[name] = &graphql.Field{Type: graphql.Int}
		names = append(names, name)
		row[name] = i
	}
	rows := make([]map[string]interface{}, n)
	for i := range rows {
		rows[i] = row
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"rows": {Type: graphql.NewList(graphql.NewObject(graphql.ObjectConfig{Name: "Row", Fields: fields})),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return rows, nil }},
		}}),
		FieldMiddleware: chain,
	})
	if err != nil {
		b.Fatal(err)
	}
	return schema, "{ rows { " + strings.Join(names, " ") + " } }"
}

func BenchmarkFieldMiddleware(b *testing.B) {
	passThrough := func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) { return next(p) }
	}
	rootOnly := func(parent *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if parent.Name() != "Query" {
			return next, nil
		}
		return passThrough(next), nil
	}
	everyField := func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		return passThrough(next), nil
	}
	for _, bench := range []struct {
		name  string
		chain []graphql.FieldMiddleware
	}{
		{"none", nil},
		{"root-only", []graphql.FieldMiddleware{rootOnly}},
		{"every-field", []graphql.FieldMiddleware{everyField}},
	} {
		b.Run(bench.name, func(b *testing.B) {
			schema, query := fmListSchema(b, 300, 20, bench.chain)
			doc, err := parser.Parse(parser.ParseParams{Source: query})
			if err != nil {
				b.Fatal(err)
			}
			plan, err := graphql.PlanQuery(&schema, doc, "")
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if result := graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema, AST: doc}); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
	}
}

// Without middleware, a plan reads each field's resolver when it runs, as
// before field middleware: a resolver replaced after the plan is built runs.
func TestFieldMiddleware_NoneReadsResolverAtExecution(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"v": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "old", nil }},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ v }`})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	query.Fields()["v"].Resolve = func(graphql.ResolveParams) (interface{}, error) { return "new", nil }
	if out, _ := json.Marshal(graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema, AST: doc})); string(out) != `{"data":{"v":"new"}}` {
		t.Errorf("got %s", out)
	}
}
