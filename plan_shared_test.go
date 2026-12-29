package graphql_test

import (
	"fmt"
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

// sharedPlanSchema has a type that reaches itself, through an object field and
// through one of an interface type. calls counts the resolvers that ran.
func sharedPlanSchema(t *testing.T, calls *int) graphql.Schema {
	t.Helper()
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}})
	next := func(graphql.ResolveParams) (interface{}, error) {
		*calls++
		return 1, nil
	}
	var book *graphql.Object
	book = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Interfaces: []*graphql.Interface{node},
		IsTypeOf:   func(graphql.IsTypeOfParams) bool { return true },
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id":    &graphql.Field{Type: graphql.ID, Resolve: next},
				"title": &graphql.Field{Type: graphql.String, Resolve: next},
				"next":  &graphql.Field{Type: book, Resolve: next},
				"node":  &graphql.Field{Type: node, Resolve: next},
				"nodes": &graphql.Field{Type: graphql.NewList(node), Resolve: func(graphql.ResolveParams) (interface{}, error) { return make([]int, 20), nil }},
				"none":  &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, nil }},
			}
		}),
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"book": &graphql.Field{Type: book, Resolve: next}}}),
		Types: []graphql.Type{book},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func executeText(t *testing.T, schema graphql.Schema, query string, variables map[string]interface{}) *graphql.Result {
	t.Helper()
	document, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	return graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document, Args: variables})
}

// Selections that are planned once give what they give when each spread has
// its own copy of the fragment.
func TestPlanSharesRepeatedFragments(t *testing.T) {
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	random := rand.New(rand.NewSource(1))
	for round := 0; round < 200; round++ {
		const levels = 5
		// bodies[i] spreads only fragments after i.
		var bodies [levels][]string
		for i := range bodies {
			for n := 1 + random.Intn(4); n > 0; n-- {
				inner := "id"
				if i+1 < levels {
					inner = fmt.Sprintf("...F%d", i+1+random.Intn(levels-i-1))
					if random.Intn(3) == 0 {
						inner += fmt.Sprintf(" title ...F%d", i+1+random.Intn(levels-i-1))
					}
				}
				alias := string("abc"[random.Intn(3)])
				directive := []string{"", "", " @include(if: $x)", " @skip(if: $x)"}[random.Intn(4)]
				bodies[i] = append(bodies[i], []string{
					alias + ": next" + directive + " { " + inner + " }",
					"n" + alias + ": node" + directive + " { ... on Book { " + inner + " } }",
					"next { " + alias + ": next { " + inner + " } }",
					inner + directive,
					"... on Book" + directive + " { " + inner + " }",
				}[random.Intn(5)])
			}
		}
		expand := func(text string) string {
			for i := range bodies {
				text = strings.ReplaceAll(text, fmt.Sprintf("...F%d @", i), fmt.Sprintf("... on Book @F%d@", i))
				text = strings.ReplaceAll(text, fmt.Sprintf("...F%d", i), "... on Book { "+strings.Join(bodies[i], " ")+" }")
				if marker := fmt.Sprintf("@F%d@", i); strings.Contains(text, marker) {
					parts := strings.Split(text, marker)
					for k := 1; k < len(parts); k++ {
						end := strings.Index(parts[k], ")") + 1
						parts[k] = "@" + parts[k][:end] + " { " + strings.Join(bodies[i], " ") + " }" + parts[k][end:]
					}
					text = strings.Join(parts, "")
				}
			}
			return text
		}
		operation := "query Q($x: Boolean!) { book { x: next { ...F0 } y: next { ...F0 } z: node { ... on Book { ...F0 } } } }"
		query := operation
		for i, body := range bodies {
			query += fmt.Sprintf(" fragment F%d on Book { %s }", i, strings.Join(body, " "))
		}
		for _, x := range []bool{true, false} {
			variables := map[string]interface{}{"x": x}
			got := executeText(t, schema, query, variables)
			want := executeText(t, schema, expand(operation), variables)
			if len(got.Errors) > 0 || len(want.Errors) > 0 || !reflect.DeepEqual(got.Data, want.Data) {
				t.Fatalf("round %d, x = %v\n%s\ngot  %v %v\nwant %v %v", round, x, query, got.Data, got.Errors, want.Data, want.Errors)
			}
		}
	}
}

// A plan made near the root is not used where its selections would go past
// the depth limit, below object fields and below fields of an interface.
func TestPlanSharedSelectionsKeepTheDepthLimit(t *testing.T) {
	chain := func(prefix, field string, from, to int, last string) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			inner := fmt.Sprintf("...%s%d", prefix, i+1)
			if i+1 == to {
				inner = last
			}
			fmt.Fprintf(&b, " fragment %s%d on Book { %s { ... on Book { %s } } }", prefix, i, field, inner)
		}
		return b.String()
	}
	for _, field := range []string{"next", "node"} {
		for _, c := range []struct {
			levels int
			errors int
		}{{1200, 1}, {300, 0}} {
			calls := 0
			schema := sharedPlanSchema(t, &calls)
			// Shared is planned at the root, twice, then at the end of Long.
			query := "{ book { a: next { ...Shared } b: next { ...Shared } c: next { ...Long0 } } } fragment Shared on Book { next { ...Shared0 } }" +
				chain("Shared", field, 0, c.levels/2, "id") + chain("Long", "next", 0, c.levels/2, "...Shared")
			r := executeText(t, schema, query, nil)
			if len(r.Errors) != c.errors {
				t.Fatalf("%s, %d levels: %d errors, want %d: %.300v", field, c.levels, len(r.Errors), c.errors, r.Errors)
			}
			if c.errors > 0 && !strings.HasPrefix(r.Errors[0].Message, "Operation is nested deeper than 1000 levels") {
				t.Errorf("%s: got %v", field, r.Errors)
			}
			if c.errors > 0 && field == "next" && (calls > 0 || r.Data != nil) {
				t.Errorf("%s: %d resolvers ran", field, calls)
			}
		}
	}
}

// manySelections has 2^k sets of fragments to merge, one for each path of k
// aliases, so that no two paths select the same.
func manySelections(k int, field string) string {
	var b strings.Builder
	link := func(alias, inner string) string { return alias + ": " + field + " { ... on Book { " + inner + " } } " }
	for i := 0; i < k; i++ {
		set := fmt.Sprintf("...S%d", i+1)
		fmt.Fprintf(&b, " fragment S%d on Book { %s%s}", i, link("a", set+fmt.Sprintf(" ...Q%dx0", i+1)), link("b", set))
		for j := 0; j < i; j++ {
			q := fmt.Sprintf("...Q%dx%d", i+1, j+1)
			fmt.Fprintf(&b, " fragment Q%dx%d on Book { %s%s}", i, j, link("a", q), link("b", q))
		}
	}
	fmt.Fprintf(&b, " fragment S%d on Book { id }", k)
	for j := 0; j < k; j++ {
		fmt.Fprintf(&b, " fragment Q%dx%d on Book { id }", k, j)
	}
	return b.String()
}

func TestPlanLimitsTheSelectionsOfRepeatedFragments(t *testing.T) {
	const message = "Repeated fragments add more than 100000 fields and fragments to the operation; it is too costly to plan."
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	r := executeText(t, schema, "{ book { ...S0 } }"+manySelections(14, "next"), nil)
	if len(r.Errors) != 1 || r.Errors[0].Message != message || len(r.Errors[0].Locations) != 1 || r.Data != nil || calls != 0 {
		t.Errorf("%d resolvers ran, got %.300v", calls, r.Errors)
	}
	// What is planned before and during execution counts together.
	concrete := strings.NewReplacer("...S", "...TS", "...Q", "...TQ", "fragment S", "fragment TS", "fragment Q", "fragment TQ").Replace(manySelections(11, "none"))
	for query, limited := range map[string]bool{
		"{ book { none { ...TS0 } } }" + concrete:                                                             false,
		"{ book { node { ... on Book { ...S0 } } } }" + manySelections(11, "none"):                            false,
		"{ book { none { ...TS0 } node { ... on Book { ...S0 } } } }" + concrete + manySelections(11, "none"): true,
	} {
		if r := executeText(t, schema, query, nil); (len(r.Errors) > 0) != limited {
			t.Errorf("%.60s: %d errors, limited %v", query, len(r.Errors), limited)
		}
	}
	calls = 0
	// Below a field of an interface type, it is an error of that field.
	r = executeText(t, schema, "{ book { node { ... on Book { ...S0 } } } }"+manySelections(14, "next"), nil)
	if len(r.Errors) != 1 || r.Errors[0].Message != message || !reflect.DeepEqual(r.Errors[0].Path, []interface{}{"book", "node"}) {
		t.Errorf("below an interface: got %.300v", r.Errors)
	}
	if r = executeText(t, schema, "{ book { ...S0 } }"+manySelections(6, "next"), nil); len(r.Errors) != 0 {
		t.Errorf("below the limit: %.300v", r.Errors)
	}
	// A document that repeats no fragment is not limited.
	document, err := parser.Parse(parser.ParseParams{Source: "{ book { " + strings.Repeat("id title ", 60000) + "} }"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphql.PlanQuery(&schema, document, ""); err != nil {
		t.Errorf("without repeated fragments: %v", err)
	}
}

// Four times the levels of fragments that spread the next one more than once
// allocate about four times as much.
func TestPlanningOfNestedFragmentsCostIsLinear(t *testing.T) {
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	parts := func(n int, part func(i int) string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString(part(i))
		}
		return b.String()
	}
	for _, test := range []struct {
		name     string
		document func(n int) string
	}{
		{"nested twice in the one before", func(n int) string {
			return "{ book { ...F0 } }" + parts(n, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { a: next { ...F%d } b: next { ...F%d } }", i, i+1, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { id }", n)
		}},
		{"nested at two depths in the one before", func(n int) string {
			return "{ book { ...F0 } }" + parts(n/2, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { a: next { ...F%d } b: next { next { ...F%d } } }", i, i+1, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { id }", n/2)
		}},
		{"nested at two depths above a field of an interface type", func(n int) string {
			return "{ book { ...F0 } }" + parts(n/2, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { a: next { ...F%d } b: next { next { ...F%d } } }", i, i+1, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { node { id } }", n/2)
		}},
		{"below many aliases", func(n int) string {
			return "{ book {" + parts(n, func(i int) string {
				return fmt.Sprintf(" a%d: next { ...F } b%d: next { ...F }", i, i)
			}) + " } } fragment F on Book {" + parts(n, func(i int) string { return fmt.Sprintf(" i%d: id", i) }) + " }"
		}},
		{"nested through two others", func(n int) string {
			return "{ book { ...F0 } }" + parts(n/2, func(i int) string {
				return fmt.Sprintf(" fragment F%d on Book { ...A%d ...B%d } fragment A%d on Book { a: next { ...F%d } } fragment B%d on Book { b: next { ...F%d } }", i, i, i, i, i+1, i, i+1)
			}) + fmt.Sprintf(" fragment F%d on Book { id }", n/2)
		}},
	} {
		allocated := func(n int) uint64 {
			document := testutil.TestParse(t, test.document(n))
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := graphql.PlanQuery(&schema, document, "")
			runtime.ReadMemStats(&after)
			if err != nil {
				t.Fatalf("%s: %v", test.name, err)
			}
			return after.TotalAlloc - before.TotalAlloc
		}
		small, large := allocated(100), allocated(400)
		if large > 7*small {
			t.Errorf("%s: %d bytes for size 100, %d for 400", test.name, small, large)
		}
	}
}

// Planning below fields of an interface type, during execution, is limited for
// the whole request: over several fields, over the values of a list, and the
// same when an earlier request made the plans.
func TestPlanLimitsAbstractFieldsByRequest(t *testing.T) {
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	// Each family has tens of thousands of selections, which no other shares.
	query := func(families int) string {
		operation, fragments := "", ""
		for i := 0; i < families; i++ {
			name := fmt.Sprintf("P%d", i)
			operation += " " + name + ": node { ...N" + name + " }"
			fragments += " fragment N" + name + " on Book { none { ..." + name + "S0 } }" + strings.NewReplacer(
				"...S", "..."+name+"S", "...Q", "..."+name+"Q", "fragment S", "fragment "+name+"S", "fragment Q", "fragment "+name+"Q",
			).Replace(manySelections(10, "none"))
		}
		return "{ book {" + operation + " } }" + fragments
	}
	for families, limited := range map[int]bool{1: false, 2: false, 8: true} {
		document, err := parser.Parse(parser.ParseParams{Source: query(families)})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := graphql.PlanQuery(&schema, document, "")
		if err != nil {
			t.Fatal(err)
		}
		first := 0
		for run := 1; run <= 3; run++ {
			r := graphql.ExecutePlan(plan, graphql.ExecuteParams{Schema: schema})
			if run == 1 {
				first = len(r.Errors)
			}
			if len(r.Errors) != first || (first > 0) != limited || first == families {
				t.Errorf("%d families, run %d: %d errors, and %d in the first run", families, run, len(r.Errors), first)
			}
		}
	}
	allocated := func(field, selections string) uint64 {
		document, err := parser.Parse(parser.ParseParams{Source: "{ book { " + field + " { ... on Book {" + selections})
		if err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		r := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document})
		runtime.ReadMemStats(&after)
		if len(r.Errors) == 0 {
			t.Errorf("%s: no errors", field)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	// The first value goes past a limit, and the others do not plan again.
	tooDeep := strings.Repeat(" id title", 3000) + " none { ...D0 } } } } }"
	for i := 0; i < 1100; i++ {
		tooDeep += fmt.Sprintf(" fragment D%d on Book { none { ...D%d } }", i, i+1)
	}
	for name, selections := range map[string]string{
		"too many selections": " none { ...S0 } } } } }" + manySelections(14, "none"),
		"too deep":            tooDeep + " fragment D1100 on Book { id }",
	} {
		if one, many := allocated("node", selections), allocated("nodes", selections); many > 2*one {
			t.Errorf("%s: %d bytes for one value, %d for a list of 20", name, one, many)
		}
	}
}

// The names that planning looks up each time count by their length, once a
// fragment is repeated, and none does before.
func TestPlanCountsLongNames(t *testing.T) {
	calls := 0
	schema := sharedPlanSchema(t, &calls)
	long := strings.Repeat("a", 40000)
	repeated := manySelections(9, "none")
	last := " fragment S9 on Book { id }"
	if !strings.Contains(repeated, last) {
		t.Fatal("the last fragment is not as expected")
	}
	for name, fragment := range map[string]string{
		"alias":              " fragment S9 on Book { " + long + ": id }",
		"field":              " fragment S9 on Book { x: " + long + " }",
		"only fragment":      " fragment S9 on Book { none { ..." + long + " } } fragment " + long + " on Book { id }",
		"directive argument": " fragment S9 on Book { id @skip(if: false, " + long + ": 1) }",
		"directive variable": " fragment S9 on Book { id @skip(if: $" + long + ") }",
	} {
		r := executeText(t, schema, "{ book { ...S0 } }"+strings.Replace(repeated, last, fragment, 1), nil)
		if len(r.Errors) != 1 || !strings.HasPrefix(r.Errors[0].Message, "Repeated fragments add more than 100000") {
			t.Errorf("%s: got %.200v", name, r.Errors)
		}
	}
	// What a fragment that does not apply selects is not planned, or counted.
	other := " fragment S9 on Query { id }"
	r := executeText(t, schema, "{ book { ...S0 } }"+strings.Replace(repeated, last, strings.Replace(other, "id", long+": id", 1), 1), nil)
	if len(r.Errors) > 0 {
		t.Errorf("a fragment that does not apply: got %.200v", r.Errors)
	}
	// Without repeated fragments, also below a field of an interface type.
	object := strings.Repeat("A", 250)
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}}})
	item := graphql.NewObject(graphql.ObjectConfig{
		Name: object, Interfaces: []*graphql.Interface{node}, Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.ID}},
		IsTypeOf: func(graphql.IsTypeOfParams) bool { return true },
	})
	named, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"node": &graphql.Field{Type: node, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return map[string]interface{}{"id": "1"}, nil
		}}}}),
		Types: []graphql.Type{item},
	})
	if err != nil {
		t.Fatal(err)
	}
	r = graphql.Do(graphql.Params{Schema: named, RequestString: "{ node { ...F ... on " + object + " { " + strings.ToLower(object) + ": id } } } fragment F on " + object + " { id }"})
	if len(r.Errors) > 0 {
		t.Errorf("without repeated fragments: %.200v", r.Errors)
	}
}

// Arguments with a long name, or the long name of a variable, are coerced once
// for a field that is planned in many places.
func TestPlanCoercesArgumentsWithLongNamesOnce(t *testing.T) {
	long := strings.Repeat("a", 100)
	parsed := 0
	number := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Number",
		Serialize:  func(value interface{}) interface{} { return value },
		ParseValue: func(value interface{}) interface{} { return value },
		ParseLiteral: func(value ast.Value) interface{} {
			parsed++
			return 1
		},
	})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"price": &graphql.Field{Type: graphql.Int, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }, Args: graphql.FieldConfigArgument{long: &graphql.ArgumentConfig{Type: number}, "a": &graphql.ArgumentConfig{Type: number}, "b": &graphql.ArgumentConfig{Type: number}}},
	}})
	book.AddFieldConfig("next", &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: book})
	if err != nil {
		t.Fatal(err)
	}
	for operation, arguments := range map[string]string{
		"":                               long + ": 1",
		"query ($" + long + ": Number) ": "a: 1, b: $" + long,
	} {
		parsed = 0
		r := executeText(t, schema, operation+"{ a: next { x: __typename ...F } b: next { y: __typename ...F } c: next { z: __typename ...F } } fragment F on Book { price("+arguments+") }", map[string]interface{}{long: 1})
		if len(r.Errors) > 0 || parsed != 1 {
			t.Errorf("%.20s: parsed the literal %d times, want once: %v", arguments, parsed, r.Errors)
		}
	}
}
