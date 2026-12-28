package unit_test

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/source"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

func expectValid(t *testing.T, schema *graphql.Schema, queryString string) {
	source := source.NewSource(&source.Source{
		Body: []byte(queryString),
		Name: "GraphQL request",
	})
	AST, err := parser.Parse(parser.ParseParams{Source: source})
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	validationResult := graphql.ValidateDocument(schema, AST, nil)

	if !validationResult.IsValid || len(validationResult.Errors) > 0 {
		t.Fatalf("Unexpected error: %v", validationResult.Errors)
	}

}

func TestValidator_SupportsFullValidation_ValidatesQueries(t *testing.T) {

	expectValid(t, testutil.TestSchema, `
      query {
        catOrDog {
          ... on Cat {
            furColor
          }
          ... on Dog {
            isHousetrained
          }
        }
      }
    `)
}

// NOTE: experimental
func TestValidator_SupportsFullValidation_ValidatesUsingACustomTypeInfo(t *testing.T) {

	// This TypeInfo will never return a valid field.
	typeInfo := graphql.NewTypeInfo(&graphql.TypeInfoConfig{
		Schema: testutil.TestSchema,
		FieldDefFn: func(schema *graphql.Schema, parentType graphql.Type, fieldAST *ast.Field) *graphql.FieldDefinition {
			return nil
		},
	})

	ast := testutil.TestParse(t, `
	  query {
        catOrDog {
          ... on Cat {
            furColor
          }
          ... on Dog {
            isHousetrained
          }
        }
      }
	`)

	errors := graphql.VisitUsingRules(testutil.TestSchema, typeInfo, ast, graphql.SpecifiedRules)

	expectedErrors := []gqlerrors.FormattedError{
		{
			Message: `Cannot query field "catOrDog" on type "QueryRoot". Did you mean "catOrDog"?`,
			Locations: []location.SourceLocation{
				{Line: 3, Column: 9},
			},
		},
		{
			Message: `Cannot query field "furColor" on type "Cat". Did you mean "furColor"?`,
			Locations: []location.SourceLocation{
				{Line: 5, Column: 13},
			},
		},
		{
			Message: `Cannot query field "isHousetrained" on type "Dog". Did you mean "isHousetrained"?`,
			Locations: []location.SourceLocation{
				{Line: 8, Column: 13},
			},
		},
	}
	if !testutil.EqualFormattedErrors(expectedErrors, errors) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expectedErrors, errors))
	}
}

// keepAncestorsRule keeps the ancestors its first IntValue visit gets and
// writes to them, as a rule that did not opt in to sharing may.
func keepAncestorsRule(kept *[]ast.Node, keptKinds *[]string) graphql.ValidationRuleFn {
	return func(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.IntValue: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					if *kept == nil {
						*kept = p.Ancestors
						for _, a := range p.Ancestors {
							if a == nil {
								*keptKinds = append(*keptKinds, "nil")
							} else {
								*keptKinds = append(*keptKinds, a.GetKind())
							}
						}
						(*kept)[len(*kept)-1] = nil
						(*keptKinds)[len(*keptKinds)-1] = "nil"
					}
					return visitor.ActionNoChange, nil
				}},
			},
		}}
	}
}

// A rule an application adds to or replaces in SpecifiedRules gets its own
// copy of the ancestors, even through ValidateDocument without rules.
func TestValidateDocument_ChangedSpecifiedRulesCopyAncestors(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"a": &graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"x": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewList(graphql.Int))}}}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ a(x: [[1], [2]]) }`})
	if err != nil {
		t.Fatal(err)
	}
	original := graphql.SpecifiedRules
	t.Cleanup(func() { graphql.SpecifiedRules = original })

	for name, change := range map[string]func(rule graphql.ValidationRuleFn) []graphql.ValidationRuleFn{
		"appended": func(rule graphql.ValidationRuleFn) []graphql.ValidationRuleFn {
			return append(append([]graphql.ValidationRuleFn{}, original...), rule)
		},
		"replaced": func(rule graphql.ValidationRuleFn) []graphql.ValidationRuleFn {
			rules := append([]graphql.ValidationRuleFn{}, original...)
			rules[0] = rule
			return rules
		},
	} {
		var kept []ast.Node
		var keptKinds []string
		graphql.SpecifiedRules = change(keepAncestorsRule(&kept, &keptKinds))
		graphql.ValidateDocument(&schema, doc, nil)
		got := []string{}
		for _, a := range kept {
			if a == nil {
				got = append(got, "nil")
			} else {
				got = append(got, a.GetKind())
			}
		}
		if len(kept) == 0 || !reflect.DeepEqual(got, keptKinds) {
			t.Errorf("%s: kept ancestors changed during validation: %v, want %v", name, got, keptKinds)
		}
	}
}

func ancestorsSchema(t *testing.T) graphql.Schema {
	t.Helper()
	var human *graphql.Object
	human = graphql.NewObject(graphql.ObjectConfig{Name: "Human", Fields: graphql.FieldsThunk(func() graphql.Fields {
		return graphql.Fields{
			"name":   &graphql.Field{Type: graphql.String},
			"friend": &graphql.Field{Type: human},
			"tag":    &graphql.Field{Type: graphql.String, Args: graphql.FieldConfigArgument{"x": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.Int)}}},
		}
	})})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"human":  &graphql.Field{Type: human},
		"person": &graphql.Field{Type: human},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// fieldRule returns a rule of the application's that visits fields, with
// visit called for each, and whether it shares the visitor's ancestors.
func fieldRule(share bool, visit func(p visitor.VisitFuncParams)) graphql.ValidationRuleFn {
	return func(*graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
			ShareAncestors: share,
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					visit(p)
					return visitor.ActionNoChange, nil
				}},
			},
		}}
	}
}

func withSpecifiedRules(rules ...graphql.ValidationRuleFn) []graphql.ValidationRuleFn {
	return append(append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...), rules...)
}

// TestValidationAncestorsCostIsLinear validates documents nested deep with
// many fields at the bottom, with rules of the library's and a rule that
// shares the ancestors, and requires four times the document to allocate
// less than eight times as much, where copying the ancestors at each node
// allocates sixteen times as much.
func TestValidationAncestorsCostIsLinear(t *testing.T) {
	schema := ancestorsSchema(t)
	document := func(n int) string {
		depth := n / 40
		return "{ human {" + strings.Repeat(" friend {", depth) + strings.Repeat(" a: name", n) + " unknown" + strings.Repeat(" }", depth) + " } }"
	}
	cases := []struct {
		name  string
		rules []graphql.ValidationRuleFn
	}{
		{"specified rules", nil},
		{"with a limit rule", withSpecifiedRules(graphql.MaxDepthRule(5000))},
		{"with a rule that shares the ancestors", withSpecifiedRules(fieldRule(true, func(visitor.VisitFuncParams) {}))},
	}
	measure := func(t *testing.T, rules []graphql.ValidationRuleFn, query string) uint64 {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		result := graphql.ValidateDocumentWithOptions(&schema, doc, rules, graphql.NoValidationLimits())
		runtime.ReadMemStats(&after)
		// The unknown field at the bottom shows that the whole document was
		// validated.
		if len(result.Errors) != 1 || result.Errors[0].Message != `Cannot query field "unknown" on type "Human".` {
			t.Fatalf("expected the unknown field error, got %.300v", result.Errors)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	n := 5000
	if raceEnabled {
		n = 2000
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			small, large := measure(t, c.rules, document(n)), measure(t, c.rules, document(4*n))
			if large > 8*small {
				t.Fatalf("%d fields allocated %d bytes, %d allocated %d", n, small, 4*n, large)
			}
			t.Logf("%d fields allocated %d bytes, %d allocated %d (%.2fx)", n, small, 4*n, large, float64(large)/float64(small))
		})
	}
}

// TestValidationRuleKeepsItsAncestors keeps the ancestors a rule of the
// application's gets for each field, and expects them to stay as they were,
// since such a rule gets its own copy.
func TestValidationRuleKeepsItsAncestors(t *testing.T) {
	schema := ancestorsSchema(t)
	// A deep branch first, so that the visitor's stack has grown and is not
	// reallocated later; then the friend of human, whose ancestors are kept
	// until the friend of the last person takes the same depth in the stack.
	query := "{ person { friend { friend { friend { name } } } } human { friend { name } } person { friend { name } } }"
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	fieldNames := func(nodes []ast.Node) []string {
		var names []string
		for _, node := range nodes {
			if field, ok := node.(*ast.Field); ok {
				names = append(names, field.Name.Value)
			}
		}
		return names
	}
	var first []ast.Node
	rule := fieldRule(false, func(p visitor.VisitFuncParams) {
		if p.Node.(*ast.Field).Name.Value == "friend" && strings.Join(fieldNames(p.Ancestors), ".") == "human" {
			first = p.Ancestors
		}
	})
	if r := graphql.ValidateDocument(&schema, doc, withSpecifiedRules(rule)); !r.IsValid {
		t.Fatal(r.Errors)
	}
	if got := fieldNames(first); strings.Join(got, ".") != "human" {
		t.Errorf("the ancestors of the friend of human changed after its visit: %v", got)
	}
}

// TestValidationRuleSharesAncestors checks that a rule that sets
// ShareAncestors sees the ancestors of each node during its visit.
func TestValidationRuleSharesAncestors(t *testing.T) {
	schema := ancestorsSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: "{ human { friend { name } } }"})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	rule := fieldRule(true, func(p visitor.VisitFuncParams) {
		var fields []string
		for _, node := range p.Ancestors {
			if field, ok := node.(*ast.Field); ok {
				fields = append(fields, field.Name.Value)
			}
		}
		seen[p.Node.(*ast.Field).Name.Value] = strings.Join(fields, ".")
	})
	if r := graphql.ValidateDocument(&schema, doc, withSpecifiedRules(rule)); !r.IsValid {
		t.Fatal(r.Errors)
	}
	want := map[string]string{"human": "", "friend": "human", "name": "human.friend"}
	for field, ancestors := range want {
		if seen[field] != ancestors {
			t.Errorf("%s: got ancestors %q, want %q", field, seen[field], ancestors)
		}
	}
}

// TestValidationRuleChangesItsOptions checks that a rule of the
// application's whose visit function adds to its options during the walk
// gets the added visit functions called, as the visitor calls them.
func TestValidationRuleChangesItsOptions(t *testing.T) {
	schema := ancestorsSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: "{ human { name } person { name } }"})
	if err != nil {
		t.Fatal(err)
	}
	fields := 0
	rule := func(*graphql.ValidationContext) *graphql.ValidationRuleInstance {
		opts := &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{}}
		opts.KindFuncMap[kinds.OperationDefinition] = visitor.NamedVisitFuncs{Kind: func(visitor.VisitFuncParams) (string, interface{}) {
			opts.KindFuncMap[kinds.Field] = visitor.NamedVisitFuncs{Kind: func(visitor.VisitFuncParams) (string, interface{}) {
				fields++
				return visitor.ActionNoChange, nil
			}}
			return visitor.ActionNoChange, nil
		}}
		return &graphql.ValidationRuleInstance{VisitorOpts: opts}
	}
	if r := graphql.ValidateDocument(&schema, doc, withSpecifiedRules(rule)); !r.IsValid {
		t.Fatal(r.Errors)
	}
	if fields != 4 {
		t.Errorf("visited %d fields, want 4", fields)
	}
}

// TestValidationRulesShareOneCopy checks that the rules of the
// application's get the same copy of the ancestors at a node, made once.
func TestValidationRulesShareOneCopy(t *testing.T) {
	schema := ancestorsSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: "{ human { name } }"})
	if err != nil {
		t.Fatal(err)
	}
	var first, second *ast.Node
	keep := func(into **ast.Node) graphql.ValidationRuleFn {
		return fieldRule(false, func(p visitor.VisitFuncParams) {
			if p.Node.(*ast.Field).Name.Value == "name" {
				*into = &p.Ancestors[0]
			}
		})
	}
	if r := graphql.ValidateDocument(&schema, doc, withSpecifiedRules(keep(&first), keep(&second))); !r.IsValid {
		t.Fatal(r.Errors)
	}
	if first == nil || first != second {
		t.Errorf("the rules got different copies of the ancestors")
	}
}

// typicalDocuments are the kind of document most requests carry: one
// operation, a few levels of fields, some arguments, variables and fragments.
var typicalDocuments = []struct{ name, document string }{
	{"SingleField", `{ dog { name } }`},
	{"FieldsAndArguments", `
		{
			human(id: "4") { name(surname: true) iq pets { name } }
			dog { name nickname barkVolume isHousetrained(atOtherHomes: true) }
			complicatedArgs { intArgField(intArg: 2) stringArgField(stringArg: "a") enumArgField(enumArg: TAN) }
		}`},
	{"VariablesAndFragments", `
		query Pets($id: ID, $command: DogCommand = SIT, $surname: Boolean = false) {
			human(id: $id) { name(surname: $surname) pets { ...PetFields } }
			dog { ...DogFields doesKnowCommand(dogCommand: $command) }
			catOrDog { ... on Cat { nickname meowVolume } ... on Dog { nickname barkVolume } }
		}
		fragment PetFields on Pet { name ... on Dog { barkVolume } ... on Cat { meowVolume } }
		fragment DogFields on Dog { name nickname barks isHousetrained(atOtherHomes: true) }`},
}

func BenchmarkValidateDocument(b *testing.B) {
	for _, d := range typicalDocuments {
		doc, err := parser.Parse(parser.ParseParams{Source: d.document})
		if err != nil {
			b.Fatal(err)
		}
		if r := graphql.ValidateDocument(testutil.TestSchema, doc, nil); !r.IsValid {
			b.Fatal(r.Errors)
		}
		b.Run(d.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				graphql.ValidateDocument(testutil.TestSchema, doc, nil)
			}
		})
	}
}

// addDocumentSeeds adds to f documents that reach most of the parser,
// validation and execution: the kitchen sinks, the introspection query, and
// queries with fragments, variables, directives and errors.
func addDocumentSeeds(f *testing.F) {
	for _, name := range []string{"../../language/testdata/kitchen-sink.graphql", "../../language/testdata/schema-kitchen-sink.graphql"} {
		body, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(body))
	}
	for _, document := range []string{
		testutil.IntrospectionQuery,
		`{ hero { name friends { name ... on Human { homePlanet } ... on Droid { primaryFunction } } } }`,
		`query Q($id: String!, $skip: Boolean = false) { human(id: $id) @skip(if: $skip) { ...F } } fragment F on Human { a: name b: name }`,
		`{ dog { name(surname: true) ... on Dog { barks: barkVolume } x: name x: nickname } }`,
		`{ complicatedArgs { complexArgField(complexArg: { requiredField: true, stringListField: ["a", null] }) } }`,
		`fragment A on Dog { ...B } fragment B on Dog { ...A } { dog { ...A } }`,
		`{ unknown { field } __typename __schema { types { name } } }`,
		`mutation { a } subscription { b c } query { d }`,
		`{ f(a: """block "string" with \""" quotes""", b: "\u00e9\n", c: [[[1]]], d: {e: {f: $v}}) }`,
	} {
		f.Add(document)
	}
}

// FuzzValidateDocument validates documents with the specified rules against
// a schema with most kinds of types: no document may make validation panic,
// or take more time or memory than its budget.
func FuzzValidateDocument(f *testing.F) {
	addDocumentSeeds(f)
	f.Fuzz(func(t *testing.T, document string) {
		testutil.ExpectWithinBudget(t, len(document), func() {
			doc, err := parser.Parse(parser.ParseParams{Source: document})
			if err == nil {
				graphql.ValidateDocument(testutil.TestSchema, doc, graphql.SpecifiedRules)
			}
		})
	})
}

// Validation looks the functions of the library's rules up once for each
// kind, and those of any other rule only when the rule asks for it: its
// options are left as it built them.
func TestValidationLeavesFixedVisitFuncsToTheRule(t *testing.T) {
	schema := ancestorsSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: "{ human { name } person { name } }"})
	if err != nil {
		t.Fatal(err)
	}
	for _, fixed := range []bool{false, true} {
		fields := 0
		opts := &visitor.VisitorOptions{
			FixedVisitFuncs: fixed,
			ShareAncestors:  true,
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {Kind: func(visitor.VisitFuncParams) (string, interface{}) {
					fields++
					return visitor.ActionNoChange, nil
				}},
			},
		}
		rule := func(*graphql.ValidationContext) *graphql.ValidationRuleInstance {
			return &graphql.ValidationRuleInstance{VisitorOpts: opts}
		}
		if r := graphql.ValidateDocument(&schema, doc, withSpecifiedRules(rule)); !r.IsValid {
			t.Fatal(r.Errors)
		}
		if fields != 4 {
			t.Errorf("FixedVisitFuncs %v: visited %d fields, want 4", fixed, fields)
		}
		if opts.FixedVisitFuncs != fixed {
			t.Errorf("FixedVisitFuncs is %v after validation, want %v", opts.FixedVisitFuncs, fixed)
		}
	}
}

// operationsSharingFragments returns a document of operations that all reach
// the same fragments, each with a use of a variable: each operation visits
// 3*fragments-1 of them, their spreads and their variables.
func operationsSharingFragments(operations, fragments int) string {
	var b strings.Builder
	for i := range operations {
		fmt.Fprintf(&b, "query Q%d($a: Boolean!) { ...F0 }\n", i)
	}
	for i := range fragments {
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
		if len(r.Errors) > 0 && !errors.Is(r.Errors[0], gqlerrors.ErrLimit) {
			t.Errorf("%+v: the error does not match ErrLimit", test)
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

// The names of the fragments that an operation spreads again count toward the
// limit too: 999 for F, with its spread, and one for the fragment it spreads.
func TestRecursivelyReferencedFragments_CountsLongNames(t *testing.T) {
	name := strings.Repeat("G", 99700)
	for _, operations := range []int{1000, 1001} {
		var b strings.Builder
		for i := range operations {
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
