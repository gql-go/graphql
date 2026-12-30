package unit_test

import (
	"math"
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

func TestFindSchemaChangesEdgeCases(t *testing.T) {
	// Root rename, non-null input field losing default, explicit null defaults,
	// field arg kind change, interface changes, and directive arg default ignored.
	old := buildChangeTestSchema(t, `
		directive @tag(level: Int = 1) on FIELD
		interface Base { id: ID! }
		interface Node implements Base { id: ID! }
		input Filter { req: Int! = 1, opt: String = null }
		type Query {
			a(x: String, y: String = null, filter: Filter): Int
			node: Node
		}
	`)
	next := buildChangeTestSchema(t, `
		directive @tag(level: Int = 2) on FIELD
		schema { query: RootQuery }
		interface Base { id: ID! }
		interface Node { id: ID! }
		input Filter { req: Int!, opt: String = "a" }
		type RootQuery {
			a(x: Int, y: String = "b", filter: Filter): Int
			node: Node
		}
	`)
	breaking := graphql.FindBreakingChanges(old, next)
	for _, want := range []struct {
		kind graphql.SchemaChangeKind
		part string
	}{
		{graphql.SchemaRootTypeChanged, "query root changed from Query to RootQuery"},
		{graphql.SchemaRequiredInputFieldAdded, "Filter.req became required"},
		{graphql.SchemaImplementedInterfaceRemoved, "Node no longer implements Base"},
	} {
		if !containsSchemaChange(breaking, want.kind, want.part) {
			t.Errorf("missing breaking change %s mentioning %q in %+v", want.kind, want.part, breaking)
		}
	}
	dangerous := graphql.FindDangerousChanges(old, next)
	if !containsSchemaChange(dangerous, graphql.SchemaInputFieldDefaultValueChange, `Filter.opt changed from null to "a"`) {
		t.Errorf("missing explicit null input default change in %+v", dangerous)
	}
	if containsSchemaChange(dangerous, graphql.SchemaArgDefaultValueChange, "@tag") {
		t.Errorf("directive arg default change should not emit ARG_DEFAULT_VALUE_CHANGE: %+v", dangerous)
	}

	// Regular field arg changed kind + programmatic directive duplicate/unsorted locations + NaN fallback default.
	progOld, err := graphql.NewSchema(graphql.SchemaConfig{
		AllowInvalidDefaultValues: true,
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": {
					Type: graphql.Int,
					Args: graphql.FieldConfigArgument{
						"a": {Type: graphql.String},
						"n": {Type: graphql.Float, DefaultValue: math.NaN()},
					},
				},
			},
		}),
		Directives: []*graphql.Directive{
			graphql.NewDirective(graphql.DirectiveConfig{
				Name:      "dup",
				Locations: []string{graphql.DirectiveLocationObject, graphql.DirectiveLocationField, graphql.DirectiveLocationField},
			}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	progNext, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": {
					Type: graphql.Int,
					Args: graphql.FieldConfigArgument{
						"a": {Type: graphql.Int},
						"n": {Type: graphql.Float, DefaultValue: 1.5},
					},
				},
			},
		}),
		Directives: []*graphql.Directive{
			graphql.NewDirective(graphql.DirectiveConfig{
				Name:      "dup",
				Locations: []string{graphql.DirectiveLocationQuery},
			}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	progBreaking := graphql.FindBreakingChanges(progOld, progNext)
	if !containsSchemaChange(progBreaking, graphql.SchemaArgChangedKind, "Query.f(a:)") {
		t.Errorf("missing arg kind change in %+v", progBreaking)
	}
	var locDescs []string
	for _, c := range progBreaking {
		if c.Kind == graphql.SchemaDirectiveLocationRemoved {
			locDescs = append(locDescs, c.Description)
		}
	}
	wantLocs := []string{
		"Location FIELD was removed from directive @dup.",
		"Location OBJECT was removed from directive @dup.",
	}
	if !slices.Equal(locDescs, wantLocs) {
		t.Fatalf("removed directive locations: got %v, want %v", locDescs, wantLocs)
	}
	progDangerous := graphql.FindDangerousChanges(progOld, progNext)
	if !containsSchemaChange(progDangerous, graphql.SchemaArgDefaultValueChange, "from null to 1.5") {
		t.Errorf("expected NaN fallback default change in %+v", progDangerous)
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

// A default that PrintSchema leaves out because its type cannot represent it
// is still compared and shown as before, since execution uses it.
func TestFindDangerousChangesUnrepresentableDefault(t *testing.T) {
	type Dialect string
	type Clause struct {
		Dialect Dialect `json:"dialect,omitempty"`
	}
	type Required struct {
		Dialect Dialect `json:"dialect"`
		Name    *string `json:"name"`
	}
	color := graphql.NewEnum(graphql.EnumConfig{Name: "Color", Values: graphql.EnumValueConfigMap{
		"RED": {Value: 1},
	}})
	dialect := graphql.NewEnum(graphql.EnumConfig{Name: "Dialect", Values: graphql.EnumValueConfigMap{
		"POSTGRES": {Value: Dialect("postgres")},
	}})
	clause := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Clause", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: dialect},
	}})
	required := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Required", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect)},
		"name":    {Type: graphql.String},
	}})
	schema := func(typ graphql.Input, value interface{}) graphql.Schema {
		t.Helper()
		s, err := graphql.NewSchema(graphql.SchemaConfig{AllowInvalidDefaultValues: true, Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"f": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"a": {Type: typ, DefaultValue: value}},
			}},
		})})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	name := func() *string { s := "x"; return &s }

	for _, tc := range []struct {
		name      string
		typ       graphql.Input
		old, next interface{}
		want      string
	}{
		{"enumToEnum", color, 99, 98, "changed from 99 to 98"},
		{"validToUnknown", color, 1, 99, "changed from RED to 99"},
		{"unknownToValid", color, 99, 1, "changed from 99 to RED"},
		{"emptyString", dialect, Dialect(""), Dialect("mysql"), `changed from "" to "mysql"`},
		{"nestedField", clause, Clause{}, Clause{Dialect: "mysql"}, `changed from {dialect: ""} to {dialect: "mysql"}`},
		{"structWithPointer", required, Required{Name: name()}, Required{Name: name()}, ""},
		{"map", required, map[string]interface{}{"dialect": Dialect(""), "name": name()}, map[string]interface{}{"dialect": Dialect(""), "name": name()}, ""},
		{"unchanged", color, 99, 99, ""},
	} {
		changes := graphql.FindDangerousChanges(schema(tc.typ, tc.old), schema(tc.typ, tc.next))
		if tc.want == "" {
			if len(changes) != 0 {
				t.Errorf("%s: changes = %+v, want none", tc.name, changes)
			}
			continue
		}
		if len(changes) != 1 || !containsSchemaChange(changes, graphql.SchemaArgDefaultValueChange, tc.want) {
			t.Errorf("%s: changes = %+v, want %q", tc.name, changes, tc.want)
		}
	}
}
