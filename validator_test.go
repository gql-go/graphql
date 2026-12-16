package graphql

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

func TestRuleVisitors_FixesTheFunctionsOfTheLibrarysRulesOnly(t *testing.T) {
	sharing := &visitor.VisitorOptions{ShareAncestors: true}
	copying := &visitor.VisitorOptions{}
	instance := func(opts *visitor.VisitorOptions) ValidationRuleFn {
		return func(*ValidationContext) *ValidationRuleInstance {
			return &ValidationRuleInstance{VisitorOpts: opts}
		}
	}
	rules := append(append([]ValidationRuleFn{}, SpecifiedRules...), instance(sharing), instance(copying), instance(nil))

	context := NewValidationContext(nil, nil, nil)
	visitors := ruleVisitors(rules, context, &ancestorsCopy{})

	if len(visitors) != len(rules) {
		t.Fatalf("%d visitors for %d rules", len(visitors), len(rules))
	}
	for i := range SpecifiedRules {
		if visitors[i] == nil || !visitors[i].FixedVisitFuncs {
			t.Errorf("specified rule %d: its functions are looked up at every node", i)
		}
	}
	rest := visitors[len(SpecifiedRules):]
	if rest[0] != sharing || sharing.FixedVisitFuncs {
		t.Errorf("a rule that shares the ancestors: options replaced or changed")
	}
	// A rule that gets a copy of the ancestors is visited through other
	// options, and its own are left as they are.
	if rest[1] == copying || rest[1].FixedVisitFuncs || copying.FixedVisitFuncs {
		t.Errorf("a rule that copies the ancestors: options kept or changed")
	}
	if rest[2] != nil {
		t.Errorf("a rule without options: got %v", rest[2])
	}
}

func variableUsagesSchema(t *testing.T) *Schema {
	t.Helper()
	input := NewInputObject(InputObjectConfig{
		Name: "In",
		Fields: InputObjectConfigFieldMap{
			"a": &InputObjectFieldConfig{Type: Int, DefaultValue: 2},
			"b": &InputObjectFieldConfig{Type: NewList(NewNonNull(Int))},
		},
	})
	var query *Object
	query = NewObject(ObjectConfig{
		Name: "Query",
		Fields: FieldsThunk(func() Fields {
			return Fields{
				"field": &Field{
					Type: query,
					Args: FieldConfigArgument{
						"int":  &ArgumentConfig{Type: Int, DefaultValue: 1},
						"req":  &ArgumentConfig{Type: NewNonNull(Int)},
						"list": &ArgumentConfig{Type: NewList(NewList(Int))},
						"obj":  &ArgumentConfig{Type: input},
					},
				},
				"leaf": &Field{Type: String},
			}
		}),
	})
	schema, err := NewSchema(SchemaConfig{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

func sameVariableUsages(a, b []*VariableUsage) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	for i := range a {
		if a[i].Node != b[i].Node || a[i].Type != b[i].Type || a[i].hasLocationDefault != b[i].hasLocationDefault || a[i].parentObject != b[i].parentObject {
			return false
		}
	}
	return true
}

// The collector finds in an operation or a fragment the variables that a
// visit of it finds, in the same order, with the same types and defaults.
func TestCollectVariableUsages_MatchesTheVisit(t *testing.T) {
	schema := variableUsagesSchema(t)
	documents := []string{
		`{ leaf }`,
		`query ($a: Int, $b: Int = 3) @skip(if: $a) {
			field(int: $a, req: $b, list: [[$a], $b, [1, $c]], obj: {a: $a, b: [$b, 2], unknown: $u}) {
				leaf @include(if: $c) @unknown(arg: $d)
				... @skip(if: $e) { unknown(arg: $f) { leaf } }
				... on Query { field(unknown: $g, obj: $h) { ...F } }
				...F @include(if: $i)
			}
			alias: field(int: $n) @skip(if: $o) { leaf @include(if: $p) }
		}
		fragment F on Query @skip(if: $j) { field(list: $k, obj: {b: $l}) { leaf } }
		fragment G on Unknown { field(int: $m) { leaf } }
		mutation ($x: Int) { field(int: $x) { leaf } }
		subscription { field(req: $y, int: "s", list: 1.5, obj: {a: true, b: null}) { leaf } }`,
	}
	total := 0
	for _, document := range documents {
		doc, err := parser.Parse(parser.ParseParams{Source: document})
		if err != nil {
			t.Fatal(err)
		}
		for _, definition := range doc.Definitions {
			node := definition.(HasSelectionSet)
			want := visitVariableUsages(schema, node)
			got, ok := collectVariableUsages(schema, node)
			if !ok {
				t.Errorf("%s: left to the visit", node.GetKind())
			}
			if !sameVariableUsages(got, want) {
				t.Errorf("%s: collected %d usages, different from the %d of the visit", node.GetKind(), len(got), len(want))
			}
			total += len(want)
		}
	}
	if total != 25 {
		t.Errorf("the documents use %d variables, want 25", total)
	}
}

// Nil pointers in a hand-built tree are passed over, as the visit passes
// over them.
func TestCollectVariableUsages_NilNodes(t *testing.T) {
	schema := variableUsagesSchema(t)
	variable := &ast.Variable{Kind: kinds.Variable, Name: &ast.Name{Kind: kinds.Name, Value: "a"}}
	operation := &ast.OperationDefinition{
		Kind:                kinds.OperationDefinition,
		Operation:           ast.OperationTypeQuery,
		VariableDefinitions: []*ast.VariableDefinition{nil},
		Directives:          []*ast.Directive{nil},
		SelectionSet: &ast.SelectionSet{
			Kind: kinds.SelectionSet,
			Selections: []ast.Selection{
				nil,
				(*ast.Field)(nil),
				(*ast.FragmentSpread)(nil),
				(*ast.InlineFragment)(nil),
				&ast.Field{
					Kind: kinds.Field,
					Name: &ast.Name{Kind: kinds.Name, Value: "field"},
					Arguments: []*ast.Argument{
						nil,
						{Kind: kinds.Argument, Name: &ast.Name{Kind: kinds.Name, Value: "int"}},
						{Kind: kinds.Argument, Value: (*ast.Variable)(nil)},
						{Kind: kinds.Argument, Value: (*ast.ListValue)(nil)},
						{Kind: kinds.Argument, Value: (*ast.ObjectValue)(nil)},
						{Kind: kinds.Argument, Value: (*ast.IntValue)(nil)},
						{Kind: kinds.Argument, Value: &ast.ObjectValue{Kind: kinds.ObjectValue, Fields: []*ast.ObjectField{nil}}},
						{Kind: kinds.Argument, Name: &ast.Name{Kind: kinds.Name, Value: "int"}, Value: variable},
					},
				},
			},
		},
	}
	want := visitVariableUsages(schema, operation)
	got, ok := collectVariableUsages(schema, operation)
	if !ok || !sameVariableUsages(got, want) || len(got) != 1 || got[0].Node != variable {
		t.Errorf("collected %v (known: %v), want the one variable the visit finds, %v", got, ok, want)
	}
}

type otherDefinition struct{ *ast.OperationDefinition }

type otherValue struct{ *ast.IntValue }

type otherSelection struct{ *ast.Field }

// A node that is not one of package ast, or whose kind is not that of its
// type, is walked by the visit only, and VariableUsages gives its answer.
func TestCollectVariableUsages_LeavesOtherNodesToTheVisit(t *testing.T) {
	schema := variableUsagesSchema(t)
	parse := func() *ast.OperationDefinition {
		doc, err := parser.Parse(parser.ParseParams{
			Source: `query Q($v: Int) @skip(if: $a) { f: field(int: $b, list: [$c], obj: {a: $d}) { ...F ... on Query { leaf } } }`,
		})
		if err != nil {
			t.Fatal(err)
		}
		return doc.Definitions[0].(*ast.OperationDefinition)
	}
	field := func(op *ast.OperationDefinition) *ast.Field { return op.SelectionSet.Selections[0].(*ast.Field) }
	changes := map[string]func(op *ast.OperationDefinition) HasSelectionSet{
		"another type of definition": func(op *ast.OperationDefinition) HasSelectionSet { return otherDefinition{op} },
		"a nil operation":            func(*ast.OperationDefinition) HasSelectionSet { return (*ast.OperationDefinition)(nil) },
		"a nil fragment":             func(*ast.OperationDefinition) HasSelectionSet { return (*ast.FragmentDefinition)(nil) },
		"operation kind":             func(op *ast.OperationDefinition) HasSelectionSet { op.Kind = ""; return op },
		"fragment kind": func(*ast.OperationDefinition) HasSelectionSet {
			return &ast.FragmentDefinition{Kind: kinds.OperationDefinition}
		},
		"variable definition kind": func(op *ast.OperationDefinition) HasSelectionSet {
			op.VariableDefinitions[0].Kind = kinds.Field
			return op
		},
		"directive kind":     func(op *ast.OperationDefinition) HasSelectionSet { op.Directives[0].Kind = ""; return op },
		"selection set kind": func(op *ast.OperationDefinition) HasSelectionSet { op.SelectionSet.Kind = ""; return op },
		"field kind":         func(op *ast.OperationDefinition) HasSelectionSet { field(op).Kind = ""; return op },
		"argument kind":      func(op *ast.OperationDefinition) HasSelectionSet { field(op).Arguments[0].Kind = ""; return op },
		"variable kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[0].Value.(*ast.Variable).Kind = kinds.IntValue
			return op
		},
		"list kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[1].Value.(*ast.ListValue).Kind = ""
			return op
		},
		"object kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[2].Value.(*ast.ObjectValue).Kind = ""
			return op
		},
		"object field kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[2].Value.(*ast.ObjectValue).Fields[0].Kind = ""
			return op
		},
		"scalar kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[0].Value = &ast.IntValue{Kind: kinds.Variable}
			return op
		},
		"another type of value": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[0].Value = otherValue{&ast.IntValue{Kind: kinds.IntValue}}
			return op
		},
		"another type of selection": func(op *ast.OperationDefinition) HasSelectionSet {
			leaf := &ast.Field{Kind: kinds.Field, Name: &ast.Name{Kind: kinds.Name, Value: "leaf"}}
			op.SelectionSet.Selections = append(op.SelectionSet.Selections, otherSelection{leaf})
			return op
		},
		"operation name kind": func(op *ast.OperationDefinition) HasSelectionSet { op.Name.Kind = kinds.Field; return op },
		"directive name kind": func(op *ast.OperationDefinition) HasSelectionSet {
			op.Directives[0].Name.Kind = kinds.Directive
			return op
		},
		"field alias kind": func(op *ast.OperationDefinition) HasSelectionSet { field(op).Alias.Kind = kinds.Field; return op },
		"field name kind":  func(op *ast.OperationDefinition) HasSelectionSet { field(op).Name.Kind = kinds.Field; return op },
		"argument name kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[0].Name.Kind = kinds.Argument
			return op
		},
		"variable name kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[0].Value.(*ast.Variable).Name.Kind = kinds.Argument
			return op
		},
		"object field name kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).Arguments[2].Value.(*ast.ObjectValue).Fields[0].Name.Kind = kinds.ObjectField
			return op
		},
		"spread name kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).SelectionSet.Selections[0].(*ast.FragmentSpread).Name.Kind = kinds.Field
			return op
		},
		"type condition kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).SelectionSet.Selections[1].(*ast.InlineFragment).TypeCondition.Kind = kinds.InlineFragment
			return op
		},
		"type condition name kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).SelectionSet.Selections[1].(*ast.InlineFragment).TypeCondition.Name.Kind = kinds.Field
			return op
		},
		"fragment name kind": func(*ast.OperationDefinition) HasSelectionSet {
			return &ast.FragmentDefinition{Kind: kinds.FragmentDefinition, Name: &ast.Name{Kind: kinds.Field}}
		},
		"fragment type condition kind": func(*ast.OperationDefinition) HasSelectionSet {
			return &ast.FragmentDefinition{Kind: kinds.FragmentDefinition, TypeCondition: &ast.Named{Kind: kinds.Field}}
		},
		"spread kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).SelectionSet.Selections[0].(*ast.FragmentSpread).Kind = ""
			return op
		},
		"inline fragment kind": func(op *ast.OperationDefinition) HasSelectionSet {
			field(op).SelectionSet.Selections[1].(*ast.InlineFragment).Kind = ""
			return op
		},
	}
	for name, change := range changes {
		node := change(parse())
		if _, ok := collectVariableUsages(schema, node); ok {
			t.Errorf("%s: collected, want it left to the visit", name)
			continue
		}
		if name == "a nil operation" || name == "a nil fragment" {
			continue
		}
		want := visitVariableUsages(schema, node)
		got := NewValidationContext(schema, nil, nil).VariableUsages(node)
		if !sameVariableUsages(got, want) {
			t.Errorf("%s: VariableUsages gives %d usages, the visit %d", name, len(got), len(want))
		}
	}

	// The kind of a value without children matters for each of its types.
	for _, value := range []ast.Value{
		&ast.FloatValue{}, &ast.StringValue{}, &ast.BooleanValue{}, &ast.EnumValue{}, &ast.NullValue{},
	} {
		op := parse()
		field(op).Arguments[0].Value = value
		if _, ok := collectVariableUsages(schema, op); ok {
			t.Errorf("%T without its kind: collected, want it left to the visit", value)
		}
	}
}

// A variable definition without a type makes TypeInfo panic when it is
// entered; the collector enters the definitions as the visit does, so both
// fail the same way.
func TestCollectVariableUsages_EntersVariableDefinitions(t *testing.T) {
	schema := variableUsagesSchema(t)
	operation := &ast.OperationDefinition{
		Kind:                kinds.OperationDefinition,
		Operation:           ast.OperationTypeQuery,
		VariableDefinitions: []*ast.VariableDefinition{{Kind: kinds.VariableDefinition}},
	}
	panics := func(find func()) (panicked bool) {
		defer func() { panicked = recover() != nil }()
		find()
		return false
	}
	if !panics(func() { visitVariableUsages(schema, operation) }) {
		t.Fatal("the visit does not panic: the test no longer shows that the definitions are entered")
	}
	if !panics(func() { collectVariableUsages(schema, operation) }) {
		t.Error("the collector does not panic where the visit does")
	}
}

// A tree nested deeper than the parser allows by default is left to the
// visit, which does not recurse, in selection sets as in values.
func TestCollectVariableUsages_LeavesDeepTreesToTheVisit(t *testing.T) {
	schema := variableUsagesSchema(t)
	shapes := map[string]func(depth int) string{
		"selection sets": func(depth int) string {
			return strings.Repeat("{ field(int: $a) ", depth) + "{ leaf }" + strings.Repeat(" }", depth)
		},
		"lists": func(depth int) string {
			return "{ field(list: " + strings.Repeat("[", depth) + "$a" + strings.Repeat("]", depth) + ") { leaf } }"
		},
		"objects": func(depth int) string {
			return "{ field(obj: " + strings.Repeat("{a: ", depth) + "$a" + strings.Repeat("}", depth) + ") { leaf } }"
		},
	}
	operation := func(document string) *ast.OperationDefinition {
		doc, err := parser.Parse(parser.ParseParams{Source: document, Options: parser.ParseOptions{MaxDepth: -1}})
		if err != nil {
			t.Fatal(err)
		}
		return doc.Definitions[0].(*ast.OperationDefinition)
	}
	for name, shape := range shapes {
		shallow := operation(shape(parser.DefaultMaxDepth / 2))
		if got, ok := collectVariableUsages(schema, shallow); !ok || !sameVariableUsages(got, visitVariableUsages(schema, shallow)) {
			t.Errorf("%s within the depth: collected %d usages (known: %v), different from the visit", name, len(got), ok)
		}
		deep := operation(shape(parser.DefaultMaxDepth + 10))
		if _, ok := collectVariableUsages(schema, deep); ok {
			t.Errorf("%s past the depth: collected, want it left to the visit", name)
		}
		want := visitVariableUsages(schema, deep)
		if got := NewValidationContext(schema, nil, nil).VariableUsages(deep); len(want) == 0 || !sameVariableUsages(got, want) {
			t.Errorf("%s past the depth: VariableUsages gives %d usages, the visit %d", name, len(got), len(want))
		}
	}
}

// The depth counts nesting, not siblings: a wide tree, with more siblings
// than the depth allows levels, is still collected.
func TestCollectVariableUsages_CollectsWideTrees(t *testing.T) {
	schema := variableUsagesSchema(t)
	wide := parser.DefaultMaxDepth + 10
	documents := map[string]string{
		"selection sets": "{ " + strings.Repeat("field(int: $a) { leaf } ", wide) + "}",
		"lists":          "{ field(list: [" + strings.Repeat("[$a] ", wide) + "]) { leaf } }",
		"objects":        "{ " + strings.Repeat("field(obj: {a: $a}) { leaf } ", wide) + "}",
	}
	for name, document := range documents {
		doc, err := parser.Parse(parser.ParseParams{Source: document})
		if err != nil {
			t.Fatal(err)
		}
		operation := doc.Definitions[0].(*ast.OperationDefinition)
		got, ok := collectVariableUsages(schema, operation)
		if !ok || len(got) != wide || !sameVariableUsages(got, visitVariableUsages(schema, operation)) {
			t.Errorf("%s: collected %d usages (known: %v), want the %d of the visit", name, len(got), ok, wide)
		}
	}
}
