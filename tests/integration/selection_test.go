package integration_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

func selectedNames(selections []graphql.Selection) []string {
	var names []string
	for _, s := range selections {
		names = append(names, s.Name())
	}
	return names
}

// shelfSchema has a list of shelves whose books, of type Book or of the
// interface Item that it implements, look at their selections with look.
func shelfSchema(t *testing.T, config graphql.SchemaConfig, field func(books *graphql.Field)) graphql.Schema {
	t.Helper()
	fields := func() graphql.Fields {
		return graphql.Fields{
			"title":   {Type: graphql.String},
			"pages":   {Type: graphql.Int},
			"reviews": {Type: graphql.String, Args: graphql.FieldConfigArgument{"ids": {Type: graphql.NewList(graphql.Int)}}},
		}
	}
	item := graphql.NewInterface(graphql.InterfaceConfig{Name: "Item", Fields: fields()})
	book := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book", Interfaces: []*graphql.Interface{item}, Fields: fields(),
		IsTypeOf: func(graphql.IsTypeOfParams) bool { return true },
	})
	books, items := &graphql.Field{Type: book}, &graphql.Field{Type: item}
	field(books)
	field(items)
	shelf := graphql.NewObject(graphql.ObjectConfig{Name: "Shelf", Fields: graphql.Fields{"book": books, "item": items}})
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"shelves": {
		Type: graphql.NewList(shelf),
		Args: graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return make([]struct{}, p.Args["n"].(int)), nil
		},
	}}})
	config.Types = []graphql.Type{book}
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Concurrent resolvers, and requests that share a plan, read the selections and
// their arguments at the same time.
func TestSelections_Concurrent(t *testing.T) {
	for name, mode := range map[string]graphql.CoercionMode{"legacy": graphql.CoercionLegacy, "spec": graphql.CoercionSpec} {
		schema := shelfSchema(t, graphql.SchemaConfig{
			Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
			Coercion:    graphql.CoercionConfig{Mode: mode},
		}, func(books *graphql.Field) {
			books.Resolve = func(p graphql.ResolveParams) (interface{}, error) {
				if got := selectedNames(p.Selections()); !reflect.DeepEqual(got, []string{"title", "reviews"}) {
					return nil, fmt.Errorf("selected %v", got)
				}
				reviews := append(p.Lookup("reviews"), p.Selections("Book")[1])
				for _, s := range reviews {
					args, err := graphql.SelectionArgsAs[struct{ IDs []int }](s)
					if err != nil || !reflect.DeepEqual(args.IDs, []int{1, 7}) {
						return nil, fmt.Errorf("arguments %v, %v", args, err)
					}
				}
				return struct{}{}, nil
			}
		})
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				result := graphql.Do(graphql.Params{
					Schema:         schema,
					PlanCache:      cache,
					RequestString:  `query($id: Int) { shelves(n: 20) { book { title reviews(ids: [1, $id]) } item { title ... on Book { reviews(ids: [1, $id]) } } } }`,
					VariableValues: map[string]interface{}{"id": 7},
				})
				if len(result.Errors) != 0 {
					t.Errorf("%s: %v", name, result.Errors[0])
				}
			})
		}
		wg.Wait()
	}
}

// Each call of a batch resolver, and the Params of a typed field, have the
// selections of their field.
func TestSelections_BatchAndTypedFields(t *testing.T) {
	var got [][]string
	schema := shelfSchema(t, graphql.SchemaConfig{}, func(books *graphql.Field) {
		books.BatchResolve = func(calls []graphql.ResolveParams) []graphql.BatchResult {
			for _, call := range calls {
				got = append(got, selectedNames(call.Selections()))
			}
			return make([]graphql.BatchResult, len(calls))
		}
	})
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a: shelves(n: 1) { book { title } } b: shelves(n: 1) { book { pages } } }`})
	if want := [][]string{{"title"}, {"pages"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("batch: got %v, want %v", got, want)
	}

	got = nil
	type book struct {
		Title string `json:"title"`
	}
	typed := graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, *book]{
		Type: graphql.NewObject(graphql.ObjectConfig{Name: "Typed", Fields: graphql.Fields{"title": {Type: graphql.String}}}),
		Resolve: func(p graphql.TypedParams[any, graphql.NoArgs]) (*book, error) {
			got = append(got, selectedNames(p.Params.Selections()))
			return &book{Title: "Dune"}, nil
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"book": typed}})})
	if err != nil {
		t.Fatal(err)
	}
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ book { title } }`})
	if want := [][]string{{"title"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("typed field: got %v, want %v", got, want)
	}
}

// ResolveParams built by hand, or changed by code that delegates to another
// resolver, answer from their Info.
func TestSelections_ParamsBuiltByHand(t *testing.T) {
	for name, mode := range map[string]graphql.CoercionMode{"legacy": graphql.CoercionLegacy, "spec": graphql.CoercionSpec} {
		var inExecution graphql.ResolveParams
		schema := shelfSchema(t, graphql.SchemaConfig{Coercion: graphql.CoercionConfig{Mode: mode}}, func(books *graphql.Field) {
			books.Resolve = func(p graphql.ResolveParams) (interface{}, error) {
				inExecution = p
				return nil, nil
			}
		})
		document, err := parser.Parse(parser.ParseParams{Source: `{ item { ...F title @skip(if: $skip) } } fragment F on Item { reviews(ids: $ids) }`})
		if err != nil {
			t.Fatal(err)
		}
		field := document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
		info := graphql.ResolveInfo{
			FieldName:      "item",
			FieldASTs:      []*ast.Field{field},
			ReturnType:     schema.Type("Item").(graphql.Output),
			Schema:         schema,
			Fragments:      map[string]ast.Definition{"F": document.Definitions[1].(ast.Definition)},
			VariableValues: map[string]interface{}{"skip": true, "ids": []interface{}{3}},
		}
		graphql.Do(graphql.Params{Schema: schema, RequestString: `query($skip: Boolean = false) { shelves(n: 1) { book { pages @skip(if: $skip) } } }`})
		if got := selectedNames(inExecution.Selections()); !reflect.DeepEqual(got, []string{"pages"}) {
			t.Errorf("%s: before the change: %v", name, got)
		}
		onlyVariables := inExecution
		onlyVariables.Info.VariableValues = map[string]interface{}{"skip": true, "ids": []interface{}{4}}
		if got := selectedNames(onlyVariables.Selections()); got != nil {
			t.Errorf("%s: with other variables: %v, want none", name, got)
		}
		inExecution.Info.FieldASTs, inExecution.Info.ReturnType = info.FieldASTs, info.ReturnType
		inExecution.Info.Fragments, inExecution.Info.VariableValues = info.Fragments, info.VariableValues
		for way, p := range map[string]graphql.ResolveParams{
			"by hand": {Context: context.Background(), Info: info}, "changed": inExecution,
		} {
			if got := selectedNames(p.Selections()); !reflect.DeepEqual(got, []string{"reviews"}) {
				t.Errorf("%s, %s: selected %v, want reviews", name, way, got)
			}
			if got := selectedNames(p.Selections("Book")); !reflect.DeepEqual(got, []string{"reviews"}) {
				t.Errorf("%s, %s: selected on Book %v, want reviews", name, way, got)
			}
			if args, err := graphql.SelectionArgsAs[struct{ IDs []int }](p.Selections()[0]); err != nil || !reflect.DeepEqual(args.IDs, []int{3}) {
				t.Errorf("%s, %s: arguments %v, %v", name, way, args, err)
			}
		}
	}
	if got := (graphql.ResolveParams{}).Selections(); got != nil {
		t.Errorf("the zero ResolveParams has selections: %v", got)
	}
}

// Arguments coerced for the execution are not those of a schema with another
// coercion mode that code puts in Info.
func TestSelections_InfoOfAnotherCoercionMode(t *testing.T) {
	var inExecution graphql.ResolveParams
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{"tag": {Type: graphql.String}}})
	child := graphql.NewObject(graphql.ObjectConfig{Name: "Child", Fields: graphql.Fields{"f": {
		Type: graphql.String,
		Args: graphql.FieldConfigArgument{"first": {Type: graphql.Int, DefaultValue: 10}, "filter": {Type: filter}},
	}}})
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"child": {
		Type: child,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			inExecution = p
			return nil, nil
		},
	}}})
	var schemas []graphql.Schema
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Coercion: graphql.CoercionConfig{Mode: mode}})
		if err != nil {
			t.Fatal(err)
		}
		schemas = append(schemas, schema)
	}
	graphql.Do(graphql.Params{Schema: schemas[0], RequestString: `{ child { f(first: null, filter: {tag: "a"}) } }`})
	first := func(p graphql.ResolveParams) interface{} {
		args, err := p.Selections()[0].Args()
		if err != nil {
			t.Fatal(err)
		}
		return args["first"]
	}
	if got := first(inExecution); got != 10 {
		t.Errorf("in the execution: %v, want the default", got)
	}
	inExecution.Info.Schema = schemas[1]
	if got := first(inExecution); got != nil {
		t.Errorf("with the other schema alone: %v, want null", got)
	}
	inExecution.Info.FieldASTs = append([]*ast.Field(nil), inExecution.Info.FieldASTs...)
	if got := first(inExecution); got != nil {
		t.Errorf("with the other schema: %v, want null", got)
	}
}

// Names of types that code takes from a client may repeat.
func TestSelectionsCost_TypeNames(t *testing.T) {
	var params graphql.ResolveParams
	schema := shelfSchema(t, graphql.SchemaConfig{}, func(books *graphql.Field) {
		books.Resolve = func(p graphql.ResolveParams) (interface{}, error) {
			params = p
			return nil, nil
		}
	})
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ shelves(n: 1) { item { title } } }`})
	testutil.ExpectLinearCost(t, 20_000, func(n int) func() {
		names := append(slices.Repeat([]string{"Missing"}, n), slices.Repeat([]string{"Book"}, n)...)
		return func() {
			if got := params.Selections(names...); len(got) != 1 {
				t.Fatalf("%d selections, want 1", len(got))
			}
		}
	})
}

// A resolver that looks ahead in each item of a list costs what it selects, and
// neither walks the document again nor coerces its arguments again.
func TestSelectionsCost(t *testing.T) {
	look := func(books *graphql.Field) {
		books.Resolve = func(p graphql.ResolveParams) (interface{}, error) {
			for _, s := range p.Selections() {
				if _, err := s.Args(); err != nil {
					return nil, err
				}
			}
			p.Selections("Book")
			p.Lookup("title")
			return nil, nil
		}
	}
	schema := shelfSchema(t, graphql.SchemaConfig{}, look)
	for name, query := range map[string]func(n int) string{
		"skipped selections": func(n int) string {
			return strings.Repeat("title @skip(if: true) ", n) + "pages"
		},
		"repeated selections": func(n int) string { return strings.Repeat("title ", n) },
		"fragments": func(n int) string {
			return strings.Repeat("... on Book { title } ...F ", n)
		},
		"long argument": func(n int) string {
			return "reviews(ids: [" + strings.Repeat("1 ", n) + "$id])"
		},
	} {
		for _, field := range []string{"book", "item"} {
			t.Run(name+"/"+field, func(t *testing.T) {
				testutil.ExpectLinearCost(t, 400, func(n int) func() {
					document, err := parser.Parse(parser.ParseParams{Source: fmt.Sprintf(
						`query($id: Int) { shelves(n: %d) { %s { %s } } } fragment F on Item { pages }`, n, field, query(n))})
					if err != nil {
						t.Fatal(err)
					}
					return func() {
						result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: map[string]interface{}{"id": 1}})
						if len(result.Errors) != 0 {
							t.Fatal(result.Errors[0])
						}
					}
				})
			})
		}
	}
}
