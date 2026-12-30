package graphql

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

// normalization is a request whose operation is run with synthetic variables
// in place of its fully-literal field-argument values. Two queries that differ
// only in literal values collapse to one normalized form, so a PlanCache keyed
// on it can reuse a single *Plan across arbitrary literal variations.
//
// key gives the key of that form and the values taken out, which every request
// needs, and document builds the form itself, which only a miss does. Both take
// the same literals, in the same order, through normCtx.take, so that the
// names of the values are those of the variables in the plan.
//
// Scope (first cut, intentional):
//   - Only field arguments are normalized. Directive arguments
//     (@skip(if: true), @deprecated(reason: "..."), etc.) stay as
//     literals — they're rare and rule-bound.
//   - Only fully-literal argument values are extracted as a single
//     synth variable. A value containing a variable somewhere
//     (e.g. {a: 1, b: $foo}) is left untouched.
//   - Abstract-typed sub-selections (Interface/Union returns) are
//     not recursed into — type inference for arg positions across
//     concrete-type branches is more bookkeeping than first-cut
//     warrants. Wide queries that shape parametric calls at the
//     top level get the win regardless.
//   - Fragment definitions stay as-is. Real-world parametric
//     queries usually carry their literals at the call site, not
//     in fragment definitions.
//
// Synth variable naming uses the prefix `__pcv` (plan-cache-var) to
// minimize collision with hand-authored variable names. query is the
// text of doc: without the prefix in it, no name can collide.
type normalization struct {
	schema *Schema
	doc    *ast.Document
	op     *ast.OperationDefinition
	root   *Object
	// taken holds the variable names of the document, when one of them may be
	// that of a synthetic variable.
	taken map[string]bool
}

// newNormalization returns the normalization of the operation of doc, or nil
// when there is none to tell, as when operationName is not found.
func newNormalization(schema *Schema, doc *ast.Document, query, operationName string) (*normalization, error) {
	if schema == nil || doc == nil {
		return nil, nil
	}

	var op *ast.OperationDefinition
	var foundOps int
	for _, def := range doc.Definitions {
		if d, ok := def.(*ast.OperationDefinition); ok {
			foundOps++
			if operationName == "" || (d.GetName() != nil && d.GetName().Value == operationName) {
				op = d
			}
		}
	}
	if op == nil || foundOps > 1 && operationName == "" {
		return nil, nil
	}

	rootType, err := getOperationRootType(*schema, op)
	if err != nil {
		return nil, err
	}

	n := &normalization{schema: schema, doc: doc, op: op, root: rootType}
	// Synthetic names skip every variable name the document declares or
	// uses: one would otherwise define a reference that validation must
	// reject as undefined.
	if strings.Contains(query, syntheticPrefix) {
		n.taken = variableNames(doc)
	}
	return n, nil
}

// key returns the key of the normalized document, and the values of its
// synthetic variables, which callers merge into the request's Args before
// ExecutePlan.
func (n *normalization) key(operationName string) (string, map[string]interface{}) {
	ctx := normCtx{schema: n.schema, taken: n.taken}
	key := fingerprint(n.doc, n.op, operationName, &ctx, n.root)
	return key, ctx.synthArgs
}

// document returns the normalized document: a clone of the operation with
// its arguments rewritten and the definitions of the synthetic variables added,
// and the other definitions as they are.
func (n *normalization) document() *ast.Document {
	ctx := normCtx{schema: n.schema, taken: n.taken}
	newOp := cloneOperation(n.op)
	ctx.normalizeSelectionSet(newOp.SelectionSet, n.root)

	if len(ctx.synthArgs) == 0 {
		return n.doc
	}

	// Append the new synth-variable definitions to the operation.
	newOp.VariableDefinitions = append(newOp.VariableDefinitions, ctx.newVarDefs...)

	// Build a new doc containing the normalized op + the rest of the
	// definitions (fragments) unchanged. Order preserved: op stays in
	// its original slot.
	newDefs := make([]ast.Node, 0, len(n.doc.Definitions))
	for _, def := range n.doc.Definitions {
		if def == n.op {
			newDefs = append(newDefs, newOp)
		} else {
			newDefs = append(newDefs, def)
		}
	}
	return &ast.Document{Kind: n.doc.Kind, Loc: n.doc.Loc, Definitions: newDefs}
}

// fingerprintDocument produces a canonical string identifying the
// normalized structural shape of `op` (and any fragments it spreads,
// recursively). Two queries with the same shape — but possibly
// different extracted literals — produce the same fingerprint, so
// they collapse to one PlanCache entry.
//
// The fingerprint captures: operation type, operation name, variable
// definitions with their default values, directives wherever they
// appear, descriptions, and the selection tree (field names, arg names, sub-
// selections, fragment spreads), followed by every other definition
// of the document. Literal values that survived normalization are
// encoded by kind and content, strings with their length, so that no
// two different documents write the same bytes.
func fingerprintDocument(doc *ast.Document, op *ast.OperationDefinition, operationName string) string {
	return fingerprint(doc, op, operationName, nil, nil)
}

// fingerprint is fingerprintDocument of the document that norm normalizes, whose
// operation has the root type root. norm may be nil.
func fingerprint(doc *ast.Document, op *ast.OperationDefinition, operationName string, norm *normCtx, root *Object) string {
	// The key is the written bytes themselves, not a hash of them: a hit
	// reuses the plan without looking at the document, so two documents must
	// never share a key.
	var b strings.Builder
	w := fingerprintWriter{h: &b, fragments: collectFragmentDefs(doc), norm: norm}
	w.writeString("OP:")
	w.writeString(string(op.Operation))
	w.writeByte(0)
	w.writeString(operationName)
	w.writeByte(0)
	// Resolvers read the name from ResolveInfo.Operation, also when the
	// request selects the operation without naming it.
	if op.Name != nil {
		w.writeString(op.Name.Value)
	}
	w.writeByte(0)
	w.writeDescription(op.Description)
	w.writeVariableDefs(op.VariableDefinitions)
	w.writeDirectives(op.Directives)
	w.writeSelections(op.SelectionSet, root)
	// Validation, which runs only on a miss, checks the whole document, so
	// the key covers the definitions the operation does not use as well.
	wroteSource := false
	for _, def := range doc.Definitions {
		switch d := def.(type) {
		case *ast.OperationDefinition:
			if d != op {
				w.writeOperation(d)
			}
		case *ast.FragmentDefinition:
			w.writeFragmentDefinition(d)
		default:
			// Validation rejects other definitions in an executable document,
			// so they only need a distinct key: the document's source, once,
			// in linear time.
			if !wroteSource {
				wroteSource = true
				w.writeDocumentSource(def)
			}
		}
	}
	return b.String()
}

func collectFragmentDefs(doc *ast.Document) map[string]*ast.FragmentDefinition {
	out := map[string]*ast.FragmentDefinition{}
	for _, def := range doc.Definitions {
		if fd, ok := def.(*ast.FragmentDefinition); ok && fd.Name != nil {
			out[fd.Name.Value] = fd
		}
	}
	return out
}

// fingerprintWriter walks the AST and writes its canonical bytes.
// Separate from the normalizer's mutating walker because we
// need a different traversal: we follow fragment spreads here (so
// spread-reachable structure participates in the cache key), but we
// don't rewrite anything.
type fingerprintWriter struct {
	h         *strings.Builder
	fragments map[string]*ast.FragmentDefinition
	visited   map[string]bool
	// expanding counts the fragment bodies being written inside each
	// other, which stop at parser.DefaultMaxDepth so that a long chain of
	// fragments cannot exhaust the stack. The key stays distinct, since
	// every fragment definition is also written on its own.
	expanding int
	// norm, when set, takes literals out of the operation as they are written.
	norm *normCtx
}

func (w *fingerprintWriter) writeString(s string) { w.h.WriteString(s) }
func (w *fingerprintWriter) writeByte(b byte)     { w.h.WriteByte(b) }

func (w *fingerprintWriter) writeVariableDefs(defs []*ast.VariableDefinition) {
	w.writeString("VD(")
	for _, d := range defs {
		if d == nil || d.Variable == nil || d.Variable.Name == nil {
			continue
		}
		w.writeString(d.Variable.Name.Value)
		w.writeByte(':')
		w.writeDescription(d.Description)
		w.writeType(d.Type)
		if d.DefaultValue != nil {
			// The plan reads defaults from the document it was built from.
			w.writeByte('=')
			w.writeValue(d.DefaultValue)
		}
		if d.Directives != nil {
			// Validation checks them, and runs only on a miss.
			w.writeDirectives(*d.Directives)
		}
		w.writeByte(',')
	}
	w.writeByte(')')
}

func (w *fingerprintWriter) writeType(t ast.Type) {
	switch tt := t.(type) {
	case *ast.NonNull:
		w.writeType(tt.Type)
		w.writeByte('!')
	case *ast.List:
		w.writeByte('[')
		w.writeType(tt.Type)
		w.writeByte(']')
	case *ast.Named:
		if tt != nil && tt.Name != nil {
			w.writeString(tt.Name.Value)
		}
	}
}

// writeSelectionSet writes selections with their literals.
func (w *fingerprintWriter) writeSelectionSet(sel *ast.SelectionSet) { w.writeSelections(sel, nil) }

// writeSelections writes selections on an object of the type parent, with the
// literals that normalization takes out as variables, or as they are when
// parent is nil.
func (w *fingerprintWriter) writeSelections(sel *ast.SelectionSet, parent *Object) {
	if sel == nil {
		return
	}
	w.writeByte('{')
	for _, isel := range sel.Selections {
		switch s := isel.(type) {
		case *ast.Field:
			if s.Alias != nil {
				w.writeString(s.Alias.Value)
				w.writeByte(':')
			}
			if s.Name != nil {
				w.writeString(s.Name.Value)
			}
			defs, below := w.norm.fieldTypes(s, parent)
			w.writeFieldArguments(s.Arguments, defs)
			w.writeDirectives(s.Directives)
			w.writeSelections(s.SelectionSet, below)
			w.writeByte(';')
		case *ast.InlineFragment:
			w.writeString("...")
			if s.TypeCondition != nil && s.TypeCondition.Name != nil {
				w.writeString(s.TypeCondition.Name.Value)
			}
			w.writeDirectives(s.Directives)
			w.writeSelections(s.SelectionSet, w.norm.conditionType(s, parent))
			w.writeByte(';')
		case *ast.FragmentSpread:
			w.writeString("...")
			if s.Name != nil {
				w.writeString(s.Name.Value)
				w.writeDirectives(s.Directives)
				w.writeByte(';')
				w.writeFragmentBody(s.Name.Value)
			}
		}
	}
	w.writeByte('}')
}

func (w *fingerprintWriter) writeFragmentBody(name string) {
	if w.visited == nil {
		w.visited = map[string]bool{}
	}
	if w.visited[name] || w.expanding >= parser.DefaultMaxDepth {
		return
	}
	w.visited[name] = true
	w.expanding++
	defer func() { w.expanding-- }()
	frag, ok := w.fragments[name]
	if !ok {
		return
	}
	w.writeByte('F')
	if frag.TypeCondition != nil && frag.TypeCondition.Name != nil {
		w.writeString(frag.TypeCondition.Name.Value)
	}
	w.writeDirectives(frag.Directives)
	w.writeSelectionSet(frag.SelectionSet)
}

// writeDocumentSource writes the source text of the document that def belongs
// to. A definition without a source, from a document built in code, gets a
// key of its own.
func (w *fingerprintWriter) writeDocumentSource(def ast.Node) {
	w.writeByte('X')
	if loc := def.GetLoc(); loc != nil && loc.Source != nil {
		w.writeString(strconv.Itoa(len(loc.Source.Body)))
		w.writeByte(':')
		_, _ = w.h.Write(loc.Source.Body)
		return
	}
	w.writeString(fmt.Sprintf("%p", def))
}

// writeDescription writes the description of an operation, a fragment or a
// variable definition: a hit gives resolvers the document of the request
// that filled the entry, descriptions included.
func (w *fingerprintWriter) writeDescription(description *ast.StringValue) {
	if description == nil {
		w.writeByte('-')
		return
	}
	w.writeValue(description)
}

// writeOperation writes an operation other than the one being executed.
func (w *fingerprintWriter) writeOperation(op *ast.OperationDefinition) {
	w.writeByte('O')
	w.writeString(string(op.Operation))
	w.writeByte(0)
	if op.Name != nil {
		w.writeString(op.Name.Value)
	}
	w.writeByte(0)
	w.writeDescription(op.Description)
	w.writeVariableDefs(op.VariableDefinitions)
	w.writeDirectives(op.Directives)
	w.writeSelectionSet(op.SelectionSet)
}

// writeFragmentDefinition writes a fragment definition in full, whether the
// operation uses it or not.
func (w *fingerprintWriter) writeFragmentDefinition(frag *ast.FragmentDefinition) {
	w.writeByte('G')
	if frag.Name != nil {
		w.writeString(frag.Name.Value)
	}
	w.writeByte(0)
	if frag.TypeCondition != nil && frag.TypeCondition.Name != nil {
		w.writeString(frag.TypeCondition.Name.Value)
	}
	w.writeDescription(frag.Description)
	w.writeDirectives(frag.Directives)
	w.writeSelectionSet(frag.SelectionSet)
}

// writeArguments writes arguments with their literals.
func (w *fingerprintWriter) writeArguments(args []*ast.Argument) {
	w.writeFieldArguments(args, argumentDefs{})
}

// writeFieldArguments writes the arguments that defs defines, those that
// normalization takes out as their variable and its type.
func (w *fingerprintWriter) writeFieldArguments(args []*ast.Argument, defs argumentDefs) {
	if len(args) == 0 {
		return
	}
	w.writeByte('(')
	for _, a := range args {
		if a == nil || a.Name == nil {
			continue
		}
		w.writeString(a.Name.Value)
		w.writeByte('=')
		if def := defs.named(a.Name.Value); def == nil {
			w.writeValue(a.Value)
		} else if name, ok := w.norm.take(a.Value, def.Type); !ok {
			w.writeValue(a.Value)
		} else {
			// The colon, which no name has, tells it from a variable that the
			// document has.
			w.writeByte('V')
			w.writeString(name)
			w.writeByte(':')
			w.writeInputType(def.Type)
		}
		w.writeByte(',')
	}
	w.writeByte(')')
}

func (w *fingerprintWriter) writeInputType(t Input) {
	switch t := t.(type) {
	case *NonNull:
		w.writeInputType(t.OfType.(Input))
		w.writeByte('!')
	case *List:
		w.writeByte('[')
		w.writeInputType(t.OfType.(Input))
		w.writeByte(']')
	default:
		w.writeString(t.Name())
	}
}

// writeDirectives writes directives with their arguments: the planner
// evaluates literal @include and @skip, and resolvers can read any
// directive from ResolveInfo.FieldASTs, so they are part of the plan.
func (w *fingerprintWriter) writeDirectives(directives []*ast.Directive) {
	for _, d := range directives {
		if d == nil || d.Name == nil {
			continue
		}
		w.writeByte('@')
		w.writeString(d.Name.Value)
		w.writeArguments(d.Arguments)
	}
}

// writeValue writes canonical bytes for an ast.Value. Variables are
// written by name (so synth var names from normalization participate
// in the key). Literals that survived normalization are written as
// their kind+content — two identical un-extractable literals map to
// the same fingerprint, two different ones don't.
func (w *fingerprintWriter) writeValue(v ast.Value) {
	switch n := v.(type) {
	case nil:
		w.writeByte('n')
	case *ast.Variable:
		w.writeByte('V')
		if n.Name != nil {
			w.writeString(n.Name.Value)
		}
	case *ast.IntValue:
		w.writeByte('i')
		w.writeString(n.Value)
	case *ast.FloatValue:
		w.writeByte('f')
		w.writeString(n.Value)
	case *ast.StringValue:
		// A string can contain the separators, so its length comes first.
		w.writeByte('s')
		w.writeString(strconv.Itoa(len(n.Value)))
		w.writeByte(':')
		w.writeString(n.Value)
	case *ast.BooleanValue:
		w.writeByte('b')
		if n.Value {
			w.writeByte('1')
		} else {
			w.writeByte('0')
		}
	case *ast.NullValue:
		w.writeByte('N')
	case *ast.EnumValue:
		w.writeByte('e')
		w.writeString(n.Value)
	case *ast.ListValue:
		w.writeByte('[')
		for _, item := range n.Values {
			w.writeValue(item)
			w.writeByte(',')
		}
		w.writeByte(']')
	case *ast.ObjectValue:
		w.writeByte('{')
		for _, f := range n.Fields {
			if f == nil || f.Name == nil {
				continue
			}
			w.writeString(f.Name.Value)
			w.writeByte('=')
			w.writeValue(f.Value)
			w.writeByte(',')
		}
		w.writeByte('}')
	}
}

// normCtx threads state across the recursive walk: schema for type
// lookups, synth counter, accumulated args + var defs.
type normCtx struct {
	schema     *Schema
	counter    int
	synthArgs  map[string]interface{}
	newVarDefs []*ast.VariableDefinition
	// taken holds the variable names of the document, when one of them may be
	// that of a synthetic variable.
	taken map[string]bool
}

// syntheticPrefix starts the names of the variables normalization adds.
const syntheticPrefix = "__pcv"

func (c *normCtx) nextName() string {
	for {
		n := syntheticPrefix + strconv.Itoa(c.counter)
		c.counter++
		if !c.taken[n] {
			return n
		}
	}
}

// normalizeSelectionSet walks selections under the given parent type.
// Inline fragments are followed (with type-condition awareness);
// fragment spreads are skipped (literals inside named fragments stay).
func (c *normCtx) normalizeSelectionSet(sel *ast.SelectionSet, parentType *Object) {
	if sel == nil {
		return
	}
	for _, isel := range sel.Selections {
		switch s := isel.(type) {
		case *ast.Field:
			c.normalizeField(s, parentType)
		case *ast.InlineFragment:
			c.normalizeSelectionSet(s.SelectionSet, c.conditionType(s, parentType))
		case *ast.FragmentSpread:
			// Skipped: see scope note in normalizeDocument.
		}
	}
}

// normalizeField rewrites a field's arguments in place (the field
// AST is already a clone of the original) and recurses into its
// sub-selection if the return type is a concrete Object.
func (c *normCtx) normalizeField(f *ast.Field, parentType *Object) {
	defs, below := c.fieldTypes(f, parentType)
	for _, arg := range f.Arguments {
		if arg == nil || arg.Name == nil {
			continue
		}
		if def := defs.named(arg.Name.Value); def != nil {
			if newVal, ok := c.tryExtract(arg.Value, def.Type); ok {
				arg.Value = newVal
			}
		}
	}
	if below != nil {
		c.normalizeSelectionSet(f.SelectionSet, below)
	}
}

// fieldTypes returns the arguments that the field f of parent defines, and the
// type of the selections below it, or nil when their literals stay: those of a
// field that is not known, or that does not return a concrete Object. List and
// NonNull wrappers are unwrapped.
func (c *normCtx) fieldTypes(f *ast.Field, parent *Object) (argumentDefs, *Object) {
	if parent == nil || f.Name == nil || len(f.Arguments) == 0 && f.SelectionSet == nil {
		return argumentDefs{}, nil
	}
	def := getFieldDef(*c.schema, parent, f.Name.Value)
	if def == nil {
		return argumentDefs{}, nil
	}
	below, _ := unwrapToNamed(def.Type).(*Object)
	return argumentDefsFor(f.Arguments, def.Args), below
}

// argumentDefs finds the arguments of a field by name.
type argumentDefs struct {
	list   []*Argument
	byName map[string]*Argument
}

// argumentDefsFor returns defs to look args up in, with an index only when both
// are many, so that a common field costs no map and a wide one no search of
// all of defs for each of args.
func argumentDefsFor(args []*ast.Argument, defs []*Argument) argumentDefs {
	const few = 8
	if len(args) <= few || len(defs) <= few {
		return argumentDefs{list: defs}
	}
	byName := make(map[string]*Argument, len(defs))
	for _, def := range defs {
		byName[def.PrivateName] = def
	}
	return argumentDefs{byName: byName}
}

func (d argumentDefs) named(name string) *Argument {
	if d.byName != nil {
		return d.byName[name]
	}
	return argumentNamed(d.list, name)
}

// conditionType returns the type of the selections of an inline fragment on
// parent, or nil when parent is nil.
func (c *normCtx) conditionType(f *ast.InlineFragment, parent *Object) *Object {
	if parent != nil && f.TypeCondition != nil {
		if t, err := typeFromAST(*c.schema, f.TypeCondition); err == nil {
			if object, ok := t.(*Object); ok {
				return object
			}
		}
	}
	return parent
}

// tryExtract attempts to replace the entire `value` AST with a synth
// variable. Returns the replacement *ast.Variable + true on success;
// returns the original value + false when extraction isn't safe
// (variable already present anywhere in the value).
func (c *normCtx) tryExtract(value ast.Value, expected Input) (ast.Value, bool) {
	name, ok := c.take(value, expected)
	if !ok {
		return value, false
	}
	c.newVarDefs = append(c.newVarDefs, ast.NewVariableDefinition(&ast.VariableDefinition{
		Variable: ast.NewVariable(&ast.Variable{Name: ast.NewName(&ast.Name{Value: name})}),
		Type:     typeASTFromGoType(expected),
	}))
	return ast.NewVariable(&ast.Variable{Name: ast.NewName(&ast.Name{Value: name})}), true
}

// take keeps in synthArgs the value of a literal that a variable can replace,
// and returns the name of the variable, or false when the literal stays.
func (c *normCtx) take(value ast.Value, expected Input) (string, bool) {
	if value == nil {
		return "", false
	}
	if _, isVar := value.(*ast.Variable); isVar {
		return "", false
	}
	if valueHasVariables(value) {
		return "", false
	}
	if valueHasNull(value) {
		// Extraction coerces with the legacy rules, which drop explicit
		// nulls; keeping the literal preserves them for spec mode and
		// ArgumentState.
		return "", false
	}
	if expected == nil {
		return "", false
	}
	if valueOmitsDefault(value, expected) {
		// Extraction would store the default as if the field were sent,
		// and ArgumentState would read it as set.
		return "", false
	}
	// The executor coerces the extracted value as a variable, so it is
	// stored as a client would send it. A literal that has no such value,
	// or that does not fit its type, which validation reports against the
	// original literal, is left in place.
	coerced, ok := variableValue(value, expected)
	if !ok {
		return "", false
	}
	name := c.nextName()
	if c.synthArgs == nil {
		c.synthArgs = map[string]interface{}{}
	}
	c.synthArgs[name] = coerced
	return name, true
}

// variableNames returns the names of the variables doc declares or uses.
func variableNames(doc *ast.Document) map[string]bool {
	names := map[string]bool{}
	visitor.Visit(doc, &visitor.VisitorOptions{
		// The visit reads no ancestors; a copy of them for each variable
		// would cost the depth of the document at each one.
		ShareAncestors: true,
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Variable: {
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					if v, ok := p.Node.(*ast.Variable); ok && v.Name != nil {
						names[v.Name.Value] = true
					}
					return visitor.ActionNoChange, nil
				},
			},
		},
	}, nil)
	return names
}

// variableValue returns the value a client would send as a variable for the
// literal value of type t, and whether there is one: for a built-in scalar,
// the coerced value, which coercing as a variable keeps; for an enum, the
// name of its value; and lists and input objects of those. A custom scalar
// has none, since its ParseValue need not accept what its ParseLiteral
// returns.
func variableValue(value ast.Value, t Input) (interface{}, bool) {
	switch t := t.(type) {
	case *NonNull:
		return variableValue(value, t.OfType.(Input))
	case *List:
		list, ok := value.(*ast.ListValue)
		if !ok {
			// A single value stands for a list of one.
			item, ok := variableValue(value, t.OfType.(Input))
			return []interface{}{item}, ok
		}
		items := make([]interface{}, 0, len(list.Values))
		for _, item := range list.Values {
			v, ok := variableValue(item, t.OfType.(Input))
			if !ok {
				return nil, false
			}
			items = append(items, v)
		}
		return items, true
	case *Scalar:
		if t != String && t != Int && t != Float && t != Boolean && t != ID {
			return nil, false
		}
		v := t.ParseLiteral(value)
		return v, v != nil
	case *Enum:
		enumValue, ok := value.(*ast.EnumValue)
		if !ok || t.ParseLiteral(value) == nil {
			return nil, false
		}
		return enumValue.Value, true
	case *InputObject:
		object, ok := value.(*ast.ObjectValue)
		if !ok {
			return nil, false
		}
		fields := t.Fields()
		out := make(map[string]interface{}, len(object.Fields))
		for _, field := range object.Fields {
			def, ok := fields[field.Name.Value]
			if _, dup := out[field.Name.Value]; !ok || dup {
				// Validation reports an unknown or repeated field against
				// the literal, which extraction would hide.
				return nil, false
			}
			v, ok := variableValue(field.Value, def.Type)
			if !ok {
				return nil, false
			}
			out[field.Name.Value] = v
		}
		for name, def := range fields {
			if _, required := def.Type.(*NonNull); required && def.DefaultValue == nil {
				if _, given := out[name]; !given {
					// Validation reports the missing field against the
					// literal.
					return nil, false
				}
			}
		}
		return out, true
	}
	return nil, false
}

// typeASTFromGoType maps a runtime Type to its AST form so we can
// build VariableDefinition.Type. NonNull and List wrap; named types
// terminate with an *ast.Named referencing the type's name.
func typeASTFromGoType(t Input) ast.Type {
	switch tt := t.(type) {
	case *NonNull:
		inner := typeASTFromGoType(tt.OfType.(Input))
		return ast.NewNonNull(&ast.NonNull{Type: inner})
	case *List:
		inner := typeASTFromGoType(tt.OfType.(Input))
		return ast.NewList(&ast.List{Type: inner})
	default:
		name := ""
		if named, ok := t.(interface{ Name() string }); ok {
			name = named.Name()
		}
		return ast.NewNamed(&ast.Named{Name: ast.NewName(&ast.Name{Value: name})})
	}
}

// unwrapToNamed strips NonNull and List wrappers to expose the inner
// named type. Mirrors plan.go's unwrapNamedType for Output positions
// but takes any Type for use against fieldDef.Type which is Output.
func unwrapToNamed(t Type) Type {
	for {
		switch tt := t.(type) {
		case *NonNull:
			t = tt.OfType
		case *List:
			t = tt.OfType
		default:
			return tt
		}
	}
}

// cloneOperation deep-copies the parts of an OperationDefinition we
// mutate: SelectionSet (recursively, only Fields' Arguments) and the
// VariableDefinitions slice (we append; original stays read-only).
// Other fields share with the original — we never write through them.
func cloneOperation(op *ast.OperationDefinition) *ast.OperationDefinition {
	out := &ast.OperationDefinition{
		Kind:                op.Kind,
		Loc:                 op.Loc,
		Operation:           op.Operation,
		Name:                op.Name,
		Directives:          op.Directives,
		VariableDefinitions: append([]*ast.VariableDefinition(nil), op.VariableDefinitions...),
		SelectionSet:        cloneSelectionSet(op.SelectionSet),
		Description:         op.Description,
	}
	return out
}

func cloneSelectionSet(sel *ast.SelectionSet) *ast.SelectionSet {
	if sel == nil {
		return nil
	}
	out := &ast.SelectionSet{Kind: sel.Kind, Loc: sel.Loc, Selections: make([]ast.Selection, len(sel.Selections))}
	for i, s := range sel.Selections {
		switch n := s.(type) {
		case *ast.Field:
			out.Selections[i] = cloneField(n)
		case *ast.InlineFragment:
			out.Selections[i] = &ast.InlineFragment{
				Kind:          n.Kind,
				Loc:           n.Loc,
				TypeCondition: n.TypeCondition,
				Directives:    n.Directives,
				SelectionSet:  cloneSelectionSet(n.SelectionSet),
			}
		default:
			// FragmentSpread or anything else: share by reference.
			out.Selections[i] = s
		}
	}
	return out
}

func cloneField(f *ast.Field) *ast.Field {
	args := make([]*ast.Argument, len(f.Arguments))
	for i, a := range f.Arguments {
		// Shallow clone of *ast.Argument so we can swap a.Value
		// without mutating the original.
		ac := *a
		args[i] = &ac
	}
	return &ast.Field{
		Kind:         f.Kind,
		Loc:          f.Loc,
		Alias:        f.Alias,
		Name:         f.Name,
		Arguments:    args,
		Directives:   f.Directives,
		SelectionSet: cloneSelectionSet(f.SelectionSet),
	}
}
