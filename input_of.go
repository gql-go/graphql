package graphql

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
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
	configured := config.Description != "" || config.Fields != nil || config.Omit != nil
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
// that an input object type derived from T would have, which ArgsAs decodes
// back into a T. The result is a new map, which the caller may change. When
// the arguments cannot be derived, the map holds a single argument named
// invalid whose type reports the error, so that NewSchema rejects the field.
func ArgsOf[T any](reg *TypeRegistry) FieldConfigArgument {
	reg.init()
	t, err := structType[T]()
	if err == nil {
		var fields InputObjectConfigFieldMap
		if fields, err = reg.deriveInputFields(t, nil, nil); err == nil {
			args := FieldConfigArgument{}
			for name, field := range fields {
				args[name] = &ArgumentConfig{Type: field.Type, Description: field.Description}
			}
			return args
		}
	}
	return FieldConfigArgument{"invalid": &ArgumentConfig{Type: invalidInput(reflect.TypeFor[T](), err)}}
}

// invalidInput returns an input object that fails with err, named after t:
// the schema skips a type with no name before it checks its error.
func invalidInput(t reflect.Type, err error) *InputObject {
	// Building the fields resets err, so derivedErr keeps it.
	return &InputObject{PrivateName: t.String(), err: err, derivedErr: err}
}

func (reg *TypeRegistry) configureInput(t reflect.Type, config InputOfConfig) error {
	return reg.configure(typeKey{t: t, input: true}, config.Name, len(config.Fields) > 0, func() {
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

	derived, err := reg.deriveInputFields(t, config.Fields, config.Omit)
	if err == nil {
		maps.Copy(fields, derived)
		maps.Copy(fields, config.Fields)
		if len(fields) == 0 {
			err = fmt.Errorf("graphql: %v has no field to derive", k)
		}
	}
	if err != nil {
		input.err, input.derivedErr = err, err
	}
	return input
}

// deriveInputFields derives the fields of the input object type of t, except
// those named in given or in omit.
func (reg *TypeRegistry) deriveInputFields(t reflect.Type, given InputObjectConfigFieldMap, omit []string) (InputObjectConfigFieldMap, error) {
	selected, err := reg.selectFields(typeKey{t: t, input: true}, func(name string) bool {
		_, ok := given[name]
		return ok
	}, omit)
	if err != nil {
		return nil, err
	}
	fields := InputObjectConfigFieldMap{}
	for _, f := range selected {
		input, err := reg.inputType(f.field.Type, f.options)
		if err != nil {
			return nil, fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, t, err)
		}
		reg.addScalarReaders(typeKey{t: t, input: true}, f.field.Type)
		fields[f.name] = &InputObjectFieldConfig{Type: input, Description: f.options.description}
	}
	return fields, nil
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
	case reflect.Slice, reflect.Array:
		reg.expanding[t] = true
		item, itemNullable, err := reg.inputBase(t.Elem())
		delete(reg.expanding, t)
		if err != nil {
			return nil, false, err
		}
		if !itemNullable {
			item = NewNonNull(item)
		}
		return NewList(item), t.Kind() == reflect.Slice || nullable, nil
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
