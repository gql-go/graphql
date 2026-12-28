package integration_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

// repeatParts joins part(i) for i from 0 to n-1 with spaces.
func repeatParts(n int, part func(i int) string) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(part(i))
		b.WriteByte(' ')
	}
	return b.String()
}

// TestValidationCostIsLinear validates documents of the shapes a client
// controls at two sizes, with the specified rules and without the limits of
// ValidationOptions, so that what is measured is the rules and not where a
// limit stops them, and requires the cost to grow linearly with the size.
// Chains of fragments are left out: each fragment definition is checked
// against the chain below it, which grows with the square of the chain, as
// in graphql-js, and ValidationOptions.MaxMergedFields bounds it (#366).
func TestValidationCostIsLinear(t *testing.T) {
	tests := []struct {
		name    string
		n       int
		invalid bool
		// perItem tells that the document has an error for each of its n
		// items, or for each but the first, so that a validation that stopped
		// early is noticed.
		perItem  bool
		document func(n int) string
	}{
		{"repeated field", 2000, false, false, func(n int) string {
			return "{ dog { " + repeatParts(n, func(int) string { return "name" }) + "} }"
		}},
		{"aliases", 2000, false, false, func(n int) string {
			return "{ dog { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: name", i) }) + "} }"
		}},
		{"fragment spread many times", 4000, false, false, func(n int) string {
			return "{ dog { " + repeatParts(n, func(int) string { return "...F" }) + "} } fragment F on Dog { name }"
		}},
		{"fragments", 1000, false, false, func(n int) string {
			return "{ dog { " + repeatParts(n, func(i int) string { return fmt.Sprintf("...F%d", i) }) + "} } " +
				repeatParts(n, func(i int) string { return fmt.Sprintf("fragment F%d on Dog { a%d: name }", i, i) })
		}},
		{"inline fragments", 2000, false, false, func(n int) string {
			return "{ dog { " + repeatParts(n, func(int) string { return "... on Dog { name }" }) + "} }"
		}},
		{"abstract fields", 1000, false, false, func(n int) string {
			return "{ catOrDog { " + repeatParts(n, func(i int) string {
				return fmt.Sprintf("... on Dog { a%d: name } ... on Cat { a%d: name }", i, i)
			}) + "} }"
		}},
		{"nesting", 200, false, false, func(n int) string {
			return "{ human { " + strings.Repeat("relatives { ", n) + "name" + strings.Repeat(" }", n) + " } }"
		}},
		{"variables", 1000, false, false, func(n int) string {
			return "query Q(" + repeatParts(n, func(i int) string { return fmt.Sprintf("$v%d: Int", i) }) + ") { complicatedArgs { " +
				repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: intArgField(intArg: $v%d)", i, i) }) + "} }"
		}},
		{"variables in a fragment", 1000, false, false, func(n int) string {
			return "query Q(" + repeatParts(n, func(i int) string { return fmt.Sprintf("$v%d: Int", i) }) + ") { complicatedArgs { ...F } } " +
				"fragment F on ComplicatedArgs { " +
				repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: intArgField(intArg: $v%d)", i, i) }) + "}"
		}},
		{"undefined variables", 1000, true, true, func(n int) string {
			return "{ complicatedArgs { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: intArgField(intArg: $v%d)", i, i) }) + "} }"
		}},
		{"unknown arguments", 2000, true, true, func(n int) string {
			return "{ dog { name(" + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: 1", i) }) + ") } }"
		}},
		{"repeated arguments", 2000, true, true, func(n int) string {
			return "{ complicatedArgs { intArgField(" + repeatParts(n, func(int) string { return "intArg: 1" }) + ") } }"
		}},
		{"directives", 2000, false, false, func(n int) string {
			return "{ dog { " + repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: name @include(if: true)", i) }) + "} }"
		}},
		{"repeated directives", 2000, true, true, func(n int) string {
			return "{ dog { name " + repeatParts(n, func(int) string { return "@include(if: true)" }) + "} }"
		}},
		{"list value", 20000, false, false, func(n int) string {
			return "{ complicatedArgs { stringListArgField(stringListArg: [" + repeatParts(n, func(int) string { return `"a"` }) + "]) } }"
		}},
		{"nested list value", 200, true, false, func(n int) string {
			return "{ complicatedArgs { stringListArgField(stringListArg: " + strings.Repeat("[", n) + `"a"` + strings.Repeat("]", n) + ") } }"
		}},
		{"object value", 2000, true, false, func(n int) string {
			return "{ complicatedArgs { complexArgField(complexArg: { requiredField: true " +
				repeatParts(n, func(i int) string { return fmt.Sprintf("f%d: 1", i) }) + "}) } }"
		}},
		{"repeated object fields", 2000, true, true, func(n int) string {
			return "{ complicatedArgs { complexArgField(complexArg: { requiredField: true " +
				repeatParts(n, func(int) string { return "intField: 1" }) + "}) } }"
		}},
		{"repeated fields of nested objects", 2000, true, true, func(n int) string {
			return "{ complicatedArgs { complexArgField(complexArg: { requiredField: true, stringListField: [" +
				repeatParts(n, func(int) string { return "{ a: 1, a: 1 }" }) + "] }) } }"
		}},
		{"operations", 1000, false, false, func(n int) string {
			return repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d { dog { name } }", i) })
		}},
		{"repeated operation names", 1000, true, true, func(n int) string {
			return repeatParts(n, func(int) string { return "query Q { dog { name } }" })
		}},
		{"operations sharing a fragment", 500, false, false, func(n int) string {
			return repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d { dog { ...F } }", i) }) +
				"fragment F on Dog { name }"
		}},
		{"unknown fields", 2000, true, true, func(n int) string {
			return "{ dog { " + repeatParts(n, func(i int) string { return fmt.Sprintf("f%d", i) }) + "} }"
		}},
		{"unknown types", 1000, true, true, func(n int) string {
			return "{ dog { " + repeatParts(n, func(i int) string { return fmt.Sprintf("... on T%d { name }", i) }) + "} }"
		}},
		{"unused fragments", 1000, true, true, func(n int) string {
			return "{ dog { name } } " + repeatParts(n, func(i int) string { return fmt.Sprintf("fragment F%d on Dog { name }", i) })
		}},
		{"unknown fragments", 2000, true, true, func(n int) string {
			return "{ dog { " + repeatParts(n, func(i int) string { return fmt.Sprintf("...F%d", i) }) + "} }"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, test.n, func(n int) func() {
				document, err := parser.Parse(parser.ParseParams{Source: test.document(n)})
				if err != nil {
					t.Fatal(err)
				}
				// The document is validated as intended, so that what is
				// measured is the rules at work.
				result := graphql.ValidateDocumentWithOptions(testutil.TestSchema, document, graphql.SpecifiedRules, graphql.NoValidationLimits())
				if result.IsValid == test.invalid || test.perItem && len(result.Errors) < n-1 {
					t.Fatalf("size %d: valid %v, %d errors: %v", n, result.IsValid, len(result.Errors), result.Errors)
				}
				return func() {
					graphql.ValidateDocumentWithOptions(testutil.TestSchema, document, graphql.SpecifiedRules, graphql.NoValidationLimits())
				}
			})
		})
	}
}

// TestValidationCostIsLinear_Subscriptions validates subscriptions that
// share a fragment, at two sizes, so that the check of a single root field
// does not walk the fragment again for each operation, also when a fragment
// cycle leaves a summary incomplete. It runs that rule alone:
// OverlappingFieldsCanBeMergedRule examines the fragment from each
// operation, which ValidationOptions.MaxMergedFields bounds.
func TestValidationCostIsLinear_Subscriptions(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	rules := []graphql.ValidationRuleFn{graphql.SingleFieldSubscriptionsRule}
	tests := []struct {
		name     string
		valid    bool
		document func(n int) string
	}{
		{"sharing a fragment", true, func(n int) string {
			return repeatParts(n, func(i int) string { return fmt.Sprintf("subscription S%d { ...F }", i) }) +
				"fragment F on Subscription { " + repeatParts(n, func(int) string { return "a" }) + "}"
		}},
		{"spreading fragments with the same long alias", true, func(n int) string {
			alias := strings.Repeat("a", 800*n)
			return repeatParts(n/2, func(i int) string {
				return fmt.Sprintf("subscription A%d { ...F ...H } subscription B%d { ...G ...H } ", i, i)
			}) + repeatParts(3, func(i int) string {
				return "fragment " + string("FGH"[i]) + " on Subscription { " + alias + ": a } "
			})
		}},
		{"a chain of fragments to two long aliases", false, func(n int) string {
			alias := strings.Repeat("a", 800*n)
			return "subscription S { ...F0 } " +
				repeatParts(n, func(i int) string { return fmt.Sprintf("fragment F%d on Subscription { ...F%d } ", i, i+1) }) +
				fmt.Sprintf("fragment F%d on Subscription { %sa: a %sb: a }", n, alias, alias)
		}},
		// The first operation leaves G summarized as empty inside the cycle,
		// and every other one spreads G.
		{"sharing a fragment cycle", false, func(n int) string {
			return "subscription S { ...F } " +
				repeatParts(n, func(i int) string { return fmt.Sprintf("subscription S%d { ...G }", i) }) +
				"fragment F on Subscription { ...G " + repeatParts(n, func(int) string { return "a" }) + "} " +
				"fragment G on Subscription { ...F }"
		}},
		// The first operation leaves G summarized as one field of
		// introspection, where the walk from G meets a plain field first; the
		// rule leaves operations through a cycle to NoFragmentCyclesRule.
		{"sharing a fragment cycle behind introspection", true, func(n int) string {
			return "subscription S { ...F } " +
				repeatParts(n, func(i int) string { return fmt.Sprintf("subscription S%d { ...G }", i) }) +
				"fragment F on Subscription { ...G " + repeatParts(n, func(int) string { return "x: a" }) + "} " +
				"fragment G on Subscription { ...F x: __typename }"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, 1000, func(n int) func() {
				document, err := parser.Parse(parser.ParseParams{Source: test.document(n)})
				if err != nil {
					t.Fatal(err)
				}
				if result := graphql.ValidateDocumentWithOptions(&schema, document, rules, graphql.NoValidationLimits()); result.IsValid != test.valid {
					t.Fatalf("size %d: valid %v, %d errors", n, result.IsValid, len(result.Errors))
				}
				return func() {
					graphql.ValidateDocumentWithOptions(&schema, document, rules, graphql.NoValidationLimits())
				}
			})
		})
	}
}

func TestValidateSDLLinearCost(t *testing.T) {
	tests := []struct {
		name     string
		document func(n int) string
	}{
		{"optional input fields", func(n int) string {
			fields := repeatParts(n, func(i int) string { return fmt.Sprintf("f%d: Int", i) })
			items := repeatParts(n, func(int) string { return "{}" })
			return fmt.Sprintf("input Big { %s } type Query { q(xs: [Big] = [%s]): Int }", fields, items)
		}},
		{"defaulted input fields with override", func(n int) string {
			fields := repeatParts(n, func(i int) string { return fmt.Sprintf("f%d: Int = 1", i) })
			items := repeatParts(n, func(int) string { return "{ f0: 2 }" })
			return fmt.Sprintf("input Big { %s } type Query { q(xs: [Big] = [%s]): Int }", fields, items)
		}},
		{"repeated enum extensions", func(n int) string {
			exts := repeatParts(n, func(i int) string { return fmt.Sprintf("extend enum E { V%d }", i+1) })
			return fmt.Sprintf("enum E { V0 } %s type Query { q(e: E = V0): Int }", exts)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, 400, func(n int) func() {
				document, err := parser.ParseSDL(parser.ParseParams{Source: test.document(n)})
				if err != nil {
					t.Fatal(err)
				}
				if result := graphql.ValidateSDL(nil, document, nil); !result.IsValid {
					t.Fatalf("size %d: expected valid SDL, got %v", n, result.Errors)
				}
				return func() {
					graphql.ValidateSDL(nil, document, nil)
				}
			})
		})
	}
}

// TestValidationCostIsLinear_SharedFragments validates operations that all
// reach the same fragments, which the rules on fragments and variables visit
// once for the document when they lead to no variable, and up to
// ValidationOptions.MaxFragmentVisits when they do.
func TestValidationCostIsLinear_SharedFragments(t *testing.T) {
	rules := []graphql.ValidationRuleFn{
		graphql.NoUnusedFragmentsRule, graphql.NoUndefinedVariablesRule,
		graphql.NoUnusedVariablesRule, graphql.VariablesInAllowedPositionRule,
	}
	operations := func(n int, body string) string {
		return repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d%s ", i, body) })
	}
	for _, test := range []struct {
		name     string
		document func(n int) string
	}{
		{"in a chain", func(n int) string {
			return operations(n, "{ ...F0 }") +
				repeatParts(n, func(i int) string { return fmt.Sprintf("fragment F%d on QueryRoot { ...F%d }", i, i+1) }) +
				fmt.Sprintf("fragment F%d on QueryRoot { dog { name } }", n)
		}},
		{"side by side", func(n int) string {
			return operations(n, "{ ...F }") +
				"fragment F on QueryRoot { " + repeatParts(n, func(i int) string { return fmt.Sprintf("...F%d", i) }) + "}" +
				repeatParts(n, func(i int) string { return fmt.Sprintf("fragment F%d on QueryRoot { dog { name } }", i) })
		}},
		{"each entering at another", func(n int) string {
			return repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d { ...F%d }", i, i) }) +
				repeatParts(n, func(i int) string { return fmt.Sprintf("fragment F%d on QueryRoot { ...F%d }", i, i+1) }) +
				fmt.Sprintf("fragment F%d on QueryRoot { dog { name } }", n)
		}},
		{"spread many times before a variable", func(n int) string {
			return operations(n, "($a: Boolean!) { ...F }") +
				"fragment F on QueryRoot { " + repeatParts(n, func(int) string { return "...G" }) + "}" +
				"fragment G on QueryRoot { dog { name @include(if: $a) } }"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, 1000, func(n int) func() {
				document, err := parser.Parse(parser.ParseParams{Source: test.document(n)})
				if err != nil {
					t.Fatal(err)
				}
				return func() {
					if r := graphql.ValidateDocumentWithOptions(testutil.TestSchema, document, rules, graphql.NoValidationLimits()); !r.IsValid {
						t.Fatalf("size %d: %v", n, r.Errors)
					}
				}
			})
		})
	}
}

// TestValidationCostIsLinear_FragmentsAskedAgain has a rule of the application
// that lists the fragments and the variables of the operation at each of its
// fields, past ValidationOptions.MaxFragmentVisits.
func TestValidationCostIsLinear_FragmentsAskedAgain(t *testing.T) {
	rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		var operation *ast.OperationDefinition
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.OperationDefinition: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				operation = p.Node.(*ast.OperationDefinition)
				return visitor.ActionNoChange, nil
			}},
			kinds.Field: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				ctx.RecursivelyReferencedFragments(operation)
				ctx.RecursiveVariableUsages(operation)
				return visitor.ActionNoChange, nil
			}},
		}}}
	}
	testutil.ExpectLinearCost(t, 1000, func(n int) func() {
		document, err := parser.Parse(parser.ParseParams{Source: "query A { dog { name } ...F } query B { " +
			repeatParts(n, func(i int) string { return fmt.Sprintf("a%d: __typename ...F ", i) }) +
			"} fragment F on QueryRoot { ...G } fragment G on QueryRoot { dog { name @include(if: $a) } }"})
		if err != nil {
			t.Fatal(err)
		}
		return func() {
			r := graphql.ValidateDocumentWithOptions(testutil.TestSchema, document, []graphql.ValidationRuleFn{rule}, graphql.ValidationOptions{MaxFragmentVisits: 2})
			if len(r.Errors) != 1 {
				t.Fatalf("size %d: %v", n, r.Errors)
			}
		}
	})
}

// TestValidationCostIsLinear_RepeatedNames validates documents whose errors
// repeat a long name or type, or the path of a long cycle.
func TestValidationCostIsLinear_RepeatedNames(t *testing.T) {
	rules := []graphql.ValidationRuleFn{
		graphql.NoUndefinedVariablesRule, graphql.NoUnusedVariablesRule, graphql.NoFragmentCyclesRule,
		graphql.OverlappingFieldsCanBeMergedRule, graphql.VariablesInAllowedPositionRule, graphql.PossibleFragmentSpreadsRule,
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
		t.Run(test.name, func(t *testing.T) {
			testutil.ExpectLinearCost(t, 4000, func(n int) func() {
				document, err := parser.Parse(parser.ParseParams{Source: test.document(n)})
				if err != nil {
					t.Fatal(err)
				}
				return func() {
					if r := graphql.ValidateDocumentWithOptions(testutil.TestSchema, document, rules, graphql.NoValidationLimits()); r.IsValid {
						t.Fatalf("size %d: no errors", n)
					}
				}
			})
		})
	}
}

// TestValidationCostIsLinear_FragmentsPastTheLimit has a rule of the
// application that lists the fragments of each operation, which all reach one
// with many spreads, past the limit of visits to fragments.
func TestValidationCostIsLinear_FragmentsPastTheLimit(t *testing.T) {
	rule := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.OperationDefinition: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				ctx.RecursivelyReferencedFragments(p.Node.(*ast.OperationDefinition))
				return visitor.ActionSkip, nil
			}},
		}}}
	}
	testutil.ExpectLinearCost(t, 8000, func(n int) func() {
		document, err := parser.Parse(parser.ParseParams{Source: repeatParts(n, func(i int) string { return fmt.Sprintf("query Q%d { ...F } ", i) }) +
			"fragment F on QueryRoot { " + strings.Repeat("...G ", n) + "} fragment G on QueryRoot { dog { name } }"})
		if err != nil {
			t.Fatal(err)
		}
		return func() {
			if r := graphql.ValidateDocumentWithOptions(testutil.TestSchema, document, []graphql.ValidationRuleFn{rule}, graphql.ValidationOptions{}); len(r.Errors) != 1 {
				t.Fatalf("size %d: %v", n, r.Errors)
			}
		}
	})
}
