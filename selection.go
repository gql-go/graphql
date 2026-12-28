package graphql

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"

	"github.com/gql-go/graphql/language/ast"
)

// Selection is a field that the operation selects below the field being
// resolved, with fragments merged and @skip and @include applied. It comes from
// ResolveParams.Selections or Lookup and is safe for concurrent use.
type Selection struct {
	scope  *selectionScope
	field  *fieldPlan
	parent Composite
}

// selectionScope is what the selections of one call share.
type selectionScope struct {
	plan *Plan
	// exec is nil outside an execution, and when the variables are not its own.
	exec      *executionContext
	ctx       context.Context
	variables map[string]interface{}
	// panics is where a panic of a scalar in Args is reported.
	panics panicReport
	look   *lookAheads
}

// lookAheads is what the look-aheads of a request share. mu guards it.
type lookAheads struct {
	mu sync.Mutex
	// levels holds the selections looked at below fields that execution has
	// not planned, and examined counts them.
	levels   map[aheadKey][]selectedField
	examined int
	// args holds the arguments that Selection.Args coerced. The executor has
	// its own, without a lock; see sharedArguments.
	args map[fieldArguments]*selectedArgument
}

// aheadKey is a field and the type of its values, nil for any.
type aheadKey struct {
	field  *fieldPlan
	object *Object
}

// aheadLevel is what is selected below a field for values of a type, or of any,
// and how many selections were examined to tell.
type aheadLevel struct {
	fields   []selectedField
	examined int
}

// maxExaminedSelections is how many selections the look-aheads of a request may
// examine below fields that execution has not planned, and how many a plan
// keeps. A fragment is planned again in each place that spreads it, so a walk of
// every level could otherwise plan far more than the document holds.
const maxExaminedSelections = 100_000

// errTooManySelections is the panic value of a look-ahead that goes past
// maxExaminedSelections.
type errTooManySelections struct{}

func (errTooManySelections) Error() string {
	return fmt.Sprintf("Resolvers looked ahead at more than %d selections.", maxExaminedSelections)
}

// selectedField is a planned field and the type it is selected on.
type selectedField struct {
	field  *fieldPlan
	parent Composite
}

// Selections returns the fields selected below the field of p, in the order of
// the operation and without __typename, or nil when it has none. A field
// selected under two response keys is there twice.
//
// When the field returns an interface or a union, it returns the fields
// selected for any type, each defined by the type it is selected on. With
// onTypes, it returns only those that apply to the object types with these
// names, type by type and defined by them, for a field of any type.
//
// In a Subscribe function, and on a ResolveParams built outside execution or
// whose Info was given another Schema, FieldASTs, ReturnType, Fragments or
// VariableValues, it answers from Info, and each call has a limit of its own.
//
// It panics with an error, for the resolver to fail with, past the nesting that
// execution accepts and when the look-aheads of a request examine more than
// 100,000 selections that execution has not planned; a goroutine that the
// resolver starts must recover it.
func (p ResolveParams) Selections(onTypes ...string) []Selection {
	scope, field := p.selectionScope()
	return scope.below(field, onTypes)
}

// Lookup returns the selections at the end of a path of field names, one for
// each level below the field of p, as in p.Lookup("edges", "node"). It follows
// each field that Selections returns without type names, so there may be
// several.
func (p ResolveParams) Lookup(path ...string) []Selection {
	return lookupSelections(p.Selections, path)
}

// Name returns the name of the field in the schema.
func (s Selection) Name() string { return s.field.fieldName }

// ResponseKey returns the alias of the field, or its name without one.
func (s Selection) ResponseKey() string { return s.field.responseKey }

// Definition returns the definition of the field, which leads to its Metadata.
// It belongs to the schema and must not be changed.
func (s Selection) Definition() *FieldDefinition { return s.field.fieldDef }

// Selections returns the fields selected below s, as ResolveParams.Selections
// does.
func (s Selection) Selections(onTypes ...string) []Selection {
	return s.scope.below(s.field, onTypes)
}

// Lookup returns the selections at the end of a path of field names below s, as
// ResolveParams.Lookup does.
func (s Selection) Lookup(path ...string) []Selection {
	return lookupSelections(s.Selections, path)
}

func lookupSelections(selections func(onTypes ...string) []Selection, path []string) []Selection {
	if len(path) == 0 {
		return nil
	}
	var found []Selection
	for _, s := range selections() {
		if s.Name() != path[0] {
			continue
		}
		if len(path) == 1 {
			found = append(found, s)
		} else {
			found = append(found, s.Lookup(path[1:]...)...)
		}
	}
	return found
}

// Args returns the arguments of the field, with variables and the default values
// of its Definition applied as for its resolver, before any field middleware. It
// returns an error when CoercionSpec rejects a value, such as a null for a
// non-null type, or when a scalar panics: a PanicHandler gets the panic, and the
// error tells only that there was one. The map is the caller's own, but the lists
// and objects in it may be shared, also with other requests: copy them before
// changing them.
func (s Selection) Args() (map[string]interface{}, error) {
	args := &s.field.args
	config := s.scope.plan.schema.coercionConfig()
	spec := config != nil && config.Mode == CoercionSpec
	if !spec && !args.hasVariables && len(args.compound) == 0 {
		if args.static == nil {
			return map[string]interface{}{}, nil
		}
		return maps.Clone(args.static), nil
	}
	if len(args.fieldDefArgs) == 0 || len(args.argASTs) == 0 {
		return s.scope.coerce(s.field, spec, func(map[string]interface{}, error) {})
	}
	shared, first := s.scope.look.arguments(argumentsKey(args.fieldDefArgs, args.argASTs))
	if first {
		_, _ = s.scope.coerce(s.field, spec, func(values map[string]interface{}, err error) {
			shared.values, shared.err = values, err
			close(shared.ready)
		})
	}
	<-shared.ready
	return maps.Clone(shared.values), shared.err
}

// coerce coerces the arguments of field. It calls done with the result before the
// panic handler, which may ask for the same arguments.
func (scope *selectionScope) coerce(field *fieldPlan, spec bool, done func(map[string]interface{}, error)) (values map[string]interface{}, err error) {
	args := &field.args
	defer func() {
		r := recover()
		if r != nil {
			// Without the text of the panic, which may not be meant for the
			// clients that a resolver returns the error to.
			values, err = nil, fmt.Errorf("graphql: coercing the arguments of field %q panicked", field.fieldName)
		}
		done(values, err)
		if r != nil {
			scope.panics.of(r)
		}
	}()
	if !spec {
		return getArgumentValues(args.fieldDefArgs, args.argASTs, scope.variables), nil
	}
	variables := scope.variables
	if scope.exec != nil {
		variables = scope.exec.specVariables()
	}
	values, _, err = specArgumentValues(args.fieldDefArgs, args.argASTs, variables)
	return values, err
}

// selectedArgument is the result of a coercion, there once ready is closed.
type selectedArgument struct {
	ready  chan struct{}
	values map[string]interface{}
	err    error
}

// arguments returns the entry of key, and whether the caller is the first, which
// fills it.
func (l *lookAheads) arguments(key fieldArguments) (entry *selectedArgument, first bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.args[key]
	if !ok {
		entry = &selectedArgument{ready: make(chan struct{})}
		if l.args == nil {
			l.args = map[fieldArguments]*selectedArgument{}
		}
		l.args[key] = entry
	}
	return entry, !ok
}

// SelectionArgsAs decodes the arguments of s into a T, which must be a struct,
// as ArgsAs does with those of the field being resolved. It also returns the
// errors of Selection.Args.
func SelectionArgsAs[T any](s Selection) (T, error) {
	var zero T
	if t := reflect.TypeFor[T](); t.Kind() != reflect.Struct {
		return zero, fmt.Errorf("graphql: SelectionArgsAs needs a struct type, got %v", t)
	}
	args, err := s.Args()
	if err != nil {
		return zero, err
	}
	return ArgsAs[T](ResolveParams{
		Args:    args,
		Context: s.scope.ctx,
		Info: ResolveInfo{
			FieldName:      s.field.fieldName,
			FieldASTs:      s.field.fieldASTs,
			ReturnType:     s.field.returnType,
			ParentType:     s.parent,
			Schema:         *s.scope.plan.schema,
			Fragments:      s.scope.plan.fragments,
			VariableValues: s.scope.variables,
		},
		exec: s.scope.exec,
	})
}

// selectionScope returns the plan of the field of p, which execution made, or
// one made from Info when p was built, or its Info changed, outside it.
func (p ResolveParams) selectionScope() (*selectionScope, *fieldPlan) {
	scope := &selectionScope{
		ctx:       p.Context,
		variables: p.Info.VariableValues,
		panics:    panicReport{ctx: p.Context, path: p.Info.Path},
	}
	if p.exec != nil {
		scope.panics.handler = p.exec.panicHandler
		if sameMap(p.Info.VariableValues, p.exec.VariableValues) {
			scope.exec = p.exec
		}
	}
	if scope.exec != nil && p.exec.plan != nil && sameSchema(p.Info.Schema, p.exec.Schema) && sameMap(p.Info.Fragments, p.exec.Fragments) && p.field.plans(p.Info) {
		scope.plan, scope.look = p.exec.plan, &p.exec.lookAheads
		return scope, p.field
	}
	schema := p.Info.Schema
	scope.plan, scope.look = &Plan{schema: &schema, fragments: p.Info.Fragments}, &lookAheads{}
	return scope, &fieldPlan{fieldASTs: p.Info.FieldASTs, returnType: p.Info.ReturnType, subDepth: 2, unplanned: true}
}

// sameSchema reports whether a and b are copies of one schema.
func sameSchema(a, b Schema) bool {
	return a.options == b.options && sameMap(a.typeMap, b.typeMap)
}

// sameMap reports whether a and b are one map, and not only equal.
func sameMap[V any](a, b map[string]V) bool {
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

// plans reports whether fp is the plan of the selections in info.
func (fp *fieldPlan) plans(info ResolveInfo) bool {
	return fp != nil && len(info.FieldASTs) == len(fp.fieldASTs) &&
		&info.FieldASTs[0] == &fp.fieldASTs[0] && info.ReturnType == fp.returnType
}

// below returns the selections below a field.
func (scope *selectionScope) below(field *fieldPlan, onTypes []string) []Selection {
	switch t := unwrapNamedType(field.returnType).(type) {
	case *Object:
		if len(onTypes) > 0 && !slices.Contains(onTypes, t.Name()) {
			return nil
		}
		if field.unplanned {
			return scope.appendAhead(nil, field, t)
		}
		if field.sub == nil {
			return nil
		}
		var selections []Selection
		for _, fp := range field.sub.fields {
			if fp.fieldDef != nil && fp.fieldDef != TypeNameMetaFieldDef {
				selections = append(selections, Selection{scope: scope, field: fp, parent: t})
			}
		}
		return selections
	case *Interface, *Union:
		if len(onTypes) == 0 {
			return scope.appendAhead(nil, field, nil)
		}
		var selections []Selection
		var seen []*Object
		for _, name := range onTypes {
			object, ok := scope.plan.schema.Type(name).(*Object)
			if ok && !slices.Contains(seen, object) && scope.plan.schema.IsPossibleType(t.(Abstract), object) {
				seen = append(seen, object)
				selections = scope.appendAhead(selections, field, object)
			}
		}
		return selections
	}
	return nil
}

func (scope *selectionScope) appendAhead(selections []Selection, field *fieldPlan, object *Object) []Selection {
	for _, f := range scope.look.fields(scope.plan, aheadKey{field, object}, scope.variables) {
		selections = append(selections, Selection{scope: scope, field: f.field, parent: f.parent})
	}
	return selections
}

// fields returns the fields selected below key. A level counts once for the
// request, also when an earlier one planned it, so that whether a request passes
// the limit does not depend on the others.
func (l *lookAheads) fields(p *Plan, key aheadKey, vars map[string]interface{}) []selectedField {
	l.mu.Lock()
	defer l.mu.Unlock()
	if fields, ok := l.levels[key]; ok {
		return fields
	}
	fields := p.fieldsAhead(key.field, key.object, vars, &l.examined)
	if l.levels == nil {
		l.levels = map[aheadKey][]selectedField{}
	}
	l.levels[key] = fields
	return fields
}

// fieldsAhead returns the fields selected below fp for values of type object,
// or of any type when it is nil, and adds the selections it takes to tell to
// examined. They are planned on first use, one level at a time, since the plans
// of the possible types of each level multiply.
func (p *Plan) fieldsAhead(fp *fieldPlan, object *Object, vars map[string]interface{}, examined *int) []selectedField {
	p.abstractMu.Lock()
	defer p.abstractMu.Unlock()
	if level, ok := fp.ahead[object]; ok {
		if *examined += level.examined; *examined > maxExaminedSelections {
			panic(errTooManySelections{})
		}
		return level.fields
	}
	before := *examined
	scope := Type(unwrapNamedType(fp.returnType))
	if object != nil {
		scope = object
	}
	c := selectionCollector{
		plan:     p,
		object:   object,
		exec:     &executionContext{VariableValues: vars},
		depth:    fp.subDepth,
		examined: examined,
		visited:  map[string]bool{},
		keyed:    map[selectionKey]*fieldPlan{},
	}
	for _, field := range fp.fieldASTs {
		if field != nil && field.SelectionSet != nil {
			checkPlanDepth(fp.subDepth, field)
			c.collect(scope, field.SelectionSet, fp.subDepth)
		}
	}
	level := aheadLevel{fields: c.fields, examined: *examined - before}
	if p.examined+level.examined <= maxExaminedSelections {
		p.examined += level.examined
		if fp.ahead == nil {
			fp.ahead = map[*Object]aheadLevel{}
		}
		fp.ahead[object] = level
	}
	return level.fields
}

// selectionCollector collects the fields of selection sets as Plan.collectInto
// does, for values of one type or of any.
type selectionCollector struct {
	plan     *Plan
	object   *Object           // nil for any type
	exec     *executionContext // holds the variables of the directives
	depth    int               // of the level collected
	examined *int
	visited  map[string]bool
	keyed    map[selectionKey]*fieldPlan
	fields   []selectedField
}

// selectionKey tells which selections are one. Validation guarantees that they
// have the same arguments.
type selectionKey struct {
	responseKey string
	definition  *FieldDefinition
}

// collect adds the fields of a selection set on scope, which is nested nesting
// levels deep.
func (c *selectionCollector) collect(scope Type, selectionSet *ast.SelectionSet, nesting int) {
	for _, selection := range selectionSet.Selections {
		if *c.examined++; *c.examined > maxExaminedSelections {
			panic(errTooManySelections{})
		}
		switch sel := selection.(type) {
		case *ast.Field:
			if shouldIncludeNode(c.exec, sel.Directives) {
				c.add(scope, sel)
			}
		case *ast.InlineFragment:
			if shouldIncludeNode(c.exec, sel.Directives) {
				c.fragment(scope, sel, sel.TypeCondition, sel.SelectionSet, nesting+1)
			}
		case *ast.FragmentSpread:
			if sel.Name == nil || c.visited[sel.Name.Value] || !shouldIncludeNode(c.exec, sel.Directives) {
				continue
			}
			c.visited[sel.Name.Value] = true
			if def, ok := c.plan.fragments[sel.Name.Value].(*ast.FragmentDefinition); ok {
				c.fragment(scope, sel, def.TypeCondition, def.SelectionSet, nesting+1)
			}
		}
	}
}

func (c *selectionCollector) fragment(scope Type, node ast.Node, on *ast.Named, selectionSet *ast.SelectionSet, nesting int) {
	if selectionSet == nil {
		return
	}
	if c.object != nil {
		if !planFragmentMatches(*c.plan.schema, on, c.object) {
			return
		}
	} else if on != nil {
		condition, err := typeFromAST(*c.plan.schema, on)
		if err != nil || condition == nil {
			return
		}
		scope = condition
	}
	checkPlanDepth(nesting, node)
	c.collect(scope, selectionSet, nesting)
}

func (c *selectionCollector) add(scope Type, field *ast.Field) {
	if field.Name == nil {
		return
	}
	name := field.Name.Value
	var parent Composite
	var def *FieldDefinition
	switch t := scope.(type) {
	case *Object:
		parent, def = t, getFieldDef(*c.plan.schema, t, name)
	case *Interface:
		parent, def = t, t.Fields()[name]
	}
	if def == nil || def == TypeNameMetaFieldDef {
		return
	}
	key := selectionKey{responseKey: getFieldEntryKey(field), definition: def}
	if selected, ok := c.keyed[key]; ok {
		selected.fieldASTs = append(selected.fieldASTs, field)
		return
	}
	fp := &fieldPlan{
		responseKey: key.responseKey,
		fieldName:   name,
		fieldDef:    def,
		fieldASTs:   []*ast.Field{field},
		// Coerced by Selection.Args, and not here with the locks held, since
		// a scalar of the application may do anything.
		args:       argPlan{hasVariables: true, fieldDefArgs: def.Args, argASTs: field.Arguments},
		unplanned:  true,
		returnType: def.Type,
		subDepth:   c.depth + 1,
	}
	c.keyed[key] = fp
	c.fields = append(c.fields, selectedField{field: fp, parent: parent})
}
