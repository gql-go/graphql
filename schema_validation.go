package graphql

import (
	"maps"
	"slices"
)

// assertTypePositions reports the first type in a position the specification
// does not allow among the named types of typeMap and the given directives,
// with the message graphql-js's validateSchema gives: a field whose type is
// not an output type, an argument or input field whose type is not an input
// type, a deprecated argument or input field that is required, a field of a
// OneOf Input Object that is non-null or has a default value, and an enum
// value named true, false or null. Names are checked in
// sorted order, so the error does not change between runs. A field, argument
// or input field without a type is rejected when it is defined; a directive
// argument without one is rejected here.
func assertTypePositions(typeMap TypeMap, names []string, directives []*Directive) error {
	slices.Sort(names)
	for _, name := range names {
		switch ttype := typeMap[name].(type) {
		case *Object:
			if err := assertFieldPositions(name, ttype.Fields()); err != nil {
				return err
			}
		case *Interface:
			if err := assertFieldPositions(name, ttype.Fields()); err != nil {
				return err
			}
		case *InputObject:
			fields := ttype.Fields()
			for _, fieldName := range slices.Sorted(maps.Keys(fields)) {
				field := fields[fieldName]
				if field.Type != nil && !IsInputType(field.Type) {
					return invariantf(false, `The type of %v.%v must be Input Type but got: %v.`, name, fieldName, field.Type)
				}
				if field.DeprecationReason != "" && isRequiredInput(field.Type, field.DefaultValue) {
					return invariantf(false, `Required input field %v.%v cannot be deprecated.`, name, fieldName)
				}
				if !ttype.IsOneOf() {
					continue
				}
				if _, nonNull := field.Type.(*NonNull); nonNull {
					return invariantf(false, `OneOf input field %v.%v must be nullable.`, name, fieldName)
				}
				if field.DefaultValue != nil {
					return invariantf(false, `OneOf input field %v.%v cannot have a default value.`, name, fieldName)
				}
			}
		case *Enum:
			for _, value := range ttype.Values() {
				switch value.Name {
				case "true", "false", "null":
					return invariantf(false, `Enum type %v cannot include value: %v.`, name, value.Name)
				}
			}
		}
	}
	for _, directive := range directives {
		for _, arg := range directive.Args {
			if !IsInputType(arg.Type) {
				return invariantf(false, `The type of @%v(%v:) must be Input Type but got: %v.`, directive.Name, arg.Name(), arg.Type)
			}
			if arg.DeprecationReason != "" && isRequiredInput(arg.Type, arg.DefaultValue) {
				return invariantf(false, `Required argument @%v(%v:) cannot be deprecated.`, directive.Name, arg.Name())
			}
		}
	}
	return nil
}

func assertFieldPositions(typeName string, fields FieldDefinitionMap) error {
	for _, fieldName := range slices.Sorted(maps.Keys(fields)) {
		field := fields[fieldName]
		if field.Type != nil && !IsOutputType(field.Type) {
			return invariantf(false, `The type of %v.%v must be Output Type but got: %v.`, typeName, fieldName, field.Type)
		}
		for _, arg := range field.Args {
			if arg.Type != nil && !IsInputType(arg.Type) {
				return invariantf(false, `The type of %v.%v(%v:) must be Input Type but got: %v.`, typeName, fieldName, arg.Name(), arg.Type)
			}
			if arg.DeprecationReason != "" && isRequiredInput(arg.Type, arg.DefaultValue) {
				return invariantf(false, `Required argument %v.%v(%v:) cannot be deprecated.`, typeName, fieldName, arg.Name())
			}
		}
	}
	return nil
}

// isRequiredInput reports whether an argument or input field of type t with
// the default value def must be given: non-null, without a default.
func isRequiredInput(t Input, def interface{}) bool {
	_, nonNull := t.(*NonNull)
	return nonNull && def == nil
}
