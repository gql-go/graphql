package graphql_test

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
)

const operationTooDeep = "Operation is nested deeper than 1000 levels, counting fragment spreads."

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

// fieldChain nests n levels of fields through a chain of fragments, one
// field per fragment, so that no part of the text nests deeply.
func fieldChain(n int) string {
	var b strings.Builder
	b.WriteString("{ a { ...F1 } }\n")
	for i := 1; i < n-1; i++ {
		fmt.Fprintf(&b, "fragment F%d on A { a { ...F%d } }\n", i, i+1)
	}
	fmt.Fprintf(&b, "fragment F%d on A { n }\n", n-1)
	return b.String()
}

// spreadChain spreads n fragments one inside the other at the root of
// rootType, each wrapped as wrap says, ending with a field.
func spreadChain(rootType, wrap string, n int) string {
	var b strings.Builder
	op := "query"
	if rootType == "Subscription" {
		op = "subscription"
	}
	fmt.Fprintf(&b, "%s { ...F1 }\n", op)
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "fragment F%d on %s { "+wrap+" }\n", i, rootType, fmt.Sprintf("...F%d", i+1))
	}
	fmt.Fprintf(&b, "fragment F%d on %s { a { n } }\n", n, rootType)
	return b.String()
}

func expectOperationTooDeep(t *testing.T, errs []gqlerrors.FormattedError, line, column int) {
	t.Helper()
	if len(errs) != 1 {
		t.Fatalf("expected one error, got %v", errs)
	}
	if errs[0].Message != operationTooDeep {
		t.Errorf("message = %q, want %q", errs[0].Message, operationTooDeep)
	}
	want := location.SourceLocation{Line: line, Column: column}
	if len(errs[0].Locations) != 1 || errs[0].Locations[0] != want {
		t.Errorf("locations = %v, want %v", errs[0].Locations, want)
	}
}

func TestOperationDepthThroughFragments(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	ok := graphql.Do(graphql.Params{Schema: schema, RequestString: fieldChain(999)})
	if len(ok.Errors) != 0 || ok.Data == nil {
		t.Fatalf("within the limit: %v", ok.Errors)
	}
	resolved = 0
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: fieldChain(1000)})
	// The spread of the fragment that would go past the limit.
	expectOperationTooDeep(t, r.Errors, 999, 26)
	if r.Data != nil || resolved != 0 {
		t.Errorf("data = %v and %d resolvers ran, want no execution", r.Data, resolved)
	}
}

func TestOperationDepthThroughSpreadsOnly(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	query := spreadChain("Query", "%s", 2000)
	// Validation compares the fragments and stops at the limit, reporting
	// the fragment where it stopped.
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	expectOperationTooDeep(t, r.Errors, 1002, 1)
	// Without validation, planning stops at the spread past the limit.
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	r = graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	expectOperationTooDeep(t, r.Errors, 1000, 26)
}

func TestOperationDepthCountsInlineFragments(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	// Each fragment wraps the next spread in an inline fragment, so 600
	// fragments nest 1200 levels without nesting the text.
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: spreadChain("Query", "... on Query { %s }", 600)})
	if len(r.Errors) != 1 || r.Errors[0].Message != operationTooDeep || r.Data != nil {
		t.Errorf("expected the depth error, got %+v", r)
	}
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

func TestOperationDepthFragmentSpreadDeepInText(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	// F1 nests 199 levels; spread under 900 levels of text, it goes past
	// the limit.
	deep := "{ a { ...F1 } b: " + strings.Repeat("a { ", 900) + "...F1" + strings.Repeat(" }", 900) + " }"
	query := strings.Replace(fieldChain(201), "{ a { ...F1 } }", deep, 1)
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	if len(r.Errors) != 1 || r.Errors[0].Message != operationTooDeep || r.Data != nil || resolved != 0 {
		t.Errorf("expected the depth error before execution, got %+v after %d resolvers", r, resolved)
	}
}

func TestOperationDepthWithoutValidation(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	for _, test := range []struct {
		name, query string
		tooDeep     bool
	}{
		{"too deep", fieldChain(1000), true},
		{"fragment within its own field", "{ a { ...F } } fragment F on A { a { ...F } }", true},
		{"through another fragment", "{ a { ...A } } fragment A on A { ...B a { ...B } } fragment B on A { ...A }", true},
		{"cycle of spreads alone", "{ a { ...F } } fragment F on A { n ...G } fragment G on A { ...F }", false},
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: test.query})
		if err != nil {
			t.Fatal(err)
		}
		r := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
		tooDeep := len(r.Errors) == 1 && r.Errors[0].Message == operationTooDeep && r.Data == nil
		if tooDeep != test.tooDeep || (!test.tooDeep && (len(r.Errors) != 0 || r.Data == nil)) {
			t.Errorf("%s: %+v", test.name, r)
		}
	}
}

func TestOperationDepthWithIncludeVariables(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	// @include with a variable plans each combination of variables on
	// first use, when the request runs.
	query := strings.Replace(fieldChain(1000), "{ a { ...F1 } }", "query ($x: Boolean!) { a @include(if: $x) { ...F1 } }", 1)
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: query, VariableValues: map[string]interface{}{"x": true}})
	expectOperationTooDeep(t, r.Errors, 999, 26)
	if r.Data != nil || resolved != 0 {
		t.Errorf("data = %v and %d resolvers ran, want no execution", r.Data, resolved)
	}
	r = graphql.Do(graphql.Params{Schema: schema, RequestString: query, VariableValues: map[string]interface{}{"x": false}})
	if len(r.Errors) != 0 {
		t.Errorf("not included: %v", r.Errors)
	}
}

func TestOperationDepthThroughAbstractTypes(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	// Selections on an interface are planned for each type found while the
	// request runs, so the depth error is a field error at that point.
	var b strings.Builder
	b.WriteString("{ a { ...F1 } }\n")
	for i := 1; i < 1200; i++ {
		fmt.Fprintf(&b, "fragment F%d on A { node { ... on A { ...F%d } } }\n", i, i+1)
	}
	b.WriteString("fragment F1200 on A { n }\n")
	r := graphql.Do(graphql.Params{Schema: schema, RequestString: b.String()})
	if len(r.Errors) != 1 || r.Errors[0].Message != operationTooDeep || len(r.Errors[0].Path) == 0 {
		t.Fatalf("expected one field error for the depth, got %v", r.Errors)
	}
}

func TestOperationDepthInSubscriptions(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	for name, query := range map[string]string{
		"fields":              strings.Replace(fieldChain(1000), "{ a { ...F1 } }", "subscription { a { ...F1 } }", 1),
		"spreads at the root": spreadChain("Subscription", "%s", 2000),
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		results := 0
		for r := range graphql.ExecuteSubscription(graphql.ExecuteParams{Schema: schema, AST: doc}) {
			results++
			if len(r.Errors) != 1 || r.Errors[0].Message != operationTooDeep || r.Data != nil {
				t.Errorf("%s: %+v", name, r)
			}
		}
		if results != 1 {
			t.Errorf("%s: got %d results, want 1", name, results)
		}
	}
}

func TestOperationDepthUnknownFragments(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	doc, err := parser.Parse(parser.ParseParams{Source: "{ a { n ...Missing } }"})
	if err != nil {
		t.Fatal(err)
	}
	// A spread without a name, as a hand-built document may have.
	field := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	field.SelectionSet.Selections = append(field.SelectionSet.Selections, ast.NewFragmentSpread(&ast.FragmentSpread{}))
	r := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	if len(r.Errors) != 0 || r.Data == nil {
		t.Errorf("unknown fragments are left to validation: %+v", r)
	}
}

// TestValidationOfLongFragmentChains validates fragment chains far longer
// than the depth limit with a small stack, in a process of its own, since
// exhausting the stack ends the process: validation must not recurse once per
// fragment.
func TestValidationOfLongFragmentChains(t *testing.T) {
	if os.Getenv("GQL_LONG_FRAGMENT_CHAINS") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestValidationOfLongFragmentChains$")
		cmd.Env = append(os.Environ(), "GQL_LONG_FRAGMENT_CHAINS=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%.2000s", err, out)
		}
		return
	}
	debug.SetMaxStack(8 << 20)
	resolved := 0
	schema := depthSchema(t, &resolved)
	const n = 60000
	// A chain of spreads alone, and a chain whose links are also spread
	// next to each other, which the overlapping fields rule compares.
	var pairs strings.Builder
	pairs.WriteString("{ a { ...F1 ...F2 } }\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&pairs, "fragment F%d on A { a { ...F%d } }\n", i, i+1)
	}
	fmt.Fprintf(&pairs, "fragment F%d on A { n }\n", n)
	// Two chains of spreads alone, side by side, which the rule compares
	// fragment against fragment.
	for _, query := range []string{spreadChain("Query", "%s", n), pairs.String(), twoChains(n, "...%s")} {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.ValidateDocument(&schema, doc, nil)
		if result.IsValid || len(result.Errors) != 1 || result.Errors[0].Message != operationTooDeep {
			t.Errorf("expected the depth error, got %v", result.Errors)
		}
		// A normalizing cache fingerprints the document before validating it.
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true, MaxQueryBytes: 64 << 20})
		if pr := cache.Get(&schema, query, ""); len(pr.Errors) != 1 || pr.Errors[0].Message != operationTooDeep {
			t.Errorf("PlanCache: expected the depth error, got %v", pr.Errors)
		}
	}
}

// twoChains spreads two chains of n fragments side by side, each link
// written by link with the next fragment's name, ending with a field.
func twoChains(n int, link string) string {
	var b strings.Builder
	b.WriteString("{ a { ...F1 ...G1 } }\n")
	for _, prefix := range []string{"F", "G"} {
		for i := 1; i < n; i++ {
			fmt.Fprintf(&b, "fragment %s%d on A { "+link+" }\n", prefix, i, fmt.Sprintf("%s%d", prefix, i+1))
		}
		fmt.Fprintf(&b, "fragment %s%d on A { n }\n", prefix, n)
	}
	return b.String()
}

func TestValidationStopsComparingDeepFragments(t *testing.T) {
	resolved := 0
	schema := depthSchema(t, &resolved)
	// The overlapping fields rule compares the two chains link by link and
	// stops at the limit; where it stopped tells which comparison reached it
	// first: a fragment against the fields of its parent selection, or the
	// selections of a field selected on both sides, when the comparison
	// starts from such a pair.
	for name, test := range map[string]struct {
		root, link   string
		line, column int
	}{
		"fragments":              {"{ a { ...F1 ...G1 } }", "...%s", 1002, 1},
		"selections":             {"{ a { ...F1 ...G1 } }", "a { ...%s }", 1602, 1},
		"selections from fields": {"{ a { x: a { ...F1 } x: a { ...G1 } } }", "a { ...%s }", 1601, 24},
	} {
		query := strings.Replace(twoChains(1100, test.link), "{ a { ...F1 ...G1 } }", test.root, 1)
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		result := graphql.ValidateDocument(&schema, doc, nil)
		want := location.SourceLocation{Line: test.line, Column: test.column}
		if len(result.Errors) != 1 || result.Errors[0].Message != operationTooDeep ||
			len(result.Errors[0].Locations) != 1 || result.Errors[0].Locations[0] != want {
			t.Errorf("%s: expected the depth error at %v, got %v", name, want, result.Errors)
		}
		// Only a guard against a hang: where the comparison stopped is checked
		// above.
		if elapsed := time.Since(start); elapsed > 2*time.Minute {
			t.Errorf("%s: validation took %v", name, elapsed)
		}
	}
}
