package graphql

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// assertDefaultValues returns an error that lists the default values, of the
// arguments and input fields of the named types and of the arguments of the
// directives, that are not valid values of their types, in the order of their
// coordinates, and then those that lead back to themselves.
func assertDefaultValues(typeMap TypeMap, names []string, directives []*Directive) error {
	var errs []error
	check := func(coordinate string, value interface{}, t Type) {
		if isNilDefault(value) {
			return
		}
		checker := defaultChecker{coordinate: coordinate, onPath: map[defaultVisit]bool{}, checked: map[checkedDefault]bool{}}
		checker.check(value, t, "")
		errs = append(errs, checker.errs...)
	}
	arguments := func(coordinate string, args []*Argument) {
		for _, arg := range slices.SortedFunc(slices.Values(args), func(a, b *Argument) int { return strings.Compare(a.Name(), b.Name()) }) {
			check(coordinate+"("+arg.Name()+":)", arg.DefaultValue, arg.Type)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		var fields FieldDefinitionMap
		switch t := typeMap[name].(type) {
		case *Object:
			fields = t.Fields()
		case *Interface:
			fields = t.Fields()
		case *InputObject:
			inputFields := t.Fields()
			for _, fieldName := range slices.Sorted(maps.Keys(inputFields)) {
				check(name+"."+fieldName, inputFields[fieldName].DefaultValue, inputFields[fieldName].Type)
			}
		}
		for _, fieldName := range slices.Sorted(maps.Keys(fields)) {
			arguments(name+"."+fieldName, fields[fieldName].Args)
		}
	}
	for _, directive := range directives {
		arguments("@"+directive.Name, directive.Args)
	}
	errs = append(errs, defaultCycles(typeMap, names)...)
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w\nCorrect the default values, or set SchemaConfig.AllowInvalidDefaultValues to build the schema with them", errors.Join(errs...))
}

// defaultCycles returns an error for each input field, of the named types, whose
// default value leaves out a field whose default leads back to it: applying
// them would not end.
func defaultCycles(typeMap TypeMap, names []string) []error {
	walker := defaultCycleWalker{active: map[string]int{}, done: map[string]bool{}}
	for _, name := range names {
		if object, ok := typeMap[name].(*InputObject); ok {
			fields := object.Fields()
			for _, fieldName := range slices.Sorted(maps.Keys(fields)) {
				walker.field(object, fields[fieldName])
			}
		}
	}
	return walker.errs
}

type defaultCycleWalker struct {
	errs []error
	// path has the coordinates of the fields whose defaults are being followed,
	// and active the index of each one in it.
	path   []string
	active map[string]int
	// done has the coordinates of the fields followed to the end.
	done map[string]bool
}

// field follows the default value of a field that a value of object leaves out.
func (w *defaultCycleWalker) field(object *InputObject, field *InputObjectField) {
	coordinate := object.Name() + "." + field.Name()
	if w.done[coordinate] {
		return
	}
	if start, ok := w.active[coordinate]; ok {
		through := "."
		if others := w.path[start+1:]; len(others) > 0 {
			through = " through " + strings.Join(others, ", ") + "."
		}
		w.errs = append(w.errs, fmt.Errorf("%s has invalid default value: it leads back to itself%s", coordinate, through))
		return
	}
	w.active[coordinate] = len(w.path)
	w.path = append(w.path, coordinate)
	omitted := omittedFields{seen: map[checkedDefault]bool{}, added: map[*InputObjectField]bool{}}
	omitted.add(field.DefaultValue, field.Type)
	for _, next := range omitted.fields {
		w.field(next.object, next.field)
	}
	w.path = w.path[:len(w.path)-1]
	delete(w.active, coordinate)
	w.done[coordinate] = true
}

// omittedFields collects the fields with a default that one value leaves out.
type omittedFields struct {
	fields []omittedField
	added  map[*InputObjectField]bool
	// seen has the values visited, each for a type.
	seen map[checkedDefault]bool
}

type omittedField struct {
	object *InputObject
	field  *InputObjectField
}

// add collects from a value of t. It passes over what is not valid, which the
// check of its own coordinate reports.
func (o *omittedFields) add(value interface{}, t Type) {
	if nonNull, ok := t.(*NonNull); ok {
		t = nonNull.OfType
	}
	if isNilDefault(value) {
		return
	}
	v := indirectDefault(value)
	if visit, shareable := visitOf(v); shareable {
		if o.seen[checkedDefault{visit, t}] {
			return
		}
		o.seen[checkedDefault{visit, t}] = true
	}
	switch t := t.(type) {
	case *List:
		if !isListOfValues(v) {
			o.add(value, t.OfType)
			return
		}
		for i := range v.Len() {
			o.add(v.Index(i).Interface(), t.OfType)
		}
	case *InputObject:
		given := objectDefaultFields(v, t)
		if given == nil {
			return
		}
		fields := t.Fields()
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			field := fields[name]
			if inner, ok := given(name); ok {
				o.add(inner, field.Type)
			} else if !isNilDefault(field.DefaultValue) && !o.added[field] {
				o.added[field] = true
				o.fields = append(o.fields, omittedField{t, field})
			}
		}
	}
}

// defaultChecker collects what is invalid in one default value.
type defaultChecker struct {
	coordinate string
	errs       []error
	// onPath holds the pointers and maps that lead to the value being checked,
	// to stop at one that contains itself.
	onPath map[defaultVisit]bool
	// checked holds the ones checked for a type, so that a value that many
	// others share is checked, and reported, once.
	checked map[checkedDefault]bool
}

type checkedDefault struct {
	visit defaultVisit
	typ   Type
}

type defaultVisit struct {
	pointer uintptr
	typ     reflect.Type
	length  int
}

// report adds an error for the value at path, such as .filter.tags[1].
func (c *defaultChecker) report(path, format string, args ...interface{}) {
	at := ""
	if path != "" {
		at = " at " + path
	}
	c.errs = append(c.errs, fmt.Errorf("%s has invalid default value%s: %s", c.coordinate, at, fmt.Sprintf(format, args...)))
}

// check reports what makes value, found at path, invalid for t.
func (c *defaultChecker) check(value interface{}, t Type, path string) {
	named := t
	if nonNull, ok := t.(*NonNull); ok {
		if isNullDefault(value, nonNull.OfType) {
			c.report(path, "null is not a value of the non-null type %v.", t)
			return
		}
		named = nonNull.OfType
	}
	if isNullDefault(value, named) {
		return
	}
	switch named := named.(type) {
	case *List:
		c.checkList(value, named, path)
	case *InputObject:
		c.checkObject(value, named, path)
	case *Enum:
		// The name of a value is printed too, but resolvers would receive it in
		// place of the value.
		if serializeDefault(named, value) == nil && serializeDefault(named, indirectDefault(value).Interface()) == nil {
			c.report(path, "%s is not a value of the enum %v, which has %s.%s", describeDefault(value), named, enumNames(named), suggestEnumValue(value, named))
		}
	case *Scalar:
		c.checkScalar(value, named, path)
	}
}

// checkScalar checks a value of a scalar whose values the library knows. Any
// other scalar takes every value, since its Serialize may be made for results
// alone.
func (c *defaultChecker) checkScalar(value interface{}, scalar *Scalar, path string) {
	switch scalar {
	case JSON, JSONObject:
		// Not by its literal: an object with a key that is not a GraphQL name
		// has none.
		if catchPanic(func() { scalar.Serialize(value) }) != nil {
			c.report(path, "%s is not a value of %v.", describeDefault(value), scalar)
		}
	case Int, Float, String, Boolean, ID, Int64, Uint64:
		v := indirectDefault(value)
		// Formatting such a value, as String does, would overflow the stack.
		if containsItself(v, map[defaultVisit]bool{}) {
			c.report(path, "the value contains itself.")
			return
		}
		switch v.Kind() {
		case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct:
			// Converting it would format all of it. String, ID and Boolean take
			// any value, Int and Float none, and Int64 and Uint64 one that has
			// another in its place.
			if scalar == String || scalar == ID || scalar == Boolean {
				return
			}
			valuer := reflect.TypeFor[driver.Valuer]()
			if scalar == Int || scalar == Float || !v.Type().Implements(valuer) && !reflect.PointerTo(v.Type()).Implements(valuer) {
				c.report(path, "%s is not a value of %v.", describeDefault(value), scalar)
				return
			}
		}
		if node := astFromValueSeen(value, scalar, true, true, map[astValueVisit]bool{}); node == nil || node == unrepresentableValue {
			c.report(path, "%s is not a value of %v.", describeDefault(value), scalar)
		}
	}
}

func (c *defaultChecker) checkList(value interface{}, list *List, path string) {
	items := indirectDefault(value)
	if !isListOfValues(items) {
		// A value that is not a list stands for a list of it.
		c.check(value, list.OfType, path)
		return
	}
	leave, skip := c.enter(items, list, path)
	if skip {
		return
	}
	defer leave()
	for i := range items.Len() {
		c.check(items.Index(i).Interface(), list.OfType, path+"["+strconv.Itoa(i)+"]")
	}
}

func (c *defaultChecker) checkObject(value interface{}, object *InputObject, path string) {
	v := indirectDefault(value)
	leave, skip := c.enter(v, object, path)
	if skip {
		return
	}
	defer leave()
	fields := object.Fields()
	field := objectDefaultFields(v, object)
	if field == nil {
		c.report(path, "%s is not an object, which the input object %v needs.", describeDefault(value), object)
		return
	}
	if v.Kind() == reflect.Map {
		var unknown []string
		for _, key := range v.MapKeys() {
			if fields[key.String()] == nil {
				unknown = append(unknown, key.String())
			}
		}
		slices.Sort(unknown)
		for _, name := range unknown {
			c.report(path, "%v has no field %s.", object, strconv.Quote(name))
		}
	}
	given := 0
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		def := fields[name]
		inner, ok := field(name)
		if !ok {
			if _, nonNull := def.Type.(*NonNull); nonNull && isNilDefault(def.DefaultValue) && !def.hasNullDefault {
				c.report(path, "the required field %v.%s is not set.", object, name)
			}
			continue
		}
		given++
		if object.IsOneOf() && isNullDefault(inner, def.Type) {
			c.report(path+"."+name, "null is not a value of a field of the OneOf input object %v.", object)
			continue
		}
		c.check(inner, def.Type, path+"."+name)
	}
	if object.IsOneOf() && given != 1 {
		c.report(path, "%d fields are set, and the OneOf input object %v needs exactly one.", given, object)
	}
}

// enter adds v, when it can contain itself, to the values that lead to the
// next ones. It reports whether to skip v: it is one of them, or was checked for
// t.
func (c *defaultChecker) enter(v reflect.Value, t Type, path string) (leave func(), skip bool) {
	visit, shareable := visitOf(v)
	if !shareable {
		return func() {}, false
	}
	if c.onPath[visit] {
		c.report(path, "the value contains itself.")
		return nil, true
	}
	if c.checked[checkedDefault{visit, t}] {
		return nil, true
	}
	c.onPath[visit] = true
	return func() {
		delete(c.onPath, visit)
		c.checked[checkedDefault{visit, t}] = true
	}, false
}

// visitOf identifies v, when other values can hold the same one.
func visitOf(v reflect.Value) (visit defaultVisit, shareable bool) {
	visit.typ = v.Type()
	switch {
	case v.Kind() == reflect.Map, v.Kind() == reflect.Slice && v.Len() > 0:
		visit.pointer, visit.length = v.Pointer(), v.Len()
	case v.CanAddr():
		visit.pointer = v.UnsafeAddr()
	default:
		return visit, false
	}
	return visit, true
}

// containsItself reports whether v is, or holds without a pointer in between, a
// map or slice that contains itself. seen has the ones walked, true while they
// lead to v.
func containsItself(v reflect.Value, seen map[defaultVisit]bool) bool {
	switch v.Kind() {
	case reflect.Map, reflect.Slice:
		if v.Len() == 0 {
			return false
		}
		visit := defaultVisit{pointer: v.Pointer(), typ: v.Type(), length: v.Len()}
		if leading, ok := seen[visit]; ok {
			return leading
		}
		seen[visit] = true
		defer func() { seen[visit] = false }()
	}
	switch v.Kind() {
	case reflect.Interface:
		return !v.IsNil() && containsItself(v.Elem(), seen)
	case reflect.Map:
		for entries := v.MapRange(); entries.Next(); {
			if containsItself(entries.Value(), seen) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if containsItself(v.Index(i), seen) {
				return true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if containsItself(v.Field(i), seen) {
				return true
			}
		}
	}
	return false
}

// objectDefaultFields returns a function that gives the value v has for a field
// of object, and whether it has one, or nil when v is not an object.
func objectDefaultFields(v reflect.Value, object *InputObject) func(name string) (interface{}, bool) {
	switch {
	case v.Kind() == reflect.Map && v.Type().Key().Kind() == reflect.String:
		return func(name string) (interface{}, bool) {
			given := v.MapIndex(reflect.ValueOf(name).Convert(v.Type().Key()))
			if !given.IsValid() {
				return nil, false
			}
			return given.Interface(), true
		}
	case v.Kind() == reflect.Struct:
		structFields, _ := promotedFields(v.Type(), true, true)
		return func(name string) (interface{}, bool) { return structDefault(v, structFields, object, name) }
	}
	return nil
}

// structDefault returns the value that the struct v gives the field name of
// object, and whether it gives one: an omitted Optional does not, nor does a nil
// pointer, slice, map or interface where the field cannot be null.
func structDefault(v reflect.Value, fields []structField, object *InputObject, name string) (interface{}, bool) {
	field, ok := inputStructFieldValue(v, fields, name)
	if !ok {
		return nil, false
	}
	if field.Kind() == reflect.Pointer && isOptionalType(field.Type().Elem()) {
		if field.IsNil() {
			return nil, false
		}
		field = field.Elem()
	}
	if isOptionalType(field.Type()) {
		optional := reflect.New(field.Type())
		optional.Elem().Set(field)
		switch optional.Interface().(interface{ State() ArgumentState }).State() {
		case ArgumentOmitted:
			return nil, false
		case ArgumentNull:
			return nil, true
		}
		return optional.Interface().(optionalTarget).optionalValue().Interface(), true
	}
	switch field.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		if field.IsNil() {
			_, nonNull := object.Fields()[name].Type.(*NonNull)
			return nil, !nonNull && !object.IsOneOf()
		}
	}
	return field.Interface(), true
}

// indirectDefault returns what value holds behind its pointers and interfaces.
func indirectDefault(value interface{}) reflect.Value {
	v := reflect.ValueOf(value)
	seen := map[uintptr]bool{}
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			break
		}
		if v.Kind() == reflect.Pointer {
			if seen[v.Pointer()] {
				break
			}
			seen[v.Pointer()] = true
		}
		v = v.Elem()
	}
	return v
}

// isNilDefault reports whether value is nil, or leads to a nil pointer.
func isNilDefault(value interface{}) bool {
	if value == nil {
		return true
	}
	v := indirectDefault(value)
	return (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) && v.IsNil()
}

// isNullDefault reports whether value is null as a value of the nullable type t:
// nil, or a value whose JSON is null for a JSON scalar.
func isNullDefault(value interface{}, t Type) bool {
	if isNilDefault(value) {
		return true
	}
	if t != JSON && t != JSONObject {
		return false
	}
	var serialized interface{}
	panicked := catchPanic(func() { serialized = t.(*Scalar).Serialize(value) })
	return panicked == nil && serialized == nil
}

// describeDefault writes a Go value for an error: a scalar as Go code, with its
// type unless the literal has it, and anything else by its type alone, since it
// may be large or contain itself.
func describeDefault(value interface{}) string {
	const maxText = 100
	v := indirectDefault(value)
	text := ""
	switch v.Kind() {
	case reflect.String:
		text = v.String()
		if len(text) > maxText {
			text = strings.ToValidUTF8(text[:maxText], "") + "..."
		}
		text = strconv.Quote(text)
	case reflect.Bool:
		text = strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		text = strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		text = strconv.FormatUint(v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		text = strconv.FormatFloat(v.Float(), 'g', -1, 64)
	default:
		return "a " + v.Type().String()
	}
	switch v.Type() {
	case reflect.TypeFor[string](), reflect.TypeFor[bool](), reflect.TypeFor[int]():
		return text
	case reflect.TypeFor[float64]():
		// A whole one is written as an int literal.
		if v.Float() != math.Trunc(v.Float()) || strings.Contains(text, "e") {
			return text
		}
	}
	return v.Type().String() + "(" + text + ")"
}

// enumNames lists the names of the values of an enum, the first ones when they
// are many.
func enumNames(enum *Enum) string {
	const maxNames = 20
	names := make([]string, 0, len(enum.Values()))
	for _, value := range enum.Values() {
		names = append(names, value.Name)
	}
	slices.Sort(names)
	if len(names) > maxNames {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:maxNames], ", "), len(names)-maxNames)
	}
	return strings.Join(names, ", ")
}

// suggestEnumValue returns the text that suggests the value of enum that value
// may stand for: the one whose name, or whose Go value but for its type, is the
// same. It is empty when none is.
func suggestEnumValue(value interface{}, enum *Enum) string {
	given := indirectDefault(value)
	for _, candidate := range enum.Values() {
		internal := indirectDefault(candidate.Value)
		if given.Kind() == reflect.String && given.String() == candidate.Name || sameBasicValue(given, internal) {
			return fmt.Sprintf(" Did you mean %s, the value of %s?", describeDefault(candidate.Value), candidate.Name)
		}
	}
	return ""
}

// sameBasicValue reports whether a and b are the same string, or the same
// integer, of two types.
func sameBasicValue(a, b reflect.Value) bool {
	switch {
	case a.Kind() == reflect.String && b.Kind() == reflect.String:
		return a.String() == b.String()
	case a.CanInt() && b.CanInt():
		return a.Int() == b.Int()
	case a.CanUint() && b.CanUint():
		return a.Uint() == b.Uint()
	case a.CanInt() && b.CanUint():
		return a.Int() >= 0 && uint64(a.Int()) == b.Uint()
	case a.CanUint() && b.CanInt():
		return sameBasicValue(b, a)
	}
	return false
}
