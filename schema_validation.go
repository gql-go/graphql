package graphql

import (
	"maps"
	"slices"
)

// hasNilPointer reports whether ttype is a nil pointer or has one inside its
// lists and non-nulls. NewList and NewNonNull take one, and so do the fields of
// a type, since OfType may be set later, until the schema is built.
func hasNilPointer(ttype Type) bool {
	for ttype != nil && !isNilValue(ttype) {
		switch wrapper := ttype.(type) {
		case *List:
			ttype = wrapper.OfType
		case *NonNull:
			ttype = wrapper.OfType
		default:
			return false
		}
	}
	return ttype != nil
}

// assertNoNilPointers returns an error for a field of the type typeName, or an
// argument of it, whose type has a nil pointer.
func assertNoNilPointers(typeName string, field *FieldDefinition) error {
	if hasNilPointer(field.Type) {
		return invariantf(false, `%v.%v field type must be Output Type but got: %v.`, typeName, field.Name, field.Type)
	}
	for _, arg := range field.Args {
		if hasNilPointer(arg.Type) {
			return invariantf(false, `%v.%v(%v:) argument type must be Input Type but got: %v.`, typeName, field.Name, arg.Name(), arg.Type)
		}
	}
	return nil
}

// assertSchemaType returns the error of a type given to the schema. A nil one,
// alone or in lists and non-nulls, such as a package variable read before it is
// set, is an error too.
func assertSchemaType(ttype Type) error {
	if !isNilValue(ttype) {
		if err := ttype.Error(); err != nil {
			return err
		}
	}
	return invariantf(!isNilValue(GetNamed(ttype)), `Schema types must be Types but got: %v.`, ttype)
}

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
				if field.sdlDeprecation.isDeprecated(field.DeprecationReason) && isRequiredInput(field.Type, field.DefaultValue) {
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
				return directiveArgTypeError(directive, arg)
			}
			if arg.sdlDeprecation.isDeprecated(arg.DeprecationReason) && isRequiredInput(arg.Type, arg.DefaultValue) {
				return invariantf(false, `Required argument @%v(%v:) cannot be deprecated.`, directive.Name, arg.Name())
			}
		}
	}
	return nil
}

func directiveArgTypeError(directive *Directive, arg *Argument) error {
	return invariantf(false, `The type of @%v(%v:) must be Input Type but got: %v.`, directive.Name, arg.Name(), arg.Type)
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
			if arg.sdlDeprecation.isDeprecated(arg.DeprecationReason) && isRequiredInput(arg.Type, arg.DefaultValue) {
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

// finiteValueTarget returns the input object that a field of input must be
// given a value of when it is used: for a OneOf Input Object, the type of
// any field that is an input object, and otherwise the type of a non-null
// field that is one. It returns nil when the field can be left out or given
// a value of another type, such as an empty list.
func finiteValueTarget(input *InputObject, fieldType Type) *InputObject {
	if !input.IsOneOf() {
		nonNull, ok := fieldType.(*NonNull)
		if !ok {
			return nil
		}
		fieldType = nonNull.OfType
	}
	target, _ := fieldType.(*InputObject)
	return target
}

// infiniteInputCycle implements the specification's
// InputObjectHasUnbreakableCycle for the input objects reachable from starts,
// in time linear in their fields: it marks the input objects that have a
// finite value, propagating from those that need no other, and returns a
// cycle among the rest, as the input object it starts from and its fields,
// such as "A.b" and "B.a". The cycle is the first that a walk from the first
// input object without a finite value reaches, in the order of the walk from
// starts, and starts where that walk comes back. It returns nil when every
// one has a finite value.
func infiniteInputCycle(starts []*InputObject) (*InputObject, []string) {
	type state struct {
		fields     []string
		targets    []*InputObject
		dependents []*InputObject
		unresolved int
		finite     bool
	}
	states := map[*InputObject]*state{}
	var order []*InputObject
	var collect func(input *InputObject)
	collect = func(input *InputObject) {
		if states[input] != nil {
			return
		}
		st := &state{}
		states[input] = st
		order = append(order, input)
		fields := input.Fields()
		names := slices.Sorted(maps.Keys(fields))
		for _, name := range names {
			if target := finiteValueTarget(input, fields[name].Type); target != nil {
				st.fields = append(st.fields, name)
				st.targets = append(st.targets, target)
			}
		}
		for _, name := range names {
			if named, ok := GetNamed(fields[name].Type).(*InputObject); ok {
				collect(named)
			}
		}
	}
	for _, start := range starts {
		collect(start)
	}

	var finite []*InputObject
	markFinite := func(input *InputObject) {
		if st := states[input]; !st.finite {
			st.finite = true
			finite = append(finite, input)
		}
	}
	for _, input := range order {
		st := states[input]
		for _, target := range st.targets {
			states[target].dependents = append(states[target].dependents, input)
		}
		if input.IsOneOf() {
			// One field that needs no input object is enough. One without
			// fields, which a map of nil fields leaves, has no cycle to report.
			if fields := len(input.Fields()); fields == 0 || len(st.targets) < fields {
				markFinite(input)
			}
		} else {
			st.unresolved = len(st.targets)
			if st.unresolved == 0 {
				markFinite(input)
			}
		}
	}
	for len(finite) > 0 {
		input := finite[len(finite)-1]
		finite = finite[:len(finite)-1]
		for _, dependent := range states[input].dependents {
			st := states[dependent]
			if st.finite {
				continue
			}
			if dependent.IsOneOf() {
				markFinite(dependent)
				continue
			}
			st.unresolved--
			if st.unresolved == 0 {
				markFinite(dependent)
			}
		}
	}

	// Each input object without a finite value has a field whose target has
	// none either, so following those fields from one reaches a cycle.
	for _, input := range order {
		if states[input].finite {
			continue
		}
		at := map[*InputObject]int{}
		var path []string
		for {
			if start, ok := at[input]; ok {
				cycle := path[start:]
				return input, cycle
			}
			at[input] = len(path)
			st := states[input]
			for i, target := range st.targets {
				if !states[target].finite {
					path = append(path, input.Name()+"."+st.fields[i])
					input = target
					break
				}
			}
		}
	}
	return nil, nil
}

// fieldPositionError returns the error that NewSchema reports for field,
// named fieldName in the type typeName, when its type is not an output type
// or the type of one of its arguments is not an input type, and nil
// otherwise. A field without a type, or with a malformed one, is left to
// defining the fields, which reports that error before any of its
// arguments. Arguments are checked in sorted order.
func fieldPositionError(typeName, fieldName string, field *Field) error {
	if field.Type == nil || malformedType(field.Type) {
		return nil
	}
	if !IsOutputType(field.Type) {
		return invariantf(false, `The type of %v.%v must be Output Type but got: %v.`, typeName, fieldName, field.Type)
	}
	for _, argName := range slices.Sorted(maps.Keys(field.Args)) {
		if arg := field.Args[argName]; arg != nil && arg.Type != nil && !malformedType(arg.Type) && !IsInputType(arg.Type) {
			return invariantf(false, `The type of %v.%v(%v:) must be Input Type but got: %v.`, typeName, fieldName, argName, arg.Type)
		}
	}
	return nil
}

// inputFieldPositionError returns the error that NewSchema reports for
// field, named fieldName in the input object typeName, when its type is not
// an input type, and nil otherwise. A malformed type is left to defining
// the fields.
func inputFieldPositionError(typeName, fieldName string, field *InputObjectFieldConfig) error {
	if field.Type != nil && !malformedType(field.Type) && !IsInputType(field.Type) {
		return invariantf(false, `The type of %v.%v must be Input Type but got: %v.`, typeName, fieldName, field.Type)
	}
	return nil
}

// malformedType reports whether t is a list or non-null type with an error
// of its own, such as a list of nil, whose position cannot be known. A
// named type with an error, such as one with a rejected field, still has a
// known position.
func malformedType(t Type) bool {
	switch t.(type) {
	case *List, *NonNull:
		return isNilValue(t) || t.Error() != nil || hasNilPointer(t) && GetNamed(t) == nil
	}
	return false
}
