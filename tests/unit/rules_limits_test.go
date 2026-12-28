package unit_test

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

func TestMaxDepthRule_Passes(t *testing.T) {
	for _, query := range []string{
		`{ human { name } }`,
		`{ human { relatives { name } } }`,
		// Fragments and inline fragments add no level of their own.
		`{ human { ...F } } fragment F on Human { relatives { name } }`,
		`{ human { ... on Human { relatives { name } } } }`,
		`query A { human { relatives { name } } } query B { dog { name } }`,
		// An unknown fragment is left to KnownFragmentNamesRule.
		`{ human { ...Missing } }`,
	} {
		testutil.ExpectPassesRule(t, graphql.MaxDepthRule(3), query)
	}
}

func TestMaxDepthRule_Fails(t *testing.T) {
	message := "Operation is nested more than 2 levels deep."
	for _, test := range []struct {
		query        string
		line, column int
	}{
		// The first field past the limit.
		{`{ human { relatives { name } } }`, 1, 23},
		// Inside an inline fragment, the field itself.
		{`{ human { ... on Human { relatives { name } } } }`, 1, 38},
		// Inside a fragment, the spread that leads to it.
		{`{ human { ...F } } fragment F on Human { relatives { name } }`, 1, 11},
		// The deepest of the selections, after one within the limit.
		{`{ dog { name } human { relatives { name } } }`, 1, 36},
	} {
		testutil.ExpectFailsRule(t, graphql.MaxDepthRule(2), test.query, []gqlerrors.FormattedError{
			testutil.RuleError(message, test.line, test.column),
		})
	}
}

func TestMaxDepthRule_EachOperation(t *testing.T) {
	testutil.ExpectFailsRule(t, graphql.MaxDepthRule(2),
		`query A { human { relatives { name } } } query B { dog { name } } query C { human { relatives { pets { name } } } }`,
		[]gqlerrors.FormattedError{
			testutil.RuleError("Operation is nested more than 2 levels deep.", 1, 31),
			testutil.RuleError("Operation is nested more than 2 levels deep.", 1, 97),
		})
}

func TestMaxAliasesRule(t *testing.T) {
	testutil.ExpectPassesRule(t, graphql.MaxAliasesRule(2), `{ a: human { b: name } dog { name } }`)
	testutil.ExpectFailsRule(t, graphql.MaxAliasesRule(1), `{ a: human { b: name } }`, []gqlerrors.FormattedError{
		testutil.RuleError("Operation has more than 1 aliases.", 1, 1),
	})
	// A fragment counts its aliases each time it is spread: 2 + 2 * 2.
	query := `{ x: human { ...F } y: human { ...F } } fragment F on Human { a: name b: name }`
	testutil.ExpectPassesRule(t, graphql.MaxAliasesRule(6), query)
	testutil.ExpectFailsRule(t, graphql.MaxAliasesRule(5), query, []gqlerrors.FormattedError{
		testutil.RuleError("Operation has more than 5 aliases.", 1, 1),
	})
}

func TestMaxAliasesRule_CountsEachOperation(t *testing.T) {
	testutil.ExpectFailsRule(t, graphql.MaxAliasesRule(1),
		`query A { a: dog { name } } query B { b: dog { c: name } }`,
		[]gqlerrors.FormattedError{
			testutil.RuleError("Operation has more than 1 aliases.", 1, 29),
		})
}

func TestNoSchemaIntrospectionRule(t *testing.T) {
	testutil.ExpectPassesRule(t, graphql.NoSchemaIntrospectionRule,
		`{ __typename human { __typename name pets { ... on Cat { furColor } } } }`)
	message := func(field string) string {
		return fmt.Sprintf(`GraphQL introspection has been disabled, but the requested query contained the field "%s".`, field)
	}
	// Every field of an introspection type is reported, as in graphql-js.
	testutil.ExpectFailsRule(t, graphql.NoSchemaIntrospectionRule, `{ __schema { queryType { name } } }`, []gqlerrors.FormattedError{
		testutil.RuleError(message("__schema"), 1, 3),
		testutil.RuleError(message("queryType"), 1, 14),
	})
	// An aliased field is reported by its name, and an introspection enum too.
	testutil.ExpectFailsRule(t, graphql.NoSchemaIntrospectionRule, `{ t: __type(name: "Human") { name kind } }`, []gqlerrors.FormattedError{
		testutil.RuleError(message("__type"), 1, 3),
		testutil.RuleError(message("kind"), 1, 35),
	})
}

// Fragments that each spread the next one twice expand to 2^40 selections;
// measuring each fragment once keeps the rules linear in the document.
func TestLimitRulesMeasureEachFragmentOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString("{ human { ...F1 } }\n")
	for i := 1; i < 40; i++ {
		fmt.Fprintf(&b, "fragment F%d on Human { a%d: name ...F%d relatives { ...F%d } }\n", i, i, i+1, i+1)
	}
	b.WriteString("fragment F40 on Human { name }\n")
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		rule    graphql.ValidationRuleFn
		message string
	}{
		"depth":   {graphql.MaxDepthRule(10), "Operation is nested more than 10 levels deep."},
		"aliases": {graphql.MaxAliasesRule(1000), "Operation has more than 1000 aliases."},
	} {
		// Validation takes milliseconds and measuring every expanded
		// selection would never end, so the limit only guards against a
		// hang; the measure is work that allocations do not show.
		done := make(chan graphql.ValidationResult, 1)
		go func() {
			done <- graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{test.rule})
		}()
		select {
		case result := <-done:
			if result.IsValid || len(result.Errors) != 1 || result.Errors[0].Message != test.message {
				t.Errorf("%s: expected %q, got %v", name, test.message, result.Errors)
			}
		case <-time.After(2 * time.Minute):
			t.Fatalf("%s: validation did not finish within 2 minutes: fragments are measured each time they are spread", name)
		}
	}
}

// A fragment cycle, which NoFragmentCyclesRule reports, and a chain of
// spreads longer than the parser's depth limit end the measure.
func TestLimitRulesTerminate(t *testing.T) {
	var chain strings.Builder
	chain.WriteString("{ human { ...F1 } }\n")
	for i := 1; i < 5000; i++ {
		fmt.Fprintf(&chain, "fragment F%d on Human { ...F%d }\n", i, i+1)
	}
	chain.WriteString("fragment F5000 on Human { name }\n")
	for _, query := range []string{
		`{ human { ...F } } fragment F on Human { relatives { ...F } }`,
		chain.String(),
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		// Both are two levels deep, without aliases.
		result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{
			graphql.MaxDepthRule(2), graphql.MaxAliasesRule(0),
		})
		if !result.IsValid {
			t.Errorf("unexpected errors: %v", result.Errors)
		}
	}
}

// A fragment spread without a name, as a hand-built document may have, adds
// nothing.
func TestLimitRulesSpreadWithoutName(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ human { name ...F } } fragment F on Human { name }`})
	if err != nil {
		t.Fatal(err)
	}
	field := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
	field.SelectionSet.Selections = append(field.SelectionSet.Selections, ast.NewFragmentSpread(&ast.FragmentSpread{}))
	// The same inside a fragment.
	fragment := doc.Definitions[1].(*ast.FragmentDefinition)
	fragment.SelectionSet.Selections = append(fragment.SelectionSet.Selections, ast.NewFragmentSpread(&ast.FragmentSpread{}))
	result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{
		graphql.MaxDepthRule(2), graphql.MaxAliasesRule(0),
	})
	if !result.IsValid {
		t.Errorf("unexpected errors: %v", result.Errors)
	}
}

// A fragment reached at the end of a long chain in one operation is measured
// as it is when another operation spreads it directly.
func TestLimitRulesMeasureFragmentsWhereverSpread(t *testing.T) {
	chain := func(head string) string {
		var b strings.Builder
		b.WriteString(head)
		for i := 1; i < 996; i++ {
			fmt.Fprintf(&b, "fragment F%d on Human { ...F%d }\n", i, i+1)
		}
		b.WriteString("fragment F996 on Human { ...X }\n")
		return b.String()
	}
	depth := chain("query A { human { relatives { ...F1 } } }\nquery B { human { ...X } }\n") +
		"fragment X on Human { relatives { relatives { relatives { name } } } }\n"
	aliases := chain("query A { human { ...F1 } }\nquery B { human { ...X } }\n") +
		"fragment X on Human { a1: name a2: name a3: name }\n"
	for name, test := range map[string]struct {
		query string
		rule  graphql.ValidationRuleFn
	}{
		"depth":   {depth, graphql.MaxDepthRule(3)},
		"aliases": {aliases, graphql.MaxAliasesRule(2)},
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: test.query})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{test.rule})
		if len(result.Errors) != 2 {
			t.Errorf("%s: expected an error for each operation, got %v", name, result.Errors)
		}
	}
}

func TestLimitRulesZeroAndNegativeLimits(t *testing.T) {
	for _, limit := range []int{0, -1} {
		testutil.ExpectFailsRule(t, graphql.MaxDepthRule(limit), `{ human { name } }`, []gqlerrors.FormattedError{
			testutil.RuleError("Operation is nested more than 0 levels deep.", 1, 3),
		})
		testutil.ExpectPassesRule(t, graphql.MaxAliasesRule(limit), `{ human { name } }`)
		testutil.ExpectFailsRule(t, graphql.MaxAliasesRule(limit), `{ h: human { name } }`, []gqlerrors.FormattedError{
			testutil.RuleError("Operation has more than 0 aliases.", 1, 1),
		})
	}
}

// TestLimitRulesLongFragmentChains measures chains of fragments far longer
// than the parser's depth limit with a small stack, in a process of its own,
// since exhausting the stack ends the process.
func TestLimitRulesLongFragmentChains(t *testing.T) {
	if os.Getenv("GQL_LIMIT_RULE_CHAINS") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLimitRulesLongFragmentChains$")
		cmd.Env = append(os.Environ(), "GQL_LIMIT_RULE_CHAINS=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%.2000s", err, out)
		}
		return
	}
	debug.SetMaxStack(8 << 20)
	const n = 60000
	var b strings.Builder
	b.WriteString("{ human { ...F1 } }\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "fragment F%d on Human { a%d: name ...F%d }\n", i, i, i+1)
	}
	fmt.Fprintf(&b, "fragment F%d on Human { relatives { relatives { name } } }\n", n)
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{
		graphql.MaxDepthRule(2), graphql.MaxAliasesRule(100),
	})
	if len(result.Errors) != 2 {
		t.Errorf("expected the depth and alias errors, got %v", result.Errors)
	}
}

// Fragments that each spread the next one twice expand to 2^69 aliases, more
// than an int holds; the count saturates instead of overflowing.
func TestLimitRulesDoNotOverflow(t *testing.T) {
	var b strings.Builder
	b.WriteString("{ human { ...F1 } }\n")
	for i := 1; i < 70; i++ {
		fmt.Fprintf(&b, "fragment F%d on Human { ...F%d ... on Human { ...F%d } }\n", i, i+1, i+1)
	}
	b.WriteString("fragment F70 on Human { a: name }\n")
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{math.MaxInt - 1, math.MaxInt} {
		result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{graphql.MaxAliasesRule(limit)})
		if result.IsValid {
			t.Errorf("limit %d: expected the alias error", limit)
		}
	}
	result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{graphql.MaxDepthRule(math.MaxInt)})
	if !result.IsValid {
		t.Errorf("unexpected depth error: %v", result.Errors)
	}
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
		testutil.ExpectPassesRule(t, graphql.MaxIntrospectionDepthRule, query)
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
		testutil.ExpectFailsRule(t, graphql.MaxIntrospectionDepthRule, test.query, want)
	}
}

// The rule measures each fragment once, however many queries of the schema and
// fragments spread it.
func TestMaxIntrospectionDepthRule_LinearCost(t *testing.T) {
	repeat := func(n int, part func(i int) string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(part(i))
		}
		return b.String()
	}
	for name, document := range map[string]func(n int) string{
		"shared fragment": func(n int) string {
			return "{ " + repeat(n, func(i int) string { return fmt.Sprintf("a%d: __schema { ...F } ", i) }) +
				"} fragment F on __Schema { types { " + repeat(n, func(int) string { return "name " }) + "} }"
		},
		"unknown fragments": func(n int) string {
			return "query Q { __schema { " + repeat(n, func(i int) string { return fmt.Sprintf("...U%d ", i) }) + "} } " +
				repeat(n, func(i int) string { return fmt.Sprintf("query Q%d { a } ", i) })
		},
		"chain of fragments": func(n int) string {
			return "{ " + repeat(n, func(i int) string { return fmt.Sprintf("a%d: __schema { types { ...F%d } } ", i, i) }) + "} " +
				repeat(n, func(i int) string { return fmt.Sprintf("fragment F%d on __Type { name ...F%d } ", i, i+1) }) +
				fmt.Sprintf("fragment F%d on __Type { name }", n)
		},
	} {
		t.Run(name, func(t *testing.T) {
			n := 2000
			if name == "unknown fragments" {
				// Looking a fragment up allocates little, so it takes more to
				// show in the time.
				n = 8000
			}
			testutil.ExpectLinearCost(t, n, func(n int) func() {
				doc := testutil.TestParse(t, document(n))
				return func() {
					result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{graphql.MaxIntrospectionDepthRule})
					if !result.IsValid {
						t.Fatal(result.Errors)
					}
				}
			})
		})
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
	if result := graphql.ValidateDocument(testutil.TestSchema, document, []graphql.ValidationRuleFn{graphql.MaxIntrospectionDepthRule}); !result.IsValid {
		t.Error(result.Errors)
	}
}

func TestLimitRules_Sentinels(t *testing.T) {
	document := testutil.TestParse(t, `{ a: human { b: name } }`)
	sentinels := []error{graphql.ErrMaxOperationDepth, graphql.ErrMaxAliases, graphql.ErrMaxMergedFields, graphql.ErrMaxFragmentVisits, graphql.ErrMaxErrors}
	for sentinel, rule := range map[error]graphql.ValidationRuleFn{
		graphql.ErrMaxOperationDepth: graphql.MaxDepthRule(1),
		graphql.ErrMaxAliases:        graphql.MaxAliasesRule(1),
	} {
		errs := graphql.ValidateDocument(testutil.TestSchema, document, []graphql.ValidationRuleFn{rule}).Errors
		if len(errs) != 1 || !errors.Is(errs[0], gqlerrors.ErrLimit) {
			t.Fatalf("%v: got %v, want one error that matches ErrLimit", sentinel, errs)
		}
		for _, other := range sentinels {
			if errors.Is(errs[0], other) != (other == sentinel) {
				t.Errorf("%q and %v", errs[0].Message, other)
			}
		}
	}
}
