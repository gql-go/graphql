package graphql_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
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
// — even though a single request only ever resolves one concrete type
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
	// next resolves to nil (no resolver returns a child) → null.
	if v, ok := start["next"]; ok && v != nil {
		t.Fatalf("expected start.next=nil, got %#v", v)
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
