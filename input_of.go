package graphql

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// InputOfConfig configures an input object type derived by InputOf. Its
// fields are those of InputObjectConfig; Fields adds fields to the derived
// ones, or replaces those with the same name, for instance to give a default
// value, and Omit lists the GraphQL names of derived fields to leave out.
type InputOfConfig struct {
	// Name is the name of the type; the default is the name of the Go type
	// with an Input suffix, unless it already ends with one.
	Name        string
	Description string
	Fields      InputObjectConfigFieldMap
	Omit        []string
	// Input is a ready input object type for the Go type, used wherever it
	// appears; the other fields stay empty with it.
	Input *InputObject
}

// InputOf returns the input object type derived from the struct type T, or
// from the struct T points to, with a field for each of its exported fields
// and those promoted from its embedded structs, which ArgsAs decodes back
// into a T. It follows the rules of ObjectOf: struct fields of struct types
// are derived through reg as input object types, the gql tag gives the names
// and the nullability, and a field that cannot be derived makes the type
// invalid. A value is a required field, and a pointer, a slice, a database
// null type and an Optional are optional ones. The deprecated option of the
// gql tag applies to object types only.
//
// A configuration given to InputOf is recorded as ConfigureType records it,
// and makes the type invalid in the same cases.
func InputOf[T any](reg *TypeRegistry, config InputOfConfig) *InputObject {
	reg.init()
	t, err := structType[T]()
	if err != nil {
		return invalidInput(reflect.TypeFor[T](), err)
	}
	k := typeKey{t: t, input: true}
	configured := config.Description != "" || config.Fields != nil || config.Omit != nil || config.Input != nil
	if configured || config.Name != "" && config.Name != reg.name(k) {
		// The error is in the type InputOf returns.
		_ = reg.configureInput(t, config)
	}
	if input, ok := reg.inputs[t]; ok {
		return input
	}
	return reg.input(t)
}

// ArgsOf returns the arguments derived from the struct type T, or from the
// struct T points to, by the rules of InputOf: an argument for each field
// that an input object type derived from T would have, with the Fields and
// Omit of its InputOfConfig, which ArgsAs decodes back into the struct, as
// ArgsAs[S] when T is *S. The result is a new map, which the caller may
// change. When the arguments cannot be derived, the map holds a single
// argument named invalid whose type reports the error, so that NewSchema
// rejects the field.
func ArgsOf[T any](reg *TypeRegistry) FieldConfigArgument {
	reg.init()
	t, err := structType[T]()
	if err == nil {
		var args FieldConfigArgument
		if args, err = reg.args(t); err == nil {
			return args
		}
	}
	return FieldConfigArgument{"invalid": &ArgumentConfig{Type: invalidInput(reflect.TypeFor[T](), err)}}
}

// args derives the arguments of the struct type t, with the configuration of
// its input object type.
func (reg *TypeRegistry) args(t reflect.Type) (FieldConfigArgument, error) {
	k := typeKey{t: t, input: true, args: true}
	for _, refused := range []typeKey{{t: t, input: true}, k} {
		if err := reg.refused[refused]; err != nil {
			return nil, err
		}
	}
	if reg.ready[typeKey{t: t, input: true}] {
		return nil, fmt.Errorf("graphql: %v is configured with a ready input object type, so its arguments are not derived from its fields; write them as that type's", t)
	}
	config := reg.inputConfigs[t]
	fields, selected, err := reg.deriveInputFields(k, config.Fields, config.Omit)
	if err != nil {
		return nil, err
	}
	maps.Copy(fields, config.Fields)
	args := FieldConfigArgument{}
	for name, field := range fields {
		// A nil field is left out, as NewInputObject leaves it out.
		if field != nil {
			args[name] = &ArgumentConfig{Type: field.Type, DefaultValue: field.DefaultValue, Description: field.Description}
		}
	}
	if err := checkDecodable(k, slices.Collect(maps.Keys(args)), selected); err != nil {
		return nil, err
	}
	reg.addReaders(k, selected)
	reg.argsDerived[t] = true
	return args, nil
}

// invalidInput returns an input object that fails with err, named after t:
// the schema skips a type with no name before it checks its error.
func invalidInput(t reflect.Type, err error) *InputObject {
	// Building the fields resets err, so derivedErr keeps it.
	return &InputObject{PrivateName: t.String(), err: err, derivedErr: err}
}

func (reg *TypeRegistry) configureInput(t reflect.Type, config InputOfConfig) error {
	if ready := config.Input; ready != nil {
		k := typeKey{t: t, input: true}
		config.Input = nil
		if config.Name != "" || config.Description != "" || config.Fields != nil || config.Omit != nil {
			// A ready input object gives fields, so the types that promoted
			// the derived ones cannot keep them.
			return reg.refuseWithReaders(k, fmt.Errorf("graphql: %v: a ready InputObject has its own name, description and fields; leave the other fields of InputOfConfig empty", t))
		}
		if err := ready.Error(); err != nil {
			return reg.refuseWithReaders(k, err)
		}
		// A ready input object replaces the fields derived from t.
		return reg.configure(k, ready.Name(), true, func() {
			reg.inputConfigs[t] = config
			reg.inputs[t] = ready
			reg.ready[k] = true
		})
	}
	return reg.configure(typeKey{t: t, input: true}, config.Name, len(config.Fields) > 0 || len(config.Omit) > 0, func() {
		config.Fields = maps.Clone(config.Fields)
		config.Omit = slices.Clone(config.Omit)
		reg.inputConfigs[t] = config
	})
}

// input derives the input object type of a struct type that reg has not
// derived yet, with its configuration if it has one. It registers the type
// before deriving its fields, so that a field of the same type refers to it.
func (reg *TypeRegistry) input(t reflect.Type) *InputObject {
	k := typeKey{t: t, input: true}
	if err := reg.refused[k]; err != nil {
		return invalidInput(t, err)
	}
	if reg.leaves[t] != nil {
		return invalidInput(t, fmt.Errorf("graphql: %v is configured as a scalar or enum, not as an input object type", t))
	}
	config := reg.inputConfigs[t]
	name, err := reg.claimName(k, config.Name)
	if err != nil {
		return invalidInput(t, err)
	}
	fields := InputObjectConfigFieldMap{}
	input := NewInputObject(InputObjectConfig{
		Name:        name,
		Description: config.Description,
		Fields:      fields,
	})
	reg.inputs[t] = input
	reg.names[name] = k

	derived, selected, err := reg.deriveInputFields(k, config.Fields, config.Omit)
	if err == nil {
		maps.Copy(fields, derived)
		maps.Copy(fields, config.Fields)
		var declared []string
		for name, field := range fields {
			if field != nil {
				declared = append(declared, name)
			}
		}
		switch {
		case len(fields) == 0:
			err = fmt.Errorf("graphql: %v has no field to derive", k)
		default:
			if err = checkDecodable(k, declared, selected); err == nil {
				if cyclic, path := nonNullCycle([]*InputObject{input}, configuredFieldTypes); cyclic != nil {
					err = fmt.Errorf("graphql: cannot reference input object %s within itself through a series of non-null fields: %s", cyclic.Name(), strings.Join(path, "."))
				}
			}
		}
		if err == nil {
			reg.addReaders(k, selected)
		}
	}
	if err != nil {
		input.err, input.derivedErr = err, err
	}
	return input
}

// deriveInputFields derives the input fields that k, an input object type or
// arguments, has for the fields of its struct type, except those named in
// given or in omit, and returns the struct fields they come from.
func (reg *TypeRegistry) deriveInputFields(k typeKey, given InputObjectConfigFieldMap, omit []string) (InputObjectConfigFieldMap, []structField, error) {
	selected, err := reg.selectFields(k, func(name string) bool {
		_, ok := given[name]
		return ok
	}, omit)
	if err != nil {
		return nil, nil, err
	}
	fields := InputObjectConfigFieldMap{}
	for _, f := range selected {
		input, err := reg.inputType(f.field.Type, f.options)
		if err != nil {
			return nil, nil, fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, k.t, err)
		}
		fields[f.name] = &InputObjectFieldConfig{Type: input, Description: f.options.description}
	}
	return fields, selected, nil
}

// checkDecodable reports a declaration of input fields or arguments that
// ArgsAs could not decode back into the struct type of k: a struct it rejects,
// such as one with two fields for one name, a struct field that matches more
// than one declared name, or one that would not receive the name derived for
// it. It uses the matching of ArgsAs itself, which decodes every field,
// whatever the configuration omits or gives.
func checkDecodable(k typeKey, declared []string, selected []structField) error {
	info := argStructOf(k.t)
	if info.err != nil {
		return info.err
	}
	derivedFor := map[string][]int{}
	for _, f := range selected {
		derivedFor[f.name] = f.index
	}
	slices.Sort(declared)
	for _, field := range info.fields {
		goName := k.t.FieldByIndex(field.index).Name
		var matches []string
		for _, name := range declared {
			if name == field.name || field.fold && strings.EqualFold(name, field.name) {
				matches = append(matches, name)
			}
		}
		if field.fold && slices.Contains(matches, field.name) {
			// ArgsAs prefers the exact name when the schema declares it.
			matches = []string{field.name}
		}
		if len(matches) > 1 {
			return fmt.Errorf("graphql: field %s of %v matches the names %s, which ArgsAs cannot tell apart; give it a name in a tag", goName, k, strings.Join(matches, ", "))
		}
		for name, index := range derivedFor {
			if slices.Equal(index, field.index) && (len(matches) == 0 || matches[0] != name) {
				return fmt.Errorf("graphql: field %s of %v is declared as %s, which ArgsAs would not decode into it; give it a name in a tag", goName, k, name)
			}
		}
	}
	return nil
}

// nonNullCycle returns an input object that reaches itself through non-null
// input object fields only, which no finite value can fill, and the path of
// field names from it back to it, or nil. It walks the input objects
// reachable from starts, in order, depth first, as graphql-js does, visiting
// each one once. fieldTypes gives the types of the fields of an input object.
func nonNullCycle(starts []*InputObject, fieldTypes func(*InputObject) map[string]Type) (*InputObject, []string) {
	visited := map[*InputObject]bool{}
	// onPath holds the input objects on the current path, with the length of
	// the path of field names when each was entered.
	onPath := map[*InputObject]int{}
	var path []string
	var walk func(input *InputObject) (*InputObject, []string)
	walk = func(input *InputObject) (*InputObject, []string) {
		visited[input] = true
		onPath[input] = len(path)
		types := fieldTypes(input)
		for _, name := range slices.Sorted(maps.Keys(types)) {
			nonNull, ok := types[name].(*NonNull)
			if !ok {
				continue
			}
			next, ok := nonNull.OfType.(*InputObject)
			if !ok {
				continue
			}
			path = append(path, name)
			if at, cyclic := onPath[next]; cyclic {
				return next, slices.Clone(path[at:])
			}
			if !visited[next] {
				if cyclic, cycle := walk(next); cyclic != nil {
					return cyclic, cycle
				}
			}
			path = path[:len(path)-1]
		}
		delete(onPath, input)
		return nil, nil
	}
	for _, start := range starts {
		if !visited[start] {
			if cyclic, cycle := walk(start); cyclic != nil {
				return cyclic, cycle
			}
		}
	}
	return nil, nil
}

// configuredFieldTypes returns the types of the fields of an input object as
// configured with a field map, during derivation, before its fields are
// defined.
func configuredFieldTypes(input *InputObject) map[string]Type {
	fields, _ := input.typeConfig.Fields.(InputObjectConfigFieldMap)
	types := map[string]Type{}
	for name, field := range fields {
		if field != nil {
			types[name] = field.Type
		}
	}
	return types
}

// definedFieldTypes returns the types of the defined fields of an input
// object, as a schema has them.
func definedFieldTypes(input *InputObject) map[string]Type {
	types := map[string]Type{}
	for name, field := range input.Fields() {
		types[name] = field.Type
	}
	return types
}

// assertNoInputCycles reports an input object among names in typeMap, or
// reachable from them, that reaches itself through non-null fields only,
// with the message of graphql-js. The input objects are walked in the order
// of their names, so the error does not depend on map order.
func assertNoInputCycles(typeMap TypeMap, names []string) error {
	slices.Sort(names)
	var inputs []*InputObject
	for _, name := range names {
		if input, ok := typeMap[name].(*InputObject); ok {
			inputs = append(inputs, input)
		}
	}
	if cyclic, path := nonNullCycle(inputs, definedFieldTypes); cyclic != nil {
		return invariantf(false, "Cannot reference Input Object %q within itself through a series of non-null fields: %q.", cyclic.Name(), strings.Join(path, "."))
	}
	return nil
}

// inputType maps a Go type to a GraphQL input type, applying the nullability
// of the Go type and the flags of the tag.
func (reg *TypeRegistry) inputType(t reflect.Type, options gqlTag) (Input, error) {
	base, nullable, err := reg.inputBase(t)
	if err != nil {
		return nil, err
	}
	switch {
	case options.nonNull:
		nullable = false
	case options.nullable:
		nullable = true
	}
	if !nullable {
		return NewNonNull(base), nil
	}
	return base, nil
}

// inputBase returns the GraphQL input type of a Go type without NonNull, and
// whether the Go type can hold no value: a pointer, a slice, a database null
// type or an Optional.
func (reg *TypeRegistry) inputBase(t reflect.Type) (Input, bool, error) {
	t, nullable, err := derefPointers(t)
	if err != nil {
		return nil, false, err
	}
	if err := reg.refused[typeKey{t: t, input: true}]; err != nil {
		return nil, false, err
	}
	if err := reg.refused[typeKey{t: t, leaf: true}]; err != nil {
		return nil, false, err
	}
	if leaf := reg.leaves[t]; leaf != nil {
		_, isNull := nullType(t)
		return leaf.(Input), nullable || isNull || t.Kind() == reflect.Slice, nil
	}
	if reg.expanding[t] {
		return nil, false, fmt.Errorf("%v contains itself, so it has no GraphQL type", t)
	}
	if isOptionalType(t) {
		reg.expanding[t] = true
		input, _, err := reg.inputBase(t.Field(0).Type)
		delete(reg.expanding, t)
		return input, true, err
	}
	if base, ok := nullType(t); ok {
		reg.expanding[t] = true
		input, _, err := reg.inputBase(base)
		delete(reg.expanding, t)
		return input, true, err
	}
	if t == timeType {
		return DateTime, nullable, nil
	}
	if scalar, ok := scalarOf(t); ok {
		return scalar, nullable, nil
	}
	switch t.Kind() {
	case reflect.Array:
		// A GraphQL list has no length, so a value would not fit the array.
		return nil, false, fmt.Errorf("no GraphQL input type for the array %v; use a slice", t)
	case reflect.Slice:
		reg.expanding[t] = true
		item, itemNullable, err := reg.inputBase(t.Elem())
		delete(reg.expanding, t)
		if err != nil {
			return nil, false, err
		}
		if !itemNullable {
			item = NewNonNull(item)
		}
		return NewList(item), true, nil
	case reflect.Struct:
		input := reg.inputs[t]
		if input == nil {
			// An input object type ends the expansion of a field's type: its
			// own fields start new ones.
			outer := reg.expanding
			reg.expanding = map[reflect.Type]bool{}
			input = reg.input(t)
			reg.expanding = outer
		}
		if input.err != nil {
			return nil, false, input.err
		}
		return input, nullable, nil
	}
	return nil, false, fmt.Errorf("no GraphQL type for %v; leave it out with gql:\"-\" or give the field in InputOfConfig.Fields", t)
}
