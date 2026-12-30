package unit_test

import (
	"slices"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

const deprecatedSchema = `
	type Query {
		normalField: String
		deprecatedField: String @deprecated(reason: "Some field reason.")
		noReason: String @deprecated(reason: "")
		defaultReason: String @deprecated
		someField(normalArg: String, deprecatedArg: String @deprecated(reason: "Some arg reason."), in: InputType, enumArg: EnumType, enums: [EnumType], matrix: [[EnumType]], any: Any): String
		schemaDefault(enumArg: EnumType = DEPRECATED_VALUE, in: InputType = {deprecatedField: "x"}): String
		node: Node
		union: Union
	}
	interface Node { id: ID @deprecated(reason: "Of the interface.") }
	type Object implements Node { id: ID }
	union Union = Object
	scalar Any
	input InputType {
		normalField: String
		deprecatedField: String @deprecated(reason: "Some input field reason.")
		enumField: EnumType
		inner: [InputType]
	}
	enum EnumType { NORMAL_VALUE DEPRECATED_VALUE @deprecated(reason: "Some enum reason.") }
	directive @someDirective(normalArg: String, deprecatedArg: String @deprecated(reason: "Some arg reason."), in: InputType, enumArg: EnumType) on FIELD | VARIABLE_DEFINITION
`

func deprecatedTestSchema(t *testing.T) *graphql.Schema {
	t.Helper()
	schema, err := graphql.BuildSchema(deprecatedSchema, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

func TestNoDeprecatedRule_Passes(t *testing.T) {
	schema := deprecatedTestSchema(t)
	for _, query := range []string{
		`{ normalField }`,
		`{ unknownField } fragment UnknownFragment on UnknownType { deprecatedField }`,
		`{ someField(normalArg: "") }`,
		`{ someField(unknownArg: "") unknownField(deprecatedArg: "") }`,
		`{ normalField @someDirective(normalArg: "") }`,
		`{ normalField @someDirective(unknownArg: "") b: normalField @unknownDirective(deprecatedArg: "") }`,
		`{ someField(in: {normalField: ""}) @someDirective(in: {normalField: ""}) }`,
		`{ someField(in: {unknownField: ""}) b: someField(unknownArg: {deprecatedField: ""}) unknownField(in: {deprecatedField: ""}) }`,
		`{ someField(enumArg: NORMAL_VALUE, enums: [NORMAL_VALUE]) }`,
		`query ($a: EnumType = UNKNOWN_VALUE, $b: UnknownType = DEPRECATED_VALUE) {
			someField(enumArg: UNKNOWN_VALUE) b: someField(unknownArg: DEPRECATED_VALUE) unknownField(enumArg: DEPRECATED_VALUE)
		}`,
		// The type of a custom scalar says nothing about what is inside.
		`{ someField(any: {deprecatedField: DEPRECATED_VALUE, list: [DEPRECATED_VALUE]}) }`,
		// The document does not have the defaults of the schema or the values
		// of variables.
		`query ($in: InputType, $enum: EnumType) { schemaDefault someField(in: $in, enumArg: $enum) }`,
		// The field of the object is not deprecated.
		`{ union { ... on Object { id } } }`,
		`{ __typename __schema { types { fields { isDeprecated } } } }`,
	} {
		testutil.ExpectPassesRuleWithSchema(t, schema, graphql.NoDeprecatedRule, query)
	}
}

func TestNoDeprecatedRule_Reports(t *testing.T) {
	const (
		field      = "The field Query.deprecatedField is deprecated. Some field reason."
		argument   = `Field "Query.someField" argument "deprecatedArg" is deprecated. Some arg reason.`
		directive  = `Directive "@someDirective" argument "deprecatedArg" is deprecated. Some arg reason.`
		inputField = "The input field InputType.deprecatedField is deprecated. Some input field reason."
		enumValue  = `The enum value "EnumType.DEPRECATED_VALUE" is deprecated. Some enum reason.`
	)
	schema := deprecatedTestSchema(t)
	for _, c := range []struct {
		query string
		want  []gqlerrors.FormattedError
	}{
		{`{ deprecatedField } fragment F on Query { a: deprecatedField }`, []gqlerrors.FormattedError{
			testutil.RuleError(field, 1, 3), testutil.RuleError(field, 1, 43),
		}},
		{`{ noReason defaultReason }`, []gqlerrors.FormattedError{
			testutil.RuleError("The field Query.noReason is deprecated.", 1, 3),
			testutil.RuleError("The field Query.defaultReason is deprecated. No longer supported", 1, 12),
		}},
		{`{ node { id } }`, []gqlerrors.FormattedError{
			testutil.RuleError("The field Node.id is deprecated. Of the interface.", 1, 10),
		}},
		{`{ someField(deprecatedArg: "") }`, []gqlerrors.FormattedError{testutil.RuleError(argument, 1, 13)}},
		{`{ normalField @someDirective(deprecatedArg: "") }`, []gqlerrors.FormattedError{testutil.RuleError(directive, 1, 30)}},
		{`{ someField(in: {deprecatedField: ""}) @someDirective(in: {deprecatedField: ""}) }`, []gqlerrors.FormattedError{
			testutil.RuleError(inputField, 1, 18), testutil.RuleError(inputField, 1, 60),
		}},
		{`{ someField(in: {inner: [{deprecatedField: "", enumField: DEPRECATED_VALUE}]}) }`, []gqlerrors.FormattedError{
			testutil.RuleError(inputField, 1, 27), testutil.RuleError(enumValue, 1, 59),
		}},
		{`query ($v: EnumType = DEPRECATED_VALUE @someDirective(enumArg: DEPRECATED_VALUE)) { someField(enumArg: DEPRECATED_VALUE) }`, []gqlerrors.FormattedError{
			testutil.RuleError(enumValue, 1, 23), testutil.RuleError(enumValue, 1, 64), testutil.RuleError(enumValue, 1, 104),
		}},
		{`query ($in: InputType = {deprecatedField: ""}, $e: [EnumType!]! = [DEPRECATED_VALUE]) { someField(enums: [NORMAL_VALUE, DEPRECATED_VALUE]) b: someField(enums: DEPRECATED_VALUE) }`, []gqlerrors.FormattedError{
			testutil.RuleError(inputField, 1, 26), testutil.RuleError(enumValue, 1, 68), testutil.RuleError(enumValue, 1, 121), testutil.RuleError(enumValue, 1, 160),
		}},
		{`{ someField(matrix: [[DEPRECATED_VALUE], DEPRECATED_VALUE]) }`, []gqlerrors.FormattedError{
			testutil.RuleError(enumValue, 1, 23), testutil.RuleError(enumValue, 1, 42),
		}},
	} {
		testutil.ExpectFailsRuleWithSchema(t, schema, graphql.NoDeprecatedRule, c.query, c.want)
	}
}

// With a rule of the application, the rules run in visitor.Visit, and report
// the same errors in the same order.
func TestNoDeprecatedRule_NextToARuleOfTheApplication(t *testing.T) {
	schema := deprecatedTestSchema(t)
	document, err := parser.Parse(parser.ParseParams{Source: `query ($v: EnumType = DEPRECATED_VALUE) {
		deprecatedField @someDirective(deprecatedArg: "", enumArg: DEPRECATED_VALUE)
		someField(deprecatedArg: "", in: {deprecatedField: "", inner: [{enumField: DEPRECATED_VALUE}]}, enums: [DEPRECATED_VALUE, DEPRECATED_VALUE])
	}`})
	if err != nil {
		t.Fatal(err)
	}
	application := func(*graphql.ValidationContext) *graphql.ValidationRuleInstance {
		return &graphql.ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{}}
	}
	messages := func(rules ...graphql.ValidationRuleFn) (messages []string) {
		for _, e := range graphql.ValidateDocument(schema, document, rules).Errors {
			if e.Rule() != "NoDeprecatedRule" {
				t.Errorf("rule %q of %q", e.Rule(), e.Message)
			}
			messages = append(messages, e.Message)
		}
		return messages
	}
	alone, together := messages(graphql.NoDeprecatedRule), messages(application, graphql.NoDeprecatedRule)
	if len(alone) != 9 || !slices.Equal(alone, together) {
		t.Errorf("alone %q, with a rule of the application %q", alone, together)
	}
}

func TestNoDeprecatedRule_SchemaInGo(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"old": {Type: graphql.String, DeprecationReason: "Use new."},
		"new": {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int, DeprecationReason: "Unused."}}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	testutil.ExpectFailsRuleWithSchema(t, &schema, graphql.NoDeprecatedRule, `{ old new(a: 1) }`, []gqlerrors.FormattedError{
		testutil.RuleError("The field Query.old is deprecated. Use new.", 1, 3),
		testutil.RuleError(`Field "Query.new" argument "a" is deprecated. Unused.`, 1, 11),
	})
}

func TestNoDeprecatedRule_NodesWithoutAName(t *testing.T) {
	schema := deprecatedTestSchema(t)
	for name, clearName := range map[string]func(argument *ast.Argument){
		"argument":    func(argument *ast.Argument) { argument.Name = nil },
		"input field": func(argument *ast.Argument) { argument.Value.(*ast.ObjectValue).Fields[0].Name = nil },
	} {
		document, err := parser.Parse(parser.ParseParams{Source: `{ someField(in: {deprecatedField: ""}) }`})
		if err != nil {
			t.Fatal(err)
		}
		clearName(document.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field).Arguments[0])
		if errs := graphql.ValidateDocument(schema, document, []graphql.ValidationRuleFn{graphql.NoDeprecatedRule}).Errors; len(errs) != 0 {
			t.Errorf("%s: got %v", name, errs)
		}
	}
}

// A normalizing cache replaces literals with variables, which the rule does not
// see: a request with rules of its own is not normalized.
func TestNoDeprecatedRule_NormalizingPlanCache(t *testing.T) {
	schema := deprecatedTestSchema(t)
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{Normalize: true})
	for _, c := range []struct {
		query string
		errs  int
	}{
		{`{ someField(enumArg: NORMAL_VALUE) }`, 0},
		{`{ someField(enumArg: DEPRECATED_VALUE) }`, 1},
		{`{ someField(enumArg: NORMAL_VALUE) }`, 0},
		{`{ someField(enumArg: DEPRECATED_VALUE) }`, 1},
	} {
		result := graphql.Do(graphql.Params{
			Schema: *schema, RequestString: c.query, PlanCache: cache,
			ValidationRules: []graphql.ValidationRuleFn{graphql.NoDeprecatedRule},
		})
		if len(result.Errors) != c.errs {
			t.Errorf("%s: got %v", c.query, result.Errors)
		}
	}
}
