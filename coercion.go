package graphql

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strconv"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

// CoercionMode selects whether input values are coerced with the legacy rules
// or with the rules of the GraphQL specification. The rules that differ are
// listed in CoercionDifferenceKind; the spec rules apply to
// ResolveParams.Args, while ResolveInfo.VariableValues keeps the legacy values.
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
	// input objects, and default values apply only to omitted values.
	//
	// Enabling it changes Args for every resolver of the schema. Run
	// CoercionReport first to find the resolvers that are affected.
	CoercionSpec
)

// CoercionConfig configures how a schema coerces input values.
type CoercionConfig struct {
	Mode CoercionMode

	// OnDifference, when set, is called in the report and spec modes for every
	// value that differs between the legacy and spec rules. It may be called
	// concurrently.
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
	// before the resolver runs, where legacy mode uses the default.
	CoercionNullRejected
)

// String returns "null dropped", "null defaulted", "default applied" or
// "null rejected".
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
	}
	return "CoercionDifferenceKind(" + strconv.Itoa(int(k)) + ")"
}

// CoercionDifference describes a value inside the arguments of a field that
// differs between the legacy and spec modes.
type CoercionDifference struct {
	Kind CoercionDifferenceKind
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
	for _, arg := range p.Info.FieldASTs[0].Arguments {
		if arg != nil && arg.Name != nil && arg.Name.Value == name {
			return stateOfAST(arg.Value, path[1:], variables, declared)
		}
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
	if g.exec.Operation == nil {
		return nil, false, nil
	}
	for _, def := range g.exec.Operation.GetVariableDefinitions() {
		if def != nil && def.Variable != nil && def.Variable.Name != nil && def.Variable.Name.Value == name {
			return nil, false, def.DefaultValue
		}
	}
	return nil, false, nil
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
		for _, field := range v.Fields {
			if field != nil && field.Name != nil && field.Name.Value == key {
				return stateOfAST(field.Value, rest[1:], variables, inputFieldType(declared, key))
			}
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
	spec, rejected, err := specArgumentValues(plan.fieldDefArgs, plan.argASTs, eCtx.specVariables())
	if config.OnDifference != nil {
		var differences []coercionDifference
		if err != nil {
			differences = append(differences, coercionDifference{kind: CoercionNullRejected, path: []interface{}{rejected}, legacy: legacy[rejected]})
		} else {
			collectDifferences(legacy, spec, nil, &differences)
		}
		for _, d := range differences {
			config.OnDifference(eCtx.Context, CoercionDifference{
				Kind:        d.kind,
				Path:        path.AsArray(),
				ParentType:  parentType,
				FieldName:   fieldName,
				Argument:    d.path,
				LegacyValue: d.legacy,
				SpecValue:   d.spec,
			})
		}
	}
	if config.Mode == CoercionSpec {
		return spec, err
	}
	return legacy, nil
}

type coercionDifference struct {
	kind   CoercionDifferenceKind
	path   []interface{}
	legacy interface{}
	spec   interface{}
}

// collectDifferences records every value of spec that legacy lacks or holds
// differently.
func collectDifferences(legacy, spec map[string]interface{}, path []interface{}, out *[]coercionDifference) {
	keys := make([]string, 0, len(spec))
	for key := range spec {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		legacyValue, inLegacy := legacy[key]
		collectValueDifferences(legacyValue, inLegacy, spec[key], appendPath(path, key), out)
	}
}

func collectValueDifferences(legacy interface{}, inLegacy bool, spec interface{}, path []interface{}, out *[]coercionDifference) {
	switch {
	case spec == nil && !inLegacy:
		*out = append(*out, coercionDifference{kind: CoercionNullDropped, path: path})
		return
	case spec == nil && legacy != nil:
		*out = append(*out, coercionDifference{kind: CoercionNullDefaulted, path: path, legacy: legacy})
		return
	case spec == nil:
		return
	case legacy == nil:
		*out = append(*out, coercionDifference{kind: CoercionDefaultApplied, path: path, spec: spec})
		return
	}
	switch s := spec.(type) {
	case map[string]interface{}:
		l, _ := legacy.(map[string]interface{})
		collectDifferences(l, s, path, out)
	case []interface{}:
		l, _ := legacy.([]interface{})
		for i, item := range s {
			var legacyItem interface{}
			if i < len(l) {
				legacyItem = l[i]
			}
			collectValueDifferences(legacyItem, i < len(l), item, appendPath(path, i), out)
		}
	}
}

func appendPath(path []interface{}, key interface{}) []interface{} {
	next := make([]interface{}, len(path)+1)
	copy(next, path)
	next[len(path)] = key
	return next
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
			return nil, def.PrivateName, coercionError(fmt.Sprintf(`Argument "%s" has invalid value %v.`, def.PrivateName, printer.Print(arg.Value)))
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
