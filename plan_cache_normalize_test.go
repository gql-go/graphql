package graphql

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"weak"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
)

// otherInput is an input type that variableValue does not know.
type otherInput struct{}

func (otherInput) Name() string        { return "Other" }
func (otherInput) Description() string { return "" }
func (otherInput) String() string      { return "Other" }
func (otherInput) Error() error        { return nil }

// A literal of an input type that variableValue does not know is not
// extracted.
func TestVariableValue_OtherInput(t *testing.T) {
	if _, ok := variableValue(ast.NewStringValue(&ast.StringValue{Value: "x"}), otherInput{}); ok {
		t.Error("extracted a value of an unknown input type")
	}
}

func fingerprintOf(t *testing.T, query string) string {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	for _, def := range doc.Definitions {
		if op, ok := def.(*ast.OperationDefinition); ok {
			return fingerprintDocument(doc, op, "")
		}
	}
	t.Fatalf("%s: no operation", query)
	return ""
}

func TestFingerprintDocument_Distinguishes(t *testing.T) {
	pairs := [][2]string{
		{`{ f @skip(if: true) }`, `{ f @skip(if: false) }`},
		{`{ f }`, `{ f @include(if: true) }`},
		{`{ f @a }`, `{ f @b }`},
		{`{ f @a(x: 1) }`, `{ f @a(x: 2) }`},
		{`{ ... on Q @skip(if: true) { f } }`, `{ ... on Q @skip(if: false) { f } }`},
		{`{ ...F @skip(if: true) } fragment F on Q { f }`, `{ ...F @skip(if: false) } fragment F on Q { f }`},
		{`{ ...F } fragment F on Q @a { f }`, `{ ...F } fragment F on Q @b { f }`},
		{`query @a { f }`, `query @b { f }`},
		{`query($v: Int = 5) { f(v: $v) }`, `query($v: Int = 7) { f(v: $v) }`},
		{`query($v: Int) { f(v: $v) }`, `query($v: Int = 7) { f(v: $v) }`},
		{`query($v: Int = null) { f(v: $v) }`, `query($v: Int = 0) { f(v: $v) }`},
		{`{ f(a: "1,b=s2") }`, `{ f(a: "1", b: "2") }`},
		{`{ f(a: "x") }`, `{ f(a: "x,") }`},
		{`{ f(a: ["1,", "2"]) }`, `{ f(a: ["1", ",2"]) }`},
		{`{ f }`, `{ f } fragment Unused on Q { f }`},
		{`{ f } fragment A on Q { f }`, `{ f } fragment B on Q { f }`},
		{`{ f } fragment A on Q { f }`, `{ f } fragment A on Q { g }`},
		{`{ f } fragment A on Q { f }`, `{ f } fragment A on Q { f } fragment A on Q { f }`},
		{`query A { f }`, `query A { f } query B { f }`},
		{`query A { f } query B { f }`, `query A { f } query B { g }`},
		{`query A { f } query B { f }`, `query A { f } query C { f }`},
		{`{ f }`, `{ f } type Extra { a: Int }`},
		{`{ f } type Extra { a: Int }`, `{ f } type Extra { b: Int }`},
	}
	for _, p := range pairs {
		if fingerprintOf(t, p[0]) == fingerprintOf(t, p[1]) {
			t.Errorf("same fingerprint for\n  %s\n  %s", p[0], p[1])
		}
	}
}

func TestFingerprintDocument_Equal(t *testing.T) {
	pairs := [][2]string{
		{`{ f @skip(if: true) }`, `{f   @skip( if :true )}`},
		{`query($v: Int = 5) { f(v: $v) }`, `query ($v:Int=5){f(v:$v)}`},
		{`{ f(a: "x") }`, `{ f(a:"x") }`},
	}
	for _, p := range pairs {
		if fingerprintOf(t, p[0]) != fingerprintOf(t, p[1]) {
			t.Errorf("different fingerprints for\n  %s\n  %s", p[0], p[1])
		}
	}
}

// A hand-built document can hold nil arguments and directives.
func TestFingerprintDocument_NilEntries(t *testing.T) {
	field := &ast.Field{
		Name:       &ast.Name{Value: "f"},
		Arguments:  []*ast.Argument{nil, {Name: &ast.Name{Value: "a"}, Value: &ast.IntValue{Value: "1"}}},
		Directives: []*ast.Directive{nil, {Name: &ast.Name{Value: "d"}}},
	}
	op := &ast.OperationDefinition{
		Operation:    ast.OperationTypeQuery,
		SelectionSet: &ast.SelectionSet{Selections: []ast.Selection{field}},
	}
	doc := &ast.Document{Definitions: []ast.Node{op}}
	if got, want := fingerprintDocument(doc, op, ""), fingerprintOf(t, `{ f(a: 1) @d }`); got != want {
		t.Errorf("fingerprint with nil entries = %s, want %s", got, want)
	}
}

// The key and the document leave out what a document built in code leaves nil,
// and still agree on the literals they take out.
func TestNormalizedKey_NilEntries(t *testing.T) {
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
		"f": {Type: String, Args: FieldConfigArgument{"a": {Type: Int}, "b": {Type: Int}}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	argument := &ast.Argument{Name: &ast.Name{Value: "a"}, Value: &ast.IntValue{Value: "1"}}
	noValue := &ast.Argument{Name: &ast.Name{Value: "b"}}
	doc := &ast.Document{Definitions: []ast.Node{&ast.OperationDefinition{
		Operation: ast.OperationTypeQuery,
		SelectionSet: &ast.SelectionSet{Selections: []ast.Selection{
			&ast.Field{Name: &ast.Name{Value: "f"}, Arguments: []*ast.Argument{{}, noValue, argument}},
		}},
	}}}
	_, values, normalized, err := normalizedKey(&schema, doc, "", "")
	if err != nil || !reflect.DeepEqual(values, map[string]interface{}{"__pcv0": 1}) {
		t.Fatalf("got %v, %v, want the value of a", values, err)
	}
	arguments := normalized().Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field).Arguments
	if variable, ok := arguments[2].Value.(*ast.Variable); !ok || variable.Name.Value != "__pcv0" || arguments[1].Value != nil {
		t.Errorf("got %v and %v, want no value and $__pcv0", arguments[1].Value, arguments[2].Value)
	}
	if name, ok := (&normCtx{schema: &schema}).take(argument.Value, nil); ok {
		t.Errorf("took a literal of no type as %s", name)
	}
}

// A type definition built in code has no source; each document then gets a key
// of its own instead of sharing one.
func TestFingerprintDocument_DefinitionWithoutSource(t *testing.T) {
	op := &ast.OperationDefinition{
		Operation:    ast.OperationTypeQuery,
		SelectionSet: &ast.SelectionSet{Selections: []ast.Selection{&ast.Field{Name: &ast.Name{Value: "f"}}}},
	}
	document := func() *ast.Document {
		return &ast.Document{Definitions: []ast.Node{op, &ast.ObjectDefinition{Name: &ast.Name{Value: "Extra"}}}}
	}
	first, second := document(), document()
	if fingerprintDocument(first, op, "") == fingerprintDocument(second, op, "") {
		t.Error("two documents with definitions built in code share a key")
	}
}

// A plan is kept with the normalized document, which must not keep the
// literals that variables replaced.
func TestNormalizeDocument_ReleasesTheLiterals(t *testing.T) {
	arguments := FieldConfigArgument{"x": {Type: String}}
	child := NewObject(ObjectConfig{Name: "Child", Fields: Fields{"b": {Type: String, Args: arguments}}})
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
		"a": {Type: child, Args: arguments},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	normalize := func() (*ast.Document, []weak.Pointer[ast.StringValue]) {
		const query = `{ c: a(x: "outer") { b(x: "inner") } }`
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		outer := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
		inner := outer.SelectionSet.Selections[0].(*ast.Field)
		literals := []weak.Pointer[ast.StringValue]{
			weak.Make(outer.Arguments[0].Value.(*ast.StringValue)),
			weak.Make(inner.Arguments[0].Value.(*ast.StringValue)),
		}
		_, values, normalized, err := normalizedKey(&schema, doc, query, "")
		if err != nil || len(values) != 2 {
			t.Fatalf("got %d values, %v, want 2", len(values), err)
		}
		return normalized(), literals
	}
	normalized, literals := normalize()
	runtime.GC()
	for _, literal := range literals {
		if value := literal.Value(); value != nil {
			t.Errorf("the normalized document keeps %q", value.Value)
		}
	}
	runtime.KeepAlive(normalized)
}

// requestGenerator writes requests that look alike: few names, literals that
// have the bytes of the key in them, and variables named like synthetic ones.
// Most of them are valid.
type requestGenerator struct {
	*rand.Rand
	// variables are the types of those the request uses.
	variables map[string]string
	fragment  bool
	aliases   int
}

func (g *requestGenerator) pick(options ...string) string { return options[g.Intn(len(options))] }

// maybe returns what write does, percent of the times.
func (g *requestGenerator) maybe(percent int, write func() string) string {
	if g.Intn(100) < percent {
		return write()
	}
	return ""
}

func (g *requestGenerator) variable(typ string, names ...string) string {
	name := g.pick(names...)
	g.variables[name] = typ
	return "$" + name
}

func (g *requestGenerator) text() string {
	return g.pick(`"1"`, `"2"`, `"1,s2"`, `"1,s1:2"`, `"V__pcv0:ID"`, `"),"`, `"""1"""`)
}

func (g *requestGenerator) number() string {
	return g.pick("1", "2", "2", g.variable("Int", "a", "__pcv0", "__pcv1"))
}

// anything returns a value that need not fit the argument.
func (g *requestGenerator) anything(depth int) string {
	switch n := g.Intn(8); {
	case n < 2:
		return g.text()
	case n < 5 || depth == 0:
		return g.pick("1", "2", "1.5", "true", "null", "RED", "V__pcv0")
	case n < 7:
		return "[" + g.anything(depth-1) + g.maybe(50, func() string { return "," + g.anything(depth-1) }) + "]"
	default:
		return "{" + g.pick("tag", "min") + ":" + g.anything(depth-1) + "}"
	}
}

func (g *requestGenerator) argument(name string) string {
	if g.Intn(40) == 0 {
		return name + ":" + g.anything(2)
	}
	switch name {
	case "id", "name":
		return name + ":" + g.text()
	case "first":
		return name + ":" + g.number()
	case "color":
		return name + ":" + g.pick("RED", "V__pcv0")
	case "list":
		return name + ":" + g.pick("1", "null", "["+g.number()+","+g.number()+"]", "["+g.number()+"]")
	case "filter":
		return name + ":{" + g.pick("", "tag:"+g.text(), "min:"+g.pick("1", "1.5"), "ids:["+g.text()+"]", "sub:{req:"+g.text()+"}", "tag:null") +
			g.maybe(40, func() string { return " def:" + g.number() }) + "}"
	default:
		// A custom scalar, whose literals stay.
		return name + ":" + g.pick(g.anything(2), `["1,s2"]`, `["1","2"]`)
	}
}

func (g *requestGenerator) selections(depth int, parent string) string {
	var b strings.Builder
	b.WriteString("{")
	for n := 1 + g.Intn(2); n > 0; n-- {
		directive := func() string {
			return g.pick("@skip", "@include") + "(if:" + g.pick("true", "false", g.variable("Boolean", "b")) + ")"
		}
		switch n := g.Intn(12); {
		case n < 9 || depth == 0:
			field := g.pick("id", "name")
			if depth > 0 && parent != "Node" {
				field = g.pick("id", "item", "item", "items", "node")
			}
			if g.Intn(60) == 0 {
				field = "unknown"
			}
			if g.Intn(20) > 0 {
				g.aliases++
				fmt.Fprintf(&b, "a%d:", g.aliases)
			}
			b.WriteString(field + g.maybe(70, func() string {
				first, second := g.pick("id", "first", "filter", "color", "custom", "list"), g.pick("name", "id")
				if first == second || g.Intn(2) == 0 {
					return "(" + g.argument(first) + ")"
				}
				return "(" + g.argument(first) + " " + g.argument(second) + ")"
			}) + g.maybe(12, directive))
			switch field {
			case "item", "items":
				b.WriteString(g.selections(depth-1, "Item"))
			case "node":
				b.WriteString(g.selections(depth-1, "Node"))
			}
		case n < 11:
			condition := parent
			if parent == "Node" {
				condition = g.pick("Node", "Item")
			}
			b.WriteString("..." + g.pick("", " on "+condition) + g.maybe(12, directive) + g.selections(depth-1, parent))
		case parent == "Item":
			g.fragment = true
			b.WriteString("...F" + g.maybe(12, directive))
		default:
			b.WriteString("id")
		}
		b.WriteString(" ")
	}
	return b.String() + "}"
}

func (g *requestGenerator) request() string {
	g.variables, g.fragment, g.aliases = map[string]string{}, false, 0
	// Small requests meet more often.
	body := g.selections([]int{0, 0, 0, 1, 1, 2}[g.Intn(6)], "Query")
	if g.fragment {
		body += " fragment F on Item{id(id:" + g.text() + ") c:name}"
	}
	var used []string
	for _, name := range []string{"a", "b", "__pcv0", "__pcv1"} {
		// Picking a value may have drawn a variable without using it.
		if typ := g.variables[name]; strings.Contains(body, "$"+name) {
			used = append(used, "$"+name+":"+typ+g.maybe(20, func() string {
				if typ == "Int" {
					return "=" + g.pick("1", "2")
				}
				return "=true"
			}))
		}
	}
	// Now and then the variables are left undefined, which is not valid.
	if len(used) == 0 || g.Intn(6) == 0 {
		return g.pick("", "query A") + body
	}
	return "query(" + strings.Join(used, " ") + ")" + body
}

// normalizationSchema has fields that return the path of arguments that led to
// them, so that the result of a request shows the arguments it was run with.
func normalizationSchema(t *testing.T) *Schema {
	t.Helper()
	color := NewEnum(EnumConfig{Name: "Color", Values: EnumValueConfigMap{"RED": {Value: 0}, "V__pcv0": {Value: 1}}})
	sub := NewInputObject(InputObjectConfig{Name: "Sub", Fields: InputObjectConfigFieldMap{"req": {Type: NewNonNull(String)}, "tag": {Type: String}}})
	filter := NewInputObject(InputObjectConfig{Name: "Filter", Fields: InputObjectConfigFieldMap{
		"tag": {Type: String}, "min": {Type: Float}, "ids": {Type: NewList(NewNonNull(ID))}, "sub": {Type: sub}, "def": {Type: Int, DefaultValue: 3},
	}})
	custom := NewScalar(ScalarConfig{
		Name:         "Custom",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(value ast.Value) interface{} { return fmt.Sprint(printer.Print(value)) },
	})
	args := FieldConfigArgument{
		"id": {Type: ID}, "first": {Type: Int}, "name": {Type: NewNonNull(String), DefaultValue: "d"}, "filter": {Type: filter},
		"color": {Type: color}, "custom": {Type: custom}, "list": {Type: NewList(NewList(Int))},
	}
	// The same names, some with other types.
	others := FieldConfigArgument{
		"id": {Type: String}, "first": {Type: Int}, "name": {Type: ID}, "filter": {Type: filter},
		"color": {Type: NewList(color)}, "custom": {Type: NewList(custom)}, "list": {Type: NewList(Int)},
	}
	resolve := func(p ResolveParams) (interface{}, error) {
		if source, ok := p.Source.(string); ok {
			return fmt.Sprintf("%s/%#v", source, p.Args), nil
		}
		return fmt.Sprintf("%#v", p.Args), nil
	}
	list := func(p ResolveParams) (interface{}, error) {
		item, err := resolve(p)
		return []interface{}{item}, err
	}
	var item *Object
	node := NewInterface(InterfaceConfig{
		Name: "Node", Fields: Fields{"id": {Type: String, Args: args}},
		ResolveType: func(ResolveTypeParams) *Object { return item },
	})
	fields := func(args, others FieldConfigArgument) FieldsThunk {
		return func() Fields {
			return Fields{
				"id": {Type: String, Args: args, Resolve: resolve}, "name": {Type: String, Args: others, Resolve: resolve},
				"item": {Type: item, Args: others, Resolve: resolve}, "items": {Type: NewNonNull(NewList(item)), Args: args, Resolve: list},
				"node": {Type: node, Args: args, Resolve: resolve},
			}
		}
	}
	item = NewObject(ObjectConfig{Name: "Item", Interfaces: []*Interface{node}, Fields: fields(args, others)})
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: fields(others, args)}), Types: []Type{item}})
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

// Requests share a key only when their normalized documents are the same, and
// a request that finds an entry of another gives the result it gives without a
// cache.
func TestNormalizedKey_OfRequestsThatLookAlike(t *testing.T) {
	schema := normalizationSchema(t)
	cache := NewPlanCache(PlanCacheOptions{Normalize: true, MaxEntries: 1 << 20})
	// The locations are those of the request that made the entry.
	resultOf := func(query string, cache *PlanCache) string {
		result := Do(Params{Schema: *schema, RequestString: query, PlanCache: cache, VariableValues: map[string]interface{}{"a": 7, "b": true, "__pcv1": 8}})
		for i := range result.Errors {
			result.Errors[i].Locations = nil
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	type keyed struct{ query, document string }
	byKey := map[string]keyed{}
	g := requestGenerator{Rand: rand.New(rand.NewSource(1))}
	run := 0
	for i := range 20000 {
		query := g.request()
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		key, _, normalized, err := normalizedKey(schema, doc, query, "")
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		document := fmt.Sprint(printer.Print(normalized()))
		if first, ok := byKey[key]; !ok {
			byKey[key] = keyed{query, document}
		} else if first.document != document {
			t.Fatalf("two requests share a key:\n%s\n%s", first.query, query)
		}
		if i%5 != 0 {
			// Running a request takes much longer than its key.
			continue
		}
		want := resultOf(query, nil)
		got := resultOf(query, cache)
		if strings.HasPrefix(want, `{"data":{`) {
			run++
		} else if strings.HasPrefix(got, `{"data":null,"errors":`) {
			// Not valid with and without the cache. The errors may name the
			// synthetic variables.
			continue
		}
		if got != want {
			t.Fatalf("%s:\ngot  %s\nwant %s", query, got, want)
		}
	}
	hits, _ := cache.HitsMisses()
	t.Logf("%d keys, %d requests were run, %d were hits", len(byKey), run, hits)
	if run < 1000 || hits < 500 {
		t.Errorf("%d requests were run and %d were hits, too few to tell", run, hits)
	}
}

// The key has the type of what it takes out, which AddFieldConfig can change
// without a new state of the schema.
func TestNormalizedKey_TypeOfTheArgument(t *testing.T) {
	query := NewObject(ObjectConfig{Name: "Query", Fields: Fields{"ok": {Type: String}}})
	schema, err := NewSchema(SchemaConfig{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]Input{}
	for _, typ := range []Input{String, ID, NewNonNull(String), NewList(String), NewNonNull(NewList(NewNonNull(String)))} {
		query.AddFieldConfig("f", &Field{Type: String, Args: FieldConfigArgument{"x": {Type: typ}}})
		const request = `{ f(x: "1") }`
		doc, err := parser.Parse(parser.ParseParams{Source: request})
		if err != nil {
			t.Fatal(err)
		}
		key, values, _, err := normalizedKey(&schema, doc, request, "")
		if err != nil || len(values) != 1 {
			t.Fatalf("%v: got %v, %v, want one value", typ, values, err)
		}
		if other, ok := keys[key]; ok {
			t.Errorf("%v and %v have the key %q", typ, other, key)
		}
		keys[key] = typ
	}
}
