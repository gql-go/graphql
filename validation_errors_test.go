package graphql_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/testutil"
)

// The errors that repeat the name of the operation for each variable shorten
// it past 100 bytes, and so do those of cycles with the names in their path.
func TestValidationErrorsShortenRepeatedNames(t *testing.T) {
	short, long := strings.Repeat("N", 100), strings.Repeat("N", 101)
	shown := short + "..."
	for _, test := range []struct {
		rule          graphql.ValidationRuleFn
		document, err string
	}{
		{graphql.NoUndefinedVariablesRule, "query " + short + " { dog @include(if: $a) { name } }", `Variable "$a" is not defined by operation "` + short + `".`},
		{graphql.NoUndefinedVariablesRule, "query " + long + " { dog @include(if: $a) { name } }", `Variable "$a" is not defined by operation "` + shown + `".`},
		{graphql.NoUnusedVariablesRule, "query " + short + "($a: Int) { dog { name } }", `Variable "$a" is never used in operation "` + short + `".`},
		{graphql.NoUnusedVariablesRule, "query " + long + "($a: Int) { dog { name } }", `Variable "$a" is never used in operation "` + shown + `".`},
		{graphql.NoFragmentCyclesRule, "fragment A on Dog { ..." + short + " } fragment " + short + " on Dog { ...A }", `Cannot spread fragment "A" within itself via ` + short + `.`},
		{graphql.NoFragmentCyclesRule, "fragment A on Dog { ..." + long + " } fragment " + long + " on Dog { ...A }", `Cannot spread fragment "A" within itself via ` + shown + `.`},
		{graphql.NoUndefinedVariablesRule, "{ dog @include(if: $" + long + ") { name } }", `Variable "$` + shown + `" is not defined.`},
		{graphql.OverlappingFieldsCanBeMergedRule, "{ dog { x: name x: " + long + " } }", `Fields "x" conflict because name and ` + shown + ` are different fields. Use different aliases on the fields to fetch both if this was intentional.`},
		{graphql.OverlappingFieldsCanBeMergedRule, "{ dog { " + long + ": name " + long + ": nickname } }", `Fields "` + shown + `" conflict because name and nickname are different fields. Use different aliases on the fields to fetch both if this was intentional.`},
		{graphql.OverlappingFieldsCanBeMergedRule, "{ dog { " + long + ": name } dog { " + long + ": nickname } }", `Fields "dog" conflict because subfields "` + shown + `" conflict because name and nickname are different fields. Use different aliases on the fields to fetch both if this was intentional.`},
		{graphql.VariablesInAllowedPositionRule, "query ($a: " + strings.Repeat("[", 60) + "Int" + strings.Repeat("]", 60) + ") { dog @include(if: $a) { name } }", `Variable "$a" of type "` + strings.Repeat("[", 60) + "Int" + strings.Repeat("]", 37) + `..." used in position expecting type "Boolean!".`},
	} {
		r := graphql.ValidateDocument(testutil.TestSchema, testutil.TestParse(t, test.document), []graphql.ValidationRuleFn{test.rule})
		if len(r.Errors) != 1 || r.Errors[0].Message != test.err {
			t.Errorf("got %v, want %s", r.Errors, test.err)
		}
	}
}

// The errors of a document list up to 10,000 spreads of its cycles. Past them,
// an error has only the spread that closes its cycle.
func TestNoFragmentCyclesRule_LimitsTheSpreadsListed(t *testing.T) {
	const fragments = 3000
	var b strings.Builder
	for i := 0; i < fragments; i++ {
		fmt.Fprintf(&b, "fragment F%d on Dog { ...F%d } ", i, i+1)
	}
	fmt.Fprintf(&b, "fragment F%d on Dog { ...F0 ...F0 ...F0 ...F0 ...F%d }", fragments, fragments-1)
	r := graphql.ValidateDocument(testutil.TestSchema, testutil.TestParse(t, b.String()), []graphql.ValidationRuleFn{graphql.NoFragmentCyclesRule})
	if len(r.Errors) != 5 {
		t.Fatalf("got %d errors, want 5", len(r.Errors))
	}
	for i, spreads := range []int{fragments, fragments, fragments, 0, 1} {
		err := r.Errors[i]
		if len(err.Locations) != spreads+1 || strings.Count(err.Message, ",") != max(spreads-1, 0) || strings.Contains(err.Message, " via ") != (spreads > 0) {
			t.Errorf("error %d has %d locations, want %d: %.80s", i, len(err.Locations), spreads+1, err.Message)
		}
	}
}

// Four times the document, with errors that repeat a long name or the path of
// a long cycle, allocates about four times as much, and not sixteen.
func TestValidationOfRepeatedNamesCostIsLinear(t *testing.T) {
	rules := []graphql.ValidationRuleFn{
		graphql.NoUndefinedVariablesRule, graphql.NoUnusedVariablesRule, graphql.NoFragmentCyclesRule,
		graphql.OverlappingFieldsCanBeMergedRule, graphql.VariablesInAllowedPositionRule, graphql.PossibleFragmentSpreadsRule,
	}
	repeatParts := func(n int, part func(i int) string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString(part(i))
		}
		return b.String()
	}
	for _, test := range []struct {
		name     string
		document func(n int) string
	}{
		{"undefined variables of an operation with a long name", func(n int) string {
			return "query " + strings.Repeat("N", 20*n) + "{ dog {" + strings.Repeat(" name @include(if: $a)", n) + " } }"
		}},
		{"unused variables of an operation with a long name", func(n int) string {
			return "query " + strings.Repeat("N", 20*n) + "(" + repeatParts(n, func(i int) string { return fmt.Sprintf("$a%d: Int ", i) }) + ") { dog { name } }"
		}},
		{"spreads that close a long cycle", func(n int) string {
			return "{ dog { ...F0 } }" + repeatParts(n, func(i int) string { return fmt.Sprintf(" fragment F%d on Dog { ...F%d }", i, i+1) }) +
				fmt.Sprintf(" fragment F%d on Dog {", n) + strings.Repeat(" ...F0", n) + " }"
		}},
		{"cycles from each fragment to the first", func(n int) string {
			return "{ dog { ...F0 } }" + repeatParts(n, func(i int) string { return fmt.Sprintf(" fragment F%d on Dog { ...F0 ...F%d }", i, i+1) }) +
				fmt.Sprintf(" fragment F%d on Dog { name }", n)
		}},
		{"fields that conflict with one of a long name", func(n int) string {
			return "{ dog { x: " + strings.Repeat("N", 20*n) + strings.Repeat(" x: name", n) + " } }"
		}},
		{"the same in one error", func(n int) string {
			return "{ dog { x: " + strings.Repeat("N", 20*n) + " } dog {" + strings.Repeat(" x: name", n) + " } }"
		}},
		{"operations that spread a conflict of a long name", func(n int) string {
			return "fragment F on QueryRoot { x: " + strings.Repeat("N", 20*n) + " x: dog { name } }" +
				repeatParts(n, func(i int) string { return fmt.Sprintf(" query Q%d { ...F }", i) })
		}},
		{"operations that reach a variable with a long name", func(n int) string {
			return "fragment F on QueryRoot { dog { name @include(if: $" + strings.Repeat("N", 20*n) + ") } }" +
				repeatParts(n, func(i int) string { return fmt.Sprintf(" query Q%d { ...F }", i) })
		}},
		{"uses of a variable of a nested list type", func(n int) string {
			return "query ($a: " + strings.Repeat("[", n/16) + "String" + strings.Repeat("]", n/16) + ") { complicatedArgs { stringListArgField(stringListArg: [" + strings.Repeat("$a ", n) + "]) } }"
		}},
	} {
		allocated := func(n int) uint64 {
			document := testutil.TestParse(t, test.document(n))
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			r := graphql.ValidateDocument(testutil.TestSchema, document, rules)
			runtime.ReadMemStats(&after)
			if r.IsValid {
				t.Fatalf("%s: no errors", test.name)
			}
			return after.TotalAlloc - before.TotalAlloc
		}
		small, large := allocated(1000), allocated(4000)
		if large > 7*small {
			t.Errorf("%s: %d bytes for size 1000, %d for 4000", test.name, small, large)
		}
	}
}

// Operations that reach the same uses of a variable report up to 10,000
// errors for them.
func TestValidationLimitsTheErrorsOfVariableUses(t *testing.T) {
	uses := "fragment F on QueryRoot { complicatedArgs { stringListArgField(stringListArg: [" + strings.Repeat("$a ", 200) + "]) } }"
	for name, variables := range map[string]string{"undefined": "", "in the wrong position": "($a: Int)"} {
		for operations, want := range map[int]int{50: 10000, 51: 10000, 49: 9800} {
			var b strings.Builder
			for i := 0; i < operations; i++ {
				fmt.Fprintf(&b, "query Q%d%s { ...F } ", i, variables)
			}
			document := testutil.TestParse(t, b.String()+uses)
			r := graphql.ValidateDocument(testutil.TestSchema, document, []graphql.ValidationRuleFn{graphql.NoUndefinedVariablesRule, graphql.VariablesInAllowedPositionRule})
			if len(r.Errors) != want {
				t.Errorf("%s, %d operations: %d errors, want %d", name, operations, len(r.Errors), want)
			}
		}
	}
}
