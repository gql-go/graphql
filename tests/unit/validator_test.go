package unit_test

import (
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
// or take more time or memory than its budget, and the library's walk reports
// what the visitor does.
func FuzzValidateDocument(f *testing.F) {
	addDocumentSeeds(f)
	for _, document := range documentsWithErrors {
		f.Add(document)
	}
	f.Fuzz(func(t *testing.T, document string) {
		var doc *ast.Document
		testutil.ExpectWithinBudget(t, len(document), func() {
			var err error
			doc, err = parser.Parse(parser.ParseParams{Source: document})
			if err == nil {
				graphql.ValidateDocument(testutil.TestSchema, doc, graphql.SpecifiedRules)
			}
		})
		if doc != nil {
			expectSameErrorsAsVisitor(t, doc, graphql.SpecifiedRules)
		}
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
