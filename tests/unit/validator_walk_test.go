package unit_test

import (
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

// genericVisitRule checks nothing. As a rule of an application, it has the
// document validated with the generic visitor.
func genericVisitRule(*graphql.ValidationContext) *graphql.ValidationRuleInstance {
	return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{}}
}

// expectSameErrorsAsVisitor fails unless rules report the same errors, in the
// same order, in the library's walk of doc and in the generic visitor.
func expectSameErrorsAsVisitor(t *testing.T, doc *ast.Document, rules []graphql.ValidationRuleFn) {
	t.Helper()
	got := graphql.ValidateDocument(testutil.TestSchema, doc, rules)
	want := graphql.ValidateDocument(testutil.TestSchema, doc, append(slices.Clone(rules), genericVisitRule))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the walk and the visitor differ\nwalk:    %v\nvisitor: %v", got.Errors, want.Errors)
	}
}

// documentsWithErrors reach the errors of the specified rules, several at a
// time, so that their order counts.
var documentsWithErrors = []string{
	`query Q($a: Int = "x", $a: Nope, $b: [ID!]! = 1) @skip(if: 1) @skip { dog(x: 1, x: 2) @nope @include { name { a } ...F ...G ... on Nope { x } } dog { name: nickname } } query Q { a } { b } fragment F on Dog { ...F name @skip } fragment F on Int { x }`,
	`{ complicatedArgs { complexArgField(complexArg: { requiredField: 1, requiredField: $v, nope: {a: 1, a: [2, {b: 1, b: $w}]} }) } } subscription S { a b ...X } fragment X on Query { c }`,
	`query Q($v: [Nope!]! @nope(a: 1) @nope) { ...A } fragment A on QueryRoot @skip { ...B dog { ...C } } fragment B on QueryRoot { ...A } fragment C on Cat { meows { x } }`,
	`query Q($a: Boolean, $b: Boolean) { dog { isHousetrained(atOtherHomes: $a) ... @include(if: $c) { name } } human(id: $b) { name(surname: "s") } } query R($c: Int) { __schema { types { fields { type { fields { type { fields { name } } } } } } } }`,
	`{ complicatedArgs { multipleReqs(req1: 1) { unknown } b: multipleReqs } } fragment Unused on Dog { name }`,
	`query Q($v: Boolean @skip(if: 1) @skip(if: 2)) @skip @skip { dog { ...F @skip @skip ... on Dog @skip @skip { name @skip @skip } } } fragment F on Dog @skip @skip { nickname }`,
	`type T { a: Int a: Int } { dog { unknown } } extend type U { b: Int }`,
}

func TestValidationWalk_ReportsTheErrorsOfTheVisitor(t *testing.T) {
	documents := slices.Clone(documentsWithErrors)
	for _, d := range typicalDocuments {
		documents = append(documents, d.document)
	}
	documents = append(documents, testutil.IntrospectionQuery)

	sets := [][]graphql.ValidationRuleFn{
		graphql.SpecifiedRules,
		append(slices.Clone(graphql.SpecifiedRules), graphql.MaxDepthRule(1), graphql.MaxAliasesRule(1), graphql.NoSchemaIntrospectionRule),
		append(slices.Clone(graphql.SpecifiedRules), graphql.MaxDepthRule(1), graphql.MaxAliasesRule(1), graphql.NoSchemaIntrospectionRule, graphql.NoDeprecatedRule),
	}
	reversed := slices.Clone(graphql.SpecifiedRules)
	slices.Reverse(reversed)
	// A rule that appears twice reports its errors twice, each time from a
	// state of its own.
	twice := append(slices.Clone(graphql.SpecifiedRules), graphql.SpecifiedRules...)
	sets = append(sets, reversed, twice)
	for _, rule := range graphql.SpecifiedRules {
		sets = append(sets, []graphql.ValidationRuleFn{rule})
	}

	for i, document := range documents {
		doc, err := parser.Parse(parser.ParseParams{Source: document})
		if err != nil {
			t.Fatal(document, err)
		}
		for j, rules := range sets {
			t.Run(fmt.Sprintf("document %d, rules %d", i, j), func(t *testing.T) {
				expectSameErrorsAsVisitor(t, doc, rules)
			})
		}
	}
}

// These nodes are of types that package ast does not define.
type (
	foreignSelection struct{ *ast.Field }
	foreignType      struct{ *ast.Named }
	foreignValue     struct{ *ast.IntValue }
)

// An AST built by hand may have nil nodes, no kinds, or the kind of another
// node, and is validated by what the visitor makes of it.
func TestValidationWalk_ASTBuiltByHand(t *testing.T) {
	name := func(value string) *ast.Name { return ast.NewName(&ast.Name{Value: value}) }
	field := func(f ast.Field) *ast.Field { return ast.NewField(&f) }
	query := func(selections ...ast.Selection) *ast.OperationDefinition {
		return ast.NewOperationDefinition(&ast.OperationDefinition{
			Operation:    ast.OperationTypeQuery,
			SelectionSet: ast.NewSelectionSet(&ast.SelectionSet{Selections: selections}),
		})
	}
	argument := func(value ast.Value) *ast.OperationDefinition {
		return query(field(ast.Field{Name: name("dog"), Arguments: []*ast.Argument{ast.NewArgument(&ast.Argument{Name: name("x"), Value: value})}}))
	}
	variable := func(definition ast.VariableDefinition) *ast.OperationDefinition {
		op := query(field(ast.Field{Name: name("unknown")}))
		definition.Variable = ast.NewVariable(&ast.Variable{Name: name("v")})
		op.VariableDefinitions = []*ast.VariableDefinition{nil, ast.NewVariableDefinition(&definition)}
		return op
	}
	variableOfForeignType := query(field(ast.Field{Name: name("dog"), SelectionSet: ast.NewSelectionSet(&ast.SelectionSet{Selections: []ast.Selection{
		field(ast.Field{Name: name("isHousetrained"), Arguments: []*ast.Argument{
			ast.NewArgument(&ast.Argument{Name: name("atOtherHomes"), Value: ast.NewVariable(&ast.Variable{Name: name("v")})}),
		}}),
	}})}))
	variableOfForeignType.VariableDefinitions = []*ast.VariableDefinition{
		ast.NewVariableDefinition(&ast.VariableDefinition{
			Variable: ast.NewVariable(&ast.Variable{Name: name("v")}),
			Type:     foreignType{&ast.Named{Kind: "Foreign", Name: name("Boolean")}},
		}),
	}
	for title, definition := range map[string]ast.Node{
		"nil operation":        (*ast.OperationDefinition)(nil),
		"nil fragment":         (*ast.FragmentDefinition)(nil),
		"nil selections":       query((*ast.Field)(nil), (*ast.FragmentSpread)(nil), (*ast.InlineFragment)(nil), field(ast.Field{Name: name("unknown")})),
		"no selection set":     ast.NewOperationDefinition(&ast.OperationDefinition{Operation: ast.OperationTypeQuery}),
		"no kind":              query(&ast.Field{Name: name("unknown")}, field(ast.Field{Name: name("other")})),
		"kind of another node": query(&ast.Field{Kind: kinds.FragmentSpread, Name: name("unknown")}, field(ast.Field{Name: name("other")})),
		"kind of a name":       query(field(ast.Field{Name: &ast.Name{Kind: kinds.Field, Value: "dog"}}), field(ast.Field{Name: name("other")})),
		"kind of an alias":     query(field(ast.Field{Alias: &ast.Name{Kind: kinds.SelectionSet, Value: "a"}, Name: name("dog")}), field(ast.Field{Name: name("other")})),
		"name without a kind":  query(field(ast.Field{Name: &ast.Name{Value: "unknown"}})),
		"nil value":            argument(nil),
		"nil variable":         argument((*ast.Variable)(nil)),
		"nil list":             argument((*ast.ListValue)(nil)),
		"nil integer":          argument((*ast.IntValue)(nil)),
		"kind of a value":      argument(&ast.IntValue{Kind: kinds.Argument, Value: "1"}),
		"list with values":     argument(ast.NewListValue(&ast.ListValue{Values: []ast.Value{nil, ast.NewIntValue(&ast.IntValue{Value: "1"})}})),
		"foreign selection":    query(foreignSelection{field(ast.Field{Name: name("unknown")})}, field(ast.Field{Name: name("other")})),
		"foreign value":        argument(foreignValue{ast.NewIntValue(&ast.IntValue{Value: "1"})}),
		"foreign type":         variable(ast.VariableDefinition{Type: foreignType{ast.NewNamed(&ast.Named{Name: name("Nope")})}}),
		"foreign type in use":  variableOfForeignType,
		"no type":              variable(ast.VariableDefinition{}),
		"nil type":             variable(ast.VariableDefinition{Type: (*ast.Named)(nil)}),
		"no directives":        variable(ast.VariableDefinition{Type: ast.NewNamed(&ast.Named{Name: name("Int")}), Directives: &[]*ast.Directive{nil}}),
	} {
		t.Run(title, func(t *testing.T) {
			doc := ast.NewDocument(&ast.Document{Definitions: []ast.Node{definition}})
			validate := func(rules []graphql.ValidationRuleFn) (result graphql.ValidationResult, panicked bool) {
				defer func() { panicked = recover() != nil }()
				return graphql.ValidateDocument(testutil.TestSchema, doc, rules), false
			}
			for _, rule := range append([]graphql.ValidationRuleFn{nil}, graphql.SpecifiedRules...) {
				rules := []graphql.ValidationRuleFn{rule}
				if rule == nil {
					rules = graphql.SpecifiedRules
				}
				got, gotPanic := validate(rules)
				want, wantPanic := validate(append(slices.Clone(rules), genericVisitRule))
				if gotPanic != wantPanic || !reflect.DeepEqual(got, want) {
					t.Errorf("walk: %v, panic %t\nvisitor: %v, panic %t", got.Errors, gotPanic, want.Errors, wantPanic)
				}
			}
		})
	}
}

// A document deeper than the walk follows is left to the visitor, which does
// not recurse.
func TestValidationWalk_DeepDocument(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(8 << 20))
	set := ast.NewSelectionSet(&ast.SelectionSet{Selections: []ast.Selection{
		ast.NewField(&ast.Field{Name: ast.NewName(&ast.Name{Value: "unknown"})}),
	}})
	for range 100_000 {
		set = ast.NewSelectionSet(&ast.SelectionSet{Selections: []ast.Selection{
			ast.NewInlineFragment(&ast.InlineFragment{SelectionSet: set}),
		}})
	}
	doc := ast.NewDocument(&ast.Document{Definitions: []ast.Node{
		ast.NewOperationDefinition(&ast.OperationDefinition{Operation: ast.OperationTypeQuery, SelectionSet: set}),
	}})
	result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{graphql.FieldsOnCorrectTypeRule})
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, `"unknown"`) {
		t.Errorf("errors = %v, want the one of the unknown field", result.Errors)
	}
}

// A document the walk does not support is validated once: the scalars of the
// application do not see its literals twice.
func TestValidationWalk_ParsesLiteralsOnce(t *testing.T) {
	parsed := 0
	scalar := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Counted",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(value ast.Value) interface{} { parsed++; return value.GetValue() },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": {Type: scalar}}}},
	})})
	if err != nil {
		t.Fatal(err)
	}
	for _, document := range []string{`{ f(a: 1) }`, `{ f(a: 1) } type T { a: Int }`} {
		doc, err := parser.Parse(parser.ParseParams{Source: document})
		if err != nil {
			t.Fatal(err)
		}
		count := func(rules []graphql.ValidationRuleFn) int {
			parsed = 0
			graphql.ValidateDocument(&schema, doc, rules)
			return parsed
		}
		got, want := count(nil), count(append(slices.Clone(graphql.SpecifiedRules), genericVisitRule))
		if got != want || got == 0 {
			t.Errorf("%s: the literal was parsed %d times, want %d", document, got, want)
		}
	}
}

// The walk stops at ValidationOptions.MaxErrors as the visitor does.
func TestValidationWalk_MaxErrors(t *testing.T) {
	document := "{" + strings.Repeat(" unknown", 5) + " }"
	do := func(rules ...graphql.ValidationRuleFn) *graphql.Result {
		return graphql.Do(graphql.Params{
			Schema: *testutil.TestSchema, RequestString: document, ValidationRules: rules,
			ValidationOptions: graphql.ValidationOptions{MaxErrors: 2},
		})
	}
	got, want := do(), do(genericVisitRule)
	if len(got.Errors) != 3 || !errors.Is(got.Errors[2], graphql.ErrMaxErrors) {
		t.Fatalf("errors = %v, want two and the one of the limit", got.Errors)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("walk: %v\nvisitor: %v", got.Errors, want.Errors)
	}
}

// Requests with different sets of rules run at the same time, and each reports
// the errors of its own set, in its order.
func TestValidationWalk_SetsOfRulesInParallel(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: documentsWithErrors[0]})
	if err != nil {
		t.Fatal(err)
	}
	reversed := slices.Clone(graphql.SpecifiedRules)
	slices.Reverse(reversed)
	var wg sync.WaitGroup
	for _, rules := range [][]graphql.ValidationRuleFn{
		graphql.SpecifiedRules,
		reversed,
		graphql.SpecifiedRules[:5],
		append(slices.Clone(graphql.SpecifiedRules), graphql.MaxDepthRule(1)),
	} {
		want := graphql.ValidateDocument(testutil.TestSchema, doc, append(slices.Clone(rules), genericVisitRule))
		for range 4 {
			wg.Go(func() {
				for range 50 {
					if got := graphql.ValidateDocument(testutil.TestSchema, doc, rules); !reflect.DeepEqual(got, want) {
						t.Errorf("errors = %v, want %v", got.Errors, want.Errors)
						return
					}
				}
			})
		}
	}
	wg.Wait()
}

// An application may replace a rule in a slice that it validated with.
func TestValidationWalk_RuleReplacedInTheSlice(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: `{ dog { unknown } }`})
	if err != nil {
		t.Fatal(err)
	}
	rules := []graphql.ValidationRuleFn{graphql.FieldsOnCorrectTypeRule}
	if errs := graphql.ValidateDocument(testutil.TestSchema, doc, rules).Errors; len(errs) != 1 {
		t.Fatalf("errors = %v, want the one of the unknown field", errs)
	}
	rules[0] = graphql.ScalarLeafsRule
	if errs := graphql.ValidateDocument(testutil.TestSchema, doc, rules).Errors; len(errs) != 0 {
		t.Errorf("errors = %v, want none of the replaced rule", errs)
	}
}

// The library's rules on a small document do not pay for the generic visitor.
func TestValidationWalk_Allocations(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector changes the allocations")
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ __typename }`})
	if err != nil {
		t.Fatal(err)
	}
	measure := func(rules []graphql.ValidationRuleFn) float64 {
		return testing.AllocsPerRun(100, func() { graphql.ValidateDocument(testutil.TestSchema, doc, rules) })
	}
	walk, visit := measure(nil), measure(append(slices.Clone(graphql.SpecifiedRules), genericVisitRule))
	if walk > visit*3/4 {
		t.Errorf("the walk allocates %v times and the visitor %v, want at most three quarters", walk, visit)
	}
}
