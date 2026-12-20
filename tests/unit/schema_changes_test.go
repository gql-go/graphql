package unit_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

func TestFindSchemaChanges(t *testing.T) {
	old := buildChangeTestSchema(t, `
		directive @tag(value: String, gone: Int) repeatable on FIELD | OBJECT
		directive @gone on FIELD
		interface Node { id: ID! }
		type A implements Node { id: ID! }
		type B { id: ID! }
		union Media = A
		enum Format { PAPER OLD }
		input Filter { count: Int, lost: Int }
		input Choice { a: Int, b: Int }
		scalar Replaced
		type Removed { x: Int }
		type Query {
			book(filter: Filter, old: Int, format: Format = OLD, need: Int! = 1): [Media!]!
			old: Boolean
			choice(value: Choice): Replaced
		}
	`)
	next := buildChangeTestSchema(t, `
		directive @tag(value: Int, added: Boolean!) on FIELD
		interface Node { id: ID! }
		type A { id: ID! }
		type B implements Node { id: ID! }
		union Media = B
		enum Format { PAPER NEW }
		input Filter { count: Int!, added: String!, optional: String }
		input Choice @oneOf { a: Int, b: Int }
		enum Replaced { VALUE }
		type Query {
			book(filter: Filter, format: Format = NEW, need: Int!, now: Int!, also: String): [Media]!
			choice(value: Choice): Replaced
		}
	`)
	breaking := graphql.FindBreakingChanges(old, next)
	dangerous := graphql.FindDangerousChanges(old, next)
	for _, want := range []struct {
		kind graphql.SchemaChangeKind
		part string
	}{
		{graphql.SchemaTypeRemoved, "Removed"},
		{graphql.SchemaTypeChangedKind, "Replaced"},
		{graphql.SchemaTypeRemovedFromUnion, "A"},
		{graphql.SchemaValueRemovedFromEnum, "OLD"},
		{graphql.SchemaRequiredInputFieldAdded, "Filter.added"},
		{graphql.SchemaInputObjectBecameOneOf, "Choice"},
		{graphql.SchemaImplementedInterfaceRemoved, "implements Node"},
		{graphql.SchemaFieldRemoved, "Query.old"},
		{graphql.SchemaFieldRemoved, "Filter.lost"},
		{graphql.SchemaFieldChangedKind, "Query.book"},
		{graphql.SchemaFieldChangedKind, "Filter.count"},
		{graphql.SchemaRequiredArgAdded, "Query.book(now:)"},
		{graphql.SchemaRequiredArgAdded, "Query.book(need:)"},
		{graphql.SchemaArgRemoved, "Query.book(old:)"},
		{graphql.SchemaDirectiveRemoved, "@gone"},
		{graphql.SchemaDirectiveArgRemoved, "@tag(gone:)"},
		{graphql.SchemaDirectiveArgChangedKind, "@tag(value:)"},
		{graphql.SchemaRequiredDirectiveArgAdded, "@tag(added:)"},
		{graphql.SchemaDirectiveRepeatableRemoved, "@tag"},
		{graphql.SchemaDirectiveLocationRemoved, "OBJECT"},
	} {
		if !containsSchemaChange(breaking, want.kind, want.part) {
			t.Errorf("missing breaking change %s mentioning %s in %+v", want.kind, want.part, breaking)
		}
	}
	for _, want := range []struct {
		kind graphql.SchemaChangeKind
		part string
	}{
		{graphql.SchemaTypeAddedToUnion, "B"},
		{graphql.SchemaValueAddedToEnum, "NEW"},
		{graphql.SchemaOptionalInputFieldAdded, "Filter.optional"},
		{graphql.SchemaOptionalArgAdded, "Query.book(also:)"},
		{graphql.SchemaImplementedInterfaceAdded, "B now implements Node"},
		{graphql.SchemaArgDefaultValueChange, "from OLD to NEW"},
	} {
		if !containsSchemaChange(dangerous, want.kind, want.part) {
			t.Errorf("missing dangerous change %s mentioning %s in %+v", want.kind, want.part, dangerous)
		}
	}
	if !slices.Equal(breaking, graphql.FindBreakingChanges(old, next)) ||
		!slices.Equal(dangerous, graphql.FindDangerousChanges(old, next)) {
		t.Fatal("the order of changes is not deterministic")
	}
}

func TestFindSchemaChangesCompatibleTypesAndDefaults(t *testing.T) {
	old := buildChangeTestSchema(t, `
		input Filter { a: Int, b: Int, c: Int = 1 }
		type Query { items(names: [String!]!, filter: Filter = { b: 2, a: 1 }): [Int] }
	`)
	next := buildChangeTestSchema(t, `
		input Filter { a: Int, b: Int, c: Int = 2 }
		type Query { items(names: [String], filter: Filter = { a: 1, c: 1, b: 2 }): [Int!]! }
	`)
	if got := graphql.FindBreakingChanges(old, next); len(got) != 0 {
		t.Errorf("unexpected breaking changes: %+v", got)
	}
	got := graphql.FindDangerousChanges(old, next)
	if len(got) != 1 || !containsSchemaChange(got, graphql.SchemaInputFieldDefaultValueChange, "Filter.c changed from 1 to 2") {
		t.Errorf("unexpected dangerous changes: %+v", got)
	}
}

func TestFindSchemaChangesRootAndNullableArguments(t *testing.T) {
	old := buildChangeTestSchema(t, `
		type Query { x(value: String = null): Int }
		type Mutation { change: Int }
	`)
	next := buildChangeTestSchema(t, `
		schema { query: Query }
		type Query { x(value: String): Int }
		type Mutation { change: Int }
	`)
	breaking := graphql.FindBreakingChanges(old, next)
	if len(breaking) != 1 || !containsSchemaChange(breaking, graphql.SchemaRootTypeChanged, "mutation") {
		t.Errorf("unexpected breaking changes: %+v", breaking)
	}
	dangerous := graphql.FindDangerousChanges(old, next)
	if len(dangerous) != 1 || !containsSchemaChange(dangerous, graphql.SchemaArgDefaultValueChange, "Query.x(value:)") {
		t.Errorf("unexpected dangerous changes: %+v", dangerous)
	}
}

func TestFindSchemaChangesAddedDefault(t *testing.T) {
	old := buildChangeTestSchema(t, `type Query { x(limit: Int): Int }`)
	next := buildChangeTestSchema(t, `type Query { x(limit: Int = 10): Int }`)
	changes := graphql.FindDangerousChanges(old, next)
	if len(changes) != 1 || !containsSchemaChange(changes, graphql.SchemaArgDefaultValueChange, "set to 10") {
		t.Errorf("unexpected dangerous changes: %+v", changes)
	}
}

func buildChangeTestSchema(t *testing.T, sdl string) graphql.Schema {
	t.Helper()
	schema, err := graphql.BuildSchema(sdl, graphql.BuildSchemaOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func containsSchemaChange(changes []graphql.SchemaChange, kind graphql.SchemaChangeKind, part string) bool {
	return slices.ContainsFunc(changes, func(change graphql.SchemaChange) bool {
		return change.Kind == kind && strings.Contains(change.Description, part)
	})
}
