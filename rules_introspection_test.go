package graphql_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

// introspectionDepthRule returns the rule on introspection, which is the last
// of the specified rules.
func introspectionDepthRule() graphql.ValidationRuleFn {
	return graphql.SpecifiedRules[len(graphql.SpecifiedRules)-1]
}

func TestMaxIntrospectionDepthRule_Passes(t *testing.T) {
	for _, query := range []string{
		testutil.IntrospectionQuery,
		`{ __schema { types { fields { type { fields { name } } } } } }`,
		`{ __type(name: "Dog") { interfaces { possibleTypes { name } } } }`,
		// Lists side by side do not multiply each other.
		`{ __type(name: "Dog") { fields { name } a: fields { name } b: fields { type { fields { name } } } } }`,
		`{ __type(name: "Dog") { ...T } } fragment T on __Type { fields { type { ofType { ofType { name } } } } }`,
		// The limit is for each query of the schema.
		`{ a: __type(name: "Dog") { ...T } b: __type(name: "Cat") { ...T } } fragment T on __Type { fields { type { fields { name } } } }`,
		// A field of the application may have the name of a list.
		`{ fields { fields { fields { fields } } } }`,
		// Unknown fragments and cycles are left to the rules about them.
		`{ __schema { types { ...Missing } } }`,
		`{ __type(name: "Dog") { ...T } } fragment T on __Type { name ...T }`,
	} {
		testutil.ExpectPassesRule(t, introspectionDepthRule(), query)
	}
}

func TestMaxIntrospectionDepthRule_Fails(t *testing.T) {
	const message = "Maximum introspection depth exceeded"
	for _, test := range []struct {
		query   string
		columns []int
	}{
		{`{ __schema { types { fields { type { fields { type { fields { name } } } } } } } }`, []int{3}},
		{`{ __type(name: "Dog") { fields { type { interfaces { possibleTypes { name } } } } } }`, []int{3}},
		{`{ __type(name: "In") { inputFields { type { inputFields { type { inputFields { name } } } } } } }`, []int{3}},
		{`{ __schema { types { ... { fields { type { ...A } } } } } } fragment A on __Type { fields { type { ...B } } } fragment B on __Type { x: fields { name } }`, []int{3}},
		{`{ ...Q } fragment Q on QueryRoot { __schema { types { fields { type { fields { type { fields { name } } } } } } } }`, []int{36}},
		// What is inside a query of the schema is not reported again.
		{`{ __schema { ... on QueryRoot { __type(name: "A") { fields { type { fields { type { fields { name } } } } } } } } }`, []int{3}},
		// Each query of the schema has an error of its own.
		{`{ a: __type(name: "A") { ...T } b: __type(name: "B") { name } c: __type(name: "C") { ...T } } fragment T on __Type { fields { type { fields { type { fields { name } } } } } }`, []int{3, 63}},
	} {
		var want []gqlerrors.FormattedError
		for _, column := range test.columns {
			want = append(want, testutil.RuleError(message, 1, column))
		}
		testutil.ExpectFailsRule(t, introspectionDepthRule(), test.query, want)
	}
}

// The rule measures each fragment once: the memory it takes grows with the
// size of the document, however many queries of the schema spread them.
func TestMaxIntrospectionDepthRule_LinearCost(t *testing.T) {
	allocated := func(n int) uint64 {
		var b strings.Builder
		b.WriteString("{ ")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "a%d: __schema { types { ...F%d } } ", i, i)
		}
		b.WriteString("} ")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "fragment F%d on __Type { name ...F%d } ", i, i+1)
		}
		fmt.Fprintf(&b, "fragment F%d on __Type { name }", n)
		doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
		if err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{introspectionDepthRule()})
		runtime.ReadMemStats(&after)
		if !result.IsValid {
			t.Fatal(result.Errors)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	// Linear work grows fourfold and quadratic work sixteenfold.
	if small, large := allocated(1000), allocated(4000); large > 8*small {
		t.Errorf("allocated %d bytes for 1000 and %d for 4000", small, large)
	}
}

// Requests are limited without any configuration, and tools read the schema as
// before.
func TestDo_LimitsIntrospectionDepth(t *testing.T) {
	result := graphql.Do(graphql.Params{Schema: *testutil.TestSchema, RequestString: `{ __schema { types { fields { type { fields { type { fields { name } } } } } } } }`})
	if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != "Maximum introspection depth exceeded" {
		t.Errorf("deep query: got %v, %v", result.Data, result.Errors)
	}
	result = graphql.Do(graphql.Params{Schema: *testutil.TestSchema, RequestString: testutil.IntrospectionQuery})
	if result.Data == nil || len(result.Errors) != 0 {
		t.Errorf("introspection query: got %v", result.Errors)
	}
}

// Only the introspection fields of the query type are limited: an application
// may have fields of the same names in other types.
func TestMaxIntrospectionDepthRule_FieldsOfTheApplication(t *testing.T) {
	var node *graphql.Object
	node = graphql.NewObject(graphql.ObjectConfig{Name: "Node", Fields: graphql.FieldsThunk(func() graphql.Fields {
		return graphql.Fields{"__type": {Type: node}, "fields": {Type: node}, "id": {Type: graphql.Int}}
	})})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"node": {Type: node}}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ node { __type { fields { fields { fields { id } } } } } }`})
	if len(result.Errors) != 0 {
		t.Error(result.Errors)
	}

	// An interface of the query type may declare the field of introspection.
	fields := graphql.Fields{"__schema": {Type: graphql.SchemaType}}
	reader := graphql.NewInterface(graphql.InterfaceConfig{Name: "Reader", Fields: fields, ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return nil }})
	schema, err = graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Interfaces: []*graphql.Interface{reader}, Fields: fields})})
	if err != nil {
		t.Fatal(err)
	}
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ ... on Reader { __schema { types { fields { type { fields { type { fields { name } } } } } } } } }`})
	if len(result.Errors) != 1 || result.Errors[0].Message != "Maximum introspection depth exceeded" {
		t.Errorf("through an interface: got %v", result.Errors)
	}
}

// A document built by hand may have a fragment without selections.
func TestMaxIntrospectionDepthRule_FragmentWithoutSelections(t *testing.T) {
	document, err := parser.Parse(parser.ParseParams{Source: `{ __schema { ...F } } fragment F on __Schema { types { name } }`})
	if err != nil {
		t.Fatal(err)
	}
	document.Definitions[1].(*ast.FragmentDefinition).SelectionSet = nil
	if result := graphql.ValidateDocument(testutil.TestSchema, document, []graphql.ValidationRuleFn{introspectionDepthRule()}); !result.IsValid {
		t.Error(result.Errors)
	}
}
