package unit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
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
			"broken": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return nil, errors.New("broken")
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
// variables at the same time; under -race it checks that variants are
// planned and stored without data races.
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

// TestPlannedConditionalFragmentChainIsLinear executes a chain of fragments
// where each one spreads the next twice under a condition. Expanding or
// evaluating every conditional spread would take 2^n steps.
func TestPlannedConditionalFragmentChainIsLinear(t *testing.T) {
	schema := skipMergeSchema(t)
	const n = 40
	query := `query ($a: Boolean!) { book { ...F0 } }`
	for i := 0; i < n; i++ {
		query += fmt.Sprintf(" fragment F%d on Book { ...F%d @include(if: $a) ...F%d @include(if: $a) }", i, i+1, i+1)
	}
	query += fmt.Sprintf(" fragment F%d on Book { pages }", n)

	for a, want := range map[bool]string{
		true:  `{"data":{"book":{"pages":183}}}`,
		false: `{"data":{"book":{}}}`,
	} {
		done := make(chan string, 1)
		go func() {
			r := graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  query,
				VariableValues: map[string]interface{}{"a": a},
			})
			out, _ := json.Marshal(r)
			done <- string(out)
		}()
		select {
		case got := <-done:
			if got != want {
				t.Errorf("a=%v: got %s, want %s", a, got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("a=%v: execution did not finish in 10s", a)
		}
	}
}

// TestPlannedMutationOrderFollowsIncludedSelections checks that a mutation
// field runs at the position of its first included selection.
func TestPlannedMutationOrderFollowsIncludedSelections(t *testing.T) {
	var calls []string
	field := func(name string) *graphql.Field {
		return &graphql.Field{
			Type: graphql.String,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				calls = append(calls, name)
				return name, nil
			},
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.String}},
		}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Mutation",
			Fields: graphql.Fields{"set": field("set"), "reset": field("reset")},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	query := `mutation ($a: Boolean!) { set @include(if: $a) reset set }`
	for a, want := range map[bool]string{true: "set,reset", false: "reset,set"} {
		calls = nil
		r := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  query,
			VariableValues: map[string]interface{}{"a": a},
		})
		if len(r.Errors) > 0 {
			t.Fatalf("a=%v: %v", a, r.Errors)
		}
		if got := strings.Join(calls, ","); got != want {
			t.Errorf("a=%v: resolvers ran in order %s, want %s", a, got, want)
		}
	}
}

// TestPlanVariantsBeyondTheLimit runs more combinations of directive
// variables than a plan keeps, so later ones are planned per request.
func TestPlanVariantsBeyondTheLimit(t *testing.T) {
	schema := skipMergeSchema(t)
	query := `query ($a: Boolean!, $b: Boolean!, $c: Boolean!, $d: Boolean!, $e: Boolean!, $f: Boolean!) {
		book {
			title @include(if: $a)
			pages @include(if: $b)
			author @include(if: $c) { name }
			asts @include(if: $d)
			asts @include(if: $e)
			title @include(if: $f)
		}
	}`
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	pr := cache.Get(&schema, query, "")
	if len(pr.Errors) > 0 {
		t.Fatal(pr.Errors)
	}
	for round := 0; round < 2; round++ {
		for mask := 0; mask < 64; mask++ {
			on := func(bit int) bool { return mask&(1<<bit) != 0 }
			vars := map[string]interface{}{
				"a": on(0), "b": on(1), "c": on(2), "d": on(3), "e": on(4), "f": on(5),
			}
			want := map[string]interface{}{}
			if on(0) || on(5) {
				want["title"] = "Earthsea"
			}
			if on(1) {
				want["pages"] = 183
			}
			if on(2) {
				want["author"] = map[string]interface{}{"name": "Le Guin"}
			}
			if n := btoi(on(3)) + btoi(on(4)); n > 0 {
				want["asts"] = n
			}
			wantJSON, _ := json.Marshal(map[string]interface{}{"book": want})
			got := skipMergeJSON(t, graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{Schema: schema, Args: vars}))
			if got != string(wantJSON) {
				t.Errorf("round %d, mask %06b: got %s, want %s", round, mask, got, wantJSON)
			}
		}
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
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

// TestPlanQueryDirectivesWithoutValidation plans documents that validation
// would reject, and checks that @include and @skip behave as in
// collectFields: a missing variable or any other directive leaves a
// selection included.
func TestPlanQueryDirectivesWithoutValidation(t *testing.T) {
	schema := skipMergeSchema(t)
	run := func(doc *ast.Document, vars map[string]interface{}) string {
		t.Helper()
		plan, err := graphql.PlanQuery(&schema, doc, "")
		if err != nil {
			t.Fatal(err)
		}
		return skipMergeJSON(t, graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema, Args: vars}))
	}
	parse := func(query string) *ast.Document {
		t.Helper()
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}

	t.Run("missing variable", func(t *testing.T) {
		doc := parse(`query ($show: Boolean) { book { pages @include(if: $show) title } }`)
		for _, vars := range []map[string]interface{}{nil, {"show": false}, nil} {
			want := `{"book":{"pages":183,"title":"Earthsea"}}`
			if vars != nil {
				want = `{"book":{"title":"Earthsea"}}`
			}
			if got := run(doc, vars); got != want {
				t.Errorf("vars %v: got %s, want %s", vars, got, want)
			}
		}
	})

	t.Run("other directive with a variable", func(t *testing.T) {
		doc := parse(`query ($n: Int) { book { title @truncate(length: $n) pages } }`)
		if got, want := run(doc, map[string]interface{}{"n": 3}), `{"book":{"pages":183,"title":"Earthsea"}}`; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	t.Run("incomplete directive nodes", func(t *testing.T) {
		doc := parse(`query ($show: Boolean!) { book { pages @include(if: $show) title } }`)
		pages := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field).
			SelectionSet.Selections[0].(*ast.Field)
		pages.Directives = append([]*ast.Directive{nil, {}}, pages.Directives...)
		for show, want := range map[bool]string{
			true:  `{"book":{"pages":183,"title":"Earthsea"}}`,
			false: `{"book":{"title":"Earthsea"}}`,
		} {
			if got := run(doc, map[string]interface{}{"show": show}); got != want {
				t.Errorf("show=%v: got %s, want %s", show, got, want)
			}
		}
	})
	t.Run("nil directive argument", func(t *testing.T) {
		// getArgumentValues does not accept nil arguments; planning must
		// not panic, and execution reports the failure as an error.
		doc := parse(`query ($show: Boolean!) { book { pages @include(if: $show) } }`)
		include := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field).
			SelectionSet.Selections[0].(*ast.Field).Directives[0]
		include.Arguments = append([]*ast.Argument{nil}, include.Arguments...)
		plan, err := graphql.PlanQuery(&schema, doc, "")
		if err != nil {
			t.Fatal(err)
		}
		r := graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema, Args: map[string]interface{}{"show": true}})
		if len(r.Errors) == 0 {
			t.Errorf("got %v, want an error", r.Data)
		}
	})
}

// TestPlannedErrorLocationsFollowIncludedSelections checks that a field
// error points at the selections the request includes.
func TestPlannedErrorLocationsFollowIncludedSelections(t *testing.T) {
	schema := skipMergeSchema(t)
	query := `query ($show: Boolean!) { book { broken @include(if: $show) broken } }`
	first := strings.Index(query, "broken") + 1
	second := strings.LastIndex(query, "broken") + 1
	for show, want := range map[bool][]int{true: {first, second}, false: {second}} {
		r := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  query,
			VariableValues: map[string]interface{}{"show": show},
		})
		if len(r.Errors) != 1 {
			t.Fatalf("show=%v: got errors %v, want one", show, r.Errors)
		}
		var got []int
		for _, loc := range r.Errors[0].Locations {
			got = append(got, loc.Column)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("show=%v: got columns %v, want %v", show, got, want)
		}
	}
}

// TestPlanVariantsConcurrently plans and stores variants from many
// goroutines at once, beyond the number a plan keeps; under -race it checks
// the variant store.
func TestPlanVariantsConcurrently(t *testing.T) {
	schema := skipMergeSchema(t)
	query := `query ($a: Boolean!, $b: Boolean!, $c: Boolean!, $d: Boolean!, $e: Boolean!, $f: Boolean!) {
		book { title @include(if: $a) pages @include(if: $b) asts @include(if: $c) asts @include(if: $d) author @include(if: $e) { name } title @skip(if: $f) }
	}`
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	pr := cache.Get(&schema, query, "")
	if len(pr.Errors) > 0 {
		t.Fatal(pr.Errors)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 256)
	for i := 0; i < 256; i++ {
		mask := i % 64
		wg.Add(1)
		go func() {
			defer wg.Done()
			on := func(bit int) bool { return mask&(1<<bit) != 0 }
			r := graphql.ExecutePlan(pr.Plan, graphql.ExecuteParams{
				Schema: schema,
				Args: map[string]interface{}{
					"a": on(0), "b": on(1), "c": on(2), "d": on(3), "e": on(4), "f": on(5),
				},
			})
			book, _ := r.Data.(map[string]interface{})["book"].(map[string]interface{})
			_, hasTitle := book["title"]
			_, hasPages := book["pages"]
			if len(r.Errors) > 0 || hasTitle != (on(0) || !on(5)) || hasPages != on(1) {
				errs <- fmt.Sprintf("mask %06b: got %v %v", mask, r.Data, r.Errors)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestExecute_FragmentOnUnknownTypeIsSkipped(t *testing.T) {
	pet := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Pet",
		Fields: graphql.Fields{"name": {Type: graphql.String}},
	})
	dog := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Dog",
		Interfaces: []*graphql.Interface{pet},
		Fields:     graphql.Fields{"name": {Type: graphql.String}},
	})
	pet.ResolveType = func(graphql.ResolveTypeParams) *graphql.Object { return dog }
	rex := func(graphql.ResolveParams) (interface{}, error) {
		return map[string]interface{}{"name": "rex"}, nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Types: []graphql.Type{dog},
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"g": {
					Type:    graphql.String,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return "g", nil },
				},
				"dog": {Type: dog, Resolve: rex},
				"pet": {Type: pet, Resolve: rex},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		query string
		want  map[string]interface{}
	}{
		{`{ ... on Unknown { skipped: g } g }`, map[string]interface{}{"g": "g"}},
		{`{ ...F g } fragment F on Unknown { skipped: g }`, map[string]interface{}{"g": "g"}},
		{`{ dog { ... on Unknown { skipped: name } name } }`, map[string]interface{}{"dog": map[string]interface{}{"name": "rex"}}},
		{`{ dog { ...F name } } fragment F on Unknown { skipped: name }`, map[string]interface{}{"dog": map[string]interface{}{"name": "rex"}}},
		// Abstract fields plan their concrete selections at execution time.
		{`{ pet { ... on Unknown { skipped: name } name } }`, map[string]interface{}{"pet": map[string]interface{}{"name": "rex"}}},
		{`{ pet { ...F name } } fragment F on Unknown { skipped: name }`, map[string]interface{}{"pet": map[string]interface{}{"name": "rex"}}},
	}
	for _, tc := range tests {
		doc, err := parser.Parse(parser.ParseParams{Source: tc.query})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
		if len(result.Errors) != 0 {
			t.Errorf("%s: unexpected errors %v", tc.query, result.Errors)
		}
		if !reflect.DeepEqual(result.Data, tc.want) {
			t.Errorf("%s: data = %v, want %v", tc.query, result.Data, tc.want)
		}
	}
}

// hookRecorder records the hooks that run, and adds its name to the result.
type hookRecorder struct {
	name  string
	mu    sync.Mutex
	hooks []string
}

func (r *hookRecorder) record(hook string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hooks = append(r.hooks, hook)
}

func (r *hookRecorder) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (r *hookRecorder) Name() string                                                { return r.name }
func (r *hookRecorder) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (r *hookRecorder) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (r *hookRecorder) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	r.record("ExecutionDidStart")
	return ctx, func(*graphql.Result) { r.record("ExecutionFinishFunc") }
}
func (r *hookRecorder) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	r.record("ResolveFieldDidStart")
	return ctx, func(interface{}, error) {}
}
func (r *hookRecorder) HasResult() bool { return true }
func (r *hookRecorder) GetResult(context.Context) interface{} {
	r.record("GetResult")
	return r.name
}

func TestExecutePlan_RunsTheHooksOfThePlanSchema(t *testing.T) {
	newSchema := func(ext graphql.Extension) graphql.Schema {
		s, err := graphql.NewSchema(graphql.SchemaConfig{
			Extensions: []graphql.Extension{ext},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"x": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return "x", nil
				}},
			}}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ x }`})
	if err != nil {
		t.Fatal(err)
	}
	all := []string{"ExecutionDidStart", "ExecutionFinishFunc", "GetResult", "ResolveFieldDidStart"}

	for _, tc := range []struct {
		name  string
		other bool
	}{{"no schema", false}, {"another schema", true}} {
		planExt := &hookRecorder{name: "plan"}
		otherExt := &hookRecorder{name: "other"}
		schema := newSchema(planExt)
		plan, err := graphql.PlanQuery(&schema, doc, "")
		if err != nil {
			t.Fatal(err)
		}
		params := graphql.ExecuteParams{Context: context.Background()}
		if tc.other {
			params.Schema = newSchema(otherExt)
		}
		result := graphql.ExecutePlan(plan, params)
		if len(result.Errors) != 0 {
			t.Fatalf("%s: errors %v", tc.name, result.Errors)
		}
		if want := map[string]interface{}{"plan": "plan"}; !reflect.DeepEqual(result.Extensions, want) {
			t.Errorf("%s: extensions = %v, want %v", tc.name, result.Extensions, want)
		}
		sort.Strings(planExt.hooks)
		if !reflect.DeepEqual(planExt.hooks, all) {
			t.Errorf("%s: hooks of the plan's schema = %v, want %v", tc.name, planExt.hooks, all)
		}
		if len(otherExt.hooks) != 0 {
			t.Errorf("%s: hooks of ExecuteParams.Schema ran: %v", tc.name, otherExt.hooks)
		}
	}
}

func TestConcurrentResolver_FunctionReturningFunction(t *testing.T) {
	nested := func(depth int, value interface{}) func() (interface{}, error) {
		fn := func() (interface{}, error) { return value, nil }
		for i := 1; i < depth; i++ {
			inner := fn
			fn = func() (interface{}, error) { return inner, nil }
		}
		return fn
	}
	item := graphql.NewObject(graphql.ObjectConfig{
		Name: "Item",
		Fields: graphql.Fields{
			"name": &graphql.Field{
				Type: graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, "child"), nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"two": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, "inner"), nil
				}},
				"three": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(3, 3), nil
				}},
				"item": &graphql.Field{Type: item, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, struct{}{}), nil
				}},
				"list": &graphql.Field{Type: graphql.NewList(graphql.String), Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return nested(2, []interface{}{"a", "b"}), nil
				}},
				"failing": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) {
						return func() (interface{}, error) { return nil, errors.New("inner failed") }, nil
					}, nil
				}},
				"wrongInner": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) {
						return func() string { return "x" }, nil
					}, nil
				}},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, mutation := range []bool{false, true} {
		query := `{ two three item { name } list failing wrongInner }`
		s := schema
		if mutation {
			// Mutations complete thunks depth-first; the same schema as the
			// mutation root covers that path.
			s, err = graphql.NewSchema(graphql.SchemaConfig{Query: schema.QueryType(), Mutation: schema.QueryType()})
			if err != nil {
				t.Fatal(err)
			}
			query = "mutation " + query
		}
		result := graphql.Do(graphql.Params{Schema: s, RequestString: query})
		want := map[string]interface{}{
			"two":        "inner",
			"three":      3,
			"item":       map[string]interface{}{"name": "child"},
			"list":       []interface{}{"a", "b"},
			"failing":    nil,
			"wrongInner": nil,
		}
		if !reflect.DeepEqual(result.Data, want) {
			t.Errorf("mutation=%v: data = %#v, want %#v", mutation, result.Data, want)
		}
		if _, err := json.Marshal(result); err != nil {
			t.Errorf("mutation=%v: result does not encode: %v", mutation, err)
		}
		messages := map[string]bool{}
		for _, e := range result.Errors {
			messages[e.Message] = true
		}
		if len(result.Errors) != 2 || !messages["inner failed"] ||
			!messages["Error resolving func. Expected `func() (interface{}, error)` signature"] {
			t.Errorf("mutation=%v: errors = %v, want inner failed and the signature error", mutation, result.Errors)
		}
	}
}

// A resolver may keep its Info.Path: it stays as it was when the resolver
// ran, for fields of objects and for items of lists, after later
// executions too.
func TestResolveInfo_PathKept(t *testing.T) {
	var mu sync.Mutex
	var kept map[string]*graphql.ResponsePath
	keep := func(p graphql.ResolveParams) (interface{}, error) {
		mu.Lock()
		defer mu.Unlock()
		kept[fmt.Sprint(p.Info.Path.AsArray())] = p.Info.Path
		return p.Info.FieldName, nil
	}
	// A list longer than a block of paths.
	items := make([]interface{}, 150)
	for i := range items {
		items[i] = i
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"a": {Type: graphql.String, Resolve: keep},
		"b": {Type: graphql.String, Resolve: keep},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return items, nil
		}},
		"other": {Type: graphql.String, Resolve: keep},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	var runs []map[string]*graphql.ResponsePath
	for range 2 {
		kept = map[string]*graphql.ResponsePath{}
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { a b } other }`}); len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		runs = append(runs, kept)
	}
	for run, kept := range runs {
		if len(kept) != 2*len(items)+1 {
			t.Fatalf("run %d kept %d paths", run, len(kept))
		}
		for want, path := range kept {
			if got := fmt.Sprint(path.AsArray()); got != want {
				t.Errorf("run %d: path %s became %s", run, want, got)
			}
		}
	}
}

// An item that grows the list it is in, through a pointer, has the new
// items completed too, each with its own path.
func TestCompleteList_Growing(t *testing.T) {
	items := &[]interface{}{0}
	var paths []string
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"n": {Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			if len(*items) < 100 {
				*items = append(*items, len(*items))
			}
			paths = append(paths, fmt.Sprint(p.Info.Path.AsArray()))
			return p.Source, nil
		}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return items, nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { n } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if got := result.Data.(map[string]interface{})["items"].([]interface{}); len(got) != 100 {
		t.Fatalf("%d items", len(got))
	}
	if len(paths) != 100 {
		t.Fatalf("%d paths", len(paths))
	}
	for i, path := range paths {
		if want := fmt.Sprintf("[items %d n]", i); path != want {
			t.Errorf("item %d: path %s", i, path)
		}
	}
}

func parseQuery(t testing.TB, query string) *ast.Document {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return doc
}

// buildAbstractFanSchema builds a schema with a single interface `Node`
// implemented by `numTypes` object types. The interface (and therefore
// every implementer) exposes a `next: Node` field, so the type graph is
// cyclic through the abstract type: planning a selection on `next` must
// consider every possible type, each of which again has a `next`.
//
// A naive planner that eagerly expands every possible type for every
// abstract field, at every nesting level, does O(numTypes ^ depth) work
// even though a single request only ever resolves one concrete type
// per level. This is the shape that made a real, deeply-nested
// polymorphic query take minutes to plan.
func buildAbstractFanSchema(t testing.TB, numTypes int) graphql.Schema {
	t.Helper()

	nodeIface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Node",
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.String},
		},
	})
	// Self-reference: `next: Node` makes the type graph cyclic through
	// the abstract type. Added after construction to reference the
	// interface itself.
	nodeIface.AddFieldConfig("next", &graphql.Field{Type: nodeIface})

	objs := make([]*graphql.Object, numTypes)
	for i := 0; i < numTypes; i++ {
		objs[i] = graphql.NewObject(graphql.ObjectConfig{
			Name:       fmt.Sprintf("T%d", i),
			Interfaces: []*graphql.Interface{nodeIface},
			Fields: graphql.Fields{
				"id":   &graphql.Field{Type: graphql.String},
				"next": &graphql.Field{Type: nodeIface},
			},
		})
	}
	// Resolve every abstract value to T0 so the correctness test has a
	// deterministic concrete type.
	nodeIface.ResolveType = func(p graphql.ResolveTypeParams) *graphql.Object { return objs[0] }

	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"start": &graphql.Field{
				Type: nodeIface,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"id": "root"}, nil
				},
			},
		},
	})

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		Types: objectsToTypes(objs),
	})
	if err != nil {
		t.Fatalf("build schema: %v", err)
	}
	return schema
}

func objectsToTypes(objs []*graphql.Object) []graphql.Type {
	types := make([]graphql.Type, len(objs))
	for i, o := range objs {
		types[i] = o
	}
	return types
}

// nestedNextQuery builds `{ start { id next { id next { ... } } } }`
// nested `depth` levels deep.
func nestedNextQuery(depth int) string {
	var b strings.Builder
	b.WriteString("{ start { id ")
	for i := 0; i < depth; i++ {
		b.WriteString("next { id ")
	}
	for i := 0; i < depth; i++ {
		b.WriteString("} ")
	}
	b.WriteString("} }")
	return b.String()
}

// TestPlanQueryAbstractFanDoesNotExplode is the regression guard: a
// deeply-nested abstract selection must plan with work linear in the
// query size, not exponential in the number of possible types.
//
// It counts the allocations of PlanQuery: eagerly expanding 8 possible
// types 6 levels deep plans ~8^6 selection sets, while the lazy planner
// allocates about the same at depth 6 as at depth 1.
func TestPlanQueryAbstractFanDoesNotExplode(t *testing.T) {
	planAllocs := func(numTypes, depth int) float64 {
		schema := buildAbstractFanSchema(t, numTypes)
		doc := parseQuery(t, nestedNextQuery(depth))
		return testing.AllocsPerRun(1, func() {
			if _, err := graphql.PlanQuery(&schema, doc, ""); err != nil {
				t.Fatalf("PlanQuery returned error: %v", err)
			}
		})
	}
	small, large := planAllocs(2, 1), planAllocs(8, 6)
	// Six times the depth allows six times the work, with a margin of two.
	if large > 12*small {
		t.Fatalf("PlanQuery made %.0f allocations for 8 types at depth 6 and %.0f for 2 types at depth 1: "+
			"abstract-type planning is expanding possible types exponentially with nesting depth", large, small)
	}
}

// TestPlanQueryAbstractFanCorrectness ensures the lazy abstract planning
// still resolves concrete types and returns correct data.
func TestPlanQueryAbstractFanCorrectness(t *testing.T) {
	schema := buildAbstractFanSchema(t, 4)
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: "{ start { id next { id } } }",
	})
	if len(result.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	data, _ := result.Data.(map[string]interface{})
	start, _ := data["start"].(map[string]interface{})
	if start == nil {
		t.Fatalf("expected start object, got: %#v", result.Data)
	}
	if start["id"] != "root" {
		t.Fatalf("expected start.id=root, got %#v", start["id"])
	}
	// next resolves to nil (no resolver returns a child), so it is null.
	if v, ok := start["next"]; !ok || v != nil {
		t.Fatalf("expected start.next present and null, got %#v (present: %v)", v, ok)
	}
}

func BenchmarkPlanQueryAbstractFan(b *testing.B) {
	for _, dims := range []struct{ numTypes, depth int }{
		{8, 6}, {16, 8}, {32, 10},
	} {
		schema := buildAbstractFanSchema(b, dims.numTypes)
		doc := parseQuery(b, nestedNextQuery(dims.depth))
		b.Run(fmt.Sprintf("types=%d/depth=%d", dims.numTypes, dims.depth), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := graphql.PlanQuery(&schema, doc, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestPlanQuery_UnknownDefinitionType(t *testing.T) {
	query := `
      { foo }
      type Query { foo: String }
    `
	expected := &graphql.Result{
		Errors: []gqlerrors.FormattedError{
			testutil.RuleError(`The "Query" definition is not executable.`, 3, 7),
		},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"foo": &graphql.Field{Type: graphql.String},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.EqualResults(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestPlanQuery_ExecuteRejectsUnknownDefinitionType(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ foo } type Query { foo: String }`})
	if err != nil {
		t.Fatal(err)
	}
	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			{
				Message:   "GraphQL cannot execute a request containing a ObjectDefinition",
				Locations: []location.SourceLocation{},
			},
		},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"foo": &graphql.Field{Type: graphql.String},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Execute(graphql.ExecuteParams{
		Schema: schema,
		AST:    doc,
	})
	if !testutil.EqualResults(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestPlanQuery_NoOperationFound(t *testing.T) {
	doc := `fragment Example on Type { a }`
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Type",
			Fields: graphql.Fields{
				"a": &graphql.Field{Type: graphql.String},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	ast := testutil.TestParse(t, doc)
	result := graphql.Execute(graphql.ExecuteParams{
		Schema: schema,
		AST:    ast,
	})
	if result.Data != nil {
		t.Fatal("expected nil data")
	}
	if len(result.Errors) != 1 || result.Errors[0].Message != "Must provide an operation." {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
}

func TestExecutePlan_VariableCoercionError(t *testing.T) {
	query := `query ($foo: String!) { a }`
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Type",
			Fields: graphql.Fields{
				"a": &graphql.Field{Type: graphql.String},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  query,
		VariableValues: map[string]interface{}{},
	})
	if len(result.Errors) == 0 {
		t.Fatal("expected variable coercion error")
	}
}

func TestCollectInto_InlineFragmentOnInterface(t *testing.T) {
	// Inline fragment with type condition on an interface exercises
	// planFragmentMatches and the InlineFragment branch in collectInto.
	charInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Character",
		Fields: graphql.Fields{
			"id":   &graphql.Field{Type: graphql.String},
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	charInterface.AddFieldConfig("friends", &graphql.Field{
		Type: graphql.NewList(charInterface),
	})
	graphql.NewObject(graphql.ObjectConfig{
		Name:       "Human",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"id":         &graphql.Field{Type: graphql.String},
			"name":       &graphql.Field{Type: graphql.String},
			"homePlanet": &graphql.Field{Type: graphql.String},
			"friends":    &graphql.Field{Type: graphql.NewList(charInterface)},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			_, ok := p.Value.(map[string]interface{})
			return ok
		},
	})
	droidType := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Droid",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"id":              &graphql.Field{Type: graphql.String},
			"name":            &graphql.Field{Type: graphql.String},
			"primaryFunction": &graphql.Field{Type: graphql.String},
			"friends":         &graphql.Field{Type: graphql.NewList(charInterface)},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			_, ok := p.Value.(map[string]interface{})
			return ok
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"hero": &graphql.Field{
				Type: charInterface,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"id": "1", "name": "R2", "primaryFunction": "astromech"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		Types: []graphql.Type{droidType},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ hero { id name ... on Droid { primaryFunction } } }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	hero := result.Data.(map[string]interface{})["hero"].(map[string]interface{})
	if hero["primaryFunction"] != "astromech" {
		t.Fatalf("expected primaryFunction, got %v", hero)
	}
}

func TestCollectInto_FragmentSpreadOnUnion(t *testing.T) {
	// Fragment spread on a union type exercises the FragmentSpread path
	// in collectInto and planFragmentMatches.
	searchResult := graphql.NewUnion(graphql.UnionConfig{
		Name: "SearchResult",
		Types: []*graphql.Object{
			graphql.NewObject(graphql.ObjectConfig{
				Name: "Human",
				Fields: graphql.Fields{
					"name": &graphql.Field{Type: graphql.String},
				},
				IsTypeOf: func(p graphql.IsTypeOfParams) bool {
					_, ok := p.Value.(map[string]interface{})
					return ok
				},
			}),
			graphql.NewObject(graphql.ObjectConfig{
				Name: "Droid",
				Fields: graphql.Fields{
					"name": &graphql.Field{Type: graphql.String},
				},
				IsTypeOf: func(p graphql.IsTypeOfParams) bool {
					_, ok := p.Value.(map[string]interface{})
					return ok
				},
			}),
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"search": &graphql.Field{
				Type: graphql.NewList(searchResult),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return []interface{}{
						map[string]interface{}{"name": "Luke"},
						map[string]interface{}{"name": "R2-D2"},
					}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ search { ...H } } fragment H on Human { name }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	// Both values resolve to Human, the first possible type whose IsTypeOf
	// accepts a map.
	want := map[string]interface{}{"search": []interface{}{
		map[string]interface{}{"name": "Luke"},
		map[string]interface{}{"name": "R2-D2"},
	}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestPlanFragmentMatches_InlineFragmentWithoutCondition(t *testing.T) {
	// An inline fragment without a type condition matches any type.
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ ... { a } }`,
		RootObject:    map[string]interface{}{"a": "val"},
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if !reflect.DeepEqual(result.Data, map[string]interface{}{"a": "val"}) {
		t.Fatalf("expected inline fragment without condition to match, got %#v", result.Data)
	}
}

func TestPlanFragmentMatches_InlineFragmentExactType(t *testing.T) {
	// Inline fragment with a type condition that exactly matches the runtime type.
	subType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Sub",
		Fields: graphql.Fields{
			"x": &graphql.Field{Type: graphql.String},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"sub": &graphql.Field{
				Type: subType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"x": "exact"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ sub { ... on Sub { x } } }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	sub := result.Data.(map[string]interface{})["sub"].(map[string]interface{})
	if sub["x"] != "exact" {
		t.Fatal("expected inline fragment on exact type to match")
	}
}

func TestPlanFragmentMatches_FragmentSpreadOnInterface(t *testing.T) {
	// Fragment spread on an interface type exercises the
	// planFragmentMatches Interface branch.
	var humanType, droidType *graphql.Object
	charInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Character",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			if m, ok := p.Value.(map[string]interface{}); ok {
				if _, isHuman := m["homePlanet"]; isHuman {
					return humanType
				}
			}
			return droidType
		},
	})
	humanType = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Human",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	droidType = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Droid",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"hero": &graphql.Field{
				Type: charInterface,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "Luke", "homePlanet": "Tatooine"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		Types: []graphql.Type{humanType, droidType},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ hero { ... charFields } } fragment charFields on Character { name }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	hero := result.Data.(map[string]interface{})["hero"].(map[string]interface{})
	if hero["name"] != "Luke" {
		t.Fatal("expected fragment on interface to match")
	}
}

func TestPlanFragmentMatches_FragmentSpreadOnUnion(t *testing.T) {
	// Fragment spread on a union type exercises the Union branch.
	humanType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Human",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			_, ok := p.Value.(map[string]interface{})
			return ok
		},
	})
	searchResult := graphql.NewUnion(graphql.UnionConfig{
		Name:  "SearchResult",
		Types: []*graphql.Object{humanType},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return humanType
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"result": &graphql.Field{
				Type: searchResult,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "Human result"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ result { ...R } } fragment R on SearchResult { ... on Human { name } }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	want := map[string]interface{}{"result": map[string]interface{}{"name": "Human result"}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestCollectInto_SpreadAndFieldDirectives(t *testing.T) {
	// A field inside a fragment spread that has @include(if: $v) and the
	// fragment spread itself has @skip(if: $w): collectInto evaluates both
	// with the variables of the request.
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	// The spread has @skip(if: $skipF) and the field @include(if: $incA):
	// a is selected only when both directives let it through.
	query := `query ($skipF: Boolean!, $incA: Boolean!) { ...F @skip(if: $skipF) } fragment F on Query { a @include(if: $incA) }`
	cases := []struct {
		skipF, incA bool
		want        map[string]interface{}
	}{
		{skipF: false, incA: true, want: map[string]interface{}{"a": "aye"}},
		{skipF: true, incA: true, want: map[string]interface{}{}},
		{skipF: false, incA: false, want: map[string]interface{}{}},
		{skipF: true, incA: false, want: map[string]interface{}{}},
	}
	for _, c := range cases {
		result := graphql.Do(graphql.Params{
			Schema:         schema,
			RequestString:  query,
			VariableValues: map[string]interface{}{"skipF": c.skipF, "incA": c.incA},
			RootObject:     map[string]interface{}{"a": "aye"},
		})
		if len(result.Errors) > 0 {
			t.Fatalf("skipF=%v incA=%v: unexpected errors: %v", c.skipF, c.incA, result.Errors)
		}
		if !reflect.DeepEqual(result.Data, c.want) {
			t.Fatalf("skipF=%v incA=%v: got %#v, want %#v", c.skipF, c.incA, result.Data, c.want)
		}
	}
}

func TestExecutePlan_NilPlan(t *testing.T) {
	result := graphql.ExecutePlan(nil, graphql.ExecuteParams{})
	if len(result.Errors) == 0 {
		t.Fatal("expected error for nil plan")
	}
	if result.Errors[0].Message != "graphql: ExecutePlan: plan is nil" {
		t.Fatalf("unexpected message: %v", result.Errors[0].Message)
	}
}

func TestPlanQuery_NoDirectiveVariables(t *testing.T) {
	// A document without directive variables is planned once, in
	// PlanQuery, and its fields are always included.
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ a }`,
		RootObject:    map[string]interface{}{"a": "val"},
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if want := map[string]interface{}{"a": "val"}; !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestValueHasVariables_NilValue(t *testing.T) {
	// An argument without a value only comes from a document built by hand,
	// which Execute runs without validation. It holds no variable, and the
	// argument is left out.
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"x": &graphql.ArgumentConfig{Type: graphql.String},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					if x, ok := p.Args["x"]; ok {
						return fmt.Sprintf("x=%v", x), nil
					}
					return "no x", nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ a(x: "hello") }`})
	if err != nil {
		t.Fatal(err)
	}
	field := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	field.Arguments[0].Value = nil
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if !reflect.DeepEqual(result.Data, map[string]interface{}{"a": "no x"}) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestPlanFragmentMatches_NameMatch(t *testing.T) {
	// Basic query execution that exercises planFragmentMatches
	// via an inline fragment on an object type.
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"item": &graphql.Field{
				Type: graphql.NewObject(graphql.ObjectConfig{
					Name: "Item",
					Fields: graphql.Fields{
						"name": &graphql.Field{Type: graphql.String},
					},
				}),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "thing"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ item { ... on Item { name } } }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	want := map[string]interface{}{"item": map[string]interface{}{"name": "thing"}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestExecutePlan_CanceledContext(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"hello": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					<-p.Context.Done()
					return nil, p.Context.Err()
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: "{ hello }",
		Context:       ctx,
	})
	if len(result.Errors) == 0 {
		t.Fatal("expected context canceled error")
	}
}

func TestCompletePlannedListValue_PointerResult(t *testing.T) {
	innerType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Inner",
		Fields: graphql.Fields{
			"val": &graphql.Field{Type: graphql.String},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"items": &graphql.Field{
				Type: graphql.NewList(innerType),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					vals := []map[string]interface{}{{"val": "first"}}
					return &vals, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ items { val } }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	items := result.Data.(map[string]interface{})["items"].([]interface{})
	if items[0].(map[string]interface{})["val"] != "first" {
		t.Fatal("expected pointer-to-list to work")
	}
}

func TestCompletePlannedValue_NonNullReturnsNull(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"mustExist": &graphql.Field{
				Type: graphql.NewNonNull(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return nil, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ mustExist }`,
	})
	if len(result.Errors) == 0 {
		t.Fatal("expected non-null field null error")
	}
}

func TestCompletePlannedObjectValue_IsTypeOfMismatch(t *testing.T) {
	subType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Sub",
		Fields: graphql.Fields{
			"x": &graphql.Field{Type: graphql.String},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			return false // never matches
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"sub": &graphql.Field{
				Type: subType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"x": "val"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ sub { x } }`,
	})
	if len(result.Errors) == 0 {
		t.Fatal("expected IsTypeOf mismatch error")
	}
}

func TestCompletePlannedAbstractValue_NotPossibleType(t *testing.T) {
	// ResolveType returns Other, an object in the schema that does not
	// implement Character.
	otherType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Other",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	charInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Character",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return otherType
		},
	})
	humanType := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Human",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"hero": &graphql.Field{
				Type: charInterface,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "Hero"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		Types: []graphql.Type{humanType, otherType},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ hero { name } }`,
	})
	if !reflect.DeepEqual(result.Data, map[string]interface{}{"hero": nil}) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
	want := `Runtime Object type "Other" is not a possible type for "Character".`
	if len(result.Errors) != 1 || result.Errors[0].Message != want {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
}

func TestExecutePlannedSelection_NilSource(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: graphql.NewObject(graphql.ObjectConfig{
					Name: "Inner",
					Fields: graphql.Fields{
						"x": &graphql.Field{Type: graphql.String},
					},
				}),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return nil, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ field { x } }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	field := result.Data.(map[string]interface{})["field"]
	if field != nil {
		t.Fatal("expected nil field for nil source")
	}
}

func TestCompletePlannedThunkValue_InvalidSignature(t *testing.T) {
	// A thunk that returns (interface{}, error) where the actual value is
	// a func() interface{} (wrong signature), which is an error.
	subType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Sub",
		Fields: graphql.Fields{
			"x": &graphql.Field{Type: graphql.String},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"sub": &graphql.Field{
				Type: subType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					// Return a thunk with wrong signature (func() interface{} instead of func() (interface{}, error))
					return func() interface{} { return nil }, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ sub { x } }`,
	})
	if len(result.Errors) == 0 {
		t.Fatal("expected error for invalid thunk signature")
	}
}

func TestCollectInto_InlineFragmentWithDirective(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
			"b": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	source := map[string]interface{}{"a": "aye", "b": "bee"}
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query ($skipB: Boolean!) { a ... on Query @skip(if: $skipB) { b } }`,
		VariableValues: map[string]interface{}{"skipB": true},
		RootObject:     source,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	data := result.Data.(map[string]interface{})
	if _, ok := data["b"]; ok {
		t.Fatal("expected b to be skipped")
	}
	if data["a"] != "aye" {
		t.Fatal("expected a to be present")
	}
}

func TestCollectInto_FragmentSpreadVisited(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	// Fragment spread used twice: the second occurrence should be skipped
	// by visitedFragmentNames.
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ ...F ...F } fragment F on Query { a }`,
		RootObject:    map[string]interface{}{"a": "val"},
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if result.Data.(map[string]interface{})["a"] != "val" {
		t.Fatal("expected a to be present via fragment")
	}
}

func TestCollectInto_LeafField(t *testing.T) {
	// A leaf field (String) has no sub-selection: collectInto plans it
	// and the plan returns its value.
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"simple": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ simple }`,
		RootObject:    map[string]interface{}{"simple": "ok"},
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if want := map[string]interface{}{"simple": "ok"}; !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestCollectInto_SkipAndIncludeVariables(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	source := map[string]interface{}{"a": "aye"}
	// Both @skip and @include with variable references: collectInto
	// evaluates both with the variables of the request.
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query ($s: Boolean!, $i: Boolean!) { a @skip(if: $s) @include(if: $i) }`,
		VariableValues: map[string]interface{}{"s": false, "i": true},
		RootObject:     source,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if result.Data.(map[string]interface{})["a"] != "aye" {
		t.Fatal("expected a to be included")
	}
}

func TestPlanArguments_Empty(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"noArgs": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ noArgs }`,
		RootObject:    map[string]interface{}{"noArgs": "ok"},
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
}

func TestAstHasVariables_NestedObjectValue(t *testing.T) {
	var got interface{}
	inputObj := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Input",
		Fields: graphql.InputObjectConfigFieldMap{
			"x": &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"input": &graphql.ArgumentConfig{Type: inputObj},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					got = p.Args["input"]
					return "ok", nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query ($x: String!) { field(input: {x: $x}) }`,
		VariableValues: map[string]interface{}{"x": "hello"},
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if want := map[string]interface{}{"x": "hello"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("input: got %#v, want %#v", got, want)
	}
}

func TestCollectInto_ConstantInclude(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ a @include(if: true) }`,
		RootObject:    map[string]interface{}{"a": "aye"},
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if want := map[string]interface{}{"a": "aye"}; !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestCompletePlannedAbstractValue_NilRuntimeType(t *testing.T) {
	searchResult := graphql.NewUnion(graphql.UnionConfig{
		Name: "SearchResult",
		Types: []*graphql.Object{
			graphql.NewObject(graphql.ObjectConfig{
				Name: "Human",
				Fields: graphql.Fields{
					"name": &graphql.Field{Type: graphql.String},
				},
			}),
		},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return nil
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"search": &graphql.Field{
				Type: searchResult,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "human"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ search { name } }`,
	})
	if len(result.Errors) == 0 {
		t.Fatal("expected error for nil runtime type from ResolveType")
	}
}

func TestCompletePlannedValue_NonNullResolveError(t *testing.T) {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"nn": &graphql.Field{
				Type: graphql.NewNonNull(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return nil, errors.New("nn error")
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ nn }`,
	})
	if len(result.Errors) == 0 {
		t.Fatal("expected non-null field error")
	}
}

func TestCompletePlannedAbstractValue_FallbackEmptyMap(t *testing.T) {
	// The value resolves to Human, a possible type, but the selection only
	// has a fragment on Droid, so Human contributes no field.
	var humanType *graphql.Object
	charInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Character",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return humanType
		},
	})
	humanType = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Human",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		},
	})
	droidType := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Droid",
		Interfaces: []*graphql.Interface{charInterface},
		Fields: graphql.Fields{
			"name":            &graphql.Field{Type: graphql.String},
			"primaryFunction": &graphql.Field{Type: graphql.String},
		},
	})
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"hero": &graphql.Field{
				Type: charInterface,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"name": "Hero"}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryType,
		Types: []graphql.Type{humanType, droidType},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ hero { ... on Droid { primaryFunction } } }`,
	})
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	want := map[string]interface{}{"hero": map[string]interface{}{}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

// cancelSchema has fields that count their calls, a field a that ends the
// request's context from its resolver, and a field nested whose concurrent
// function ends it before returning another function, on both the query and
// the mutation root. Ending the context from a resolver makes the order of
// events independent of timing.
func cancelSchema(t *testing.T, calls *int32, cancel context.CancelFunc) graphql.Schema {
	t.Helper()
	count := func(graphql.ResolveParams) (interface{}, error) {
		atomic.AddInt32(calls, 1)
		return "ran", nil
	}
	fields := func() graphql.Fields {
		return graphql.Fields{
			"a": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				cancel()
				return "a", nil
			}},
			"b": &graphql.Field{Type: graphql.String, Resolve: count},
			"c": &graphql.Field{Type: graphql.String, Resolve: count},
			"nested": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) {
					cancel()
					return func() (interface{}, error) { return count(graphql.ResolveParams{}) }, nil
				}, nil
			}},
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields()}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields()}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// checkCancelledResult accepts the two results ExecutePlan can return once the
// context is done: the context's error alone, or, when the execution result
// wins the race, the fields that ran and the context's error on each field it
// skipped.
func checkCancelledResult(t *testing.T, query string, result *graphql.Result, skipped ...string) {
	t.Helper()
	if result.Data == nil {
		if len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
			t.Errorf("%s: errors = %v, want the context's error", query, result.Errors)
		}
		return
	}
	want := map[string]interface{}{"a": "a"}
	for _, name := range skipped {
		want[name] = nil
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("%s: data = %v, want %v", query, result.Data, want)
	}
	if len(result.Errors) != len(skipped) {
		t.Errorf("%s: errors = %v, want one per skipped field %v", query, result.Errors, skipped)
		return
	}
	for i, e := range result.Errors {
		if e.Message != context.Canceled.Error() || len(e.Path) != 1 || e.Path[0] != skipped[i] {
			t.Errorf("%s: error %d = %+v, want the context's error at %s", query, i, e, skipped[i])
		}
	}
}

func TestExecution_ContextDoneBeforeTheCallRunsNoResolver(t *testing.T) {
	var calls int32
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	schema := cancelSchema(t, &calls, cancel)
	for i := 0; i < 20; i++ {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ b c }`, Context: ctx})
		if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
			t.Fatalf("result = %+v, want no data and the context's error", result)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := atomic.LoadInt32(&calls); n != 0 {
		t.Errorf("resolvers ran %d times, want 0", n)
	}
}

func TestExecution_StopsCallingResolversOnceTheContextIsDone(t *testing.T) {
	for _, query := range []string{`{ a b c }`, `mutation { a b c }`} {
		var calls int32
		ctx, cancel := context.WithCancel(context.Background())
		schema := cancelSchema(t, &calls, cancel)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx})
		checkCancelledResult(t, query, result, "b", "c")
		// Fields are skipped right after a returns; give a field that would
		// still run the time to do it.
		time.Sleep(50 * time.Millisecond)
		if n := atomic.LoadInt32(&calls); n != 0 {
			t.Errorf("%s: %d resolvers ran after the context was done, want 0", query, n)
		}
	}
}

func TestExecution_RunsEveryResolverWhileTheContextIsLive(t *testing.T) {
	var calls int32
	schema := cancelSchema(t, &calls, func() {})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a b c nested }`, Context: context.Background()})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	if n := atomic.LoadInt32(&calls); n != 3 {
		t.Errorf("counted resolvers ran %d times, want 3", n)
	}
}

// A function a concurrent resolver returned continues work its resolver
// started, such as receiving from its goroutine, so it runs even after the
// context is done; only new resolvers are skipped.
func TestExecution_CallsReturnedFunctionsAfterTheContextIsDone(t *testing.T) {
	var calls int32
	ctx, cancel := context.WithCancel(context.Background())
	schema := cancelSchema(t, &calls, cancel)
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ nested }`, Context: ctx})
	deadline := time.Now().Add(5 * time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Errorf("the inner function ran %d times, want 1", n)
	}
}

type cancellingExtension struct {
	cancel context.CancelFunc
}

func (e *cancellingExtension) Init(ctx context.Context, _ *graphql.Params) context.Context {
	return ctx
}
func (e *cancellingExtension) Name() string { return "cancelling" }
func (e *cancellingExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (e *cancellingExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (e *cancellingExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}
func (e *cancellingExtension) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.cancel()
	return ctx, func(interface{}, error) {}
}
func (e *cancellingExtension) HasResult() bool                       { return false }
func (e *cancellingExtension) GetResult(context.Context) interface{} { return nil }

// A context that ends while ResolveFieldDidStart runs stops the resolver it
// precedes.
func TestExecution_ContextEndingInResolveFieldDidStartSkipsTheResolver(t *testing.T) {
	var calls int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Extensions: []graphql.Extension{&cancellingExtension{cancel: cancel}},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"b": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				atomic.AddInt32(&calls, 1)
				return "ran", nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ b }`, Context: ctx})
	time.Sleep(50 * time.Millisecond)
	if n := atomic.LoadInt32(&calls); n != 0 {
		t.Errorf("the resolver ran %d times after the hook ended the context, want 0", n)
	}
}

// infoExtension changes the ResolveInfo of the field "renamed": its
// ResolveFieldDidStart sets RootValue, which the resolver reads, and its
// finish function sets FieldName, which completing the field reads.
type infoExtension struct{}

func (infoExtension) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (infoExtension) Name() string                                                { return "info" }
func (infoExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (infoExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (infoExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}
func (infoExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	if info.FieldName != "renamed" {
		return ctx, func(interface{}, error) {}
	}
	info.RootValue = "set by the hook"
	return ctx, func(interface{}, error) { info.FieldName = "changedByFinish" }
}
func (infoExtension) HasResult() bool                       { return false }
func (infoExtension) GetResult(context.Context) interface{} { return nil }

// The changes extensions make to the ResolveInfo they receive reach the
// resolver, from ResolveFieldDidStart, and the completion of the field, from
// the finish function.
func TestExtensions_ChangeResolveInfo(t *testing.T) {
	var seen interface{}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"renamed": {
				Type: graphql.NewNonNull(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					seen = p.Info.RootValue
					return nil, nil
				},
			},
		}}),
		Extensions: []graphql.Extension{infoExtension{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ renamed }`})
	if seen != "set by the hook" {
		t.Errorf("resolver saw RootValue %v", seen)
	}
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "Query.changedByFinish") {
		t.Errorf("errors %v", result.Errors)
	}
}

func depthSchema(t *testing.T, resolved *int) graphql.Schema {
	t.Helper()
	node := map[string]interface{}{"n": 1}
	node["a"] = node
	node["node"] = node
	nodeInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"n": &graphql.Field{Type: graphql.Int}},
	})
	var a *graphql.Object
	a = graphql.NewObject(graphql.ObjectConfig{
		Name:       "A",
		Interfaces: []*graphql.Interface{nodeInterface},
		IsTypeOf:   func(graphql.IsTypeOfParams) bool { return true },
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"n": &graphql.Field{Type: graphql.Int},
				"a": &graphql.Field{Type: a, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					*resolved++
					return node, nil
				}},
				"node": &graphql.Field{Type: nodeInterface},
			}
		}),
	})
	root := func(graphql.ResolveParams) (interface{}, error) { return node, nil }
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"a": &graphql.Field{Type: a, Resolve: root}},
		}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{
			Name: "Subscription",
			Fields: graphql.Fields{"a": &graphql.Field{
				Type:    a,
				Resolve: root,
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					c := make(chan interface{}, 1)
					c <- node
					close(c)
					return c, nil
				},
			}},
		}),
		Types: []graphql.Type{a},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestOperationDepthMeasuresEachFragmentOnce(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	// Every fragment spreads the next one twice, so the operation expands
	// to 2^40 selections; planning merges them level by level.
	var b strings.Builder
	b.WriteString("{ a { ...F1 } }\n")
	for i := 1; i < 40; i++ {
		fmt.Fprintf(&b, "fragment F%d on A { ...F%d a { ...F%d } }\n", i, i+1, i+1)
	}
	b.WriteString("fragment F40 on A { n }\n")
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	// Planning takes milliseconds and expanding the selections would never
	// end, so the limit only guards against a hang; the expansion is work
	// that allocations do not show.
	done := make(chan error, 1)
	go func() {
		_, err := graphql.PlanQuery(&schema, doc, "")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("PlanQuery: %v", err)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("planning did not finish within 2 minutes: fragments are expanded instead of merged")
	}
}

// serialOrderSchema returns a schema whose fields a, b and c, in the query
// and in the mutation type, record in events when their resolver is called,
// when the function it returns is called, and when the field below them is
// resolved. A field whose name is in failing returns an error from its
// function.
func serialOrderSchema(t *testing.T, events *[]string, failing ...string) graphql.Schema {
	t.Helper()
	step := graphql.NewObject(graphql.ObjectConfig{
		Name: "Step",
		Fields: graphql.Fields{
			"below": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					name := p.Source.(string)
					*events = append(*events, "below "+name)
					return func() (interface{}, error) {
						*events = append(*events, "run below "+name)
						return name, nil
					}, nil
				},
			},
		},
	})
	fields := graphql.Fields{}
	for _, name := range []string{"a", "b", "c"} {
		fields[name] = &graphql.Field{
			Type: step,
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				*events = append(*events, "resolve "+name)
				return func() (interface{}, error) {
					*events = append(*events, "run "+name)
					for _, f := range failing {
						if f == name {
							return nil, errors.New(name + " failed")
						}
					}
					return name, nil
				}, nil
			},
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Each root field of a mutation is completed, the functions its resolvers
// returned included, before the next one is resolved, in document order
// (https://spec.graphql.org/draft/#sec-Normal-and-Serial-Execution).
func TestMutation_CompletesEachRootFieldBeforeTheNext(t *testing.T) {
	want := []string{
		"resolve c", "run c", "below c", "run below c",
		"resolve a", "run a", "below a", "run below a",
		"resolve b", "run b", "below b", "run below b",
	}
	// Repeated, since an order that follows the iteration of a map is the
	// expected one in most single runs.
	for run := 0; run < 50; run++ {
		var events []string
		schema := serialOrderSchema(t, &events)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { c { below } a { below } b { below } }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("run %d: events\n%v\nwant\n%v", run, events, want)
		}
		wantData := map[string]interface{}{
			"c": map[string]interface{}{"below": "c"},
			"a": map[string]interface{}{"below": "a"},
			"b": map[string]interface{}{"below": "b"},
		}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Fatalf("run %d: data %v, want %v", run, result.Data, wantData)
		}
	}
}

// A root field whose function fails is null with its error, and the fields
// after it still run, with the errors in document order.
func TestMutation_GoesOnAfterARootFieldFunctionFails(t *testing.T) {
	for run := 0; run < 50; run++ {
		var events []string
		schema := serialOrderSchema(t, &events, "c", "b")
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { c { below } a { below } b { below } }`})

		wantEvents := []string{"resolve c", "run c", "resolve a", "run a", "below a", "run below a", "resolve b", "run b"}
		if !reflect.DeepEqual(events, wantEvents) {
			t.Fatalf("run %d: events\n%v\nwant\n%v", run, events, wantEvents)
		}
		wantData := map[string]interface{}{"c": nil, "a": map[string]interface{}{"below": "a"}, "b": nil}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Fatalf("run %d: data %v, want %v", run, result.Data, wantData)
		}
		var messages []string
		for _, err := range result.Errors {
			messages = append(messages, err.Message)
		}
		if want := []string{"c failed", "b failed"}; !reflect.DeepEqual(messages, want) {
			t.Fatalf("run %d: errors %v, want %v", run, messages, want)
		}
	}
}

// A query resolves all its root fields before it calls any of the functions
// they returned, so that the work they started overlaps.
func TestQuery_ResolvesEveryRootFieldBeforeTheirFunctions(t *testing.T) {
	var events []string
	schema := serialOrderSchema(t, &events)
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ c { below } a { below } b { below } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if got, want := events[:3], []string{"resolve c", "resolve a", "resolve b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("first events %v, want %v", got, want)
	}
	if len(events) != 12 {
		t.Errorf("%d events, want 12: %v", len(events), events)
	}
}

// Whatever form the functions of a root field take, they are called before
// the next root field is resolved.
func TestMutation_CallsEveryFormOfFunctionBeforeTheNextRootField(t *testing.T) {
	var events []string
	record := func(event string) { events = append(events, event) }
	function := func(name string) func() (interface{}, error) {
		return func() (interface{}, error) {
			record("run " + name)
			return name, nil
		}
	}
	// lazy serializes to a map that holds a function, which the executor
	// calls as it calls the functions resolvers return.
	lazy := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Lazy",
		Serialize: func(value interface{}) interface{} {
			return map[string]interface{}{"inner": func() interface{} {
				record("run serialized")
				return value
			}}
		},
	})
	end := &graphql.Field{
		Type: graphql.String,
		Resolve: func(graphql.ResolveParams) (interface{}, error) {
			record("resolve end")
			return "end", nil
		},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"end": end}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"list": &graphql.Field{
				Type: graphql.NewList(graphql.String),
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return []interface{}{function("item 0"), function("item 1")}, nil
				},
			},
			"nested": &graphql.Field{
				Type: graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) {
						record("run outer")
						return function("inner"), nil
					}, nil
				},
			},
			"serialized": &graphql.Field{
				Type: lazy,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return "value", nil
				},
			},
			"panics": &graphql.Field{
				Type: graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) {
						record("run panics")
						panic("function panicked")
					}, nil
				},
			},
			"end": end,
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		field      string
		wantEvents []string
		wantValue  interface{}
		wantError  string
	}{
		{"list", []string{"run item 0", "run item 1", "resolve end"}, []interface{}{"item 0", "item 1"}, ""},
		{"nested", []string{"run outer", "run inner", "resolve end"}, "inner", ""},
		{"serialized", []string{"run serialized", "resolve end"}, map[string]interface{}{"inner": "value"}, ""},
		{"panics", []string{"run panics", "resolve end"}, nil, "function panicked"},
	}
	for _, c := range cases {
		events = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { ` + c.field + ` end }`})
		if !reflect.DeepEqual(events, c.wantEvents) {
			t.Errorf("%s: events %v, want %v", c.field, events, c.wantEvents)
		}
		wantData := map[string]interface{}{c.field: c.wantValue, "end": "end"}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Errorf("%s: data %v, want %v", c.field, result.Data, wantData)
		}
		switch {
		case c.wantError == "" && len(result.Errors) > 0:
			t.Errorf("%s: errors %v", c.field, result.Errors)
		case c.wantError != "" && (len(result.Errors) != 1 || result.Errors[0].Message != c.wantError):
			t.Errorf("%s: errors %v, want %q", c.field, result.Errors, c.wantError)
		}
	}
}

// When the function of a non-null root field fails, the result is null and
// the root fields after it are not resolved.
func TestMutation_StopsAfterANonNullRootFieldFunctionFails(t *testing.T) {
	var events []string
	field := func(name string, fieldType graphql.Output, err error) *graphql.Field {
		return &graphql.Field{
			Type: fieldType,
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				events = append(events, "resolve "+name)
				return func() (interface{}, error) {
					events = append(events, "run "+name)
					return name, err
				}, nil
			},
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"first": field("first", graphql.String, nil),
		}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"first":    field("first", graphql.String, nil),
			"required": field("required", graphql.NewNonNull(graphql.String), errors.New("required failed")),
			"last":     field("last", graphql.String, nil),
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { first required last }`})

	if want := []string{"resolve first", "run first", "resolve required", "run required"}; !reflect.DeepEqual(events, want) {
		t.Errorf("events %v, want %v", events, want)
	}
	if result.Data != nil {
		t.Errorf("data %v, want null", result.Data)
	}
	if len(result.Errors) != 1 || result.Errors[0].Message != "required failed" {
		t.Errorf("errors %v, want the failure of the non-null field", result.Errors)
	}
}

// A failure among the functions of a nullable root field that nothing below
// it catches makes that field null, with the error, and the root fields
// after it are resolved.
func TestMutation_GoesOnAfterAFunctionBelowANullableRootFieldFails(t *testing.T) {
	var events []string
	// lazy serializes to a map that holds a function that panics.
	lazy := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Lazy",
		Serialize: func(value interface{}) interface{} {
			return map[string]interface{}{"inner": func() interface{} { panic("serialized function panicked") }}
		},
	})
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"required": &graphql.Field{
			Type: graphql.NewNonNull(graphql.String),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return nil, errors.New("required failed") }, nil
			},
		},
	}})
	end := &graphql.Field{
		Type: graphql.String,
		Resolve: func(graphql.ResolveParams) (interface{}, error) {
			events = append(events, "resolve end")
			return "end", nil
		},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"end": end}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"object": &graphql.Field{
				Type:    inner,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
			},
			"serialized": &graphql.Field{
				Type:    lazy,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
			},
			"end": end,
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		document  string
		field     string
		wantError string
		wantPath  []interface{}
	}{
		{`mutation { object { required } end }`, "object", "required failed", []interface{}{"object", "required"}},
		{`mutation { serialized end }`, "serialized", "serialized function panicked", []interface{}{"serialized"}},
	}
	for _, c := range cases {
		events = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.document})
		if want := []string{"resolve end"}; !reflect.DeepEqual(events, want) {
			t.Errorf("%s: events %v, want %v", c.field, events, want)
		}
		wantData := map[string]interface{}{c.field: nil, "end": "end"}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Errorf("%s: data %v, want %v", c.field, result.Data, wantData)
		}
		if len(result.Errors) != 1 || result.Errors[0].Message != c.wantError || !reflect.DeepEqual(result.Errors[0].Path, c.wantPath) {
			t.Errorf("%s: errors %v, want %q at %v", c.field, result.Errors, c.wantError, c.wantPath)
		}
	}
}

// The functions resolvers return are called one level of the result after
// the other and, in a level, in the order their fields come in the
// document, in every execution.
func TestQuery_CallsFunctionsInDocumentOrder(t *testing.T) {
	want := []string{
		"resolve c", "resolve a", "resolve b",
		"run c", "below c", "run a", "below a", "run b", "below b",
		"run below c", "run below a", "run below b",
	}
	// Repeated, since an order that follows the iteration of a map is the
	// expected one in some runs.
	for run := 0; run < 50; run++ {
		var events []string
		schema := serialOrderSchema(t, &events)
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ c { below } a { below } b { below } }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("run %d: events\n%v\nwant\n%v", run, events, want)
		}
	}
}

// The errors of functions that fail are in the result in the order of their
// fields, in every execution.
func TestQuery_ErrorsOfFunctionsAreInDocumentOrder(t *testing.T) {
	for run := 0; run < 50; run++ {
		var events []string
		schema := serialOrderSchema(t, &events, "a", "b", "c")
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ c { below } a { below } b { below } }`})

		var messages []string
		for _, err := range result.Errors {
			messages = append(messages, err.Message)
		}
		if want := []string{"c failed", "a failed", "b failed"}; !reflect.DeepEqual(messages, want) {
			t.Fatalf("run %d: errors %v, want %v", run, messages, want)
		}
		wantData := map[string]interface{}{"c": nil, "a": nil, "b": nil}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Fatalf("run %d: data %v, want %v", run, result.Data, wantData)
		}
	}
}

// Functions in the items of a list are called in the order of the items,
// before the functions their values bring.
func TestQuery_CallsFunctionsOfListItemsInOrder(t *testing.T) {
	var events []string
	item := graphql.NewObject(graphql.ObjectConfig{
		Name: "Item",
		Fields: graphql.Fields{
			"name": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					name := p.Source.(string)
					return func() (interface{}, error) {
						events = append(events, "name "+name)
						return name, nil
					}, nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": &graphql.Field{
				Type: graphql.NewList(item),
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					var items []interface{}
					for _, name := range []string{"x", "y", "z"} {
						items = append(items, func() (interface{}, error) {
							events = append(events, "item "+name)
							return name, nil
						})
					}
					return items, nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 50; run++ {
		events = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { name } }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		if want := []string{"item x", "item y", "item z", "name x", "name y", "name z"}; !reflect.DeepEqual(events, want) {
			t.Fatalf("run %d: events %v, want %v", run, events, want)
		}
		wantData := map[string]interface{}{"items": []interface{}{
			map[string]interface{}{"name": "x"}, map[string]interface{}{"name": "y"}, map[string]interface{}{"name": "z"},
		}}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Fatalf("run %d: data %v, want %v", run, result.Data, wantData)
		}
	}
}

// A function that the function of a field ends in, as a scalar that
// serializes to one, is called too, so that no function is left in the
// result.
func TestQuery_CallsAFunctionThatAFunctionEndsIn(t *testing.T) {
	lazy := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Lazy",
		Serialize: func(value interface{}) interface{} {
			return func() interface{} { return func() interface{} { return value } }
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"direct": &graphql.Field{
				Type:    lazy,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "direct", nil },
			},
			"deferred": &graphql.Field{
				Type: lazy,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) { return "deferred", nil }, nil
				},
			},
			"list": &graphql.Field{
				Type:    graphql.NewList(lazy),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return []string{"x", "y"}, nil },
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ direct deferred list }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	want := map[string]interface{}{"direct": "direct", "deferred": "deferred", "list": []interface{}{"x", "y"}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data %v, want %v", result.Data, want)
	}
}

// Below a root field of a mutation, the functions are called one level after
// the other, in document order, as in a query.
func TestMutation_CallsFunctionsBelowARootFieldInDocumentOrder(t *testing.T) {
	var events []string
	var node *graphql.Object
	node = graphql.NewObject(graphql.ObjectConfig{
		Name: "Node",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			child := func(name string) *graphql.Field {
				return &graphql.Field{
					Type: node,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						path := p.Source.(string) + name
						return func() (interface{}, error) {
							events = append(events, path)
							return path, nil
						}, nil
					},
				}
			}
			return graphql.Fields{"x": child("x"), "y": child("y")}
		}),
	})
	root := &graphql.Field{Type: node, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "", nil }}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"root": root}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{"root": root}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"y", "x", "yx", "yy", "xy", "xx"}
	for run := 0; run < 50; run++ {
		events = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { root { y { x { __typename } y { __typename } } x { y { __typename } x { __typename } } } }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("run %d: functions called as %v, want %v", run, events, want)
		}
	}
}

// A function nearer the root is called before a deeper one, whatever the
// order of their fields.
func TestQuery_CallsShallowerFunctionsFirst(t *testing.T) {
	var events []string
	function := func(name string) *graphql.Field {
		return &graphql.Field{
			Type: graphql.String,
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) {
					events = append(events, name)
					return nil, errors.New(name + " failed")
				}, nil
			},
		}
	}
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{"deep": function("deep")}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"object": &graphql.Field{
				Type:    inner,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
			},
			"list": &graphql.Field{
				Type:    graphql.NewList(inner),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1}, nil },
			},
			"shallow": function("shallow"),
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ list { deep } object { deep } shallow }`})

	if want := []string{"shallow", "deep", "deep"}; !reflect.DeepEqual(events, want) {
		t.Errorf("functions called as %v, want %v", events, want)
	}
	var paths [][]interface{}
	for _, err := range result.Errors {
		paths = append(paths, err.Path)
	}
	wantPaths := [][]interface{}{{"shallow"}, {"object", "deep"}, {"list", 0, "deep"}}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Errorf("errors at %v, want %v", paths, wantPaths)
	}
}

// What a function that a scalar serialized to returns is looked into: the
// functions in its maps and lists are called.
func TestQuery_CallsFunctionsInWhatASerializedFunctionReturns(t *testing.T) {
	lazy := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Lazy",
		Serialize: func(value interface{}) interface{} {
			return func() interface{} {
				return map[string]interface{}{
					"value": func() interface{} { return value },
					"list":  []interface{}{func() interface{} { return value }},
				}
			}
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"direct": &graphql.Field{
				Type:    lazy,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "direct", nil },
			},
			"deferred": &graphql.Field{
				Type: lazy,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return func() (interface{}, error) { return "deferred", nil }, nil
				},
			},
			"list": &graphql.Field{
				Type:    graphql.NewList(lazy),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return []string{"item"}, nil },
			},
		}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"direct": &graphql.Field{
				Type:    lazy,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "direct", nil },
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	holder := func(value string) map[string]interface{} {
		return map[string]interface{}{"value": value, "list": []interface{}{value}}
	}
	cases := []struct {
		document string
		want     map[string]interface{}
	}{
		{`{ direct deferred list }`, map[string]interface{}{
			"direct": holder("direct"), "deferred": holder("deferred"), "list": []interface{}{holder("item")},
		}},
		{`mutation { direct }`, map[string]interface{}{"direct": holder("direct")}},
	}
	for _, c := range cases {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.document})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		if !reflect.DeepEqual(result.Data, c.want) {
			t.Errorf("%s: data %v, want %v", c.document, result.Data, c.want)
		}
		if _, err := json.Marshal(result); err != nil {
			t.Errorf("%s: the result does not encode: %v", c.document, err)
		}
	}
}

// The functions of a value that failed and is not in the result are not
// called, and so add no error of their own.
func TestFunctionsOfAValueThatFailedAreNotCalled(t *testing.T) {
	var called []string
	function := func(fieldType graphql.Output) *graphql.Field {
		return &graphql.Field{
			Type: fieldType,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) {
					called = append(called, p.Info.FieldName)
					return nil, errors.New(p.Info.FieldName + " failed")
				}, nil
			},
		}
	}
	object := graphql.NewObject(graphql.ObjectConfig{Name: "Object", Fields: graphql.Fields{
		"required": function(graphql.NewNonNull(graphql.String)),
		"optional": function(graphql.String),
		"broken": &graphql.Field{
			Type: graphql.NewNonNull(graphql.String),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nil, errors.New("broken failed")
			},
		},
	}})
	fields := graphql.Fields{
		"object": &graphql.Field{
			Type:    object,
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
		},
		"list": &graphql.Field{
			Type:    graphql.NewList(object),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2}, nil },
		},
		"other": &graphql.Field{
			Type:    graphql.String,
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return "other", nil },
		},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		document   string
		wantData   map[string]interface{}
		wantErrors []string
	}{
		{`{ object { required broken } other }`,
			map[string]interface{}{"object": nil, "other": "other"}, []string{"broken failed"}},
		{`{ object { optional broken } other }`,
			map[string]interface{}{"object": nil, "other": "other"}, []string{"broken failed"}},
		{`{ list { required broken } other }`,
			map[string]interface{}{"list": []interface{}{nil, nil}, "other": "other"}, []string{"broken failed", "broken failed"}},
		{`mutation { list { required broken } other }`,
			map[string]interface{}{"list": []interface{}{nil, nil}, "other": "other"}, []string{"broken failed", "broken failed"}},
	}
	for _, c := range cases {
		called = nil
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.document})
		if len(called) > 0 {
			t.Errorf("%s: called the functions of %v", c.document, called)
		}
		if !reflect.DeepEqual(result.Data, c.wantData) {
			t.Errorf("%s: data %v, want %v", c.document, result.Data, c.wantData)
		}
		var messages []string
		for _, err := range result.Errors {
			messages = append(messages, err.Message)
		}
		if !reflect.DeepEqual(messages, c.wantErrors) {
			t.Errorf("%s: errors %v, want %v", c.document, messages, c.wantErrors)
		}
	}
}

// A level holds functions found while the fields were resolved and functions
// that the functions of the levels above brought. They are called in the
// order of their place in the result, not in the order they were found.
func TestQuery_CallsFunctionsOfALevelInResultOrder(t *testing.T) {
	var events []string
	named := func(event string, value interface{}) func() (interface{}, error) {
		return func() (interface{}, error) {
			events = append(events, event)
			return value, nil
		}
	}
	author := graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{
		"name": &graphql.Field{
			Type: graphql.String,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				id := p.Source.(string)
				return func() (interface{}, error) {
					events = append(events, "name "+id)
					return nil, errors.New("name " + id + " failed")
				}, nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			// The second author comes from a function, the others are there.
			"authors": &graphql.Field{
				Type: graphql.NewList(author),
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return []interface{}{"a", named("load b", "b"), "c"}, nil
				},
			},
			"later": &graphql.Field{
				Type:    author,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return named("load later", "later"), nil },
			},
			"ready": &graphql.Field{
				Type:    author,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "ready", nil },
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		document   string
		wantEvents []string
		wantErrors []string
	}{
		{`{ authors { name } }`,
			[]string{"load b", "name a", "name b", "name c"},
			[]string{"name a failed", "name b failed", "name c failed"}},
		{`{ later { name } ready { name } }`,
			[]string{"load later", "name later", "name ready"},
			[]string{"name later failed", "name ready failed"}},
		{`{ ready { name } later { name } }`,
			[]string{"load later", "name ready", "name later"},
			[]string{"name ready failed", "name later failed"}},
	}
	for _, c := range cases {
		for run := 0; run < 20; run++ {
			events = nil
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.document})
			if !reflect.DeepEqual(events, c.wantEvents) {
				t.Fatalf("%s: functions called as %v, want %v", c.document, events, c.wantEvents)
			}
			var messages []string
			for _, err := range result.Errors {
				messages = append(messages, err.Message)
			}
			if !reflect.DeepEqual(messages, c.wantErrors) {
				t.Fatalf("%s: errors %v, want %v", c.document, messages, c.wantErrors)
			}
		}
	}
}

// failingFunctionSchema has fields whose functions fail, below nullable and
// non-null values. called receives the path of the field of each function
// called.
func failingFunctionSchema(t *testing.T, called *[]string) graphql.Schema {
	t.Helper()
	function := func(fieldType graphql.Output, fail bool) *graphql.Field {
		return &graphql.Field{
			Type: fieldType,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) {
					*called = append(*called, strings.Trim(fmt.Sprint(p.Info.Path.AsArray()), "[]"))
					if fail {
						return nil, errors.New(p.Info.FieldName + " failed")
					}
					return p.Info.FieldName, nil
				}, nil
			},
		}
	}
	plain := func(fieldType graphql.Output, value interface{}) *graphql.Field {
		return &graphql.Field{
			Type:    fieldType,
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return value, nil },
		}
	}
	// lazy serializes to a function, which fails for the value "fail", and
	// held to a map that holds such a function.
	lazy := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Lazy",
		Serialize: func(value interface{}) interface{} {
			return func() interface{} {
				*called = append(*called, "lazy")
				if value == "fail" {
					panic("lazy failed")
				}
				return value
			}
		},
	})
	held := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Held",
		Serialize: func(value interface{}) interface{} {
			return map[string]interface{}{"value": func() interface{} { panic("held failed") }}
		},
	})
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"required":   function(graphql.NewNonNull(graphql.String), true),
		"optional":   function(graphql.String, false),
		"lazy":       plain(lazy, "fail"),
		"strictLazy": plain(graphql.NewNonNull(lazy), "fail"),
		"strictHeld": plain(graphql.NewNonNull(held), 1),
	}})
	inner.AddFieldConfig("self", plain(inner, 1))
	inner.AddFieldConfig("strictSelf", plain(graphql.NewNonNull(inner), 1))
	inner.AddFieldConfig("lazySelf", &graphql.Field{
		Type: graphql.NewNonNull(inner),
		Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) { return 1, nil }, nil
		},
	})
	fields := graphql.Fields{
		"object":     plain(inner, 1),
		"strict":     plain(graphql.NewNonNull(inner), 1),
		"list":       plain(graphql.NewList(inner), []int{1, 2}),
		"strictList": plain(graphql.NewList(graphql.NewNonNull(inner)), []int{1, 2}),
		"lists":      plain(graphql.NewList(graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(inner)))), [][]int{{1}, {2}}),
		"lazyList": plain(graphql.NewList(inner), []interface{}{
			func() (interface{}, error) { return 1, nil },
			func() (interface{}, error) { return 2, nil },
		}),
		"lazyObject": &graphql.Field{
			Type: inner,
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return 1, nil }, nil
			},
		},
		"held":  plain(held, 1),
		"lazy":  plain(lazy, "fail"),
		"early": function(graphql.String, true),
		"end":   plain(graphql.String, "end"),
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// The failure of the function of a non-null field puts null in the nearest
// nullable value above it, as the failure of a resolver does, and the rest
// of the result is kept.
func TestFunctionOfANonNullFieldThatFailsNullsTheNearestNullableValue(t *testing.T) {
	var called []string
	schema := failingFunctionSchema(t, &called)
	type object = map[string]interface{}
	type list = []interface{}
	cases := []struct {
		document   string
		wantData   interface{}
		wantErrors []string
		wantPaths  []list
	}{
		{`{ object { required } end }`,
			object{"object": nil, "end": "end"},
			[]string{"required failed"}, []list{{"object", "required"}}},
		{`{ object { strictSelf { lazySelf { required } } } end }`,
			object{"object": nil, "end": "end"},
			[]string{"required failed"}, []list{{"object", "strictSelf", "lazySelf", "required"}}},
		{`{ object { self { required } optional } end }`,
			object{"object": object{"self": nil, "optional": "optional"}, "end": "end"},
			[]string{"required failed"}, []list{{"object", "self", "required"}}},
		{`{ lazyObject { required } end }`,
			object{"lazyObject": nil, "end": "end"},
			[]string{"required failed"}, []list{{"lazyObject", "required"}}},
		{`{ list { required } end }`,
			object{"list": list{nil, nil}, "end": "end"},
			[]string{"required failed", "required failed"}, []list{{"list", 0, "required"}, {"list", 1, "required"}}},
		{`{ lazyList { required } end }`,
			object{"lazyList": list{nil, nil}, "end": "end"},
			[]string{"required failed", "required failed"}, []list{{"lazyList", 0, "required"}, {"lazyList", 1, "required"}}},
		{`{ strictList { required } end }`,
			object{"strictList": nil, "end": "end"},
			[]string{"required failed"}, []list{{"strictList", 0, "required"}}},
		{`{ lists { required } end }`,
			object{"lists": nil, "end": "end"},
			[]string{"required failed"}, []list{{"lists", 0, 0, "required"}}},
		{`{ strict { required } end }`,
			nil,
			[]string{"required failed"}, []list{{"strict", "required"}}},
		{`{ early object { required } end }`,
			object{"early": nil, "object": nil, "end": "end"},
			[]string{"early failed", "required failed"}, []list{{"early"}, {"object", "required"}}},
		{`mutation { list { required } end }`,
			object{"list": list{nil, nil}, "end": "end"},
			[]string{"required failed", "required failed"}, []list{{"list", 0, "required"}, {"list", 1, "required"}}},
		{`mutation { object { strictSelf { required } } end }`,
			object{"object": nil, "end": "end"},
			[]string{"required failed"}, []list{{"object", "strictSelf", "required"}}},
		// What a scalar serialized to fails as its field does.
		{`{ lazy end }`,
			object{"lazy": nil, "end": "end"},
			[]string{"lazy failed"}, []list{{"lazy"}}},
		{`{ object { self { strictLazy } lazy } end }`,
			object{"object": object{"self": nil, "lazy": nil}, "end": "end"},
			[]string{"lazy failed", "lazy failed"}, []list{{"object", "lazy"}, {"object", "self", "strictLazy"}}},
		{`{ held object { strictHeld } end }`,
			object{"held": nil, "object": nil, "end": "end"},
			[]string{"held failed", "held failed"}, []list{{"held"}, {"object", "strictHeld"}}},
		{`mutation { lazy object { strictHeld } end }`,
			object{"lazy": nil, "object": nil, "end": "end"},
			[]string{"lazy failed", "held failed"}, []list{{"lazy"}, {"object", "strictHeld"}}},
	}
	for _, c := range cases {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.document})
		if !reflect.DeepEqual(result.Data, c.wantData) {
			t.Errorf("%s: data %v, want %v", c.document, result.Data, c.wantData)
		}
		var messages []string
		var paths []list
		for _, err := range result.Errors {
			messages = append(messages, err.Message)
			paths = append(paths, err.Path)
			if len(err.Locations) != 1 {
				t.Errorf("%s: error %q at %v, want one location", c.document, err.Message, err.Locations)
			}
		}
		if !reflect.DeepEqual(messages, c.wantErrors) {
			t.Errorf("%s: errors %v, want %v", c.document, messages, c.wantErrors)
		}
		if !reflect.DeepEqual(paths, c.wantPaths) {
			t.Errorf("%s: errors at %v, want %v", c.document, paths, c.wantPaths)
		}
		if _, err := json.Marshal(result); err != nil {
			t.Errorf("%s: the result does not encode: %v", c.document, err)
		}
	}
}

// The functions in a value that the failure of another function replaced by
// null are not called.
func TestFunctionsInAValueAFunctionNulledAreNotCalled(t *testing.T) {
	var called []string
	schema := failingFunctionSchema(t, &called)
	cases := []struct {
		document   string
		wantCalled []string
	}{
		// At the same depth, after the one that fails.
		{`{ object { optional required } end }`, []string{"object optional", "object required"}},
		{`{ object { required optional lazy } end }`, []string{"object required"}},
		// Deeper, and those a deeper function would bring.
		{`{ object { self { optional lazySelf { optional } } required } }`, []string{"object required"}},
		// Outside the value, they are called.
		{`{ strictList { required optional } list { optional } }`,
			[]string{"strictList 0 required", "list 0 optional", "list 1 optional"}},
		{`mutation { object { required optional } list { optional } }`,
			[]string{"object required", "list 0 optional", "list 1 optional"}},
	}
	for _, c := range cases {
		called = nil
		graphql.Do(graphql.Params{Schema: schema, RequestString: c.document})
		if !reflect.DeepEqual(called, c.wantCalled) {
			t.Errorf("%s: called %v, want %v", c.document, called, c.wantCalled)
		}
	}
}

// Fields of a document built by hand may share an argument node and differ in
// the others.
func TestExecute_FieldsThatShareAnArgumentNode(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"l": {Type: graphql.NewList(graphql.Int)}, "x": {Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return fmt.Sprint(p.Args), nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := parser.Parse(parser.ParseParams{Source: `{ a: f(l: [1], x: 1) b: f(l: [1], x: 2) c: f(l: [1]) }`})
	if err != nil {
		t.Fatal(err)
	}
	fields := document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections
	shared := fields[0].(*ast.Field).Arguments[0]
	for _, field := range fields {
		field.(*ast.Field).Arguments[0] = shared
	}
	// The third field also shares the start of the first one's slice.
	fields[2].(*ast.Field).Arguments = fields[0].(*ast.Field).Arguments[:1]
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
	want := map[string]interface{}{"a": "map[l:[1] x:1]", "b": "map[l:[1] x:2]", "c": "map[l:[1]]"}
	if len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
		t.Errorf("got %v, %v; want %v", result.Data, result.Errors, want)
	}
}

// An argument node without a name, which only a document built by hand has, is
// ignored, and each request still coerces the list after it.
func TestExecutePlan_ArgumentNodeWithoutAName(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"l": {Type: graphql.NewList(graphql.Int)}, "x": {Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					received := fmt.Sprint(p.Args)
					p.Args["l"].([]interface{})[0] = 99
					return received, nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := parser.Parse(parser.ParseParams{Source: `{ f(x: 1, l: [1]) }`})
	if err != nil {
		t.Fatal(err)
	}
	field := document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	field.Arguments[0].Name = nil
	plan, err := graphql.PlanQuery(&schema, document, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"f": "map[l:[1]]"}
	for range 2 {
		result := graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema})
		if len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
			t.Errorf("got %v, %v; want %v", result.Data, result.Errors, want)
		}
	}
}

// A literal that gives no value when a request coerces it leaves its argument
// out, instead of the value that the plan kept.
func TestExecutePlan_LiteralWithoutAValueForTheRequest(t *testing.T) {
	valid := true
	bag := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Bag",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} {
			if !valid {
				return nil
			}
			return map[string]interface{}{"a": 1}
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"bag": {Type: bag}, "x": {Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return fmt.Sprint(p.Args), nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := parser.Parse(parser.ParseParams{Source: `{ f(bag: "b", x: 1) }`})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, document, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"map[bag:map[a:1] x:1]", "map[x:1]"} {
		result := graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema})
		if data, _ := result.Data.(map[string]interface{}); len(result.Errors) != 0 || data["f"] != want {
			t.Errorf("got %v, %v; want %s", result.Data, result.Errors, want)
		}
		valid = false
	}
}

// A plan keeps the value of a literal argument that shares no memory with its
// copies. Each request coerces any other for itself, since a resolver could
// change what the value refers to.
func TestExecutePlan_LiteralsWithoutReferencesAreShared(t *testing.T) {
	type point struct {
		X, Y int
		name string
		ID   [16]byte
	}
	type tagged struct {
		ID   int
		Tags []string
	}
	type hidden struct {
		ID   int
		next *int
	}
	type outer struct {
		Points [2]point
		Deep   struct{ In [1]hidden }
	}
	tests := []struct {
		name  string
		value func() interface{}
		// list writes the literal as a list of two values.
		list bool
		// parses is how many times a request that runs the plan again calls
		// ParseLiteral.
		parses int
	}{
		{name: "string", value: func() interface{} { return "a" }},
		{name: "byte array", value: func() interface{} { return [16]byte{1, 2} }},
		{name: "nested arrays", value: func() interface{} { return [2][2]string{{"a"}, {"b"}} }},
		{name: "struct of values", value: func() interface{} { return point{X: 1, name: "a"} }},
		{name: "empty struct", value: func() interface{} { return struct{}{} }},
		{name: "struct with a slice", value: func() interface{} { return tagged{Tags: []string{"a"}} }, parses: 1},
		{name: "struct with a nil slice", value: func() interface{} { return tagged{} }, parses: 1},
		{name: "struct with an unexported pointer", value: func() interface{} { return hidden{next: new(int)} }, parses: 1},
		{name: "reference below arrays and structs", value: func() interface{} { return outer{} }, parses: 1},
		{name: "array of pointers", value: func() interface{} { return [1]*int{new(int)} }, parses: 1},
		{name: "array of interfaces", value: func() interface{} { return [1]interface{}{1} }, parses: 1},
		{name: "struct with a function", value: func() interface{} { return struct{ F func() }{} }, parses: 1},
		{name: "struct with a channel", value: func() interface{} { return struct{ C chan int }{} }, parses: 1},
		{name: "time", value: func() interface{} { return time.Unix(0, 0).UTC() }, parses: 1},
		{name: "map", value: func() interface{} { return map[string]int{"a": 1} }, parses: 1},
		{name: "slice", value: func() interface{} { return []byte{1} }, parses: 1},
		{name: "pointer", value: func() interface{} { return new(int) }, parses: 1},
		{name: "list of byte arrays", value: func() interface{} { return [16]byte{1, 2} }, list: true, parses: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parses := 0
			scalar := graphql.NewScalar(graphql.ScalarConfig{
				Name:       "Custom",
				Serialize:  func(v interface{}) interface{} { return v },
				ParseValue: func(v interface{}) interface{} { return v },
				ParseLiteral: func(ast.Value) interface{} {
					parses++
					return tt.value()
				},
			})
			var typ graphql.Input = scalar
			query, want := `{ f(id: "x") }`, tt.value()
			if tt.list {
				typ = graphql.NewList(scalar)
				query, want = `{ f(id: ["x", "y"]) }`, []interface{}{tt.value(), tt.value()}
			}
			var got interface{}
			schema, err := graphql.NewSchema(graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"f": {
						Type: graphql.String,
						Args: graphql.FieldConfigArgument{"id": {Type: typ}},
						Resolve: func(p graphql.ResolveParams) (interface{}, error) {
							got = p.Args["id"]
							return "ok", nil
						},
					},
				}}),
			})
			if err != nil {
				t.Fatal(err)
			}
			cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
			for request := range 3 {
				parses, got = 0, nil
				result := graphql.Do(graphql.Params{Schema: schema, PlanCache: cache, RequestString: query})
				if len(result.Errors) != 0 {
					t.Fatal(result.Errors)
				}
				if request > 0 && parses != tt.parses {
					t.Errorf("request %d parsed the literal %d times, want %d", request+1, parses, tt.parses)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("request %d received %#v, want %#v", request+1, got, want)
				}
			}
		})
	}
}

// What a resolver changes behind a literal argument is not seen by the next
// request with the same plan, however deep the reference is.
func TestExecutePlan_ChangesBehindLiteralsStayInTheRequest(t *testing.T) {
	type counter struct{ n *int }
	custom := func(name string, value func() interface{}) *graphql.Scalar {
		return graphql.NewScalar(graphql.ScalarConfig{
			Name:         name,
			Serialize:    func(v interface{}) interface{} { return v },
			ParseValue:   func(v interface{}) interface{} { return v },
			ParseLiteral: func(ast.Value) interface{} { return value() },
		})
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {
				Type: graphql.Int,
				Args: graphql.FieldConfigArgument{
					"map":     {Type: custom("Map", func() interface{} { return map[string]int{} })},
					"slice":   {Type: custom("Slice", func() interface{} { return []int{0} })},
					"array":   {Type: custom("Array", func() interface{} { return [1]*int{new(int)} })},
					"counter": {Type: custom("Counter", func() interface{} { return counter{n: new(int)} })},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					switch {
					case p.Args["map"] != nil:
						m := p.Args["map"].(map[string]int)
						m["n"]++
						return m["n"], nil
					case p.Args["slice"] != nil:
						s := p.Args["slice"].([]int)
						s[0]++
						return s[0], nil
					case p.Args["array"] != nil:
						a := p.Args["array"].([1]*int)
						*a[0]++
						return *a[0], nil
					}
					c := p.Args["counter"].(counter)
					*c.n++
					return *c.n, nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	want := map[string]interface{}{"m": 1, "s": 1, "a": 1, "c": 1}
	for request := range 3 {
		result := graphql.Do(graphql.Params{Schema: schema, PlanCache: cache, RequestString: `{ m: f(map: 1) s: f(slice: 1) a: f(array: 1) c: f(counter: 1) }`})
		if len(result.Errors) != 0 || !reflect.DeepEqual(result.Data, want) {
			t.Errorf("request %d: got %v, %v; want %v", request+1, result.Data, result.Errors, want)
		}
	}
}

// The errors raised before the failure that makes data null are reported, in
// order, and the fields after the failing one add none: without concurrency
// their resolvers do not run.
func TestExecutePlan_ErrorsBeforeANullRoot(t *testing.T) {
	const nonNullFailed = "nonNull failed at [nonNull]"
	type resolver func(name string) graphql.FieldResolveFn
	fail := func(name string) error { return errors.New(name + " failed") }
	loader := graphql.NewLoader(func(_ context.Context, names []string) []graphql.LoaderResult[string] {
		results := make([]graphql.LoaderResult[string], len(names))
		for i, name := range names {
			results[i].Err = fail(name)
		}
		return results
	})
	resolvers := map[string]resolver{
		"values": func(name string) graphql.FieldResolveFn {
			return func(graphql.ResolveParams) (interface{}, error) { return nil, fail(name) }
		},
		"functions": func(name string) graphql.FieldResolveFn {
			return func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return nil, fail(name) }, nil
			}
		},
		"loader": func(name string) graphql.FieldResolveFn {
			return func(p graphql.ResolveParams) (interface{}, error) { return loader.Load(p, name) }
		},
	}
	for kind, resolve := range resolvers {
		for _, concurrent := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/concurrent=%t", kind, concurrent), func(t *testing.T) {
				var called atomic.Bool
				after := func(p graphql.ResolveParams) (interface{}, error) {
					called.Store(true)
					return resolve("after")(p)
				}
				item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
					"a":       {Type: graphql.String, Resolve: resolve("a")},
					"nonNull": {Type: graphql.NewNonNull(graphql.String), Resolve: resolve("nonNull")},
					"after":   {Type: graphql.String, Resolve: after},
				}})
				one := func(graphql.ResolveParams) (interface{}, error) { return map[string]interface{}{}, nil }
				fields := graphql.Fields{
					"a":        {Type: graphql.String, Resolve: resolve("a")},
					"nonNull":  {Type: graphql.NewNonNull(graphql.String), Resolve: resolve("nonNull")},
					"after":    {Type: graphql.String, Resolve: after},
					"item":     {Type: item, Resolve: one},
					"required": {Type: graphql.NewNonNull(item), Resolve: one},
				}
				schema, err := graphql.NewSchema(graphql.SchemaConfig{
					Query:       graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
					Mutation:    graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
					Concurrency: graphql.ConcurrencyConfig{Resolvers: concurrent},
				})
				if err != nil {
					t.Fatal(err)
				}
				for _, tc := range []struct {
					request string
					data    interface{}
					want    []string
				}{
					{`{ a nonNull after }`, nil, []string{"a failed at [a]", nonNullFailed}},
					{`mutation { a nonNull after }`, nil, []string{"a failed at [a]", nonNullFailed}},
					{`{ nonNull after }`, nil, []string{nonNullFailed}},
					{`{ required { a nonNull after } }`, nil, []string{"a failed at [required a]", "nonNull failed at [required nonNull]"}},
					{`{ item { a nonNull after } }`, map[string]interface{}{"item": nil}, []string{"a failed at [item a]", "nonNull failed at [item nonNull]"}},
				} {
					called.Store(false)
					result := graphql.Do(graphql.Params{Schema: schema, RequestString: tc.request})
					var got []string
					for _, err := range result.Errors {
						got = append(got, fmt.Sprintf("%s at %v", err.Message, err.Path))
					}
					if !reflect.DeepEqual(got, tc.want) || !reflect.DeepEqual(result.Data, tc.data) {
						t.Errorf("%s: data %v, errors %q; want %v, %q", tc.request, result.Data, got, tc.data, tc.want)
					}
					if called.Load() && kind == "values" && !concurrent {
						t.Errorf("%s: the field after the failing one was resolved", tc.request)
					}
				}
			})
		}
	}
}

// A resolver that ends its goroutine makes data null too, and the errors
// raised before it are kept.
func TestExecutePlan_ErrorsBeforeAResolverExits(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errors.New("a failed") }},
			"exit": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				runtime.Goexit()
				return nil, nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	// A context that can end makes the request run in a goroutine of its own.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a exit }`, Context: ctx})
	if result.Data != nil || len(result.Errors) != 2 || result.Errors[0].Message != "a failed" {
		t.Errorf("data %v, errors %v; want the error of a and that of the exit", result.Data, result.Errors)
	}
}

// lateDoneContext is a context that has ended while its Done channel is not
// ready, so that the result of an execution always arrives first.
type lateDoneContext struct {
	context.Context
	done  chan struct{}
	ended atomic.Bool
}

func (c *lateDoneContext) Done() <-chan struct{} { return c.done }

func (c *lateDoneContext) Err() error {
	if c.ended.Load() {
		return context.Canceled
	}
	return nil
}

// The result of an execution during which the context ended is the error of
// the context, also when the result arrives first.
func TestExecutePlan_ContextEndsBeforeTheResultArrives(t *testing.T) {
	for _, end := range []bool{true, false} {
		for _, concurrency := range []graphql.FieldConcurrency{graphql.FieldConcurrencyOff, graphql.FieldConcurrencyOn} {
			t.Run(fmt.Sprintf("ends=%v/concurrency=%v", end, concurrency), func(t *testing.T) {
				ctx := &lateDoneContext{Context: context.Background(), done: make(chan struct{})}
				schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
					Name: "Query",
					Fields: graphql.Fields{"a": &graphql.Field{
						Type:        graphql.String,
						Concurrency: concurrency,
						Resolve: func(graphql.ResolveParams) (interface{}, error) {
							ctx.ended.Store(end)
							return "a", nil
						},
					}},
				})})
				if err != nil {
					t.Fatal(err)
				}
				result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ a }", Context: ctx})
				if !end {
					if want := map[string]interface{}{"a": "a"}; !reflect.DeepEqual(result.Data, want) || result.HasErrors() {
						t.Errorf("result = %v, %v; want %v", result.Data, result.Errors, want)
					}
					return
				}
				if result.Data != nil || len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() || len(result.Errors[0].Path) != 0 {
					t.Errorf("result = %v, %v; want only the error of the context", result.Data, result.Errors)
				}
			})
		}
	}
}

// sharedPlanSchema has a type that reaches itself, through an object field and
// through one of an interface type. calls counts the resolvers that ran.
func sharedPlanSchema(t *testing.T, calls *int) graphql.Schema {
	t.Helper()
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}})
	next := func(graphql.ResolveParams) (interface{}, error) {
		*calls++
		return 1, nil
	}
	var book *graphql.Object
	book = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Interfaces: []*graphql.Interface{node},
		IsTypeOf:   func(graphql.IsTypeOfParams) bool { return true },
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id":    &graphql.Field{Type: graphql.ID, Resolve: next},
				"title": &graphql.Field{Type: graphql.String, Resolve: next},
				"next":  &graphql.Field{Type: book, Resolve: next},
				"node":  &graphql.Field{Type: node, Resolve: next},
				"nodes": &graphql.Field{Type: graphql.NewList(node), Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]int, 20), nil }},
				"none":  &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, nil }},
			}
		}),
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"book": &graphql.Field{Type: book, Resolve: next}}}),
		Types: []graphql.Type{book},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func executeText(t *testing.T, schema graphql.Schema, query string, variables map[string]interface{}) *graphql.Result {
	t.Helper()
	document, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	return graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: variables})
}

// Selections that are planned once give what they give when each spread has
// its own copy of the fragment.
func TestPlanSharesRepeatedFragments(t *testing.T) {
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	random := rand.New(rand.NewSource(1))
	for round := range 200 {
		const levels = 5
		// bodies[i] spreads only fragments after i.
		var bodies [levels][]string
		for i := range bodies {
			for n := 1 + random.Intn(4); n > 0; n-- {
				inner := "id"
				if i+1 < levels {
					inner = fmt.Sprintf("...F%d", i+1+random.Intn(levels-i-1))
					if random.Intn(3) == 0 {
						inner += fmt.Sprintf(" title ...F%d", i+1+random.Intn(levels-i-1))
					}
				}
				alias := string("abc"[random.Intn(3)])
				directive := []string{"", "", " @include(if: $x)", " @skip(if: $x)"}[random.Intn(4)]
				bodies[i] = append(bodies[i], []string{
					alias + ": next" + directive + " { " + inner + " }",
					"n" + alias + ": node" + directive + " { ... on Book { " + inner + " } }",
					"next { " + alias + ": next { " + inner + " } }",
					inner + directive,
					"... on Book" + directive + " { " + inner + " }",
				}[random.Intn(5)])
			}
		}
		expand := func(text string) string {
			for i := range bodies {
				text = strings.ReplaceAll(text, fmt.Sprintf("...F%d @", i), fmt.Sprintf("... on Book @F%d@", i))
				text = strings.ReplaceAll(text, fmt.Sprintf("...F%d", i), "... on Book { "+strings.Join(bodies[i], " ")+" }")
				if marker := fmt.Sprintf("@F%d@", i); strings.Contains(text, marker) {
					parts := strings.Split(text, marker)
					for k := 1; k < len(parts); k++ {
						end := strings.Index(parts[k], ")") + 1
						parts[k] = "@" + parts[k][:end] + " { " + strings.Join(bodies[i], " ") + " }" + parts[k][end:]
					}
					text = strings.Join(parts, "")
				}
			}
			return text
		}
		operation := "query Q($x: Boolean!) { book { x: next { ...F0 } y: next { ...F0 } z: node { ... on Book { ...F0 } } } }"
		query := operation
		for i, body := range bodies {
			query += fmt.Sprintf(" fragment F%d on Book { %s }", i, strings.Join(body, " "))
		}
		for _, x := range []bool{true, false} {
			variables := map[string]interface{}{"x": x}
			got := executeText(t, schema, query, variables)
			want := executeText(t, schema, expand(operation), variables)
			if len(got.Errors) > 0 || len(want.Errors) > 0 || !reflect.DeepEqual(got.Data, want.Data) {
				t.Fatalf("round %d, x = %v\n%s\ngot  %v %v\nwant %v %v", round, x, query, got.Data, got.Errors, want.Data, want.Errors)
			}
		}
	}
}

// A plan made near the root is not used where its selections would go past
// the depth limit, below object fields and below fields of an interface.
func TestPlanSharedSelectionsKeepTheDepthLimit(t *testing.T) {
	chain := func(prefix, field string, from, to int, last string) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			inner := fmt.Sprintf("...%s%d", prefix, i+1)
			if i+1 == to {
				inner = last
			}
			fmt.Fprintf(&b, " fragment %s%d on Book { %s { ... on Book { %s } } }", prefix, i, field, inner)
		}
		return b.String()
	}
	for _, field := range []string{"next", "node"} {
		for _, c := range []struct {
			levels int
			errors int
		}{{1200, 1}, {300, 0}} {
			calls := 0
			schema := sharedPlanSchema(t, &calls)
			// Shared is planned at the root, twice, then at the end of Long.
			query := "{ book { a: next { ...Shared } b: next { ...Shared } c: next { ...Long0 } } } fragment Shared on Book { next { ...Shared0 } }" +
				chain("Shared", field, 0, c.levels/2, "id") + chain("Long", "next", 0, c.levels/2, "...Shared")
			r := executeText(t, schema, query, nil)
			if len(r.Errors) != c.errors {
				t.Fatalf("%s, %d levels: %d errors, want %d: %.300v", field, c.levels, len(r.Errors), c.errors, r.Errors)
			}
			if c.errors > 0 && !strings.HasPrefix(r.Errors[0].Message, "Operation is nested deeper than 1000 levels") {
				t.Errorf("%s: got %v", field, r.Errors)
			}
			if c.errors > 0 && field == "next" && (calls > 0 || r.Data != nil) {
				t.Errorf("%s: %d resolvers ran", field, calls)
			}
		}
	}
}

// manySelections has 2^k sets of fragments to merge, one for each path of k
// aliases, so that no two paths select the same.
func manySelections(k int, field string) string {
	var b strings.Builder
	link := func(alias, inner string) string { return alias + ": " + field + " { ... on Book { " + inner + " } } " }
	for i := range k {
		set := fmt.Sprintf("...S%d", i+1)
		fmt.Fprintf(&b, " fragment S%d on Book { %s%s}", i, link("a", set+fmt.Sprintf(" ...Q%dx0", i+1)), link("b", set))
		for j := range i {
			q := fmt.Sprintf("...Q%dx%d", i+1, j+1)
			fmt.Fprintf(&b, " fragment Q%dx%d on Book { %s%s}", i, j, link("a", q), link("b", q))
		}
	}
	fmt.Fprintf(&b, " fragment S%d on Book { id }", k)
	for j := range k {
		fmt.Fprintf(&b, " fragment Q%dx%d on Book { id }", k, j)
	}
	return b.String()
}

func TestPlanLimitsTheSelectionsOfRepeatedFragments(t *testing.T) {
	const message = "Repeated fragments add more than 100000 fields and fragments to the operation; it is too costly to plan."
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	r := executeText(t, schema, "{ book { ...S0 } }"+manySelections(14, "next"), nil)
	if len(r.Errors) != 1 || r.Errors[0].Message != message || len(r.Errors[0].Locations) != 1 || r.Data != nil || calls != 0 {
		t.Errorf("%d resolvers ran, got %.300v", calls, r.Errors)
	}
	// What is planned before and during execution counts together.
	concrete := strings.NewReplacer("...S", "...TS", "...Q", "...TQ", "fragment S", "fragment TS", "fragment Q", "fragment TQ").Replace(manySelections(11, "none"))
	for query, limited := range map[string]bool{
		"{ book { none { ...TS0 } } }" + concrete:                                                             false,
		"{ book { node { ... on Book { ...S0 } } } }" + manySelections(11, "none"):                            false,
		"{ book { none { ...TS0 } node { ... on Book { ...S0 } } } }" + concrete + manySelections(11, "none"): true,
	} {
		if r := executeText(t, schema, query, nil); (len(r.Errors) > 0) != limited {
			t.Errorf("%.60s: %d errors, limited %v", query, len(r.Errors), limited)
		}
	}
	calls = 0
	// Below a field of an interface type, it is an error of that field.
	r = executeText(t, schema, "{ book { node { ... on Book { ...S0 } } } }"+manySelections(14, "next"), nil)
	if len(r.Errors) != 1 || r.Errors[0].Message != message || !reflect.DeepEqual(r.Errors[0].Path, []interface{}{"book", "node"}) {
		t.Errorf("below an interface: got %.300v", r.Errors)
	}
	if r = executeText(t, schema, "{ book { ...S0 } }"+manySelections(6, "next"), nil); len(r.Errors) != 0 {
		t.Errorf("below the limit: %.300v", r.Errors)
	}
	// A document that repeats no fragment is not limited.
	document, err := parser.Parse(parser.ParseParams{Source: "{ book { " + strings.Repeat("id title ", 60000) + "} }"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphql.PlanQuery(&schema, document, ""); err != nil {
		t.Errorf("without repeated fragments: %v", err)
	}
}

// Planning below fields of an interface type, during execution, is limited for
// the whole request: over several fields, over the values of a list, and the
// same when an earlier request made the plans.
func TestPlanLimitsAbstractFieldsByRequest(t *testing.T) {
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	// Each family has tens of thousands of selections, which no other shares.
	query := func(families int) string {
		operation, fragments := "", ""
		for i := range families {
			name := fmt.Sprintf("P%d", i)
			operation += " " + name + ": node { ...N" + name + " }"
			fragments += " fragment N" + name + " on Book { none { ..." + name + "S0 } }" + strings.NewReplacer(
				"...S", "..."+name+"S", "...Q", "..."+name+"Q", "fragment S", "fragment "+name+"S", "fragment Q", "fragment "+name+"Q",
			).Replace(manySelections(10, "none"))
		}
		return "{ book {" + operation + " } }" + fragments
	}
	for families, limited := range map[int]bool{1: false, 2: false, 8: true} {
		document, err := parser.Parse(parser.ParseParams{Source: query(families)})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := graphql.PlanQuery(&schema, document, "")
		if err != nil {
			t.Fatal(err)
		}
		first := 0
		for run := 1; run <= 3; run++ {
			r := graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema})
			if run == 1 {
				first = len(r.Errors)
			}
			if len(r.Errors) != first || (first > 0) != limited || first == families {
				t.Errorf("%d families, run %d: %d errors, and %d in the first run", families, run, len(r.Errors), first)
			}
		}
	}
	allocated := func(field, selections string) uint64 {
		document, err := parser.Parse(parser.ParseParams{Source: "{ book { " + field + " { ... on Book {" + selections})
		if err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		r := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
		runtime.ReadMemStats(&after)
		if len(r.Errors) == 0 {
			t.Errorf("%s: no errors", field)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	// The first value goes past a limit, and the others do not plan again.
	tooDeep := strings.Repeat(" id title", 3000) + " none { ...D0 } } } } }"
	for i := range 1100 {
		tooDeep += fmt.Sprintf(" fragment D%d on Book { none { ...D%d } }", i, i+1)
	}
	for name, selections := range map[string]string{
		"too many selections": " none { ...S0 } } } } }" + manySelections(14, "none"),
		"too deep":            tooDeep + " fragment D1100 on Book { id }",
	} {
		if one, many := allocated("node", selections), allocated("nodes", selections); many > 2*one {
			t.Errorf("%s: %d bytes for one value, %d for a list of 20", name, one, many)
		}
	}
}

// The names that planning looks up each time count by their length, once a
// fragment is repeated, and none does before.
func TestPlanCountsLongNames(t *testing.T) {
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	long := strings.Repeat("a", 40000)
	repeated := manySelections(9, "none")
	last := " fragment S9 on Book { id }"
	if !strings.Contains(repeated, last) {
		t.Fatal("the last fragment is not as expected")
	}
	for name, fragment := range map[string]string{
		"alias":              " fragment S9 on Book { " + long + ": id }",
		"field":              " fragment S9 on Book { x: " + long + " }",
		"inline fragment":    " fragment S9 on Book { ... on " + long + " { id } }",
		"fragment":           " fragment S9 on " + long + " { id }",
		"only fragment":      " fragment S9 on Book { none { ..." + long + " } } fragment " + long + " on Book { id }",
		"directive argument": " fragment S9 on Book { id @skip(if: false, " + long + ": 1) }",
		"directive variable": " fragment S9 on Book { id @skip(if: $" + long + ") }",
	} {
		r := executeText(t, schema, "{ book { ...S0 } }"+strings.Replace(repeated, last, fragment, 1), nil)
		if len(r.Errors) != 1 || !strings.HasPrefix(r.Errors[0].Message, "Repeated fragments add more than 100000") {
			t.Errorf("%s: got %.200v", name, r.Errors)
		}
	}
	// The type of a fragment is looked up where it does not apply too.
	places := ""
	for i := range 300 {
		places += fmt.Sprintf(" n%d: none { i%d: id ...F }", i, i)
	}
	if r := executeText(t, schema, "{ book {"+places+" } } fragment F on "+long+" { id }", nil); len(r.Errors) != 1 {
		t.Errorf("a fragment on another type: got %.200v", r.Errors)
	}
	// What a fragment that does not apply selects is not planned, or counted.
	other := " fragment S9 on Query { id }"
	r := executeText(t, schema, "{ book { ...S0 } }"+strings.Replace(repeated, last, strings.Replace(other, "id", long+": id", 1), 1), nil)
	if len(r.Errors) > 0 {
		t.Errorf("a fragment that does not apply: got %.200v", r.Errors)
	}
	// Without repeated fragments, also below a field of an interface type.
	object := strings.Repeat("A", 250)
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}})
	item := graphql.NewObject(graphql.ObjectConfig{
		Name: object, Interfaces: []*graphql.Interface{node}, Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		IsTypeOf: func(graphql.IsTypeOfParams) bool { return true },
	})
	named, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"node": &graphql.Field{Type: node, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return map[string]interface{}{"id": "1"}, nil
		}}}}),
		Types: []graphql.Type{item},
	})
	if err != nil {
		t.Fatal(err)
	}
	r = graphql.Do(graphql.Params{Schema: named, RequestString: "{ node { ...F ... on " + object + " { " + strings.ToLower(object) + ": id } } } fragment F on " + object + " { id }"})
	if len(r.Errors) > 0 {
		t.Errorf("without repeated fragments: %.200v", r.Errors)
	}
}

// Arguments with a long name, or the long name of a variable, are coerced once
// for a field that is planned in many places.
func TestPlanCoercesArgumentsWithLongNamesOnce(t *testing.T) {
	long := strings.Repeat("a", 100)
	parsed := 0
	number := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Number",
		Serialize:  func(value interface{}) interface{} { return value },
		ParseValue: func(value interface{}) interface{} { return value },
		ParseLiteral: func(value ast.Value) interface{} {
			parsed++
			return 1
		},
	})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"price": &graphql.Field{Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }, Args: graphql.FieldConfigArgument{long: &graphql.ArgumentConfig{Type: number}, "a": &graphql.ArgumentConfig{Type: number}, "b": &graphql.ArgumentConfig{Type: number}}},
	}})
	book.AddFieldConfig("next", &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: book})
	if err != nil {
		t.Fatal(err)
	}
	for operation, arguments := range map[string]string{
		"":                               long + ": 1",
		"query ($" + long + ": Number) ": "a: 1, b: $" + long,
	} {
		parsed = 0
		r := executeText(t, schema, operation+"{ a: next { x: __typename ...F } b: next { y: __typename ...F } c: next { z: __typename ...F } } fragment F on Book { price("+arguments+") }", map[string]interface{}{long: 1})
		if len(r.Errors) > 0 || parsed != 1 {
			t.Errorf("%.20s: parsed the literal %d times, want once: %v", arguments, parsed, r.Errors)
		}
	}
}
