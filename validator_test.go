package graphql_test

import (
	"reflect"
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
