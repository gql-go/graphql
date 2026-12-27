package graphql

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
)

// CoercionMode selects whether input values are coerced with the legacy rules
// or with the rules of the GraphQL specification. The rules that differ are
// listed in CoercionDifferenceKind; the spec rules decide which variables are
// valid and apply to ResolveParams.Args, while ResolveInfo.VariableValues
// keeps the legacy values.
type CoercionMode int

const (
	// CoercionLegacy keeps the historical rules, such as dropping an explicit
	// null from Args or replacing it with the default value. It is the
	// default.
	CoercionLegacy CoercionMode = iota
	// CoercionReport returns the same Args as CoercionLegacy and calls
	// CoercionConfig.OnDifference for every value that would differ in
	// CoercionSpec.
	CoercionReport
	// CoercionSpec coerces as the GraphQL specification and graphql-js do. For
	// example, an explicit null is a present key with a nil value, also inside
	// input objects, default values apply only to omitted values, and a
	// variable of a built-in scalar takes only the JSON type of that scalar.
	//
	// Enabling it changes Args for every resolver of the schema. Run
	// CoercionReport first to find the resolvers that are affected.
	CoercionSpec
)

// CoercionConfig configures how a schema coerces input values.
type CoercionConfig struct {
	Mode CoercionMode

	// OnDifference, when set, is called in the report and spec modes for every
	// value that differs between the legacy and spec rules, except that at
	// most 50 values of one variable are told as CoercionValueRejected. It may
	// be called concurrently.
	OnDifference func(ctx context.Context, d CoercionDifference)
}

// CoercionDifferenceKind tells which rule makes a value differ between the
// legacy and spec modes.
type CoercionDifferenceKind int

const (
	// CoercionNullDropped means an explicit null that legacy mode omits.
	CoercionNullDropped CoercionDifferenceKind = iota + 1
	// CoercionNullDefaulted means an explicit null that legacy mode replaces
	// with the default value.
	CoercionNullDefaulted
	// CoercionDefaultApplied means a default value that spec mode applies to
	// an omitted value, such as an input field whose variable is not sent,
	// where legacy mode omits the key.
	CoercionDefaultApplied
	// CoercionNullRejected means a null in a non-null position, through a
	// variable with a default, that spec mode rejects with a field error
	// before the resolver runs, where legacy mode uses the default. A null
	// variable that a @skip or @include directive uses is rejected with a
	// request error; CoercionDifference.Variable is then set.
	CoercionNullRejected
	// CoercionValueRejected means a value of another JSON type, in a variable,
	// that legacy mode converts to a built-in scalar, such as "3" for an Int,
	// and that spec mode rejects with a request error.
	// CoercionDifference.Variable is set.
	CoercionValueRejected
)

// String returns "null dropped", "null defaulted", "default applied", "null
// rejected" or "value rejected".
func (k CoercionDifferenceKind) String() string {
	switch k {
	case CoercionNullDropped:
		return "null dropped"
	case CoercionNullDefaulted:
		return "null defaulted"
	case CoercionDefaultApplied:
		return "default applied"
	case CoercionNullRejected:
		return "null rejected"
	case CoercionValueRejected:
		return "value rejected"
	}
	return "CoercionDifferenceKind(" + strconv.Itoa(int(k)) + ")"
}

// CoercionDifference describes a value inside the arguments of a field, or
// inside a variable, that differs between the legacy and spec modes.
type CoercionDifference struct {
	Kind CoercionDifferenceKind
	// Variable is the name of the variable whose value spec mode rejects
	// before the execution starts. Path, ParentType and FieldName are then
	// empty, and Argument is the path of the value inside the variable. It is
	// empty for a value inside the arguments of a field.
	Variable string
	// Path is the response path of the field.
	Path       []interface{}
	ParentType string
	FieldName  string
	// Argument is the path of the value inside the arguments, with strings for
	// argument and input field names and ints for list indexes, such as
	// ["input", "description"].
	Argument []interface{}
	// LegacyValue is the value in legacy mode, nil when it omits the key.
	LegacyValue interface{}
	// SpecValue is the value in spec mode, nil for an explicit null and for a
	// rejected one.
	SpecValue interface{}
}

// ArgumentState tells whether an argument, or a value inside it, was given
// in the operation.
type ArgumentState int

const (
	// ArgumentOmitted means the operation does not give the value. Args may
	// still hold a default value.
	ArgumentOmitted ArgumentState = iota
	// ArgumentNull means the operation gives an explicit null, as a literal
	// or through a variable.
	ArgumentNull
	// ArgumentSet means the operation gives a value.
	ArgumentSet
)

// String returns "omitted", "null" or "set".
func (s ArgumentState) String() string {
	switch s {
	case ArgumentOmitted:
		return "omitted"
	case ArgumentNull:
		return "null"
	case ArgumentSet:
		return "set"
	}
	return "ArgumentState(" + strconv.Itoa(int(s)) + ")"
}

// ArgumentState reports whether the operation gives an argument, or a value
// inside it, and whether that value is null. The path starts with the
// argument name and continues with input field names (strings) and list
// indexes (ints), as in p.ArgumentState("input", "description"). The answer
// is the same in every CoercionMode and follows the specification: a
// variable that is not sent counts as omitted, and one that falls back to the
// default of its definition counts as given. A single value given where the
// schema declares a list is the list's item 0. A path that does not exist
// reports ArgumentOmitted.
//
// It is computed when called. On a ResolveParams built outside execution it
// answers from Args.
func (p ResolveParams) ArgumentState(path ...interface{}) ArgumentState {
	if len(path) == 0 {
		return ArgumentOmitted
	}
	name, ok := path[0].(string)
	if !ok {
		return ArgumentOmitted
	}
	if p.exec == nil || len(p.Info.FieldASTs) == 0 || p.Info.FieldASTs[0] == nil {
		return stateOfData(p.Args, path, nil)
	}
	var declared Type
	if def := p.Info.FieldDefinition(); def != nil {
		for _, arg := range def.Args {
			if arg.PrivateName == name {
				declared = arg.Type
			}
		}
	}
	variables := givenVariables{exec: p.exec}
	// Validation guarantees that merged fields have the same arguments.
	if value, ok := variables.argument(p.Info.FieldASTs[0].Arguments, name); ok {
		return stateOfAST(value, path[1:], variables, declared)
	}
	return ArgumentOmitted
}

// givenVariables looks up variables as sent, before defaults are applied, so
// that an input field the client did not send reads as omitted.
type givenVariables struct {
	exec *executionContext
}

// lookup returns the sent value of a variable, or else the default value of
// its definition.
func (g givenVariables) lookup(name string) (sent interface{}, isSent bool, defaultValue ast.Value) {
	if value, ok := g.exec.rawVariables[name]; ok {
		return value, true, nil
	}
	return nil, false, g.exec.variableDefaults()[name]
}

// argument returns the value written for an argument.
func (g givenVariables) argument(args []*ast.Argument, name string) (ast.Value, bool) {
	return writtenValue(g.exec, args, name, func(arg *ast.Argument) (*ast.Name, ast.Value) {
		if arg == nil {
			return nil, nil
		}
		return arg.Name, arg.Value
	})
}

// objectField returns the value written for a field of an input object.
func (g givenVariables) objectField(fields []*ast.ObjectField, name string) (ast.Value, bool) {
	return writtenValue(g.exec, fields, name, func(field *ast.ObjectField) (*ast.Name, ast.Value) {
		if field == nil {
			return nil, nil
		}
		return field.Name, field.Value
	})
}

// writtenNodes identifies a slice of nodes of a document.
type writtenNodes struct {
	first interface{}
	count int
}

// writtenValue returns the value of the first node with a name. A document
// that was not validated may repeat names without limit, so many nodes are
// indexed once for the request.
func writtenValue[N any](exec *executionContext, nodes []*N, name string, read func(*N) (*ast.Name, ast.Value)) (ast.Value, bool) {
	if len(nodes) <= maxSmallArguments {
		for _, node := range nodes {
			if n, value := read(node); n != nil && n.Value == name {
				return value, true
			}
		}
		return nil, false
	}
	index, _ := exec.writtenValues.LoadOrStore(writtenNodes{&nodes[0], len(nodes)}, sync.OnceValue(func() map[string]ast.Value {
		values := map[string]ast.Value{}
		for _, node := range nodes {
			if n, value := read(node); n != nil {
				if _, repeated := values[n.Value]; !repeated {
					values[n.Value] = value
				}
			}
		}
		return values
	}))
	value, ok := index.(func() map[string]ast.Value)()[name]
	return value, ok
}

// declared is the type that the schema declares for value, or nil when it is
// not known.
func stateOfAST(value ast.Value, rest []interface{}, variables givenVariables, declared Type) ArgumentState {
	declared = nullableOf(declared)
	switch v := value.(type) {
	case nil:
		return ArgumentOmitted
	case *ast.Variable:
		if v.Name == nil {
			return ArgumentOmitted
		}
		sent, isSent, defaultValue := variables.lookup(v.Name.Value)
		if isSent {
			return stateOfData(sent, rest, declared)
		}
		return stateOfAST(defaultValue, rest, variables, declared)
	case *ast.NullValue:
		if len(rest) == 0 {
			return ArgumentNull
		}
		return ArgumentOmitted
	case *ast.ListValue:
	default:
		// A single value where a list is declared is a list of that value.
		if list, isList := declared.(*List); isList && len(rest) > 0 {
			if index, ok := rest[0].(int); !ok || index != 0 {
				return ArgumentOmitted
			}
			return stateOfAST(value, rest[1:], variables, list.OfType)
		}
	}
	if len(rest) > 0 && !pathReaches(declared, rest[0]) {
		return ArgumentOmitted
	}
	switch v := value.(type) {
	case *ast.ObjectValue:
		if len(rest) == 0 {
			return ArgumentSet
		}
		key, ok := rest[0].(string)
		if !ok {
			return ArgumentOmitted
		}
		if field, ok := variables.objectField(v.Fields, key); ok {
			return stateOfAST(field, rest[1:], variables, inputFieldType(declared, key))
		}
		return ArgumentOmitted
	case *ast.ListValue:
		if len(rest) == 0 {
			return ArgumentSet
		}
		index, ok := rest[0].(int)
		if !ok || index < 0 || index >= len(v.Values) {
			return ArgumentOmitted
		}
		item := v.Values[index]
		if variable, isVariable := item.(*ast.Variable); isVariable && variable.Name != nil {
			// A list item whose variable is not sent and has no default is null.
			if _, isSent, defaultValue := variables.lookup(variable.Name.Value); !isSent && defaultValue == nil {
				if len(rest) == 1 {
					return ArgumentNull
				}
				return ArgumentOmitted
			}
		}
		return stateOfAST(item, rest[1:], variables, itemType(declared))
	}
	if len(rest) == 0 {
		return ArgumentSet
	}
	return ArgumentOmitted
}

// stateOfData walks plain values: maps for input objects, slices for lists.
// declared is the type that the schema declares for data, or nil when it is
// not known.
func stateOfData(data interface{}, path []interface{}, declared Type) ArgumentState {
	for _, key := range path {
		declared = nullableOf(declared)
		switch k := key.(type) {
		case string:
			if !pathReaches(declared, k) {
				return ArgumentOmitted
			}
			fields, ok := data.(map[string]interface{})
			if !ok {
				return ArgumentOmitted
			}
			value, present := fields[k]
			if !present {
				return ArgumentOmitted
			}
			data = value
			declared = inputFieldType(declared, k)
		case int:
			items := reflect.ValueOf(data)
			if _, isList := declared.(*List); isList && !isNullish(data) && items.Kind() != reflect.Slice {
				// A single value where a list is declared is a list of that value.
				if k != 0 {
					return ArgumentOmitted
				}
				declared = itemType(declared)
				continue
			}
			if !pathReaches(declared, k) {
				return ArgumentOmitted
			}
			if items.Kind() != reflect.Slice || k < 0 || k >= items.Len() {
				return ArgumentOmitted
			}
			data = items.Index(k).Interface()
			declared = itemType(declared)
		default:
			return ArgumentOmitted
		}
	}
	// A nil pointer is null, as it is for coercion.
	if isNullish(data) {
		return ArgumentNull
	}
	return ArgumentSet
}

// pathReaches reports whether a path key can lead into a value of the
// declared type: an index into a list, a field name into an input object. A
// scalar or enum, even one whose Go value is a slice or a map, has no parts.
// Without a declared type, any key can.
func pathReaches(declared Type, key interface{}) bool {
	if declared == nil {
		return true
	}
	switch key.(type) {
	case int:
		_, ok := declared.(*List)
		return ok
	case string:
		_, ok := declared.(*InputObject)
		return ok
	}
	return false
}

// nullableOf returns t without its NonNull wrapper.
func nullableOf(t Type) Type {
	if nonNull, ok := t.(*NonNull); ok {
		return nonNull.OfType
	}
	return t
}

// itemType returns the item type of a list type, or nil.
func itemType(t Type) Type {
	if list, ok := t.(*List); ok {
		return list.OfType
	}
	return nil
}

// inputFieldType returns the type of a field of an input object type, or nil.
func inputFieldType(t Type, name string) Type {
	if object, ok := t.(*InputObject); ok {
		if field := object.Fields()[name]; field != nil {
			return field.Type
		}
	}
	return nil
}

// resolveArguments returns the Args for a field in the schema's mode, given
// its legacy Args, and reports the differences between the two modes. In spec
// mode it returns an error, to be reported as a field error, when an argument
// value is a null in a non-null position.
func resolveArguments(eCtx *executionContext, legacy map[string]interface{}, plan *argPlan, path *ResponsePath, parentType, fieldName string) (map[string]interface{}, error) {
	config := eCtx.Schema.coercionConfig()
	if config == nil || len(plan.fieldDefArgs) == 0 {
		return legacy, nil
	}
	var spec specArguments
	if plan.small {
		spec = eCtx.coerceSpecArguments(plan, legacy)
	} else {
		spec = eCtx.sharedArguments(plan).spec.getReporting(
			func() specArguments { return eCtx.coerceSpecArguments(plan, legacy) },
			func(r interface{}) interface{} { return eCtx.reportPanic(eCtx.Context, r, path) })
		// A resolver may change the map it receives.
		spec.values = maps.Clone(spec.values)
	}
	for _, d := range spec.differences {
		config.OnDifference(eCtx.Context, CoercionDifference{
			Kind:        d.kind,
			Path:        path.AsArray(),
			ParentType:  parentType,
			FieldName:   fieldName,
			Argument:    slices.Clone(d.path),
			LegacyValue: d.legacy,
			SpecValue:   d.spec,
		})
	}
	if config.Mode == CoercionSpec {
		return spec.values, spec.err
	}
	return legacy, nil
}

// specArguments holds the arguments of a field coerced with the spec rules,
// or the error of doing so, and what differs from the legacy rules when the
// schema has an OnDifference.
type specArguments struct {
	values      map[string]interface{}
	err         error
	differences []coercionDifference
}

// coerceSpecArguments coerces the arguments of a plan with the spec rules;
// legacy holds them coerced with the legacy ones.
func (eCtx *executionContext) coerceSpecArguments(plan *argPlan, legacy map[string]interface{}) specArguments {
	values, rejected, err := specArgumentValues(plan.fieldDefArgs, plan.argASTs, eCtx.specVariables())
	args := specArguments{values: values, err: err}
	if eCtx.Schema.coercionConfig().OnDifference == nil {
		return args
	}
	if err != nil {
		args.differences = []coercionDifference{{kind: CoercionNullRejected, path: []interface{}{rejected}, legacy: legacy[rejected]}}
	} else {
		collector := differenceCollector{variables: eCtx.differencesOfVariables()}
		collector.object(legacy, values)
		args.differences = collector.out
	}
	return args
}

type coercionDifference struct {
	kind   CoercionDifferenceKind
	path   []interface{}
	legacy interface{}
	spec   interface{}
}

// differenceCollector records every value of the spec arguments that the
// legacy ones lack or hold differently.
type differenceCollector struct {
	// path leads to the value being compared.
	path []interface{}
	out  []coercionDifference
	// variables holds the differences of the values of variables, so that
	// each value is compared once for the request and not for every use.
	variables map[valuePair]*coerced[[]coercionDifference]
}

func (c *differenceCollector) object(legacy, spec map[string]interface{}) {
	keys := make([]string, 0, len(spec))
	for key := range spec {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		legacyValue, inLegacy := legacy[key]
		c.path = append(c.path, key)
		c.value(legacyValue, inLegacy, spec[key])
		c.path = c.path[:len(c.path)-1]
	}
}

func (c *differenceCollector) value(legacy interface{}, inLegacy bool, spec interface{}) {
	switch {
	case spec == nil && !inLegacy:
		c.add(coercionDifference{kind: CoercionNullDropped})
		return
	case spec == nil && legacy != nil:
		c.add(coercionDifference{kind: CoercionNullDefaulted, legacy: legacy})
		return
	case spec == nil:
		return
	case legacy == nil:
		c.add(coercionDifference{kind: CoercionDefaultApplied, spec: spec})
		return
	}
	if len(c.variables) > 0 {
		if pair, ok := valuePairOf(legacy, spec); ok {
			if variable := c.variables[pair]; variable != nil {
				for _, d := range variable.get(func() []coercionDifference {
					var own differenceCollector
					own.contents(legacy, spec)
					return own.out
				}) {
					c.add(d)
				}
				return
			}
		}
	}
	c.contents(legacy, spec)
}

// contents compares what two values hold, when they hold others.
func (c *differenceCollector) contents(legacy, spec interface{}) {
	switch s := spec.(type) {
	case map[string]interface{}:
		l, _ := legacy.(map[string]interface{})
		c.object(l, s)
	case []interface{}:
		l, _ := legacy.([]interface{})
		for i, item := range s {
			var legacyItem interface{}
			if i < len(l) {
				legacyItem = l[i]
			}
			c.path = append(c.path, i)
			c.value(legacyItem, i < len(l), item)
			c.path = c.path[:len(c.path)-1]
		}
	}
}

// add records a difference, whose path starts at the current one.
func (c *differenceCollector) add(d coercionDifference) {
	d.path = slices.Concat(c.path, d.path)
	c.out = append(c.out, d)
}

// valuePair identifies the legacy and spec values of a variable by their
// addresses. Every use of a variable holds the same two values.
type valuePair struct {
	legacy, spec uintptr
	// length is that of lists, which may start at the same address. It is
	// zero for input objects, to which a resolver may add fields.
	length int
}

// valuePairOf returns the pair of two input objects, or of two lists that are
// not empty.
func valuePairOf(legacy, spec interface{}) (valuePair, bool) {
	switch s := spec.(type) {
	case map[string]interface{}:
		if l, ok := legacy.(map[string]interface{}); ok {
			return valuePair{legacy: reflect.ValueOf(l).Pointer(), spec: reflect.ValueOf(s).Pointer()}, true
		}
	case []interface{}:
		if l, ok := legacy.([]interface{}); ok && len(s) > 0 && len(l) == len(s) {
			return valuePair{reflect.ValueOf(l).Pointer(), reflect.ValueOf(s).Pointer(), len(s)}, true
		}
	}
	return valuePair{}, false
}

// differencesOfVariables returns the entries of the variables of the request
// for a differenceCollector.
func (eCtx *executionContext) differencesOfVariables() map[valuePair]*coerced[[]coercionDifference] {
	if eCtx.variableDifferences == nil {
		eCtx.variableDifferences = map[valuePair]*coerced[[]coercionDifference]{}
		for name, spec := range eCtx.specVariables() {
			if pair, ok := valuePairOf(eCtx.VariableValues[name], spec); ok {
				eCtx.variableDifferences[pair] = &coerced[[]coercionDifference]{}
			}
		}
	}
	return eCtx.variableDifferences
}

// specArgumentValues coerces arguments as graphql-js getArgumentValues does:
// an explicit null is kept, and a default value applies only when the
// argument is omitted or its variable is not sent. A null in a non-null
// position returns an error naming the argument, which is also returned as
// rejected.
func specArgumentValues(argDefs []*Argument, argASTs []*ast.Argument, variables map[string]interface{}) (values map[string]interface{}, rejected string, err error) {
	byName := make(map[string]*ast.Argument, len(argASTs))
	for _, arg := range argASTs {
		if arg != nil && arg.Name != nil {
			byName[arg.Name.Value] = arg
		}
	}
	results := map[string]interface{}{}
	for _, def := range argDefs {
		var value interface{}
		given, valid := false, true
		arg, ok := byName[def.PrivateName]
		if ok {
			value, given, valid = specValueFromAST(arg.Value, def.Type, variables)
		}
		if !valid {
			if _, isVariable := arg.Value.(*ast.Variable); isVariable {
				return nil, def.PrivateName, coercionError(fmt.Sprintf(`Argument "%s" of non-null type "%v" must not be null.`, def.PrivateName, def.Type))
			}
			at, reason := invalidSpecValue(arg.Value, def.Type, variables, nil)
			return nil, def.PrivateName, coercionError(fmt.Sprintf(`Argument "%s" has invalid value%s: %s`, def.PrivateName, printValuePath(at), reason))
		}
		if !given {
			if def.DefaultValue != nil || def.hasNullDefault {
				results[def.PrivateName] = def.DefaultValue
			}
			continue
		}
		results[def.PrivateName] = value
	}
	return results, "", nil
}

// variableCheck collects the values of a variable that legacy mode converts to
// a built-in scalar and spec mode rejects.
type variableCheck struct {
	// reject makes each of them an error of the variable, and rejected tells
	// that there was one. invalid is set when the variable has an error that
	// makes legacy mode reject the request too.
	reject, rejected, invalid bool
	// collect records them in differences, up to maxInputMessages, since the
	// path of each costs its depth.
	collect     bool
	differences []coercionDifference
}

// converted takes a value of the variable m checks, which legacy mode converts
// to parsed.
func (c *variableCheck) converted(m *inputMessages, scalar *Scalar, value, parsed interface{}) {
	if c.collect && len(c.differences) < maxInputMessages {
		c.differences = append(c.differences, coercionDifference{kind: CoercionValueRejected, path: slices.Clone(m.path), legacy: parsed})
	}
	if c.reject {
		c.rejected = true
		m.write(`Expected type "%v", found "%v".`, scalar.Name(), value)
	}
}

// fitsScalar reports whether the value of a variable has the JSON type that
// the specification gives a built-in scalar, or a Go type equivalent to it.
// Other scalars decide in their ParseValue. value is one that ParseValue
// accepts.
func fitsScalar(scalar *Scalar, value interface{}) bool {
	switch scalar {
	case Int, Float, String, Boolean, ID:
	default:
		return true
	}
	v := reflect.ValueOf(value)
	if v.Kind() == reflect.Pointer {
		if _, isText := value.(*string); !isText && (scalar == String || scalar == ID) {
			// ParseValue gives the address of any other.
			return false
		}
		v = v.Elem()
	}
	if v.IsValid() && v.Type() == jsonNumberType {
		if scalar == ID {
			// ParseValue takes any text, and wholeJSONNumber other JSON and the
			// white space around it.
			text := v.String()
			if text == "" || text[0] != '-' && !isDigit(text[0]) || !isDigit(text[len(text)-1]) {
				return false
			}
			_, _, whole := wholeJSONNumber(json.Number(text))
			return whole
		}
		// Int.ParseValue takes only whole ones.
		return scalar == Int || scalar == Float
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return scalar == Int || scalar == Float || scalar == ID
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsInf(f, 0) {
			return false
		}
		return scalar == Float || (scalar == Int || scalar == ID) && f == math.Trunc(f)
	case reflect.String:
		return scalar == String || scalar == ID
	case reflect.Bool:
		// ParseValue does not read a type with a Value method.
		_, isValuer := value.(driver.Valuer)
		return scalar == Boolean && !isValuer
	}
	return false
}

// coerceVariables returns the variables of a request coerced with the legacy
// rules, and in spec mode an error when the spec rules reject one that they
// accept. It tells OnDifference about those. operation and fragments are those
// of the request.
func coerceVariables(ctx context.Context, schema Schema, operation *ast.OperationDefinition, fragments map[string]ast.Definition, inputs map[string]interface{}) (map[string]interface{}, error) {
	config := schema.coercionConfig()
	defs := operation.GetVariableDefinitions()
	if config == nil || config.Mode != CoercionSpec && config.OnDifference == nil {
		return getVariableValues(schema, defs, inputs)
	}
	var differences []CoercionDifference
	var rejection error
	values := map[string]interface{}{}
	// nulls are the definitions of the variables sent as null.
	var nulls []*ast.VariableDefinition
	for _, def := range defs {
		if def == nil || def.Variable == nil || def.Variable.Name == nil {
			continue
		}
		name := def.Variable.Name.Value
		input, sent := inputs[name]
		check := variableCheck{reject: config.Mode == CoercionSpec && rejection == nil, collect: config.OnDifference != nil}
		var value interface{}
		var err error
		if rejection == nil {
			value, err = getVariableValue(schema, def, input, &check)
			if err != nil && (check.invalid || !check.rejected || !check.collect) {
				return values, err
			}
			rejection = err
		} else if panicked := catchPanic(func() { value, err = getVariableValue(schema, def, input, &check) }); panicked != nil || err != nil {
			// Legacy mode rejects the request too, so there is no difference.
			return values, rejection
		}
		for _, d := range check.differences {
			differences = append(differences, CoercionDifference{Kind: d.kind, Variable: name, Argument: d.path, LegacyValue: d.legacy})
			if err != nil && len(d.path) == 0 {
				// A directive may use the variable.
				value = d.legacy
			}
		}
		values[name] = value
		if sent && isNullish(input) {
			nulls = append(nulls, def)
		}
	}
	if len(nulls) > 0 {
		used := nullDirectiveVariables(operation, fragments, values, nulls)
		for _, def := range nulls {
			name := def.Variable.Name.Value
			if !used[name] {
				continue
			}
			differences = append(differences, CoercionDifference{Kind: CoercionNullRejected, Variable: name, LegacyValue: values[name]})
			if config.Mode == CoercionSpec && rejection == nil {
				rejection = gqlerrors.NewError(
					fmt.Sprintf(`Argument "if" of @skip or @include has invalid value: Expected variable "$%s" provided to non-null type "Boolean!" not to be null.`, name),
					[]ast.Node{def}, "", nil, []int{}, nil,
				)
			}
		}
	}
	if config.OnDifference != nil {
		for _, d := range differences {
			config.OnDifference(ctx, d)
		}
	}
	return values, rejection
}

// nullDirectiveVariables returns which of the variables sent as null a @skip
// or @include directive evaluates, in the selections of the operation that the
// directives above them include. values holds the variables of the request.
func nullDirectiveVariables(operation *ast.OperationDefinition, fragments map[string]ast.Definition, values map[string]interface{}, nulls []*ast.VariableDefinition) map[string]bool {
	isNull := make(map[string]bool, len(nulls))
	for _, def := range nulls {
		isNull[def.Variable.Name.Value] = true
	}
	used := map[string]bool{}
	eCtx := &executionContext{VariableValues: values}
	// evaluate evaluates the directives called name, as shouldIncludeNode does.
	evaluate := func(directives []*ast.Directive, name string) bool {
		var found []*ast.Directive
		for _, directive := range directives {
			if directive != nil && directive.Name != nil && directive.Name.Value == name {
				found = []*ast.Directive{directive}
			}
		}
		if found == nil {
			return true
		}
		var condition ast.Value
		for _, arg := range found[0].Arguments {
			if arg != nil && arg.Name != nil && arg.Name.Value == "if" {
				condition = arg.Value
			}
		}
		if v, ok := condition.(*ast.Variable); ok && v.Name != nil && isNull[v.Name.Value] {
			used[v.Name.Value] = true
		}
		return shouldIncludeNode(eCtx, found)
	}
	included := func(directives []*ast.Directive) bool {
		return evaluate(directives, SkipDirective.Name) && evaluate(directives, IncludeDirective.Name)
	}
	// Each fragment is walked once, after the selections that spread it.
	var spread []*ast.FragmentDefinition
	visited := map[string]bool{}
	var walk func(*ast.SelectionSet)
	visit := func(selection ast.Selection) {
		switch sel := selection.(type) {
		case *ast.Field:
			if included(sel.Directives) {
				walk(sel.SelectionSet)
			}
		case *ast.InlineFragment:
			if included(sel.Directives) {
				walk(sel.SelectionSet)
			}
		case *ast.FragmentSpread:
			// As CollectFields in the specification does, the directives of
			// another spread of a fragment are read too.
			if !included(sel.Directives) || sel.Name == nil || visited[sel.Name.Value] {
				return
			}
			visited[sel.Name.Value] = true
			if fragment, ok := fragments[sel.Name.Value].(*ast.FragmentDefinition); ok {
				spread = append(spread, fragment)
			}
		}
	}
	walk = func(selectionSet *ast.SelectionSet) {
		if selectionSet == nil {
			return
		}
		for _, selection := range selectionSet.Selections {
			// A document built by hand may hold a selection that cannot be
			// read, which is an error only where the execution reaches it.
			_ = catchPanic(func() { visit(selection) })
		}
	}
	walk(operation.GetSelectionSet())
	for len(spread) > 0 {
		next := spread[len(spread)-1]
		spread = spread[:len(spread)-1]
		walk(next.GetSelectionSet())
	}
	return used
}

// invalidSpecValue returns the path of the first null that specValueFromAST
// rejects in a value, and why, in the words of graphql-js validateInputLiteral.
// It does not print the value, whose size a client controls, since the error
// is reported for each call of the field.
func invalidSpecValue(value ast.Value, t Input, variables map[string]interface{}, path []interface{}) (at []interface{}, reason string) {
	_, nonNull := t.(*NonNull)
	switch v := value.(type) {
	case nil:
		return nil, ""
	case *ast.Variable:
		if nonNull && !omitsSpecValue(v, variables) && variables[v.Name.Value] == nil {
			return path, fmt.Sprintf(`Expected variable "$%s" provided to non-null type "%v" not to be null.`, v.Name.Value, t)
		}
		return nil, ""
	case *ast.NullValue:
		if nonNull {
			return path, fmt.Sprintf(`Expected value of non-null type "%v" not to be null.`, t)
		}
		return nil, ""
	}
	switch t := t.(type) {
	case *NonNull:
		return invalidSpecValue(value, t.OfType, variables, path)
	case *List:
		list, ok := value.(*ast.ListValue)
		if !ok {
			return invalidSpecValue(value, t.OfType, variables, path)
		}
		_, itemNonNull := t.OfType.(*NonNull)
		for i, item := range list.Values {
			itemPath := append(path, i)
			if itemNonNull && omitsSpecValue(item, variables) {
				return itemPath, omittedReason(item, t.OfType)
			}
			if at, reason := invalidSpecValue(item, t.OfType, variables, itemPath); reason != "" {
				return at, reason
			}
		}
	case *InputObject:
		object, ok := value.(*ast.ObjectValue)
		if !ok {
			return nil, ""
		}
		fieldASTs := make(map[string]*ast.ObjectField, len(object.Fields))
		for _, field := range object.Fields {
			if field != nil && field.Name != nil {
				fieldASTs[field.Name.Value] = field
			}
		}
		fields := t.Fields()
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			field, fieldPath := fields[name], append(path, name)
			fieldAST, written := fieldASTs[name]
			if written && !omitsSpecValue(fieldAST.Value, variables) {
				if at, reason := invalidSpecValue(fieldAST.Value, field.Type, variables, fieldPath); reason != "" {
					return at, reason
				}
				continue
			}
			if _, required := field.Type.(*NonNull); !required || field.DefaultValue != nil || field.hasNullDefault {
				continue
			}
			if written {
				return fieldPath, omittedReason(fieldAST.Value, field.Type)
			}
			return path, fmt.Sprintf(`Expected value of type "%v" to include required field "%s".`, t, name)
		}
		if t.IsOneOf() && !givesOneField(fields, fieldASTs, variables) {
			return path, fmt.Sprintf(`Within OneOf Input Object type "%v", exactly one field must be specified, and the value for that field must be non-null.`, t)
		}
	}
	return nil, ""
}

// givesOneField reports whether the fields written for a OneOf input object
// are exactly one of its fields, not null. The values are otherwise valid.
func givesOneField(fields InputObjectFieldMap, written map[string]*ast.ObjectField, variables map[string]interface{}) bool {
	if len(written) != 1 {
		return false
	}
	for name, fieldAST := range written {
		field := fields[name]
		if field == nil {
			return false
		}
		switch fieldAST.Value.(type) {
		case nil, *ast.Variable, *ast.NullValue:
		default:
			// Lists and objects are not coerced again, only to tell that they
			// are not null.
			switch nullableOf(field.Type).(type) {
			case *List:
				return true
			case *InputObject:
				_, isObject := fieldAST.Value.(*ast.ObjectValue)
				return isObject
			}
		}
		result, _, _ := specValueFromAST(fieldAST.Value, field.Type, variables)
		return !isNullish(result)
	}
	return false
}

// omitsSpecValue reports whether specValueFromAST takes a value as not given,
// as a variable that is not sent.
func omitsSpecValue(value ast.Value, variables map[string]interface{}) bool {
	switch v := value.(type) {
	case nil:
		return true
	case *ast.Variable:
		if v.Name == nil {
			return true
		}
		_, sent := variables[v.Name.Value]
		return !sent
	}
	return false
}

// omittedReason tells why a value not given is not valid for a non-null type.
func omittedReason(value ast.Value, t Input) string {
	if variable, ok := value.(*ast.Variable); ok && variable.Name != nil {
		return fmt.Sprintf(`Expected variable "$%s" provided to type "%v" to provide a runtime value.`, variable.Name.Value, t)
	}
	return fmt.Sprintf(`Expected value of non-null type "%v" not to be null.`, t)
}

// printValuePath formats the path of a value inside an argument as graphql-js
// does, as in " at .items[2]", or returns "" for the argument itself.
func printValuePath(path []interface{}) string {
	if len(path) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(" at ")
	for _, key := range path {
		if index, ok := key.(int); ok {
			fmt.Fprintf(&b, "[%d]", index)
		} else {
			fmt.Fprintf(&b, ".%v", key)
		}
	}
	return b.String()
}

// coercionError is an argument coercion error. Its message follows graphql-js,
// which ends it with a period.
type coercionError string

func (e coercionError) Error() string {
	return string(e)
}

// specValueFromAST coerces a value AST, keeping explicit nulls. given is false
// when the value is a variable that was not sent; valid is false when a null
// reaches a non-null position through a variable, which validation allows when
// the variable has a default.
func specValueFromAST(value ast.Value, t Input, variables map[string]interface{}) (result interface{}, given, valid bool) {
	_, nonNull := t.(*NonNull)
	switch v := value.(type) {
	case nil:
		return nil, false, true
	case *ast.Variable:
		if v.Name == nil {
			return nil, false, true
		}
		result, given = variables[v.Name.Value]
		return result, given, !nonNull || !given || result != nil
	case *ast.NullValue:
		return nil, true, !nonNull
	}
	switch t := t.(type) {
	case *NonNull:
		return specValueFromAST(value, t.OfType, variables)
	case *List:
		items := []interface{}{}
		_, itemNonNull := t.OfType.(*NonNull)
		if list, ok := value.(*ast.ListValue); ok {
			for _, itemAST := range list.Values {
				// A list item whose variable is not sent is null.
				item, itemGiven, itemValid := specValueFromAST(itemAST, t.OfType, variables)
				if !itemValid || (itemNonNull && !itemGiven) {
					return nil, true, false
				}
				items = append(items, item)
			}
			return items, true, true
		}
		item, _, itemValid := specValueFromAST(value, t.OfType, variables)
		if !itemValid {
			return nil, true, false
		}
		return append(items, item), true, true
	case *InputObject:
		object, ok := value.(*ast.ObjectValue)
		if !ok {
			return nil, true, true
		}
		fieldASTs := make(map[string]*ast.ObjectField, len(object.Fields))
		for _, field := range object.Fields {
			if field != nil && field.Name != nil {
				fieldASTs[field.Name.Value] = field
			}
		}
		fields := map[string]interface{}{}
		for name, field := range t.Fields() {
			var fieldValue interface{}
			fieldGiven, fieldValid := false, true
			if fieldAST, ok := fieldASTs[name]; ok {
				fieldValue, fieldGiven, fieldValid = specValueFromAST(fieldAST.Value, field.Type, variables)
			}
			if !fieldValid {
				return nil, true, false
			}
			if !fieldGiven {
				if field.DefaultValue != nil || field.hasNullDefault {
					fields[name] = field.DefaultValue
				} else if _, required := field.Type.(*NonNull); required {
					return nil, true, false
				}
				continue
			}
			fields[name] = fieldValue
		}
		if t.IsOneOf() {
			// A OneOf value is exactly one field, not null.
			if len(fieldASTs) != 1 || len(fields) != 1 {
				return nil, true, false
			}
			for _, fieldValue := range fields {
				if isNullish(fieldValue) {
					return nil, true, false
				}
			}
		}
		return fields, true, true
	case *Scalar:
		return t.ParseLiteral(value), true, true
	case *Enum:
		return t.ParseLiteral(value), true, true
	}
	return nil, true, true
}

// specVariableValues coerces variables as graphql-js coerceVariableValues
// does: a variable that is not sent takes the default of its definition or
// stays absent, and one sent as null stays null. Validation errors are
// reported by the legacy coercion, which runs first.
func specVariableValues(schema Schema, defs []*ast.VariableDefinition, inputs map[string]interface{}) map[string]interface{} {
	values := map[string]interface{}{}
	for _, def := range defs {
		if def == nil || def.Variable == nil || def.Variable.Name == nil {
			continue
		}
		name := def.Variable.Name.Value
		typ, err := typeFromAST(schema, def.Type)
		inputType, ok := typ.(Input)
		if err != nil || !ok || !IsInputType(typ) {
			continue
		}
		input, sent := inputs[name]
		if !sent {
			if def.DefaultValue != nil {
				values[name], _, _ = specValueFromAST(def.DefaultValue, inputType, nil)
			}
			continue
		}
		values[name] = specCoerceValue(inputType, input)
	}
	return values
}

// specCoerceValue coerces a variable value, keeping explicit nulls in lists
// and input objects; fields that are not sent take their default.
func specCoerceValue(t Input, value interface{}) interface{} {
	if isNullish(value) {
		return nil
	}
	switch t := t.(type) {
	case *NonNull:
		return specCoerceValue(t.OfType, value)
	case *List:
		items := []interface{}{}
		if v := reflect.ValueOf(value); v.Kind() == reflect.Slice {
			for i := 0; i < v.Len(); i++ {
				items = append(items, specCoerceValue(t.OfType, v.Index(i).Interface()))
			}
			return items
		}
		return append(items, specCoerceValue(t.OfType, value))
	case *InputObject:
		given, _ := value.(map[string]interface{})
		fields := map[string]interface{}{}
		for name, field := range t.Fields() {
			fieldValue, sent := given[name]
			if !sent {
				if field.DefaultValue != nil || field.hasNullDefault {
					fields[name] = field.DefaultValue
				}
				continue
			}
			fields[name] = specCoerceValue(field.Type, fieldValue)
		}
		return fields
	case *Scalar, *Enum:
		return coerceValue(t, value)
	}
	return nil
}
