package unit_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

const cacheTenant graphql.CacheScope = "tenant"

// cacheCalls counts the calls of the resolvers of cacheSchema.
type cacheCalls struct {
	me, flag, countries, echo, fails, bump, slow, nan atomic.Int64
	// slowGate, when set, is called by the slow field before it returns.
	slowGate func()
	// nanValue, when set, is what the nan field returns instead of a
	// channel.
	nanValue interface{}
}

// cacheSchema returns a schema whose fields carry the cache hints the tests
// of the cache policy and of the response cache combine.
func cacheSchema(t testing.TB, calls *cacheCalls) graphql.Schema {
	t.Helper()
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": {Type: graphql.ID}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return nil
		},
	})
	user := graphql.NewObject(graphql.ObjectConfig{
		Name:       "User",
		Interfaces: []*graphql.Interface{node},
		CacheHint:  &graphql.CacheHint{MaxAge: 2 * time.Minute},
		Fields: graphql.Fields{
			"id":     {Type: graphql.ID},
			"name":   {Type: graphql.String},
			"secret": {Type: graphql.String, CacheHint: &graphql.CacheHint{}},
		},
	})
	user.AddFieldConfig("friend", &graphql.Field{Type: user})
	country := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Country",
		Interfaces: []*graphql.Interface{node},
		CacheHint:  &graphql.CacheHint{MaxAge: 30 * time.Minute, Scope: graphql.CacheShared},
		Fields: graphql.Fields{
			"id":   {Type: graphql.ID},
			"code": {Type: graphql.String},
		},
	})
	shared := func(maxAge time.Duration) *graphql.CacheHint {
		return &graphql.CacheHint{MaxAge: maxAge, Scope: graphql.CacheShared}
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"me": {
			Type:      user,
			CacheHint: &graphql.CacheHint{MaxAge: time.Minute},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				calls.me.Add(1)
				caller, _ := p.Context.Value(cacheCallerKey{}).(string)
				return map[string]interface{}{"id": caller, "name": "name of " + caller}, nil
			},
		},
		"flag": {
			Type:      graphql.Boolean,
			CacheHint: &graphql.CacheHint{MaxAge: 5 * time.Minute, Scope: cacheTenant},
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				calls.flag.Add(1)
				return true, nil
			},
		},
		"countries": {
			Type:      graphql.NewList(country),
			CacheHint: shared(time.Hour),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				n := calls.countries.Add(1)
				return []interface{}{
					map[string]interface{}{"id": "1", "code": "BR"},
					map[string]interface{}{"id": "2", "code": "PT", "call": n},
				}, nil
			},
		},
		"node":  {Type: node, CacheHint: shared(10 * time.Minute)},
		"plain": {Type: graphql.String},
		"never": {Type: graphql.String, CacheHint: &graphql.CacheHint{Scope: graphql.CacheShared}},
		"echo": {
			Type:      graphql.Int,
			Args:      graphql.FieldConfigArgument{"v": {Type: graphql.Int}, "o": {Type: cacheFilter}},
			CacheHint: shared(time.Hour),
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				calls.echo.Add(1)
				return p.Args["v"], nil
			},
		},
		"fails": {
			Type:      graphql.String,
			CacheHint: shared(time.Hour),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				calls.fails.Add(1)
				return nil, errors.New("failed")
			},
		},
		"nan": {
			Type:      cacheRaw,
			CacheHint: shared(time.Hour),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				calls.nan.Add(1)
				if calls.nanValue != nil {
					return calls.nanValue, nil
				}
				return make(chan int), nil
			},
		},
		"kind": {
			Type:      graphql.String,
			Args:      graphql.FieldConfigArgument{"v": {Type: cacheRaw}},
			CacheHint: shared(time.Hour),
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Args["v"], nil
			},
		},
		"slow": {
			Type:      graphql.String,
			CacheHint: shared(time.Hour),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				calls.slow.Add(1)
				if calls.slowGate != nil {
					calls.slowGate()
				}
				return "done", nil
			},
		},
	}})
	mutation := graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
		"bump": {
			Type:      graphql.Int,
			CacheHint: shared(time.Hour),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return int(calls.bump.Add(1)), nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Mutation: mutation, Types: []graphql.Type{user, country}})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

type cacheCallerKey struct{}

// cacheRaw is a scalar that serializes any value as it is, including one
// that JSON cannot encode, and whose variable values become the name of
// their Go type.
var cacheRaw = graphql.NewScalar(graphql.ScalarConfig{
	Name:         "Raw",
	Serialize:    func(value interface{}) interface{} { return value },
	ParseValue:   func(value interface{}) interface{} { return fmt.Sprintf("%T", value) },
	ParseLiteral: func(value ast.Value) interface{} { return value.GetValue() },
})

var cacheFilter = graphql.NewInputObject(graphql.InputObjectConfig{
	Name: "Filter",
	Fields: graphql.InputObjectConfigFieldMap{
		"a": {Type: graphql.Int},
		"b": {Type: graphql.Int},
	},
})

func cachePlan(t testing.TB, schema *graphql.Schema, query string) *graphql.Plan {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query, Options: parser.ParseOptions{MaxDepth: -1}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestCachePolicy_MostRestrictive(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	caller, tenant := graphql.CachePerCaller, cacheTenant
	cases := []struct {
		name, query string
		maxAge      time.Duration
		scopes      []graphql.CacheScope
		blocker     string
	}{
		{name: "shared field and type", query: `{ countries { code } }`, maxAge: 30 * time.Minute},
		{name: "per caller by the zero value", query: `{ me { name } }`, maxAge: time.Minute, scopes: []graphql.CacheScope{caller}},
		{name: "the type's hint is the default of its fields", query: `{ node { ... on User { name } } }`, maxAge: 2 * time.Minute, scopes: []graphql.CacheScope{caller}},
		{name: "levels are combined", query: `{ countries { code } flag me { name } }`, maxAge: time.Minute, scopes: []graphql.CacheScope{caller, tenant}},
		{name: "an application level alone", query: `{ flag }`, maxAge: 5 * time.Minute, scopes: []graphql.CacheScope{tenant}},
		{name: "no hint", query: `{ plain }`, blocker: "Query.plain"},
		{name: "no hint among hinted fields", query: `{ countries { code } plain }`, blocker: "Query.plain"},
		{name: "a hint without MaxAge", query: `{ never }`, blocker: "Query.never"},
		{name: "a field that opts out of its type's hint", query: `{ me { name secret } }`, blocker: "User.secret"},
		{name: "__typename is neutral", query: `{ __typename countries { __typename code } }`, maxAge: 30 * time.Minute},
		{name: "only __typename", query: `{ __typename }`, blocker: "no selected field has a cache hint"},
		{name: "introspection", query: `{ countries { code } __schema { queryType { name } } }`, blocker: "introspection is not cached"},
		{name: "__type", query: `{ __type(name: "User") { name } }`, blocker: "introspection is not cached"},
		{name: "mutation", query: `mutation { bump }`, blocker: "mutations are not cached"},
		{name: "a field on an interface takes every possible type", query: `{ node { id } }`, maxAge: 2 * time.Minute, scopes: []graphql.CacheScope{caller}},
		{name: "an inline fragment narrows the type", query: `{ node { ... on Country { code } } }`, maxAge: 10 * time.Minute},
		{
			name:   "fragments are followed",
			query:  `{ ...Q } fragment Q on Query { countries { ...C } ...Q2 } fragment C on Country { code } fragment Q2 on Query { flag }`,
			maxAge: 5 * time.Minute, scopes: []graphql.CacheScope{tenant},
		},
		{name: "a fragment that is not spread does not count", query: `{ countries { code } } fragment P on Query { plain }`, maxAge: 30 * time.Minute},
		{
			name:    "directives do not narrow the policy",
			query:   `query ($skip: Boolean!) { countries { code } plain @skip(if: $skip) }`,
			blocker: "Query.plain",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			policy := cachePlan(t, &schema, c.query).CachePolicy()
			if policy.MaxAge != c.maxAge || !reflect.DeepEqual(policy.Scopes, c.scopes) || policy.Blocker != c.blocker {
				t.Errorf("policy = %+v, want MaxAge %v, Scopes %q, Blocker %q", policy, c.maxAge, c.scopes, c.blocker)
			}
			if got, want := policy.Cacheable(), c.blocker == ""; got != want {
				t.Errorf("Cacheable = %v, want %v", got, want)
			}
		})
	}
}

// Documents that validation rejects still get a policy, since PlanQuery and
// Execute take any document: they are not cacheable.
func TestCachePolicy_InvalidDocuments(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	deep := `query ($skip: Boolean!) { flag @skip(if: $skip) me ` +
		strings.Repeat(`{ friend `, parser.DefaultMaxDepth+1) + `{ name }` + strings.Repeat(` }`, parser.DefaultMaxDepth+1) + ` }`
	cases := []struct{ query, blocker string }{
		{`{ countries { code } nope }`, "unknown field nope"},
		{`{ countries { code nope } }`, "unknown field nope"},
		{`{ countries { code } ...Missing }`, "unknown fragment Missing"},
		{deep, "the operation is nested too deep"},
	}
	for _, c := range cases {
		if policy := cachePlan(t, &schema, c.query).CachePolicy(); policy.Blocker != c.blocker || policy.Cacheable() {
			t.Errorf("%.40s: policy = %+v, want the blocker %q", c.query, policy, c.blocker)
		}
	}

	// A field of an object type without a selection set has nothing to
	// walk below it.
	if policy := cachePlan(t, &schema, `{ me }`).CachePolicy(); policy.Blocker != "" || policy.MaxAge != time.Minute {
		t.Errorf("a field without its selection set: %+v", policy)
	}

	// A node without a name, which only a document built by hand has.
	doc, err := parser.Parse(parser.ParseParams{Source: `{ countries { code } ...F }`})
	if err != nil {
		t.Fatal(err)
	}
	selections := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections
	selections[1].(*ast.FragmentSpread).Name = nil
	unnamed, err := graphql.PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	if policy := unnamed.CachePolicy(); policy.Blocker != "unknown fragment " {
		t.Errorf("a spread without a name: %+v", policy)
	}
}

func TestCachePolicy_Subscription(t *testing.T) {
	field := graphql.Fields{"tick": {Type: graphql.Int, CacheHint: &graphql.CacheHint{MaxAge: time.Minute, Scope: graphql.CacheShared}}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: field}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: field}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if policy := cachePlan(t, &schema, `subscription { tick }`).CachePolicy(); policy.Blocker != "subscriptions are not cached" {
		t.Errorf("policy = %+v", policy)
	}
	if policy := cachePlan(t, &schema, `{ tick }`).CachePolicy(); !policy.Cacheable() {
		t.Errorf("the query's policy = %+v", policy)
	}
}

func TestCachePolicy_ReturnsCopies(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	plan := cachePlan(t, &schema, `{ flag me { name } }`)
	plan.CachePolicy().Scopes[0] = "changed"
	selection := plan.CacheSelection()
	selection.Types[0], selection.Fields[0] = "changed", "changed"
	if got := plan.CachePolicy().Scopes; !reflect.DeepEqual(got, []graphql.CacheScope{graphql.CachePerCaller, cacheTenant}) {
		t.Errorf("Scopes = %q after a caller changed its copy", got)
	}
	if got := plan.CacheSelection(); got.Types[0] != "Query" || got.Fields[0] != "Query.flag" {
		t.Errorf("selection = %+v after a caller changed its copy", got)
	}
}

func TestCacheSelection(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	cases := []struct {
		query         string
		types, fields []string
	}{
		{
			query:  `{ node { id } countries { code } }`,
			types:  []string{"Country", "Query", "User"},
			fields: []string{"Country.code", "Country.id", "Query.countries", "Query.node", "User.id"},
		},
		{
			query:  `{ me { __typename } }`,
			types:  []string{"Query", "User"},
			fields: []string{"Query.me"},
		},
		{
			query:  `mutation { bump }`,
			types:  []string{"Mutation"},
			fields: []string{"Mutation.bump"},
		},
		{
			query:  `query ($skip: Boolean!) { flag @skip(if: $skip) ...F } fragment F on Query { echo(v: 1) }`,
			types:  []string{"Query"},
			fields: []string{"Query.echo", "Query.flag"},
		},
		{query: `{ __typename }`},
	}
	for _, c := range cases {
		selection := cachePlan(t, &schema, c.query).CacheSelection()
		if !reflect.DeepEqual(selection.Types, c.types) || !reflect.DeepEqual(selection.Fields, c.fields) {
			t.Errorf("%s:\n got %+v\nwant types %q, fields %q", c.query, selection, c.types, c.fields)
		}
	}
}

type cacheBook struct {
	Title string `json:"title"`
}

type cacheListArgs struct {
	graphql.ConnectionArgs
}

// The fields of the page and connection types the library derives carry no
// hint and cannot be given one: the field that returns the type decides, and
// the item type keeps its own. A field the application adds to such a type
// is a field like any other.
func TestCachePolicy_DerivedPagesAreTransparent(t *testing.T) {
	hint := &graphql.CacheHint{MaxAge: time.Minute, Scope: graphql.CacheShared}
	schemaOf := func(item graphql.ObjectOfConfig) graphql.Schema {
		reg := graphql.NewTypeRegistry()
		graphql.ObjectOf[cacheBook](reg, item)
		fields := graphql.Fields{}
		err := graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[cacheBook, graphql.NoArgs, cacheListArgs]{
			Page: graphql.OperationConfig[cacheListArgs, graphql.Page[cacheBook]]{
				Name:      "page",
				CacheHint: hint,
				Handle: func(graphql.OperationParams[cacheListArgs]) (graphql.Page[cacheBook], error) {
					return graphql.Page[cacheBook]{}, nil
				},
			},
			Connection: graphql.OperationConfig[cacheListArgs, graphql.Connection[cacheBook]]{
				Name:      "connection",
				CacheHint: hint,
				Handle: func(graphql.OperationParams[cacheListArgs]) (graphql.Connection[cacheBook], error) {
					return graphql.Connection[cacheBook]{}, nil
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return schema
	}
	const query = `{
		page { items { title } hasNextPage totalCount }
		connection { edges { cursor node { title } } pageInfo { hasNextPage endCursor } totalCount }
	}`

	hinted := schemaOf(graphql.ObjectOfConfig{CacheHint: &graphql.CacheHint{MaxAge: time.Hour, Scope: graphql.CacheShared}})
	if policy := cachePlan(t, &hinted, query).CachePolicy(); !policy.Cacheable() || policy.MaxAge != time.Minute {
		t.Errorf("policy = %+v, want cacheable for a minute", policy)
	}
	if got := hinted.Type("cacheBook").(*graphql.Object).CacheHint(); got == nil || got.MaxAge != time.Hour {
		t.Errorf("the object's CacheHint = %v", got)
	}

	plain := schemaOf(graphql.ObjectOfConfig{})
	if policy := cachePlan(t, &plain, query).CachePolicy(); policy.Blocker != "cacheBook.title" {
		t.Errorf("Blocker = %q, want the item's field, which has no hint", policy.Blocker)
	}

	added := schemaOf(graphql.ObjectOfConfig{CacheHint: hint})
	added.Type("cacheBookPage").(*graphql.Object).AddFieldConfig("viewerNote", &graphql.Field{Type: graphql.String})
	if policy := cachePlan(t, &added, `{ page { hasNextPage viewerNote } }`).CachePolicy(); policy.Blocker != "cacheBookPage.viewerNote" {
		t.Errorf("Blocker = %q, want the field added to the page type", policy.Blocker)
	}
}

func TestCachePolicy_TypedFieldHint(t *testing.T) {
	hint := &graphql.CacheHint{MaxAge: time.Second, Scope: graphql.CacheShared}
	field := graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, string]{Type: graphql.String, CacheHint: hint})
	if field.CacheHint != hint {
		t.Errorf("CacheHint = %v, want the config's", field.CacheHint)
	}
}

// TestCachePolicyCostIsLinear computes the policy of documents of the shapes
// a client controls, at two sizes, and requires the cost to grow linearly
// with the size. The @skip on a variable keeps PlanQuery from planning the
// selections, so that the policy is most of the work.
func TestCachePolicyCostIsLinear(t *testing.T) {
	schema := cacheSchema(t, &cacheCalls{})
	shapes := map[string]func(n int) string{
		"aliased fields": func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, " a%d: flag", i)
			}
			return `{` + b.String() + ` }`
		},
		"fields on an interface": func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, " a%d: id", i)
			}
			return `{ node {` + b.String() + ` } }`
		},
		"one fragment spread many times": func(n int) string {
			return `{` + strings.Repeat(` ...F`, n) + ` } fragment F on Query { flag countries { code } }`
		},
		"a chain of fragments": func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, " fragment F%d on Query { flag ...F%d }", i, i+1)
			}
			return `{ ...F0 }` + b.String() + fmt.Sprintf(" fragment F%d on Query { flag }", n)
		},
	}
	for name, shape := range shapes {
		t.Run(name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, 2000, func(n int) func() {
				query := `query ($skip: Boolean!) { plain @skip(if: $skip) ...Shape } fragment Shape on Query ` + shape(n)
				doc, err := parser.Parse(parser.ParseParams{Source: query})
				if err != nil {
					t.Fatal(err)
				}
				return func() {
					plan, err := graphql.PlanQuery(&schema, doc, "")
					if err != nil {
						t.Fatal(err)
					}
					if policy := plan.CachePolicy(); policy.Blocker != "Query.plain" {
						t.Fatalf("size %d: %+v", n, policy)
					}
				}
			})
		})
	}
}
