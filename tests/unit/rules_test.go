package unit_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

func TestValidate_FieldsOnCorrectTypeErrorMessage_WorksWithNoSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{}, []string{})
	expected := `Cannot query field "f" on type "T".`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_WorksWithNoSmallNumbersOfTypeSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{"A", "B"}, []string{})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean to use an inline fragment on "A" or "B"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_WorksWithNoSmallNumbersOfFieldSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{}, []string{"z", "y"})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean "z" or "y"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}
func TestValidate_FieldsOnCorrectTypeErrorMessage_OnlyShowsOneSetOfSuggestionsAtATimePreferringTypes(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{"A", "B"}, []string{"z", "y"})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean to use an inline fragment on "A" or "B"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_LimitLotsOfTypeSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage("f", "T", []string{"A", "B", "C", "D", "E", "F"}, []string{})
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean to use an inline fragment on "A", "B", "C", "D", or "E"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

func TestValidate_FieldsOnCorrectTypeErrorMessage_LimitLotsOfFieldSuggestions(t *testing.T) {
	message := graphql.UndefinedFieldMessage(
		"f", "T", []string{}, []string{"z", "y", "x", "w", "v", "u"},
	)
	expected := `Cannot query field "f" on type "T". ` +
		`Did you mean "z", "y", "x", "w", or "v"?`
	if message != expected {
		t.Fatalf("Unexpected message, expected: %v, got %v", expected, message)
	}
}

// TestUnknownFieldSuggestionsAreTheSameOnEveryRun validates a document with an
// unknown field many times: the fields of the type come from a map, in random
// order, and the message must not depend on it.
func TestUnknownFieldSuggestionsAreTheSameOnEveryRun(t *testing.T) {
	fields := graphql.Fields{}
	for _, name := range []string{"dag", "dig", "dob", "doe", "dot", "dug"} {
		fields[name] = &graphql.Field{Type: graphql.String}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: "{ dog }"})
	if err != nil {
		t.Fatal(err)
	}
	expected := `Cannot query field "dog" on type "Query". Did you mean "dag", "dig", "dob", "doe", or "dot"?`
	for i := 0; i < 50; i++ {
		r := graphql.ValidateDocument(&schema, doc, []graphql.ValidationRuleFn{graphql.FieldsOnCorrectTypeRule})
		if len(r.Errors) != 1 || r.Errors[0].Message != expected {
			t.Fatalf("run %d: expected %q, got: %v", i, expected, r.Errors)
		}
	}
}

// KnownDirectivesRule checks the location of a directive on a variable
// definition, VARIABLE_DEFINITION, and an operation with such directives
// runs.
func TestValidate_KnownDirectives_OnVariableDefinition(t *testing.T) {
	onVariable := graphql.NewDirective(graphql.DirectiveConfig{
		Name:      "v",
		Locations: []string{graphql.DirectiveLocationVariableDefinition},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["a"], nil }},
		}}),
		Directives: append(append([]*graphql.Directive{}, graphql.SpecifiedDirectives...), onVariable),
	})
	if err != nil {
		t.Fatal(err)
	}
	for request, want := range map[string]string{
		`query ($a: Int = 3 @v) { f(a: $a) }`:   ``,
		`query ($a: Int @skip(if: true)) { f }`: `Directive "skip" may not be used on VARIABLE_DEFINITION.`,
		`query ($a: Int @unknown) { f }`:        `Unknown directive "unknown".`,
		`{ f @v }`:                              `Directive "v" may not be used on FIELD.`,
	} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: request})
		got := ""
		if len(result.Errors) > 0 {
			got = result.Errors[0].Message
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", request, got, want)
		}
		if want == "" && fmt.Sprint(result.Data) != "map[f:3]" {
			t.Errorf("%s: data %v", request, result.Data)
		}
	}
}

// A literal of a OneOf Input Object gives exactly one field, not null, and a
// variable in one of its fields is non-null, also in a non-null argument.
func TestValidate_OneOfInputObject(t *testing.T) {
	schema := oneOfSchema(t, graphql.CoercionLegacy)
	for request, want := range map[string]string{
		`{ f(by: {id: "1"}) }`:                                  ``,
		`{ g(by: {name: "n"}) }`:                                ``,
		`{ f(by: {id: "1", name: "n"}) }`:                       "Argument \"by\" has invalid value {id: \"1\", name: \"n\"}.\nOneOf Input Object \"By\" must specify exactly one key.",
		`{ f(by: {}) }`:                                         "Argument \"by\" has invalid value {}.\nOneOf Input Object \"By\" must specify exactly one key.",
		`{ f(by: {id: null}) }`:                                 "Argument \"by\" has invalid value {id: null}.\nField \"By.id\" must be non-null.",
		`{ f(by: {id: "1", name: null}) }`:                      "Argument \"by\" has invalid value {id: \"1\", name: null}.\nOneOf Input Object \"By\" must specify exactly one key.",
		`{ f(by: {id: 1.5}) }`:                                  "Argument \"by\" has invalid value {id: 1.5}.\nIn field \"id\": Expected type \"ID\", found 1.5.",
		`query ($by: By = {id: "1", name: "n"}) { f(by: $by) }`: "Variable \"$by\" has invalid default value: {id: \"1\", name: \"n\"}.\nOneOf Input Object \"By\" must specify exactly one key.",
		`query ($id: ID!) { f(by: {id: $id}) }`:                 ``,
		`query ($id: ID) { f(by: {id: $id}) }`:                  `Variable "$id" is of type "ID" but must be non-nullable to be used for OneOf Input Object "By".`,
		`query ($id: ID = "1") { f(by: {id: $id}) }`:            `Variable "$id" is of type "ID" but must be non-nullable to be used for OneOf Input Object "By".`,
		`query ($id: ID) { g(by: {id: $id}) }`:                  `Variable "$id" is of type "ID" but must be non-nullable to be used for OneOf Input Object "By".`,
		`query ($by: By) { f(by: $by) }`:                        ``,
	} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: request, VariableValues: map[string]interface{}{"id": "1"}})
		got := ""
		if len(result.Errors) > 0 {
			got = result.Errors[0].Message
		}
		if got != want || len(result.Errors) > 1 {
			t.Errorf("%s: got %v, want %q", request, result.Errors, want)
		}
	}
}

// KnownDirectivesRule accepts @deprecated on the arguments and input fields
// of an SDL document, and still rejects it on a type.
func TestValidate_KnownDirectives_DeprecatedOnInputValues(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	testutil.ExpectPassesRuleWithSchema(t, &schema, graphql.KnownDirectivesRule, `
      type Query {
        f(old: Int @deprecated(reason: "Use new."), new: Int): String
      }
      input In {
        old: Int @deprecated
      }
    `)
	testutil.ExpectFailsRuleWithSchema(t, &schema, graphql.KnownDirectivesRule, `
      type Query @deprecated {
        f: String
      }
    `, []gqlerrors.FormattedError{
		testutil.RuleError(`Directive "deprecated" may not be used on OBJECT.`, 2, 18),
	})
}

func TestDo_ConditionlessInlineFragmentOnWrappedField(t *testing.T) {
	object := graphql.NewObject(graphql.ObjectConfig{Name: "A", Fields: graphql.Fields{
		"s": &graphql.Field{Type: graphql.String},
	}})
	other := graphql.NewObject(graphql.ObjectConfig{Name: "B", Fields: graphql.Fields{
		"s": &graphql.Field{Type: graphql.String},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Types: []graphql.Type{other}, Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"plain":  &graphql.Field{Type: object},
			"strict": &graphql.Field{Type: graphql.NewNonNull(object)},
			"list":   &graphql.Field{Type: graphql.NewList(object)},
		},
	})})
	if err != nil {
		t.Fatal(err)
	}
	item := map[string]interface{}{"s": "x"}
	root := map[string]interface{}{"plain": item, "strict": item, "list": []interface{}{item}}
	for _, tt := range []struct{ name, document, want string }{
		{"plain", "{ plain { ... { s } } }", `{"plain":{"s":"x"}}`},
		{"explicit condition", "{ strict { ... on A { s } } }", `{"strict":{"s":"x"}}`},
		{"non-null", "{ strict { ... { s } } }", `{"strict":{"s":"x"}}`},
		{"non-null with include", "{ strict { ... @include(if: true) { s } } }", `{"strict":{"s":"x"}}`},
		{"list", "{ list { ... { s } } }", `{"list":[{"s":"x"}]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tt.document, RootObject: root})
			if len(result.Errors) != 0 {
				t.Fatalf("unexpected validation errors: %v", result.Errors)
			}
			got, err := json.Marshal(result.Data)
			if err != nil || string(got) != tt.want {
				t.Fatalf("data = %s, err = %v; want %s", got, err, tt.want)
			}
		})
	}
	for _, field := range []string{"strict", "list"} {
		t.Run(field+" with incompatible type condition", func(t *testing.T) {
			result := graphql.Do(graphql.Params{
				Schema: schema, RootObject: root, RequestString: fmt.Sprintf("{ %s { ... on B { s } } }", field),
			})
			want := `Fragment cannot be spread here as objects of type "A" can never be of type "B".`
			if len(result.Errors) != 1 || result.Errors[0].Message != want {
				t.Fatalf("errors = %v; want exactly %q", result.Errors, want)
			}
			if result.Data != nil {
				t.Fatalf("data = %v; want nil for an invalid spread", result.Data)
			}
		})
	}
}

// An application may visit a part of a document with a rule: an argument
// visited alone has no field or directive to be checked against.
func TestKnownArgumentNamesRule_VisitsAnArgumentAlone(t *testing.T) {
	argument := ast.NewArgument(&ast.Argument{
		Name:  ast.NewName(&ast.Name{Value: "unknown"}),
		Value: ast.NewIntValue(&ast.IntValue{Value: "1"}),
	})
	doc := ast.NewDocument(&ast.Document{})
	context := graphql.NewValidationContext(testutil.TestSchema, doc, graphql.NewTypeInfo(&graphql.TypeInfoConfig{Schema: testutil.TestSchema}))
	visitor.Visit(argument, graphql.KnownArgumentNamesRule(context).VisitorOpts, nil)
	if errs := context.Errors(); len(errs) != 0 {
		t.Errorf("errors = %v, want none", errs)
	}
}

// A rule of an application may drop variable usages from the list that the
// validation context keeps, which the other rules read too.
func TestNoUndefinedVariablesRule_UsagesDroppedByAnotherRule(t *testing.T) {
	drop := func(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.OperationDefinition: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				usages := context.RecursiveVariableUsages(p.Node.(*ast.OperationDefinition))
				usages[0], usages[1].Node = nil, nil
				return visitor.ActionNoChange, nil
			}},
		}}}
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ a: human(id: $a) { iq } b: human(id: $b) { iq } c: human(id: $c) { iq } }`})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateDocument(testutil.TestSchema, doc, append([]graphql.ValidationRuleFn{drop}, graphql.SpecifiedRules...))
	if len(result.Errors) != 1 || result.Errors[0].Message != graphql.UndefinedVarMessage("c", "") {
		t.Errorf("errors = %v, want the one of $c", result.Errors)
	}
}

// UniqueInputFieldNamesRule checks nested objects in the default value of a
// variable and in SDL too.
func TestUniqueInputFieldNamesRule_NestedInDefaultValues(t *testing.T) {
	const want = `There can be only one input field named "a".`
	const types = "input B { a: Int } input A { b: B } "
	schema, err := graphql.BuildSchema(types+"type Query { f(v: A): Int }", graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "query($v: A = {b: {a: 1, a: 2}}) { f(v: $v) }"})
	if len(result.Errors) != 1 || result.Errors[0].Message != want {
		t.Errorf("default of a variable: errors = %v, want %q", result.Errors, want)
	}
	_, err = graphql.BuildSchema(types+"type Query { f(v: A = {b: {a: 1, a: 2}}): Int }", graphql.BuildSchemaOptions{})
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("default in SDL: err = %v, want %q", err, want)
	}
}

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
	for i := range fragments {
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

func TestSingleFieldSubscriptionsRule_ShortensTheName(t *testing.T) {
	schema := mergedFieldsSchema(t)
	document := testutil.TestParse(t, "subscription "+strings.Repeat("N", 101)+" { __typename }")
	r := graphql.ValidateDocument(&schema, document, []graphql.ValidationRuleFn{graphql.SingleFieldSubscriptionsRule})
	want := `Subscription "` + strings.Repeat("N", 100) + `..." must not select an introspection top level field.`
	if len(r.Errors) != 1 || r.Errors[0].Message != want {
		t.Errorf("got %v, want %s", r.Errors, want)
	}
}

// An argument or an input field without a name is an unknown one.
func TestValidateDocument_ArgumentWithoutAName(t *testing.T) {
	for _, c := range []struct {
		query string
		edit  func(field *ast.Field)
		want  string
	}{
		{`{ dog { name } human(id: 1, id: 2) { name } }`, func(field *ast.Field) { field.Arguments[1].Name = nil },
			`Unknown argument "" on field "human" of type "QueryRoot".`},
		{`{ dog { name } human(id: 1) @include(if: true, if: true) { name } }`, func(field *ast.Field) { field.Directives[0].Arguments[1].Name = nil },
			`Unknown argument "" on directive "@include".`},
		{`{ dog { name } complicatedArgs { complexArgField(complexArg: {requiredField: true, intField: 1}) } }`, func(field *ast.Field) {
			inner := field.SelectionSet.Selections[0].(*ast.Field)
			inner.Arguments[0].Value.(*ast.ObjectValue).Fields[1].Name = nil
		}, "Argument \"complexArg\" has invalid value {requiredField: true, : 1}.\nIn field \"\": Unknown field."},
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: c.query})
		if err != nil {
			t.Fatal(err)
		}
		c.edit(doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[1].(*ast.Field))
		result := graphql.ValidateDocument(testutil.TestSchema, doc, nil)
		if len(result.Errors) != 1 || result.Errors[0].Message != c.want {
			t.Errorf("%s: errors = %v, want %q", c.query, result.Errors, c.want)
		}
	}
}
