package graphql

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gql-go/graphql/language/ast"
)

// RedactLiterals returns the text of doc without the values that a client may
// have written in it, such as to log it: each number is printed as 0, each
// string as "", each list as [] and each input object as {}. Enum values,
// booleans, null and variables stay, since they tell requests of different
// shapes apart, and so do names and aliases. Comments, descriptions and
// definitions that are not executable, such as those of types, are left out.
// The text parses when doc does, and doc is not changed. It is "" for a nil
// document and for one without executable definitions.
func RedactLiterals(doc *ast.Document) string {
	if doc == nil {
		return ""
	}
	w := signatureWriter{}
	for _, definition := range doc.Definitions {
		operation, _ := definition.(*ast.OperationDefinition)
		fragment, _ := definition.(*ast.FragmentDefinition)
		if operation == nil && fragment == nil {
			continue
		}
		if w.b.Len() > 0 {
			w.b.WriteString("\n\n")
		}
		if operation != nil {
			w.operation(operation)
		} else {
			w.fragment(fragment)
		}
	}
	return w.b.String()
}

// OperationSignature returns a text that is the same for every request of one
// operation, to group them in metrics and logs. It has the operation that
// operationName selects in doc, then the fragments it uses, sorted by name,
// with literal values replaced as RedactLiterals does, without aliases, and
// with what is selected and given sorted: fields, then fragment spreads, then
// inline fragments, and arguments and variables, each by name. Requests that
// differ only in the values replaced, in aliases, in the order of what is
// sorted, in layout or in definitions that are not used have the same
// signature; the order of directives is kept, and so is that of arguments or
// variables that repeat a name, which validation rejects. The errors are those of an execution for a
// document without that operation, and doc is not changed.
func OperationSignature(doc *ast.Document, operationName string) (string, error) {
	if doc == nil {
		return "", errors.New("graphql: OperationSignature: document is nil")
	}
	var operation *ast.OperationDefinition
	fragments := map[string]*ast.FragmentDefinition{}
	for _, definition := range doc.Definitions {
		switch d := definition.(type) {
		case *ast.OperationDefinition:
			if d == nil {
				continue
			}
			if operationName == "" && operation != nil {
				return "", errors.New("Must provide operation name if query contains multiple operations.") //nolint:staticcheck // The message of an execution.
			}
			if operationName == "" || (d.Name != nil && d.Name.Value == operationName) {
				operation = d
			}
		case *ast.FragmentDefinition:
			if d != nil && d.Name != nil {
				fragments[d.Name.Value] = d
			}
		}
	}
	if operation == nil {
		if operationName != "" {
			return "", fmt.Errorf(`Unknown operation named "%v".`, operationName) //nolint:staticcheck // The message of an execution.
		}
		return "", errors.New("Must provide an operation.") //nolint:staticcheck // The message of an execution.
	}

	w := signatureWriter{signature: true, fragments: fragments, used: map[string]bool{}}
	w.operation(operation)
	// Each fragment is written apart, since which ones are used is known only
	// once those that spread them are written, and they come sorted.
	body := w.b.String()
	var texts []string
	for len(w.found) > 0 {
		found := w.found
		w.found = nil
		for _, name := range found {
			w.b.Reset()
			w.fragment(fragments[name])
			texts = append(texts, w.b.String())
		}
	}
	// A text starts with "fragment", a space and the name, which no other shares.
	slices.Sort(texts)
	return body + strings.Join(texts, ""), nil
}

// signatureWriter writes the executable definitions of a document without
// their literal values. With signature it writes no aliases and no spaces
// that are not needed, sorts what has names and notes the fragments spread.
type signatureWriter struct {
	b         strings.Builder
	signature bool
	depth     int

	fragments map[string]*ast.FragmentDefinition
	used      map[string]bool
	found     []string
}

func nameOf(name *ast.Name) string {
	if name == nil {
		return ""
	}
	return name.Value
}

func variableName(v *ast.Variable) string {
	if v == nil {
		return ""
	}
	return nameOf(v.Name)
}

// space writes a space where the layout has one and the grammar needs none.
func (w *signatureWriter) space() {
	if !w.signature {
		w.b.WriteByte(' ')
	}
}

func (w *signatureWriter) operation(op *ast.OperationDefinition) {
	// The short form of a query is written in full, so that both are one.
	if op.Operation == "" {
		w.b.WriteString(ast.OperationTypeQuery)
	} else {
		w.b.WriteString(op.Operation)
	}
	if name := nameOf(op.Name); name != "" {
		w.b.WriteByte(' ')
		w.b.WriteString(name)
	}
	w.variables(op.VariableDefinitions)
	w.directives(op.Directives)
	w.space()
	w.selectionSet(op.SelectionSet)
}

func (w *signatureWriter) fragment(f *ast.FragmentDefinition) {
	w.b.WriteString("fragment ")
	w.b.WriteString(nameOf(f.Name))
	w.variables(f.VariableDefinitions)
	if f.TypeCondition != nil {
		w.b.WriteString(" on ")
		w.b.WriteString(nameOf(f.TypeCondition.Name))
	}
	w.directives(f.Directives)
	w.space()
	w.selectionSet(f.SelectionSet)
}

func (w *signatureWriter) variables(definitions []*ast.VariableDefinition) {
	if slices.Contains(definitions, nil) {
		definitions = slices.DeleteFunc(slices.Clone(definitions), func(d *ast.VariableDefinition) bool { return d == nil })
	}
	if len(definitions) == 0 {
		return
	}
	if w.signature {
		definitions = slices.Clone(definitions)
		slices.SortStableFunc(definitions, func(a, b *ast.VariableDefinition) int {
			return cmp.Compare(variableName(a.Variable), variableName(b.Variable))
		})
	}
	w.b.WriteByte('(')
	for i, d := range definitions {
		if i > 0 {
			w.separator()
		}
		w.b.WriteByte('$')
		w.b.WriteString(variableName(d.Variable))
		w.b.WriteByte(':')
		w.space()
		w.typeOf(d.Type)
		if d.DefaultValue != nil {
			w.space()
			w.b.WriteByte('=')
			w.space()
			w.value(d.DefaultValue)
		}
		if d.Directives != nil {
			w.directives(*d.Directives)
		}
	}
	w.b.WriteByte(')')
}

// separator comes between the items of a list on one line.
func (w *signatureWriter) separator() {
	if w.signature {
		w.b.WriteByte(',')
	} else {
		w.b.WriteString(", ")
	}
}

func (w *signatureWriter) typeOf(t ast.Type) {
	// A nil pointer, in a document built by hand, writes nothing.
	switch t := t.(type) {
	case *ast.Named:
		if t != nil {
			w.b.WriteString(nameOf(t.Name))
		}
	case *ast.List:
		if t != nil {
			w.b.WriteByte('[')
			w.typeOf(t.Type)
			w.b.WriteByte(']')
		}
	case *ast.NonNull:
		if t != nil {
			w.typeOf(t.Type)
			w.b.WriteByte('!')
		}
	}
}

func (w *signatureWriter) value(value ast.Value) {
	switch v := value.(type) {
	case *ast.Variable:
		w.b.WriteByte('$')
		w.b.WriteString(variableName(v))
	case *ast.IntValue, *ast.FloatValue:
		w.b.WriteByte('0')
	case *ast.StringValue:
		w.b.WriteString(`""`)
	case *ast.ListValue:
		w.b.WriteString("[]")
	case *ast.ObjectValue:
		w.b.WriteString("{}")
	case *ast.BooleanValue:
		if v != nil && v.Value {
			w.b.WriteString("true")
		} else {
			w.b.WriteString("false")
		}
	case *ast.EnumValue:
		if v == nil {
			w.b.WriteString("null")
		} else {
			w.b.WriteString(v.Value)
		}
	default:
		w.b.WriteString("null")
	}
}

// directives keeps their order, which may matter to what executes them.
func (w *signatureWriter) directives(directives []*ast.Directive) {
	for _, d := range directives {
		if d == nil {
			continue
		}
		w.space()
		w.b.WriteByte('@')
		w.b.WriteString(nameOf(d.Name))
		w.arguments(d.Arguments)
	}
}

func (w *signatureWriter) arguments(arguments []*ast.Argument) {
	if slices.Contains(arguments, nil) {
		arguments = slices.DeleteFunc(slices.Clone(arguments), func(a *ast.Argument) bool { return a == nil })
	}
	if len(arguments) == 0 {
		return
	}
	if w.signature {
		arguments = slices.Clone(arguments)
		slices.SortStableFunc(arguments, func(a, b *ast.Argument) int { return cmp.Compare(nameOf(a.Name), nameOf(b.Name)) })
	}
	w.b.WriteByte('(')
	for i, a := range arguments {
		if i > 0 {
			w.separator()
		}
		w.b.WriteString(nameOf(a.Name))
		w.b.WriteByte(':')
		w.space()
		w.value(a.Value)
	}
	w.b.WriteByte(')')
}

func (w *signatureWriter) selectionSet(set *ast.SelectionSet) {
	if set == nil {
		w.b.WriteString("{}")
		return
	}
	if w.signature {
		w.sortedSelections(set.Selections)
		return
	}
	w.b.WriteByte('{')
	w.depth++
	for _, selection := range set.Selections {
		if !isNilSelection(selection) {
			w.line(0)
			w.selection(selection)
		}
	}
	w.depth--
	w.line(-1)
	w.b.WriteByte('}')
}

// sortedSelections writes a selection set for a signature. Selections with the
// same name, such as a field selected twice with other arguments, are ordered
// by their own text, so that the order they were written in does not show.
func (w *signatureWriter) sortedSelections(selections []ast.Selection) {
	type sorted struct {
		selection ast.Selection
		rank      int
		name      string
		text      string
	}
	items := make([]sorted, 0, len(selections))
	for _, selection := range selections {
		if !isNilSelection(selection) {
			rank, name := selectionOrder(selection)
			items = append(items, sorted{selection: selection, rank: rank, name: name})
		}
	}
	byName := func(a, b sorted) int { return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.name, b.name)) }
	slices.SortStableFunc(items, byName)
	for i := 0; i < len(items); {
		end := i + 1
		for end < len(items) && byName(items[i], items[end]) == 0 {
			end++
		}
		if end-i > 1 {
			// Each is written apart and put in the text below.
			apart := signatureWriter{signature: true, fragments: w.fragments, used: w.used, found: w.found}
			for j := i; j < end; j++ {
				apart.b.Reset()
				apart.selection(items[j].selection)
				items[j].text = apart.b.String()
				items[j].selection = nil
			}
			w.found = apart.found
			slices.SortFunc(items[i:end], func(a, b sorted) int { return cmp.Compare(a.text, b.text) })
		}
		i = end
	}
	w.b.WriteByte('{')
	for i, item := range items {
		w.line(i)
		if item.selection == nil {
			w.b.WriteString(item.text)
		} else {
			w.selection(item.selection)
		}
	}
	w.b.WriteByte('}')
}

func (w *signatureWriter) selection(selection ast.Selection) {
	switch s := selection.(type) {
	case *ast.Field:
		if alias := nameOf(s.Alias); alias != "" && !w.signature {
			w.b.WriteString(alias)
			w.b.WriteString(": ")
		}
		w.b.WriteString(nameOf(s.Name))
		w.arguments(s.Arguments)
		w.directives(s.Directives)
		if s.SelectionSet != nil {
			w.space()
			w.selectionSet(s.SelectionSet)
		}
	case *ast.FragmentSpread:
		name := nameOf(s.Name)
		if w.signature && !w.used[name] && w.fragments[name] != nil {
			w.used[name] = true
			w.found = append(w.found, name)
		}
		w.b.WriteString("...")
		w.b.WriteString(name)
		w.directives(s.Directives)
	case *ast.InlineFragment:
		w.b.WriteString("...")
		if s.TypeCondition != nil {
			w.space()
			w.b.WriteString("on ")
			w.b.WriteString(nameOf(s.TypeCondition.Name))
		}
		w.directives(s.Directives)
		w.space()
		w.selectionSet(s.SelectionSet)
	}
}

// line starts the line of the selection at index i of a set, or with -1 that
// of the brace that closes it.
func (w *signatureWriter) line(i int) {
	if w.signature {
		if i > 0 {
			w.b.WriteByte(' ')
		}
		return
	}
	w.b.WriteByte('\n')
	for range w.depth {
		w.b.WriteString("  ")
	}
}

// isNilSelection reports whether a document built by hand left the selection
// out, as nil or as a nil pointer.
func isNilSelection(selection ast.Selection) bool {
	switch s := selection.(type) {
	case *ast.Field:
		return s == nil
	case *ast.FragmentSpread:
		return s == nil
	case *ast.InlineFragment:
		return s == nil
	}
	return selection == nil
}

// selectionOrder is the place of a selection in a signature: fields, then
// fragment spreads, then inline fragments, each by name or type condition.
func selectionOrder(selection ast.Selection) (int, string) {
	switch s := selection.(type) {
	case *ast.Field:
		return 0, nameOf(s.Name)
	case *ast.FragmentSpread:
		return 1, nameOf(s.Name)
	case *ast.InlineFragment:
		if s.TypeCondition != nil {
			return 2, nameOf(s.TypeCondition.Name)
		}
	}
	return 2, ""
}
