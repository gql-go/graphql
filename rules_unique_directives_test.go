package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/testutil"
)

// Ported from graphql-js's UniqueDirectivesPerLocationRule-test.

// uniqueDirectivesSchema has the directives of graphql-js's test schema for
// this rule.
func uniqueDirectivesSchema(t *testing.T) *graphql.Schema {
	t.Helper()
	locations := []string{graphql.DirectiveLocationField, graphql.DirectiveLocationFragmentDefinition}
	directives := append([]*graphql.Directive{}, graphql.SpecifiedDirectives...)
	for _, name := range []string{"directive", "directiveA", "directiveB"} {
		directives = append(directives, graphql.NewDirective(graphql.DirectiveConfig{Name: name, Locations: locations}))
	}
	directives = append(directives, graphql.NewDirective(graphql.DirectiveConfig{Name: "repeatable", Locations: locations, IsRepeatable: true}))
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:      graphql.NewObject(graphql.ObjectConfig{Name: "Type", Fields: graphql.Fields{"field": {Type: graphql.String}}}),
		Directives: directives,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

func expectUniqueDirectivesPass(t *testing.T, document string) {
	t.Helper()
	testutil.ExpectPassesRuleWithSchema(t, uniqueDirectivesSchema(t), graphql.UniqueDirectivesPerLocationRule, document)
}

func expectUniqueDirectivesFail(t *testing.T, document string, errs []gqlerrors.FormattedError) {
	t.Helper()
	testutil.ExpectFailsRuleWithSchema(t, uniqueDirectivesSchema(t), graphql.UniqueDirectivesPerLocationRule, document, errs)
}

func duplicateDirective(name string, locs ...int) gqlerrors.FormattedError {
	return testutil.RuleError(`The directive "@`+name+`" can only be used once at this location.`, locs...)
}

func TestValidate_UniqueDirectivesPerLocation_NoDirectives(t *testing.T) {
	expectUniqueDirectivesPass(t, `
      fragment Test on Type {
        field
      }
    `)
}

func TestValidate_UniqueDirectivesPerLocation_UniqueDirectivesInDifferentLocations(t *testing.T) {
	expectUniqueDirectivesPass(t, `
      fragment Test on Type @directiveA {
        field @directiveB
      }
    `)
}

func TestValidate_UniqueDirectivesPerLocation_UniqueDirectivesInSameLocations(t *testing.T) {
	expectUniqueDirectivesPass(t, `
      fragment Test on Type @directiveA @directiveB {
        field @directiveA @directiveB
      }
    `)
}

func TestValidate_UniqueDirectivesPerLocation_SameDirectivesInDifferentLocations(t *testing.T) {
	expectUniqueDirectivesPass(t, `
      fragment Test on Type @directiveA {
        field @directiveA
      }
    `)
}

func TestValidate_UniqueDirectivesPerLocation_SameDirectivesInSimilarLocations(t *testing.T) {
	expectUniqueDirectivesPass(t, `
      fragment Test on Type {
        field @directive
        field @directive
      }
    `)
}

func TestValidate_UniqueDirectivesPerLocation_UnknownDirectivesMustBeIgnored(t *testing.T) {
	expectUniqueDirectivesPass(t, `
      type Test @unknown @unknown {
        field: String! @unknown @unknown
      }

      extend type Test @unknown {
        anotherField: String!
      }
    `)
}

func TestValidate_UniqueDirectivesPerLocation_DuplicateDirectivesInOneLocation(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      fragment Test on Type {
        field @directive @directive
      }
    `, []gqlerrors.FormattedError{
		duplicateDirective("directive", 3, 15, 3, 26),
	})
}

func TestValidate_UniqueDirectivesPerLocation_ManyDuplicateDirectivesInOneLocation(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      fragment Test on Type {
        field @directive @directive @directive
      }
    `, []gqlerrors.FormattedError{
		duplicateDirective("directive", 3, 15, 3, 26),
		duplicateDirective("directive", 3, 15, 3, 37),
	})
}

func TestValidate_UniqueDirectivesPerLocation_DifferentDuplicateDirectivesInOneLocation(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      fragment Test on Type {
        field @directiveA @directiveB @directiveA @directiveB
      }
    `, []gqlerrors.FormattedError{
		duplicateDirective("directiveA", 3, 15, 3, 39),
		duplicateDirective("directiveB", 3, 27, 3, 51),
	})
}

func TestValidate_UniqueDirectivesPerLocation_DuplicateDirectivesInManyLocations(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      fragment Test on Type @directive @directive {
        field @directive @directive
      }
    `, []gqlerrors.FormattedError{
		duplicateDirective("directive", 2, 29, 2, 40),
		duplicateDirective("directive", 3, 15, 3, 26),
	})
}

// The built-in directives are not repeatable either.
func TestValidate_UniqueDirectivesPerLocation_DuplicateBuiltInDirective(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      {
        field @include(if: true) @include(if: false)
      }
    `, []gqlerrors.FormattedError{
		duplicateDirective("include", 3, 15, 3, 34),
	})
}

// graphql-js's test covers the extensions of every kind of type and of the
// schema; this library parses extensions of object types only, and types
// with a field list only.
func TestValidate_UniqueDirectivesPerLocation_DuplicateDirectivesOnSDLDefinitions(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      directive @nonRepeatable on
        SCHEMA | SCALAR | OBJECT | INTERFACE | UNION | INPUT_OBJECT | ENUM

      schema @nonRepeatable @nonRepeatable { query: Dummy }

      scalar TestScalar @nonRepeatable @nonRepeatable
      type TestObject @nonRepeatable @nonRepeatable { f: Int }
      interface TestInterface @nonRepeatable @nonRepeatable { f: Int }
      union TestUnion @nonRepeatable @nonRepeatable = TestObject
      input TestInput @nonRepeatable @nonRepeatable { f: Int }
      enum TestEnum @nonRepeatable @nonRepeatable { A }
    `, []gqlerrors.FormattedError{
		duplicateDirective("nonRepeatable", 5, 14, 5, 29),
		duplicateDirective("nonRepeatable", 7, 25, 7, 40),
		duplicateDirective("nonRepeatable", 8, 23, 8, 38),
		duplicateDirective("nonRepeatable", 9, 31, 9, 46),
		duplicateDirective("nonRepeatable", 10, 23, 10, 38),
		duplicateDirective("nonRepeatable", 11, 23, 11, 38),
		duplicateDirective("nonRepeatable", 12, 21, 12, 36),
	})
}

// A type definition and its extension are one location.
func TestValidate_UniqueDirectivesPerLocation_DuplicateDirectivesBetweenDefinitionAndExtension(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      directive @nonRepeatable on OBJECT

      type TestObject @nonRepeatable { f: Int }
      extend type TestObject @nonRepeatable { g: Int }
    `, []gqlerrors.FormattedError{
		duplicateDirective("nonRepeatable", 4, 23, 5, 30),
	})
}

// Fields, arguments, input fields and enum values of a type definition are
// locations of their own.
func TestValidate_UniqueDirectivesPerLocation_DuplicateDirectivesInsideSDLDefinitions(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      directive @nonRepeatable on
        FIELD_DEFINITION | ARGUMENT_DEFINITION | INPUT_FIELD_DEFINITION | ENUM_VALUE

      type TestObject {
        f(a: Int @nonRepeatable @nonRepeatable): Int @nonRepeatable @nonRepeatable
        g: Int @nonRepeatable
      }
      input TestInput { f: Int @nonRepeatable @nonRepeatable }
      enum TestEnum { A @nonRepeatable @nonRepeatable B @nonRepeatable }
    `, []gqlerrors.FormattedError{
		duplicateDirective("nonRepeatable", 6, 18, 6, 33),
		duplicateDirective("nonRepeatable", 6, 54, 6, 69),
		duplicateDirective("nonRepeatable", 9, 32, 9, 47),
		duplicateDirective("nonRepeatable", 10, 25, 10, 40),
	})
}

func TestValidate_UniqueDirectivesPerLocation_RepeatableDirectivesInSameLocation(t *testing.T) {
	expectUniqueDirectivesPass(t, `
      fragment Test on Type @repeatable @repeatable {
        field @repeatable @repeatable
      }
    `)
}

// A directive the document declares repeatable may repeat in SDL, and one
// it declares without it may not.
func TestValidate_UniqueDirectivesPerLocation_RepeatableDirectivesInSDL(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      directive @tag repeatable on SCALAR | OBJECT
      directive @once on SCALAR

      scalar TestScalar @tag @tag @once @once
      type TestObject @tag { f: Int }
      extend type TestObject @tag { g: Int }
    `, []gqlerrors.FormattedError{
		duplicateDirective("once", 5, 35, 5, 41),
	})
}

// A document cannot make a directive of the schema repeatable by defining
// it again.
func TestValidate_UniqueDirectivesPerLocation_DocumentCannotRedefineSchemaDirective(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      directive @directive repeatable on FIELD

      {
        field @directive @directive
      }
    `, []gqlerrors.FormattedError{
		duplicateDirective("directive", 5, 15, 5, 26),
	})
}

// A variable definition is a location of its own.
func TestValidate_UniqueDirectivesPerLocation_DuplicateDirectivesOnVariableDefinition(t *testing.T) {
	expectUniqueDirectivesFail(t, `
      query ($a: Int @directive @directive, $b: Int @directive) {
        field
      }
    `, []gqlerrors.FormattedError{
		duplicateDirective("directive", 2, 22, 2, 33),
	})
}
