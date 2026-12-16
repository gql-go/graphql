package graphql

import (
	"fmt"
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
)

// overlapTestSchema has interfaces, a union, fields of the same name with
// different types and arguments, and lists and non-null types, so that random
// documents reach every kind of conflict.
func overlapTestSchema(t testing.TB) *Schema {
	t.Helper()
	pet := NewInterface(InterfaceConfig{
		Name: "Pet",
		Fields: Fields{
			"name": &Field{Type: String},
			"tag":  &Field{Type: String, Args: FieldConfigArgument{"x": &ArgumentConfig{Type: Int}}},
		},
	})
	var human, dog, cat *Object
	human = NewObject(ObjectConfig{Name: "Human", Fields: FieldsThunk(func() Fields {
		return Fields{
			"name":   &Field{Type: String},
			"size":   &Field{Type: Int},
			"friend": &Field{Type: human},
			"pets":   &Field{Type: NewList(pet)},
			"best":   &Field{Type: dog},
		}
	})})
	dog = NewObject(ObjectConfig{Name: "Dog", Interfaces: []*Interface{pet}, IsTypeOf: func(IsTypeOfParams) bool { return true }, Fields: FieldsThunk(func() Fields {
		return Fields{
			"name":  &Field{Type: String},
			"tag":   &Field{Type: String, Args: FieldConfigArgument{"x": &ArgumentConfig{Type: Int}}},
			"size":  &Field{Type: Int},
			"bark":  &Field{Type: NewNonNull(String)},
			"owner": &Field{Type: human},
			"kids":  &Field{Type: NewList(dog)},
		}
	})})
	cat = NewObject(ObjectConfig{Name: "Cat", Interfaces: []*Interface{pet}, IsTypeOf: func(IsTypeOfParams) bool { return true }, Fields: FieldsThunk(func() Fields {
		return Fields{
			"name":  &Field{Type: String},
			"tag":   &Field{Type: String, Args: FieldConfigArgument{"x": &ArgumentConfig{Type: Int}}},
			"size":  &Field{Type: String},
			"bark":  &Field{Type: String},
			"owner": &Field{Type: human},
			"kids":  &Field{Type: NewList(NewNonNull(cat))},
		}
	})})
	catOrDog := NewUnion(UnionConfig{Name: "CatOrDog", Types: []*Object{cat, dog}})
	schema, err := NewSchema(SchemaConfig{
		Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
			"pet":      &Field{Type: pet},
			"dog":      &Field{Type: dog},
			"cat":      &Field{Type: cat},
			"human":    &Field{Type: human},
			"catOrDog": &Field{Type: catOrDog},
		}}),
		Types: []Type{dog, cat},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

// overlapDocument writes a random document of a few fragments and one
// operation, made of the fields of the schema, with aliases chosen from a few
// names so that response names collide, arguments, inline fragments on
// possible types, and spreads of later fragments only, so that it has no
// cycle.
type overlapDocument struct {
	r      *rand.Rand
	schema *Schema
	// rare makes colliding aliases and differing arguments rare, so that
	// more documents reach the merged sub-selections before a conflict.
	rare      bool
	fragments []string // type condition of fragment Fi, as "Dog"
}

func (d *overlapDocument) selection(parent Type, depth int, fragmentFrom int) string {
	var s strings.Builder
	s.WriteString("{")
	n := 1 + d.r.Intn(4)
	for i := 0; i < n; i++ {
		switch k := d.r.Intn(10); {
		case k < 6:
			d.field(&s, parent, depth, fragmentFrom)
		case k < 8:
			types := d.possible(parent)
			t := types[d.r.Intn(len(types))]
			fmt.Fprintf(&s, " ... on %s %s", t.Name(), d.selection(t, depth, fragmentFrom))
		default:
			if fragmentFrom < len(d.fragments) {
				f := fragmentFrom + d.r.Intn(len(d.fragments)-fragmentFrom)
				fmt.Fprintf(&s, " ...F%d", f)
			} else {
				d.field(&s, parent, depth, fragmentFrom)
			}
		}
	}
	s.WriteString(" }")
	return s.String()
}

func (d *overlapDocument) field(s *strings.Builder, parent Type, depth, fragmentFrom int) {
	var fields FieldDefinitionMap
	switch p := parent.(type) {
	case *Object:
		fields = p.Fields()
	case *Interface:
		fields = p.Fields()
	}
	names := []string{"__typename"}
	for name := range fields {
		names = append(names, name)
	}
	// Map order is random; sort for a reproducible document.
	sortStrings(names)
	name := names[d.r.Intn(len(names))]
	if d.r.Intn(3) == 0 && (!d.rare || d.r.Intn(8) == 0) {
		fmt.Fprintf(s, " %s:", []string{"a", "b", "name", "size"}[d.r.Intn(4)])
	}
	s.WriteString(" " + name)
	if def, ok := fields[name]; ok {
		if len(def.Args) > 0 && d.r.Intn(2) == 0 {
			x := d.r.Intn(2)
			if d.rare && d.r.Intn(8) != 0 {
				x = 0
			}
			fmt.Fprintf(s, "(x: %d)", x)
		}
		named := GetNamed(def.Type).(Type)
		if !IsLeafType(named) && depth > 0 {
			s.WriteString(" " + d.selection(named, depth-1, fragmentFrom))
		} else if !IsLeafType(named) {
			s.WriteString(" { __typename }")
		}
	}
}

func (d *overlapDocument) possible(parent Type) []Type {
	switch p := parent.(type) {
	case *Interface, *Union:
		var out []Type
		out = append(out, parent)
		for _, o := range d.schema.PossibleTypes(p.(Abstract)) {
			out = append(out, o)
		}
		return out
	}
	return []Type{parent}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func (d *overlapDocument) generate() string {
	roots := []string{"Dog", "Cat", "Human", "Pet", "CatOrDog"}
	nFragments := d.r.Intn(4)
	d.fragments = make([]string, nFragments)
	for i := range d.fragments {
		d.fragments[i] = roots[d.r.Intn(len(roots))]
	}
	var b strings.Builder
	query := d.schema.QueryType()
	b.WriteString(d.selection(query, 3, 0))
	b.WriteString("\n")
	for i := len(d.fragments) - 1; i >= 0; i-- {
		t := d.schema.Type(d.fragments[i])
		fmt.Fprintf(&b, "fragment F%d on %s %s\n", i, t.Name(), d.selection(t, 2, i+1))
	}
	return b.String()
}

func overlapErrors(schema *Schema, query string, fast bool) []string {
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		panic(err)
	}
	overlapFastCheck = fast
	defer func() { overlapFastCheck = true }()
	result := ValidateDocument(schema, doc, []ValidationRuleFn{OverlappingFieldsCanBeMergedRule})
	var messages []string
	for _, e := range result.Errors {
		messages = append(messages, fmt.Sprintf("%s %v", e.Message, e.Locations))
	}
	return messages
}

// TestOverlapFastCheckAgreesWithPairwise compares the rule with the fast check
// and the rule comparing every pair on random documents: they must report the
// same errors, so that the fast check never lets a conflict through.
func TestOverlapFastCheckAgreesWithPairwise(t *testing.T) {
	schema := overlapTestSchema(t)
	n := overlapDifferentialDocuments
	if testing.Short() {
		n /= 10
	} else if raceEnabled {
		n /= 4
	}
	for _, rare := range []bool{false, true} {
		r := rand.New(rand.NewSource(1))
		conflicts := 0
		for i := 0; i < n; i++ {
			d := &overlapDocument{r: r, schema: schema, rare: rare}
			query := d.generate()
			fast, pairwise := overlapErrors(schema, query, true), overlapErrors(schema, query, false)
			if !reflect.DeepEqual(fast, pairwise) {
				t.Fatalf("rare %v, document %d:\n%s\nfast:     %v\npairwise: %v", rare, i, query, fast, pairwise)
			}
			if len(pairwise) > 0 {
				conflicts++
			}
		}
		// The documents must exercise both outcomes.
		if conflicts == 0 || conflicts == n {
			t.Fatalf("rare %v: %d of %d documents have conflicts", rare, conflicts, n)
		}
		t.Logf("rare %v: %d of %d documents have conflicts", rare, conflicts, n)
	}
}

// overlapDifferentialDocuments is the number of random documents of each
// kind TestOverlapFastCheckAgreesWithPairwise compares; raise it to search
// longer.
var overlapDifferentialDocuments = 2000

// TestOverlapCostIsLinear validates documents that repeat a field, or a
// field and its sub-selection, many times, at two sizes. Where the fields
// can be merged, the fast check must decide alone, without comparing any
// pair of fields, and examine at most 64 fields for each repetition, as
// ValidationOptions.MaxMergedFields counts them, where comparing every pair
// costs the square of the repetitions. Every document must also allocate
// less than eight times as much at four times the repetitions, and one with
// a conflict must report no more errors.
func TestOverlapCostIsLinear(t *testing.T) {
	schema := overlapTestSchema(t)
	documents := []struct {
		name     string
		generate func(n int) string
		invalid  bool
	}{
		{name: "repeated field", generate: func(n int) string {
			return "{ dog {" + strings.Repeat(" name", n) + " } }"
		}},
		{name: "repeated sub-selection", generate: func(n int) string {
			return "{" + strings.Repeat(" dog { name }", n) + " }"
		}},
		{name: "distinct aliases in sub-selections", generate: func(n int) string {
			var b strings.Builder
			b.WriteString("{")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, " dog { x%d: name }", i)
			}
			b.WriteString(" }")
			return b.String()
		}},
		{name: "repeated spread", generate: func(n int) string {
			return "{ dog {" + strings.Repeat(" ...F", n) + " } } fragment F on Dog { name }"
		}},
		{name: "inline fragments on possible types", generate: func(n int) string {
			return "{ pet {" + strings.Repeat(" ... on Dog { name } ... on Cat { name }", n/2) + " } }"
		}},
		{name: "fragment spread under the same name", generate: func(n int) string {
			return "{" + strings.Repeat(" dog { ...F }", n) + " }" + overlapFragmentOfAliases(n)
		}},
		{name: "fragments spreading the next one twice", generate: func(n int) string {
			// A fixed depth, with more fields at each level; copying the
			// spreads is caught by TestOverlapGathersDoubledSpreadsOnce.
			const levels = 20
			var fields strings.Builder
			for i := 0; i < n/levels; i++ {
				fmt.Fprintf(&fields, " x%d: name", i)
			}
			var b strings.Builder
			b.WriteString("{ dog { ...F0 } }")
			for i := 0; i < levels; i++ {
				fmt.Fprintf(&b, " fragment F%d on Dog {%s ...F%d ...F%d }", i, fields.String(), i+1, i+1)
			}
			fmt.Fprintf(&b, " fragment F%d on Dog {%s }", levels, fields.String())
			return b.String()
		}},
		{name: "fragment spread many times in a merged selection", generate: func(n int) string {
			var b strings.Builder
			b.WriteString("{ human {")
			for i := 0; i < n/5; i++ {
				fmt.Fprintf(&b, " k%d: friend { ...G s: friend { name } }", i)
			}
			b.WriteString(" } } fragment G on Human { s: friend {")
			b.WriteString(strings.Repeat(" ...F", n/5))
			b.WriteString(" } } fragment F on Human { name }")
			return b.String()
		}},
		{name: "conflict next to fields with a large argument", invalid: true, generate: func(n int) string {
			// The fields of x are compared in pairs, each with the same list.
			list := "[" + strings.Repeat("0, ", 99) + "0]"
			return "{ dog { c: name c: bark" + strings.Repeat(" x: tag(x: "+list+")", n/50) + " } }"
		}},
		{name: "conflict next to a large fragment and many small ones", invalid: true, generate: func(n int) string {
			var b strings.Builder
			b.WriteString("{ dog { c: name c: bark ...A")
			for i := 0; i < n/10; i++ {
				fmt.Fprintf(&b, " ...B%d", i)
			}
			b.WriteString(" } } fragment A on Dog {")
			for i := 0; i < n/10; i++ {
				fmt.Fprintf(&b, " a%d: name", i)
			}
			b.WriteString(" }")
			for i := 0; i < n/10; i++ {
				fmt.Fprintf(&b, " fragment B%d on Dog { z%d: name }", i, i)
			}
			return b.String()
		}},
		{name: "conflict next to many fragments", invalid: true, generate: func(n int) string {
			var b strings.Builder
			b.WriteString("{ dog { x: name x: bark")
			for i := 0; i < n/5; i++ {
				fmt.Fprintf(&b, " ...F%d", i)
			}
			b.WriteString(" } }")
			for i := 0; i < n/5; i++ {
				fmt.Fprintf(&b, " fragment F%d on Dog { a%d: name }", i, i)
			}
			return b.String()
		}},
		{name: "conflict after many fields", invalid: true, generate: func(n int) string {
			return "{ dog {" + strings.Repeat(" a: name", n) + " a: bark } }"
		}},
	}
	// measure validates a document of n repetitions and returns the bytes
	// allocated and the errors. A valid document gets no comparisons, so that
	// comparing a single pair reports it as too costly.
	measure := func(query string, n int, valid bool) (uint64, []string) {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		if valid {
			defer func(budget int) { overlapCompareBudget = budget }(overlapCompareBudget)
			overlapCompareBudget = 0
		}
		options := ValidationOptions{MaxMergedFields: 64 * n, MaxErrors: -1}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		result := ValidateDocumentWithOptions(schema, doc, []ValidationRuleFn{OverlappingFieldsCanBeMergedRule}, options)
		runtime.ReadMemStats(&after)
		var errors []string
		for _, e := range result.Errors {
			errors = append(errors, e.Message)
		}
		return after.TotalAlloc - before.TotalAlloc, errors
	}
	n := 5000
	if raceEnabled {
		n = 2000
	}
	for _, d := range documents {
		t.Run(d.name, func(t *testing.T) {
			small, smallErrors := measure(d.generate(n), n, !d.invalid)
			large, largeErrors := measure(d.generate(4*n), 4*n, !d.invalid)
			if (len(smallErrors) > 0) != d.invalid || (len(largeErrors) > 0) != d.invalid {
				t.Fatalf("errors: %q and %q", smallErrors, largeErrors)
			}
			// The comparisons stop after overlapCompareBudget whatever the size
			// of the document, so the larger one reports no more conflicts.
			if len(largeErrors) > len(smallErrors) {
				t.Fatalf("%d fields gave %d errors, %d gave %d", n, len(smallErrors), 4*n, len(largeErrors))
			}
			if large > 8*small {
				t.Fatalf("%d fields allocated %d bytes, %d allocated %d", n, small, 4*n, large)
			}
			t.Logf("%d fields allocated %d bytes, %d allocated %d (%.2fx)", n, small, 4*n, large, float64(large)/float64(small))
		})
	}
}

// TestOverlapBudgetReportsTheFastCheckConflict runs out of comparisons
// before the comparison of every pair reaches the conflict, which is then
// reported as the fast check found it.
func TestOverlapBudgetReportsTheFastCheckConflict(t *testing.T) {
	schema := overlapTestSchema(t)
	defer func(budget int) { overlapCompareBudget = budget }(overlapCompareBudget)
	overlapCompareBudget = 10
	query := "{ dog {" + strings.Repeat(" a: name", 20) + " a: bark } }"
	errors := overlapErrors(schema, query, true)
	want := []string{`Fields "a" conflict because they return conflicting types String and String!. Use different aliases on the fields to fetch both if this was intentional. [{1 9} {1 169}]`}
	if !reflect.DeepEqual(errors, want) {
		t.Fatalf("got %v, want %v", errors, want)
	}
}

// overlapFragmentOfAliases defines fragment F on Dog with n fields, each with
// its own alias.
func overlapFragmentOfAliases(n int) string {
	var b strings.Builder
	b.WriteString(" fragment F on Dog {")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, " x%d: name", i)
	}
	b.WriteString(" }")
	return b.String()
}

// TestOverlapConflictAfterTheFastCheckGaveUp makes the fast check give up on
// a chain of fragments deeper than the depth limit, then spends the
// comparisons on a valid operation before one with a conflict: the document
// must not be accepted.
func TestOverlapConflictAfterTheFastCheckGaveUp(t *testing.T) {
	schema := overlapTestSchema(t)
	var b strings.Builder
	b.WriteString("query A { human { ...F0 } }\n")
	for i := 0; i < 1100; i++ {
		fmt.Fprintf(&b, "fragment F%d on Human { friend { ...F%d } }\n", i, i+1)
	}
	b.WriteString("fragment F1100 on Human { name }\n")
	b.WriteString("query B { dog {" + strings.Repeat(" name", 460) + " } }\n")
	b.WriteString("query C { dog { x: name x: bark } }\n")
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	queryC := doc.Definitions[len(doc.Definitions)-1].(*ast.OperationDefinition)
	lineOfC := location.GetLocation(queryC.Loc.Source, queryC.Loc.Start).Line
	// Besides any error about the depth of A, the document gets the conflict
	// of C, at C, or the error that rejects it as too costly to compare.
	r := ValidateDocument(schema, doc, []ValidationRuleFn{OverlappingFieldsCanBeMergedRule})
	for _, e := range r.Errors {
		if strings.Contains(e.Message, "too costly to validate") {
			return
		}
		for _, l := range e.Locations {
			if l.Line == lineOfC {
				return
			}
		}
	}
	t.Fatalf("neither an error at query C, line %d, nor the cost error: %v", lineOfC, r.Errors)
}

// TestSameArgumentsCostIsLinear compares two lists of many arguments, as the
// rule on overlapping fields does for fields of the same name, and requires
// four times the arguments to examine less than eight times as many argument
// names, where looking each argument up by a search of the other list
// examines sixteen times as many.
func TestSameArgumentsCostIsLinear(t *testing.T) {
	schema := overlapTestSchema(t)
	arguments := func(n int) ([]*ast.Argument, []*ast.Argument) {
		var args strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&args, "a%d: 1 ", i)
		}
		doc, err := parser.Parse(parser.ParseParams{Source: "{ f(" + args.String() + ") g(" + args.String() + ") }"})
		if err != nil {
			t.Fatal(err)
		}
		selections := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections
		return selections[0].(*ast.Field).Arguments, selections[1].(*ast.Field).Arguments
	}
	// measure returns the argument names that comparing two lists of n
	// arguments examines.
	measure := func(n int) int {
		args1, args2 := arguments(n)
		context := NewValidationContext(schema, &ast.Document{}, NewTypeInfo(&TypeInfoConfig{Schema: schema}))
		if !sameArguments(context, args1, args2) {
			t.Fatal("the arguments differ")
		}
		return context.argumentsCompared
	}
	const n = 4000
	small, large := measure(n), measure(4*n)
	if large > 8*small {
		t.Fatalf("%d arguments examined %d names, %d examined %d", n, small, 4*n, large)
	}
	t.Logf("%d arguments examined %d names, %d examined %d (%.2fx)", n, small, 4*n, large, float64(large)/float64(small))
}

// TestOverlapCountsAbstractFieldsForEachType merges fields of an unknown
// parent with the fields of each object type, and expects that work to count
// towards ValidationOptions.MaxMergedFields.
func TestOverlapCountsAbstractFieldsForEachType(t *testing.T) {
	schema := overlapTestSchema(t)
	types := []string{"Dog", "Cat", "Human", "Query", "__Type", "__Field", "__Schema", "__Directive", "__EnumValue", "__InputValue"}
	var b strings.Builder
	b.WriteString("{ nope {" + strings.Repeat(" __typename", 1000))
	for _, name := range types {
		fmt.Fprintf(&b, " ... on %s { __typename }", name)
	}
	b.WriteString(" } }")
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	rules := []ValidationRuleFn{OverlappingFieldsCanBeMergedRule}
	if r := ValidateDocumentWithOptions(schema, doc, rules, ValidationOptions{MaxMergedFields: 8000}); r.IsValid {
		t.Fatal("the merged fields of each type were not counted")
	}
	if r := ValidateDocumentWithOptions(schema, doc, rules, ValidationOptions{MaxMergedFields: 100000}); !r.IsValid {
		t.Fatalf("got %v", r.Errors)
	}
}

// TestOverlapConflictFoundInAnEarlierDefinition checks a fragment with a
// conflict from one operation, then from another that spends the comparisons:
// the conflict is reported, not hidden by an error on the cost.
func TestOverlapConflictFoundInAnEarlierDefinition(t *testing.T) {
	schema := overlapTestSchema(t)
	query := "query A { ...F } query B { ...F" + strings.Repeat(" __typename", 460) + " } fragment F on Query { d: human { x: name x: size } }"
	errors := overlapErrors(schema, query, true)
	if len(errors) == 0 {
		t.Fatal("the document was accepted")
	}
	for _, e := range errors {
		if strings.Contains(e, "too costly") {
			t.Errorf("got %v", errors)
		}
	}
}

// TestOverlapGathersDoubledSpreadsOnce spreads each of forty fragments twice
// in the one before it, which would gather 2^40 fields if spreads were
// copied, and requires the document to stay within a small limit.
func TestOverlapGathersDoubledSpreadsOnce(t *testing.T) {
	schema := overlapTestSchema(t)
	const levels = 40
	var b strings.Builder
	b.WriteString("{ dog { ...F0 } }")
	for i := 0; i < levels; i++ {
		fmt.Fprintf(&b, " fragment F%d on Dog { name ...F%d ...F%d }", i, i+1, i+1)
	}
	fmt.Fprintf(&b, " fragment F%d on Dog { name }", levels)
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	r := ValidateDocumentWithOptions(schema, doc, []ValidationRuleFn{OverlappingFieldsCanBeMergedRule}, ValidationOptions{MaxMergedFields: 100000})
	if !r.IsValid {
		t.Fatalf("got %v", r.Errors)
	}
}

// TestSameArguments compares argument lists below and above the size at
// which arguments are found by name.
func TestSameArguments(t *testing.T) {
	schema := overlapTestSchema(t)
	context := NewValidationContext(schema, &ast.Document{}, NewTypeInfo(&TypeInfoConfig{Schema: schema}))
	arguments := func(list string) []*ast.Argument {
		doc, err := parser.Parse(parser.ParseParams{Source: "{ f(" + list + ") }"})
		if err != nil {
			t.Fatal(err)
		}
		return doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field).Arguments
	}
	many := func(last string) string {
		var b strings.Builder
		for i := 0; i < 12; i++ {
			fmt.Fprintf(&b, "a%d: %d ", i, i)
		}
		return b.String() + last
	}
	for _, c := range []struct {
		args1, args2 string
		same         bool
	}{
		{"a: 1 b: 2", "b: 2 a: 1", true},
		{"a: 1 b: 2", "a: 1 b: 3", false},
		{"a: 1 b: 2", "a: 1 c: 2", false},
		{"a: 1", "a: 1 b: 2", false},
		{"a: 1 a: 2", "a: 1 b: 1", false},
		{"a: 1 a: 1", "a: 1 a: 9", true},
		{many("z: 1"), many("z: 1"), true},
		{many("z: 1"), many("z: 2"), false},
		{many("z: 1"), many("y: 1"), false},
		// The first argument of a name is the one compared, as in a search.
		{many("a0: 0"), many("a0: 9"), true},
	} {
		if got := sameArguments(context, arguments(c.args1), arguments(c.args2)); got != c.same {
			t.Errorf("(%s) and (%s): got %v, want %v", c.args1, c.args2, got, c.same)
		}
	}
	// An argument built without a name, which the parser never makes, has
	// the empty name.
	nameless := func() *ast.Argument {
		return ast.NewArgument(&ast.Argument{Value: ast.NewIntValue(&ast.IntValue{Value: "1"})})
	}
	if !sameArguments(context, []*ast.Argument{nameless()}, []*ast.Argument{nameless()}) {
		t.Error("two nameless arguments of the same value differ")
	}
	if sameArguments(context, []*ast.Argument{nameless()}, arguments("a: 1")) {
		t.Error("a nameless argument is the same as a named one")
	}
}

// fastFindsConflict reports whether the fast check, run alone on each
// operation and fragment definition of query, finds a conflict.
func fastFindsConflict(t *testing.T, schema *Schema, query string) bool {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	context := NewValidationContext(schema, doc, NewTypeInfo(&TypeInfoConfig{Schema: schema}))
	check := newOverlapCheck(context)
	for _, definition := range doc.Definitions {
		var parentType Named
		var set *ast.SelectionSet
		switch d := definition.(type) {
		case *ast.OperationDefinition:
			parentType, set = schema.QueryType(), d.SelectionSet
		case *ast.FragmentDefinition:
			parentType, set = schema.Type(d.TypeCondition.Name.Value), d.SelectionSet
		default:
			continue
		}
		if check.selectionSet(parentType, set) == overlapConflict {
			return true
		}
	}
	return false
}

// TestOverlapFastAndPairwiseFindTheSameConflicts compares the verdict of the
// fast check with the conflicts of the comparison of every pair on random
// documents. The rule reports a conflict the fast check finds only through
// that comparison, so a conflict the comparison misses would go unreported
// while the two still agree on the errors.
func TestOverlapFastAndPairwiseFindTheSameConflicts(t *testing.T) {
	schema := overlapTestSchema(t)
	n := overlapDifferentialDocuments
	if testing.Short() {
		n /= 10
	} else if raceEnabled {
		n /= 4
	}
	for _, rare := range []bool{false, true} {
		r := rand.New(rand.NewSource(2))
		for i := 0; i < n; i++ {
			d := &overlapDocument{r: r, schema: schema, rare: rare}
			query := d.generate()
			fast := fastFindsConflict(t, schema, query)
			pairwise := len(overlapErrors(schema, query, false)) > 0
			if fast != pairwise {
				t.Fatalf("rare %v, document %d:\n%s\nfast finds a conflict: %v, pairwise: %v", rare, i, query, fast, pairwise)
			}
		}
	}
}

// overlapCount runs the fast check alone on each operation and fragment
// definition of query and returns its results and the fields it counted
// against ValidationOptions.MaxMergedFields.
func overlapCount(t *testing.T, schema *Schema, query string) ([]overlapResult, int) {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	return overlapCountDocument(schema, doc)
}

func overlapCountDocument(schema *Schema, doc *ast.Document) ([]overlapResult, int) {
	context := NewValidationContext(schema, doc, NewTypeInfo(&TypeInfoConfig{Schema: schema}))
	check := newOverlapCheck(context)
	start := check.left
	var results []overlapResult
	for _, definition := range doc.Definitions {
		var parentType Named
		var set *ast.SelectionSet
		switch d := definition.(type) {
		case *ast.OperationDefinition:
			parentType, set = schema.QueryType(), d.SelectionSet
		case *ast.FragmentDefinition:
			parentType, set = schema.Type(d.TypeCondition.Name.Value), d.SelectionSet
		default:
			continue
		}
		results = append(results, check.selectionSet(parentType, set))
	}
	return results, start - check.left
}

// TestOverlapReusedGroupsCountTheSameWork checks the fast check with and
// without the groups it keeps for each set of selections, on random
// documents: the results and the fields counted against
// ValidationOptions.MaxMergedFields must be the same, so that reusing the
// groups changes no document that the limit accepts or rejects.
func TestOverlapReusedGroupsCountTheSameWork(t *testing.T) {
	schema := overlapTestSchema(t)
	n := overlapDifferentialDocuments
	if testing.Short() {
		n /= 10
	} else if raceEnabled {
		n /= 4
	}
	defer func() { overlapReuseGroups = true }()
	for _, rare := range []bool{false, true} {
		r := rand.New(rand.NewSource(3))
		for i := 0; i < n; i++ {
			d := &overlapDocument{r: r, schema: schema, rare: rare}
			query := d.generate()
			overlapReuseGroups = true
			reused, reusedCount := overlapCount(t, schema, query)
			overlapReuseGroups = false
			fresh, freshCount := overlapCount(t, schema, query)
			if !reflect.DeepEqual(reused, fresh) || reusedCount != freshCount {
				t.Fatalf("rare %v, document %d: %q: reused: %v, %d fields; without: %v, %d fields",
					rare, i, query, reused, reusedCount, fresh, freshCount)
			}
		}
	}
}

// inlineFragmentFields returns the first selection of each inline fragment
// of the first definition of doc, a fragment.
func inlineFragmentFields(t *testing.T, doc *ast.Document) []*ast.Field {
	t.Helper()
	var fields []*ast.Field
	for _, selection := range doc.Definitions[0].(*ast.FragmentDefinition).SelectionSet.Selections {
		fields = append(fields, selection.(*ast.InlineFragment).SelectionSet.Selections[0].(*ast.Field))
	}
	return fields
}

// TestOverlapReusedGroupsCountRepeatedSelectionSets shares one selection set
// among three fields of a document built by hand, so that the check merges
// it three times for one property and twice for the other: the groups kept
// for one must not be counted for the other.
func TestOverlapReusedGroupsCountRepeatedSelectionSets(t *testing.T) {
	schema := overlapTestSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: `fragment F on CatOrDog {
		... on Dog { owner { name size } }
		... on Cat { owner { name size } }
		... on Dog { owner { name size } }
	}`})
	if err != nil {
		t.Fatal(err)
	}
	owners := inlineFragmentFields(t, doc)
	for _, owner := range owners[1:] {
		owner.SelectionSet = owners[0].SelectionSet
	}
	defer func() { overlapReuseGroups = true }()
	overlapReuseGroups = true
	reused, reusedCount := overlapCountDocument(schema, doc)
	overlapReuseGroups = false
	fresh, freshCount := overlapCountDocument(schema, doc)
	if !reflect.DeepEqual(reused, fresh) || reusedCount != freshCount {
		t.Fatalf("reused: %v, %d fields; without: %v, %d fields", reused, reusedCount, fresh, freshCount)
	}
}

// TestOverlapReportsAConflictThroughASharedFieldNode puts one field node,
// built by hand, in two inline fragments whose types give it different
// types: the fast check must find the conflict that comparing every pair
// finds.
func TestOverlapReportsAConflictThroughASharedFieldNode(t *testing.T) {
	schema := overlapTestSchema(t)
	doc, err := parser.Parse(parser.ParseParams{Source: `fragment F on CatOrDog { ... on Dog { size } ... on Cat { size } }`})
	if err != nil {
		t.Fatal(err)
	}
	cat := doc.Definitions[0].(*ast.FragmentDefinition).SelectionSet.Selections[1].(*ast.InlineFragment)
	cat.SelectionSet.Selections[0] = inlineFragmentFields(t, doc)[0]
	for _, fast := range []bool{true, false} {
		overlapFastCheck = fast
		result := ValidateDocument(schema, doc, []ValidationRuleFn{OverlappingFieldsCanBeMergedRule})
		overlapFastCheck = true
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "conflicting types Int and String") {
			t.Fatalf("fast %v: %v", fast, result.Errors)
		}
	}
}
