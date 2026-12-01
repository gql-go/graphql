package graphql_test

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

type skipMergeBook struct {
	Title string `json:"title"`
	Pages int    `json:"pages"`
}

// skipMergeSchema returns a schema whose Book.asts field reports how many
// selections the executor passed in ResolveInfo.FieldASTs.
func skipMergeSchema(t *testing.T) graphql.Schema {
	t.Helper()
	var bookType *graphql.Object
	mediaType := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Media",
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
		},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return bookType
		},
	})
	authorType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Author",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	bookType = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Interfaces: []*graphql.Interface{mediaType},
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
			"pages": &graphql.Field{Type: graphql.Int},
			"asts": &graphql.Field{
				Type: graphql.Int,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return len(p.Info.FieldASTs), nil
				},
			},
			"author": &graphql.Field{
				Type: authorType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "Le Guin"}, nil
				},
			},
		},
	})
	book := func(p graphql.ResolveParams) (interface{}, error) {
		return &skipMergeBook{Title: "Earthsea", Pages: 183}, nil
	}
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"book":  &graphql.Field{Type: bookType, Resolve: book},
			"media": &graphql.Field{Type: mediaType, Resolve: book},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		Types: []graphql.Type{bookType},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func skipMergeJSON(t *testing.T, r *graphql.Result) string {
	t.Helper()
	if len(r.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", r.Errors)
	}
	out, err := json.Marshal(r.Data)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestPlannedSkipMergesSelections checks that @include and @skip are
// evaluated for each selection of a field, as CollectFields does, when the
// same response key is selected more than once.
func TestPlannedSkipMergesSelections(t *testing.T) {
	schema := skipMergeSchema(t)
	tests := []struct {
		name  string
		query string
		vars  map[string]interface{}
		want  string
	}{
		{
			name:  "later selection excluded",
			query: `query ($show: Boolean!) { book { asts asts @include(if: $show) } }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"asts":1}}`,
		},
		{
			name:  "later selection included",
			query: `query ($show: Boolean!) { book { asts asts @include(if: $show) } }`,
			vars:  map[string]interface{}{"show": true},
			want:  `{"book":{"asts":2}}`,
		},
		{
			name:  "earlier selection excluded",
			query: `query ($show: Boolean!) { book { asts @include(if: $show) asts } }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"asts":1}}`,
		},
		{
			name:  "earlier selection skipped",
			query: `query ($hide: Boolean!) { book { asts @skip(if: $hide) asts } }`,
			vars:  map[string]interface{}{"hide": true},
			want:  `{"book":{"asts":1}}`,
		},
		{
			name:  "both conditional, neither included",
			query: `query ($a: Boolean!, $b: Boolean!) { book { asts @include(if: $a) asts @include(if: $b) } }`,
			vars:  map[string]interface{}{"a": false, "b": false},
			want:  `{"book":{}}`,
		},
		{
			name:  "both conditional, second included",
			query: `query ($a: Boolean!, $b: Boolean!) { book { asts @include(if: $a) asts @include(if: $b) } }`,
			vars:  map[string]interface{}{"a": false, "b": true},
			want:  `{"book":{"asts":1}}`,
		},
		{
			name:  "both conditional, both included",
			query: `query ($a: Boolean!, $b: Boolean!) { book { asts @include(if: $a) asts @include(if: $b) } }`,
			vars:  map[string]interface{}{"a": true, "b": true},
			want:  `{"book":{"asts":2}}`,
		},
		{
			name:  "literal skip",
			query: `{ book { asts @skip(if: true) asts } }`,
			want:  `{"book":{"asts":1}}`,
		},
		{
			name:  "sub-selection of an excluded selection",
			query: `query ($show: Boolean!) { book { title } book @include(if: $show) { pages } }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"title":"Earthsea"}}`,
		},
		{
			name:  "sub-selection of an included selection",
			query: `query ($show: Boolean!) { book { title } book @include(if: $show) { pages } }`,
			vars:  map[string]interface{}{"show": true},
			want:  `{"book":{"pages":183,"title":"Earthsea"}}`,
		},
		{
			name:  "excluded selection first, then included",
			query: `query ($show: Boolean!) { book @include(if: $show) { pages } book { title } }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"title":"Earthsea"}}`,
		},
		{
			name:  "nested fields of an excluded selection",
			query: `query ($show: Boolean!) { book { author { name } } book @include(if: $show) { author { name } title } }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"author":{"name":"Le Guin"}}}`,
		},
		{
			name:  "conditional spread, then the same fragment",
			query: `query ($show: Boolean!) { book { ...F @include(if: $show) ...F } } fragment F on Book { pages }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"pages":183}}`,
		},
		{
			name:  "fragment, then a conditional spread of it",
			query: `query ($show: Boolean!) { book { ...F ...F @include(if: $show) } } fragment F on Book { pages }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"pages":183}}`,
		},
		{
			name:  "same fragment under an excluded and an included selection",
			query: `query ($show: Boolean!) { book @include(if: $show) { ...F } book { ...F } } fragment F on Book { pages asts }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"asts":1,"pages":183}}`,
		},
		{
			name:  "same fragment twice, selections not duplicated",
			query: `query ($show: Boolean!) { book { ...F @include(if: $show) ...F } } fragment F on Book { asts }`,
			vars:  map[string]interface{}{"show": true},
			want:  `{"book":{"asts":1}}`,
		},
		{
			name:  "fragment under a conditional inline fragment, then spread again",
			query: `query ($show: Boolean!) { book { ... @include(if: $show) { ...F } ...F } } fragment F on Book { pages }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"pages":183}}`,
		},
		{
			name:  "conditional inline fragment",
			query: `query ($show: Boolean!) { book { ... @include(if: $show) { title } title } }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"book":{"title":"Earthsea"}}`,
		},
		{
			name:  "abstract field with an excluded selection",
			query: `query ($show: Boolean!) { media { ... on Book { pages } } media @include(if: $show) { title } }`,
			vars:  map[string]interface{}{"show": false},
			want:  `{"media":{"pages":183}}`,
		},
		{
			name:  "abstract field with both selections included",
			query: `query ($show: Boolean!) { media { ... on Book { pages } } media @include(if: $show) { title } }`,
			vars:  map[string]interface{}{"show": true},
			want:  `{"media":{"pages":183,"title":"Earthsea"}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := skipMergeJSON(t, graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  tt.query,
				VariableValues: tt.vars,
			}))
			if got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// TestPlannedSkipMergesSelectionsConcurrently runs one plan with different
// variables at the same time; under -race it checks that the per-selection
// conditions are read without shared writes.
func TestPlannedSkipMergesSelectionsConcurrently(t *testing.T) {
	schema := skipMergeSchema(t)
	query := `query ($show: Boolean!) { book { asts @include(if: $show) asts } book @include(if: $show) { pages } }`
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	pr := cache.Get(&schema, query, "")
	if len(pr.Errors) > 0 {
		t.Fatal(pr.Errors)
	}
	want := map[bool]string{
		false: `{"book":{"asts":1}}`,
		true:  `{"book":{"asts":2,"pages":183}}`,
	}
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := 0; i < 64; i++ {
		show := i%2 == 0
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{
				Schema: schema,
				Args:   map[string]interface{}{"show": show},
			})
			out, _ := json.Marshal(r.Data)
			if len(r.Errors) > 0 || string(out) != want[show] {
				errs <- fmt.Sprintf("show=%v: got %s %v, want %s", show, out, r.Errors, want[show])
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// TestPlannedConditionalFragmentChainIsLinear plans a chain of fragments
// where each one spreads the next twice under a condition. Expanding every
// conditional spread would take 2^n steps; each fragment must be expanded
// once.
func TestPlannedConditionalFragmentChainIsLinear(t *testing.T) {
	schema := skipMergeSchema(t)
	const n = 40
	query := `query ($a: Boolean!) { book { ...F0 } }`
	for i := 0; i < n; i++ {
		query += fmt.Sprintf(" fragment F%d on Book { ...F%d @include(if: $a) ...F%d @include(if: $a) }", i, i+1, i+1)
	}
	query += fmt.Sprintf(" fragment F%d on Book { pages }", n)

	done := make(chan string, 1)
	go func() {
		r := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  query,
			VariableValues: map[string]interface{}{"a": true},
		})
		out, _ := json.Marshal(r)
		done <- string(out)
	}()
	select {
	case got := <-done:
		if want := `{"data":{"book":{"pages":183}}}`; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("planning did not finish in 10s")
	}
}

// TestPlanQueryFragmentCycleTerminates plans a document with a fragment
// cycle, which validation rejects, directly with PlanQuery.
func TestPlanQueryFragmentCycleTerminates(t *testing.T) {
	schema := skipMergeSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: `query ($a: Boolean!) { book { ...A } }
		fragment A on Book { pages ...B @include(if: $a) }
		fragment B on Book { title ...A @include(if: $a) }`})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	got := skipMergeJSON(t, graphql.ExecutePlan(plan, graphql.ExecuteParams{
		Schema: schema,
		Args:   map[string]interface{}{"a": true},
	}))
	if want := `{"book":{"pages":183,"title":"Earthsea"}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
