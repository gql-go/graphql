package unit_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
	"github.com/gql-go/graphql/testutil"
)

// An application may build a rule of the library and call or replace its
// visit functions, each where NamedVisitFuncs has it.
func TestLibraryRule_VisitFuncsCanBeWrapped(t *testing.T) {
	var fields []string
	wrapped := func(context *graphql.ValidationContext) *graphql.ValidationRuleInstance {
		instance := graphql.FieldsOnCorrectTypeRule(context)
		funcs := instance.VisitorOpts.KindFuncMap[kinds.Field]
		check := funcs.Kind
		funcs.Kind = func(p visitor.VisitFuncParams) (string, interface{}) {
			fields = append(fields, p.Node.(*ast.Field).Name.Value)
			return check(p)
		}
		instance.VisitorOpts.KindFuncMap[kinds.Field] = funcs
		return instance
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ dog { name unknown } }`})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateDocument(testutil.TestSchema, doc, []graphql.ValidationRuleFn{wrapped})
	if len(result.Errors) != 1 || len(fields) != 3 {
		t.Errorf("errors = %v, fields = %v; want one error and three fields", result.Errors, fields)
	}

	arguments := graphql.ProvidedNonNullArgumentsRule(graphql.NewValidationContext(testutil.TestSchema, doc, nil)).VisitorOpts.KindFuncMap
	if funcs := arguments[kinds.Field]; funcs.Leave == nil || funcs.Kind != nil || funcs.Enter != nil {
		t.Errorf("the rule on required arguments has other functions than Leave for a field")
	}
}
