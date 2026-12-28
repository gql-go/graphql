package graphql

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/gql-go/graphql/gqlerrors"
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
	// returned counts the selections below interfaces and unions; see count.
	returned atomic.Int64
}

// maxSelections is how many selections below interfaces and unions the calls
// that start at one call of ResolveParams.Selections or Lookup may return. Each
// is planned when it is reached, and a fragment again in each place that spreads
// it, so a walk of every level could otherwise plan far more than the document
// holds.
const maxSelections = 100_000

func (scope *selectionScope) count(n int) {
	if scope.returned.Add(int64(n)) > maxSelections {
		panic(raised{
			value: fmt.Errorf("graphql: more than %d fields are selected below interfaces and unions", maxSelections),
			kind:  gqlerrors.KindExecution,
		})
	}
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
// On a ResolveParams built outside execution it answers from Info. It panics,
// which fails the field being resolved, past the nesting that execution accepts
// and past 100,000 fields below interfaces and unions in one walk.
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

// Args returns the arguments of the field as its resolver receives them, with
// variables and default values applied under the coercion mode of the schema.
// It returns an error when a value cannot be coerced or a scalar panics, which
// a PanicHandler is told about. The map is the caller's own, but the lists and
// objects in it may be shared by the calls of a request: copy them before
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
	exec := s.scope.exec
	if exec == nil || args.small && len(args.compound) == 0 || len(args.fieldDefArgs) == 0 || len(args.argASTs) == 0 {
		return s.scope.coerce(args, spec)
	}
	shared := exec.selectedArgs.entry(argumentsKey(args.fieldDefArgs, args.argASTs))
	shared.once.Do(func() { shared.values, shared.err = s.scope.coerce(args, spec) })
	return maps.Clone(shared.values), shared.err
}

func (scope *selectionScope) coerce(args *argPlan, spec bool) (values map[string]interface{}, err error) {
	defer func() {
		if r := recover(); r != nil {
			scope.panics.of(r)
			values, err = nil, fmt.Errorf("%v", r)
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

// selectedArguments holds the arguments that Selection.Args coerced for a
// request and its calls share. The executor has its own, without a lock; see
// sharedArguments.
type selectedArguments struct {
	mu     sync.Mutex
	values map[fieldArguments]*selectedArgument
}

type selectedArgument struct {
	once   sync.Once
	values map[string]interface{}
	err    error
}

func (a *selectedArguments) entry(key fieldArguments) *selectedArgument {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, ok := a.values[key]
	if !ok {
		entry = &selectedArgument{}
		if a.values == nil {
			a.values = map[fieldArguments]*selectedArgument{}
		}
		a.values[key] = entry
	}
	return entry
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
	if scope.exec != nil && p.exec.plan != nil && sameMap(p.Info.Fragments, p.exec.Fragments) && p.field.plans(p.Info) {
		scope.plan = p.exec.plan
		return scope, p.field
	}
	schema := p.Info.Schema
	scope.plan = &Plan{schema: &schema, fragments: p.Info.Fragments}
	field := &fieldPlan{fieldASTs: p.Info.FieldASTs, returnType: p.Info.ReturnType}
	defer raiseTooDeep()
	scope.plan.planMergedFieldChildren(field, scope.variables, 2)
	return scope, field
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

// raiseTooDeep, deferred, makes the depth error of planning a field error.
func raiseTooDeep() {
	if r := recover(); r != nil {
		panic(raised{value: errors.New(planTooDeep(r).Error()), kind: gqlerrors.KindExecution})
	}
}

// below returns the selections below a field.
func (scope *selectionScope) below(field *fieldPlan, onTypes []string) []Selection {
	switch t := unwrapNamedType(field.returnType).(type) {
	case *Object:
		if len(onTypes) > 0 && !slices.Contains(onTypes, t.Name()) {
			return nil
		}
		return scope.appendPlanned(nil, field.sub)
	case *Interface, *Union:
		if len(onTypes) == 0 {
			var selections []Selection
			merged := scope.plan.mergedFields(field, scope.variables)
			scope.count(len(merged))
			for _, f := range merged {
				selections = append(selections, Selection{scope: scope, field: f.field, parent: f.parent})
			}
			return selections
		}
		var selections []Selection
		for i, name := range onTypes {
			object, ok := scope.plan.schema.Type(name).(*Object)
			if !ok || slices.Contains(onTypes[:i], name) || !scope.plan.schema.IsPossibleType(t.(Abstract), object) {
				continue
			}
			selections = scope.appendPlanned(selections, scope.plan.abstractAlternative(field, object, scope.variables))
		}
		scope.count(len(selections))
		return selections
	}
	return nil
}

func (scope *selectionScope) appendPlanned(selections []Selection, sp *selectionPlan) []Selection {
	if sp == nil {
		return selections
	}
	for _, fp := range sp.fields {
		if fp.fieldDef != nil && fp.fieldDef != TypeNameMetaFieldDef {
			selections = append(selections, Selection{scope: scope, field: fp, parent: sp.parentType})
		}
	}
	return selections
}

// mergedFields returns the fields selected below fp, which returns an interface
// or a union, for any of its types. It is planned on first use from the
// document alone: the plans of each possible type, merged, would multiply at
// each level of nested interfaces.
func (p *Plan) mergedFields(fp *fieldPlan, vars map[string]interface{}) []selectedField {
	p.abstractMu.Lock()
	defer p.abstractMu.Unlock()
	if fp.merged != nil {
		return *fp.merged
	}
	defer raiseTooDeep()
	m := selectionMerger{
		plan:    p,
		exec:    &executionContext{VariableValues: vars},
		visited: map[string]bool{},
		keyed:   map[mergedKey]*fieldPlan{},
	}
	for _, field := range fp.fieldASTs {
		if field != nil && field.SelectionSet != nil {
			checkPlanDepth(fp.subDepth, field)
			m.collect(unwrapNamedType(fp.returnType), field.SelectionSet, fp.subDepth)
		}
	}
	for _, f := range m.fields {
		p.planMergedFieldChildren(f.field, vars, fp.subDepth+1)
	}
	fp.merged = &m.fields
	return m.fields
}

// selectionMerger collects the fields of selection sets whatever the runtime
// type, as Plan.collectInto does for one type.
type selectionMerger struct {
	plan    *Plan
	exec    *executionContext // holds the variables of the directives
	visited map[string]bool
	keyed   map[mergedKey]*fieldPlan
	fields  []selectedField
}

// mergedKey tells which selections are one. Validation guarantees that they
// have the same arguments.
type mergedKey struct {
	responseKey string
	definition  *FieldDefinition
}

// collect adds the fields of a selection set on scope.
func (m *selectionMerger) collect(scope Type, selectionSet *ast.SelectionSet, nesting int) {
	for _, selection := range selectionSet.Selections {
		switch sel := selection.(type) {
		case *ast.Field:
			if shouldIncludeNode(m.exec, sel.Directives) {
				m.add(scope, sel)
			}
		case *ast.InlineFragment:
			if shouldIncludeNode(m.exec, sel.Directives) {
				m.fragment(scope, sel, sel.TypeCondition, sel.SelectionSet, nesting+1)
			}
		case *ast.FragmentSpread:
			if sel.Name == nil || m.visited[sel.Name.Value] || !shouldIncludeNode(m.exec, sel.Directives) {
				continue
			}
			m.visited[sel.Name.Value] = true
			if def, ok := m.plan.fragments[sel.Name.Value].(*ast.FragmentDefinition); ok {
				m.fragment(scope, sel, def.TypeCondition, def.SelectionSet, nesting+1)
			}
		}
	}
}

func (m *selectionMerger) fragment(scope Type, node ast.Node, on *ast.Named, selectionSet *ast.SelectionSet, nesting int) {
	if selectionSet == nil {
		return
	}
	if on != nil {
		condition, err := typeFromAST(*m.plan.schema, on)
		if err != nil || condition == nil {
			return
		}
		scope = condition
	}
	checkPlanDepth(nesting, node)
	m.collect(scope, selectionSet, nesting)
}

func (m *selectionMerger) add(scope Type, field *ast.Field) {
	if field.Name == nil {
		return
	}
	name := field.Name.Value
	var parent Composite
	var def *FieldDefinition
	switch t := scope.(type) {
	case *Object:
		parent, def = t, getFieldDef(*m.plan.schema, t, name)
	case *Interface:
		parent, def = t, t.Fields()[name]
	}
	if def == nil || def == TypeNameMetaFieldDef {
		return
	}
	key := mergedKey{responseKey: getFieldEntryKey(field), definition: def}
	if merged, ok := m.keyed[key]; ok {
		merged.fieldASTs = append(merged.fieldASTs, field)
		return
	}
	fp := &fieldPlan{
		responseKey: key.responseKey,
		fieldName:   name,
		fieldDef:    def,
		fieldASTs:   []*ast.Field{field},
		args:        m.plan.planArguments(def.Args, field.Arguments),
		returnType:  def.Type,
	}
	m.keyed[key] = fp
	m.fields = append(m.fields, selectedField{field: fp, parent: parent})
}
