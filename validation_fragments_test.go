package graphql_test

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

// operationsSharingFragments returns a document of operations that all reach
// the same fragments, each with a use of a variable: each operation visits
// 3*fragments-1 of them, their spreads and their variables.
func operationsSharingFragments(operations, fragments int) string {
	var b strings.Builder
	for i := 0; i < operations; i++ {
		fmt.Fprintf(&b, "query Q%d($a: Boolean!) { ...F0 }\n", i)
	}
	for i := 0; i < fragments; i++ {
		next := ""
		if i+1 < fragments {
			next = fmt.Sprintf(" ...F%d", i+1)
		}
		fmt.Fprintf(&b, "fragment F%d on QueryRoot { dog { name @include(if: $a) }%s }\n", i, next)
	}
	return b.String()
}

const fragmentVisitsError = "Validating the operations of the document visits its fragments more than 1000000 times; it is too costly to validate."

// Past the limit there is one error, at the operation that went past it, and
// none about its variables. A document of one operation is not limited.
func TestValidationLimitsFragmentVisits(t *testing.T) {
	rules := []graphql.ValidationRuleFn{
		graphql.NoUnusedFragmentsRule, graphql.NoUndefinedVariablesRule,
		graphql.NoUnusedVariablesRule, graphql.VariablesInAllowedPositionRule,
	}
	for _, test := range []struct {
		operations, fragments int
		valid                 bool
	}{{500, 667, true}, {501, 667, false}, {3000, 1000, false}, {1, 5000, true}} {
		document := testutil.TestParse(t, operationsSharingFragments(test.operations, test.fragments))
		r := graphql.ValidateDocument(testutil.TestSchema, document, rules)
		if test.valid {
			if !r.IsValid {
				t.Errorf("%+v: %v", test, r.Errors)
			}
			continue
		}
		line := 1000000/(3*test.fragments-1) + 1
		if len(r.Errors) != 1 || r.Errors[0].Message != fragmentVisitsError || len(r.Errors[0].Locations) != 1 || r.Errors[0].Locations[0].Line != line {
			t.Errorf("%+v: got %v, want one error at line %d", test, r.Errors, line)
		}
	}
}

// The methods that list the fragments and the variables of an operation count
// for the rules of the application too, and make the document invalid past the
// limit.
func TestValidationLimitsFragmentVisits_ApplicationRules(t *testing.T) {
	for name, list := range map[string]func(*graphql.ValidationContext, *ast.OperationDefinition) int{
		"fragments": func(ctx *graphql.ValidationContext, op *ast.OperationDefinition) int {
			return len(ctx.RecursivelyReferencedFragments(op))
		},
		"variables": func(ctx *graphql.ValidationContext, op *ast.OperationDefinition) int {
			return len(ctx.RecursiveVariableUsages(op))
		},
	} {
		name, list := name, list
		complete := 0
		rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
			return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.OperationDefinition: {Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					operation := p.Node.(*ast.OperationDefinition)
					listed := list(ctx, operation)
					if listed == 1000 {
						complete++
					}
					if again := list(ctx, operation); again != listed {
						t.Errorf("%s: listed %d, then %d", name, listed, again)
					}
					return visitor.ActionNoChange, nil
				}},
			}}}
		}
		for _, operations := range []int{3, 600} {
			complete = 0
			document := testutil.TestParse(t, operationsSharingFragments(operations, 1000))
			r := graphql.ValidateDocument(testutil.TestSchema, document, []graphql.ValidationRuleFn{rule})
			if operations == 3 && (!r.IsValid || complete != 3) {
				t.Errorf("%s: %d complete lists, %v", name, complete, r.Errors)
			}
			if operations == 600 && (len(r.Errors) != 1 || r.Errors[0].Message != fragmentVisitsError || complete < 300 || complete > 510) {
				t.Errorf("%s past the limit: %d complete lists, %v", name, complete, r.Errors)
			}
		}
	}
}

// Only the fragments that lead to a variable are visited again, and the uses
// keep their order, through cycles, repeated spreads and missing fragments.
func TestRecursiveVariableUsages_OrderWithSeveralOperations(t *testing.T) {
	const fragments = `
		fragment A on QueryRoot { ...None ...B dog { name @include(if: $a) } ...C ...B ...Missing }
		fragment B on QueryRoot { ...None ...D dog { name @include(if: $b) } ...A }
		fragment C on QueryRoot { ...D dog { name @include(if: $c) } }
		fragment D on QueryRoot { dog { name @include(if: $d) } ...None }
		fragment None on QueryRoot { dog { name } ...Other }
		fragment Other on QueryRoot { dog { name } }`
	uses := func(source string) []string {
		document := testutil.TestParse(t, source)
		var names []string
		ctx := graphql.NewValidationContext(testutil.TestSchema, document, graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: testutil.TestSchema}))
		for _, use := range ctx.RecursiveVariableUsages(document.Definitions[0].(*ast.OperationDefinition)) {
			names = append(names, use.Node.Name.Value)
		}
		return names
	}
	operation := "query Q { dog { name @include(if: $q) } ...None ...A ...C }"
	alone, several := uses(operation+fragments), uses(operation+" query R { ...B }"+fragments)
	if len(alone) != 5 || !reflect.DeepEqual(alone, several) {
		t.Errorf("with one operation %v, with several %v", alone, several)
	}
}

// A document built by hand may have nil definitions and selections, which the
// methods on fragments and variables skip, and FragmentSpreads returns.
func TestRecursiveVariableUsages_NilNodes(t *testing.T) {
	document := testutil.TestParse(t, "query A { ...G dog { name @include(if: $a) } } query B { ...G } fragment F on QueryRoot { ...G } fragment G on QueryRoot @include(if: $g) { dog { name } }")
	fragment := document.Definitions[2].(*ast.FragmentDefinition)
	fragment.SelectionSet.Selections = append(fragment.SelectionSet.Selections, (*ast.FragmentSpread)(nil), (*ast.Field)(nil), (*ast.InlineFragment)(nil))
	document.Definitions[3].(*ast.FragmentDefinition).SelectionSet = nil
	document.Definitions = append(document.Definitions, (*ast.FragmentDefinition)(nil), (*ast.OperationDefinition)(nil))
	ctx := graphql.NewValidationContext(testutil.TestSchema, document, graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: testutil.TestSchema}))
	operation := document.Definitions[0].(*ast.OperationDefinition)
	// A rule of the application may have cleared a use.
	ctx.VariableUsages(document.Definitions[3].(*ast.FragmentDefinition))[0].Node = nil
	if uses := ctx.RecursiveVariableUsages(operation); len(uses) != 2 {
		t.Errorf("got %d uses, want that of the operation and that of G", len(uses))
	}
	if fragments := ctx.RecursivelyReferencedFragments(operation); len(fragments) != 1 {
		t.Errorf("got %d fragments, want 1", len(fragments))
	}
	if spreads := ctx.FragmentSpreads(fragment.SelectionSet); len(spreads) != 2 || spreads[1] != nil {
		t.Errorf("got the spreads %v, want one and a nil one", spreads)
	}
}

// Operations that reach the same fragments, which lead to no variable, visit
// them once for the document: four times the operations and the fragments
// allocate about four times as much, and not sixteen.
func TestValidationOfSharedFragmentsCostIsLinear(t *testing.T) {
	rules := []graphql.ValidationRuleFn{
		graphql.NoUnusedFragmentsRule, graphql.NoUndefinedVariablesRule,
		graphql.NoUnusedVariablesRule, graphql.VariablesInAllowedPositionRule,
	}
	for name, fragment := range map[string]func(i, n int) string{
		"in a chain": func(i, n int) string {
			return fmt.Sprintf("fragment F%d on QueryRoot { ...F%d }", i, i+1)
		},
		"side by side": func(i, n int) string {
			if i == 0 {
				var b strings.Builder
				for j := 1; j <= n; j++ {
					fmt.Fprintf(&b, " ...F%d", j)
				}
				return "fragment F0 on QueryRoot {" + b.String() + " }"
			}
			return fmt.Sprintf("fragment F%d on QueryRoot { dog { name } }", i)
		},
	} {
		allocated := func(n int) uint64 {
			var b strings.Builder
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "query Q%d { ...F0 } %s ", i, fragment(i, n))
			}
			fmt.Fprintf(&b, "fragment F%d on QueryRoot { dog { name } }", n)
			document := testutil.TestParse(t, b.String())
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			r := graphql.ValidateDocument(testutil.TestSchema, document, rules)
			runtime.ReadMemStats(&after)
			if !r.IsValid {
				t.Fatalf("%s: %v", name, r.Errors)
			}
			return after.TotalAlloc - before.TotalAlloc
		}
		small, large := allocated(500), allocated(2000)
		if large > 7*small {
			t.Errorf("%s: %d bytes for 500 operations and fragments, %d for 2000", name, small, large)
		}
	}
}

// The names of the fragments that an operation spreads again count toward the
// limit too: 999 for F, with its spread, and one for the fragment it spreads.
func TestRecursivelyReferencedFragments_CountsLongNames(t *testing.T) {
	name := strings.Repeat("G", 99700)
	for _, operations := range []int{1000, 1001} {
		var b strings.Builder
		for i := 0; i < operations; i++ {
			fmt.Fprintf(&b, "query Q%d { ...F } ", i)
		}
		b.WriteString("fragment F on QueryRoot { ..." + name + " } fragment " + name + " on QueryRoot { dog { name } }")
		rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
			return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.OperationDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					ctx.RecursivelyReferencedFragments(p.Node.(*ast.OperationDefinition))
					return visitor.ActionSkip, nil
				}},
			}}}
		}
		r := graphql.ValidateDocument(testutil.TestSchema, testutil.TestParse(t, b.String()), []graphql.ValidationRuleFn{rule})
		if r.IsValid != (operations == 1000) {
			t.Errorf("%d operations: %v", operations, r.Errors)
		}
	}
}
