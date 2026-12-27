package graphql

import (
	"database/sql"
	"database/sql/driver"
	"encoding"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Optional is an argument or input field that keeps whether the operation
// gave it, gave it as null or left it out. ArgsAs fills it; the zero value
// is omitted.
type Optional[T any] struct {
	value T
	state ArgumentState
}

// OptionalOf returns an Optional that is set to value.
func OptionalOf[T any](value T) Optional[T] {
	return Optional[T]{value: value, state: ArgumentSet}
}

// OptionalNull returns an Optional that holds an explicit null.
func OptionalNull[T any]() Optional[T] {
	return Optional[T]{state: ArgumentNull}
}

// State reports whether the operation gave the value, as
// ResolveParams.ArgumentState does.
func (o Optional[T]) State() ArgumentState {
	return o.state
}

// Value returns the value found in Args, whatever State reports: the one the
// operation gave, or the default value when Args holds it, as for an omitted
// argument and, in legacy coercion, for an explicit null. It is the zero
// value of T when Args holds no value.
func (o Optional[T]) Value() T {
	return o.value
}

// Get returns the value and true when the operation gave one, and the zero
// value of T and false when it gave null or left it out.
func (o Optional[T]) Get() (T, bool) {
	if o.state != ArgumentSet {
		var zero T
		return zero, false
	}
	return o.value, true
}

func (o *Optional[T]) optionalValue() reflect.Value {
	return reflect.ValueOf(&o.value).Elem()
}

func (o *Optional[T]) setOptionalState(state ArgumentState) {
	o.state = state
}

// optionalTarget is implemented by *Optional[T], so that the decoder can
// recognize an Optional of any T.
type optionalTarget interface {
	optionalValue() reflect.Value
	setOptionalState(state ArgumentState)
}

var (
	optionalTargetType = reflect.TypeFor[optionalTarget]()
	optionalPkgPath    = reflect.TypeFor[Optional[struct{}]]().PkgPath()
)

// isOptionalType reports whether t is an Optional[T]. A struct that embeds an
// Optional has its methods too, so the methods alone do not tell.
func isOptionalType(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && t.PkgPath() == optionalPkgPath &&
		strings.HasPrefix(t.Name(), "Optional[") && reflect.PointerTo(t).Implements(optionalTargetType)
}

// ArgsAs decodes the arguments of p into a T, which must be a struct. A field
// takes the argument named by the name option of its gql tag, else by its
// graphql tag, else by its json tag, else the one that matches its name
// without regard to case. It returns an error when
// T is not a struct, when its fields do not tell which argument each one
// takes, or when a value does not fit its field. A gql tag that is not in the
// format of this package is ignored, unless the schema of p sets
// DefaultResolverConfig.StrictTags.
//
// Each call returns a T of its own, but the calls of a request that decode the
// same list or input object share the contents of slices, maps and nested
// pointers: copy them before changing them.
func ArgsAs[T any](p ResolveParams) (T, error) {
	var target T
	value := reflect.ValueOf(&target).Elem()
	if value.Kind() != reflect.Struct {
		return target, fmt.Errorf("graphql: ArgsAs needs a struct type, got %v", value.Type())
	}
	d := argDecoder{params: p}
	if err := d.decodeStruct(value, p.Args); err != nil {
		var zero T
		return zero, err
	}
	return target, nil
}

// ArgsAsGiven decodes the arguments of p into a T as ArgsAs does, and also
// returns the fields of T that the arguments gave, so that a resolver of a
// partial update writes only those. A field is given when the arguments hold
// a value or an explicit null for it as they are decoded: a field whose
// argument code removed from Args is not given, and one added to Args by
// code is. A value that only comes from the default of its argument or input
// field, because the operation omits it, is not given, nor is a value that
// code put in place of such a default. The default coercion drops an
// explicit null from Args, or replaces it with a default, so there a null is
// not given, nor is any value in its place; CoercionSpec keeps it, and an
// Optional field tells it in every mode. Without the executor, as on a
// ResolveParams built by hand, the keys present in Args decide, and a nil
// value is an explicit null.
func ArgsAsGiven[T any](p ResolveParams) (T, Given, error) {
	return argsAsGiven[T](p, false)
}

// argsAsGiven is ArgsAsGiven; with rejectNull, a null given for a field whose
// Go type cannot hold one is an error instead of the zero value.
func argsAsGiven[T any](p ResolveParams, rejectNull bool) (T, Given, error) {
	var target T
	value := reflect.ValueOf(&target).Elem()
	if value.Kind() != reflect.Struct {
		return target, Given{}, fmt.Errorf("graphql: ArgsAsGiven needs a struct type, got %v", value.Type())
	}
	d := argDecoder{params: p, given: &[]givenField{}, owner: -1, rejectNull: rejectNull}
	if err := d.decodeStruct(value, p.Args); err != nil {
		var zero T
		return zero, Given{}, err
	}
	return target, Given{fields: *d.given}, nil
}

// Given is the set of struct fields that ArgsAsGiven found in the arguments.
// A field is named by its path: the Go names of the fields from the struct
// decoded down to it, joined by dots, as in Address.City. A nested input
// given field by field, as an input object in the operation, adds its own
// path and those of its given fields. Any other value is given as a whole,
// without paths into it: a scalar, a null, a list, a value decoded whole by
// its Scan, and a value that the arguments hold as a Go value of the field's
// type rather than as a map. The zero Given has no field.
type Given struct {
	fields []givenField
}

// givenField is a path of Given, and whether its value was given field by
// field rather than as a whole.
type givenField struct {
	path    string
	partial bool
	// nested holds the given fields of a shared value, with paths that start
	// at it.
	nested *givenFields
}

// each calls yield with every field given and its path, each nested input
// followed by its fields.
func (g Given) each(yield func(path string, f givenField)) {
	eachGiven("", g.fields, yield)
}

func eachGiven(prefix string, fields []givenField, yield func(path string, f givenField)) {
	for _, f := range fields {
		path := prefix + f.path
		yield(path, f)
		if f.nested != nil {
			eachGiven(path+".", f.nested.fields, yield)
		}
	}
}

// Has reports whether the field at path was given.
func (g Given) Has(path string) bool {
	for _, f := range g.fields {
		if f.path == path {
			return true
		}
		if f.nested != nil && strings.HasPrefix(path, f.path) && path[len(f.path)] == '.' && f.nested.has(path[len(f.path)+1:]) {
			return true
		}
	}
	return false
}

// givenFields holds the given fields of a value that calls share. It is safe
// for concurrent use.
type givenFields struct {
	fields []givenField
	once   sync.Once
	byPath map[string]*givenFields
}

func (g *givenFields) has(path string) bool {
	g.once.Do(func() {
		g.byPath = make(map[string]*givenFields, len(g.fields))
		for _, f := range g.fields {
			g.byPath[f.path] = f.nested
		}
	})
	if _, ok := g.byPath[path]; ok {
		return true
	}
	for i := range len(path) {
		if path[i] == '.' {
			if nested := g.byPath[path[:i]]; nested != nil && nested.has(path[i+1:]) {
				return true
			}
		}
	}
	return false
}

// Names returns the Go names of the fields of the decoded struct itself that
// were given, in the order ArgsAs decodes them: its own fields, then those
// promoted from the structs it embeds.
func (g Given) Names() []string {
	var names []string
	for _, f := range g.fields {
		if !strings.Contains(f.path, ".") {
			names = append(names, f.path)
		}
	}
	return names
}

// Paths returns the paths of every field given, each nested input followed
// by the paths of its fields.
func (g Given) Paths() []string {
	var paths []string
	g.each(func(path string, _ givenField) { paths = append(paths, path) })
	return paths
}

// Leaves returns the paths of the values given as a whole, those a partial
// update writes: every path but those of nested inputs given field by
// field, whose given fields are there instead. A nested input given with no
// field, as {}, adds nothing.
func (g Given) Leaves() []string {
	var leaves []string
	g.each(func(path string, f givenField) {
		if !f.partial {
			leaves = append(leaves, path)
		}
	})
	return leaves
}

// SourceAs returns the source of p as a T. A source that is a pointer to T is
// dereferenced, and a T is given as a pointer to a copy when T is a pointer
// type. It returns an error when the source is nil, is a nil pointer or has
// another type.
func SourceAs[T any](p ResolveParams) (T, error) {
	var zero T
	want := reflect.TypeFor[T]()
	if p.Source == nil {
		return zero, fmt.Errorf("graphql: source is nil, want %v", want)
	}
	source := reflect.ValueOf(p.Source)
	if source.Kind() == reflect.Pointer && source.IsNil() {
		return zero, fmt.Errorf("graphql: source is a nil %v, want %v", source.Type(), want)
	}
	if typed, ok := p.Source.(T); ok {
		return typed, nil
	}
	switch {
	case source.Kind() == reflect.Pointer && source.Type().Elem() == want:
		// The assertion fails for a pointer to a nil interface.
		if typed, ok := source.Elem().Interface().(T); ok {
			return typed, nil
		}
	case want.Kind() == reflect.Pointer && source.Type() == want.Elem():
		ptr := reflect.New(source.Type())
		ptr.Elem().Set(source)
		// Convert, since T may be a named pointer type.
		return ptr.Convert(want).Interface().(T), nil
	}
	return zero, fmt.Errorf("graphql: source is %v, want %v", source.Type(), want)
}

// argField is a struct field that takes an argument or input field.
type argField struct {
	name string
	// fold means that name is the Go field name, matched without regard to
	// case.
	fold  bool
	index []int
}

type argStruct struct {
	fields []argField
	err    error
}

var argStructs sync.Map // reflect.Type to *argStruct

func argStructOf(t reflect.Type) *argStruct {
	if cached, ok := argStructs.Load(t); ok {
		return cached.(*argStruct)
	}
	info := &argStruct{}
	// The fields are those an input object derived from t has, selected by
	// the same rules; a gql tag in another format is ignored.
	fields, _ := promotedFields(t, true, true)
	for _, f := range fields {
		if hasOwnName(f.field, f.options) {
			info.fields = append(info.fields, argField{name: f.name, index: f.index})
		} else {
			info.fields = append(info.fields, argField{name: f.field.Name, fold: true, index: f.index})
		}
	}
	info.err = info.duplicate(t)
	cached, _ := argStructs.LoadOrStore(t, info)
	return cached.(*argStruct)
}

// duplicate reports two fields for one argument, which derivation reports as
// two fields with one GraphQL name.
func (s *argStruct) duplicate(t reflect.Type) error {
	for i, field := range s.fields {
		for _, other := range s.fields[:i] {
			same := field.name == other.name
			if field.fold || other.fold {
				same = strings.EqualFold(field.name, other.name)
			}
			if same {
				return fmt.Errorf("graphql: %v has more than one field for argument %q", t, other.name)
			}
		}
	}
	return nil
}

// argDecoder decodes the arguments of one field; path is the position of the
// value being decoded.
type argDecoder struct {
	params ResolveParams
	path   []interface{}
	// given collects the fields given, for ArgsAsGiven; goPath is the Go
	// path of the value being decoded, owner the index in given of the field
	// it is the value of, or -1, givenRoot the length of goPath where the
	// paths of given start, and givenOff counts the values entered that
	// do not give their fields: a field that is not given, a list, or the
	// value of a scalar.
	given  *[]givenField
	goPath []string
	owner  int

	givenRoot int
	givenOff  int
	// rejectNull makes a null given for a field that cannot hold one an
	// error, for the patches of RegisterMutations, in list items too, which
	// lists counts.
	rejectNull bool
	lists      int
	// sharing tells whether the value being decoded is inside one that
	// decodeShared decodes.
	sharing argSharing
	// wrappers holds the pointer and Optional types entered since the decoder
	// last moved to another value, to stop at a type that wraps itself.
	wrappers []reflect.Type
}

// enter records that the decoder goes into a pointer or Optional type, and
// reports false when it is already inside that type for the same value, as
// for type Loop *Loop.
func (d *argDecoder) enter(t reflect.Type) bool {
	for _, wrapper := range d.wrappers {
		if wrapper == t {
			return false
		}
	}
	d.wrappers = append(d.wrappers, t)
	return true
}

func (d *argDecoder) doesNotFit(value interface{}, t reflect.Type) error {
	described := describeArg(reflect.ValueOf(value))
	err := d.fail(func(path []interface{}, _ []string) string {
		return fmt.Sprintf("graphql: cannot decode argument %q: %v does not fit %v", argPathString(path), described, t)
	})
	err.notFit = true
	return err
}

// argError is an error of the value at a position of the arguments. The
// position is kept apart from the message, since the same value may be at
// others.
type argError struct {
	path    []interface{}
	goPath  []string
	message func(path []interface{}, goPath []string) string
	// notFit tells a value whose shape does not fit its field from one that a
	// Scan or UnmarshalText method rejected, whose error is cause.
	notFit bool
	cause  error
}

func (e *argError) Error() string { return e.message(e.path, e.goPath) }

func (e *argError) Unwrap() error { return e.cause }

// fail returns an error at the position of the decoder.
func (d *argDecoder) fail(message func(path []interface{}, goPath []string) string) *argError {
	return &argError{path: slices.Clone(d.path), goPath: slices.Clone(d.goPath), message: message}
}

// decodeWhole gives a value that did not fit a slice or struct type item by
// item or field by field to the type's own Scan or UnmarshalText, on a new
// value so that it sees no partial result. A rejection by a method of an item
// or field stands.
func (d *argDecoder) decodeWhole(dst reflect.Value, value interface{}, err error) error {
	// Only the decoder's own error, not one a method wrapped: a method that
	// rejects a value rejects it whatever it says.
	if own, isOwn := err.(*argError); !isOwn || !own.notFit {
		return err
	}
	fresh := reflect.New(dst.Type()).Elem()
	decoded, methodErr := d.decodeWithMethod(fresh, value)
	if !decoded {
		return err
	}
	if methodErr == nil {
		dst.Set(fresh)
	}
	return methodErr
}

func (d *argDecoder) decodeStruct(dst reflect.Value, values map[string]interface{}) error {
	if d.params.Info.Schema.strictTags() {
		if err := inputTagError(dst.Type()); err != nil {
			return err
		}
	}
	info := argStructOf(dst.Type())
	if info.err != nil {
		return info.err
	}
	for _, field := range info.fields {
		key, name, err := d.argName(field, values)
		if err != nil {
			return err
		}
		value, present := values[key]
		target, isOptional := fieldTarget(dst, field.index, present)
		if !present && !isOptional && d.given == nil {
			continue
		}
		if err := d.push(name); err != nil {
			return err
		}
		err = d.decodeField(dst.Type().FieldByIndex(field.index).Name, target, value, present, isOptional)
		d.path = d.path[:len(d.path)-1]
		if err != nil {
			return err
		}
	}
	return nil
}

// decodeField decodes the value of a struct field named goName, at the
// position of the decoder, and records whether it is given.
func (d *argDecoder) decodeField(goName string, target reflect.Value, value interface{}, present, isOptional bool) error {
	if d.given != nil {
		given := d.givenOff == 0 && d.isGiven(present, value)
		d.goPath = append(d.goPath, goName)
		owner := d.owner
		// A list is given whole, so the fields of its items are checked too,
		// but not the parts of a scalar's value.
		if d.rejectNull && present && isNilValue(value) && !isOptional && !holdsNull(target.Type()) &&
			(given || d.lists > 0 && !d.parentInScalar()) {
			return d.fail(func(path []interface{}, goPath []string) string {
				return fmt.Sprintf("graphql: argument %v cannot be null: field %v of type %v has no null", argPathString(path), strings.Join(goPath, "."), target.Type())
			})
		}
		if given {
			d.owner = len(*d.given)
			*d.given = append(*d.given, givenField{path: strings.Join(d.goPath[d.givenRoot:], ".")})
		} else {
			d.owner = -1
			d.givenOff++
		}
		defer func() {
			d.goPath = d.goPath[:len(d.goPath)-1]
			d.owner = owner
			if !given {
				d.givenOff--
			}
		}()
	}
	switch {
	case isOptional:
		return d.decodeOptional(target, value, present)
	case present:
		return d.decode(target, value)
	}
	return nil
}

// holdsNull reports whether a field of type t can hold a null, which the
// decoder sets as its zero value: a type whose zero value is nil, or a
// database null type.
func holdsNull(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface,
		reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return true
	}
	_, ok := nullType(t)
	return ok
}

// isGiven reports whether value, at the position of the decoder, is given;
// present tells whether the arguments hold it.
func (d *argDecoder) isGiven(present bool, value interface{}) bool {
	if !present || !d.inExecution() {
		return present
	}
	switch d.params.ArgumentState(d.path...) {
	case ArgumentOmitted:
		// A value the operation omits is a default when there is one, but
		// only inside an object the operation gives: in one that code added,
		// or put in place of a null, coercion applied no default, so code set
		// every key.
		if len(d.path) > 1 && d.params.ArgumentState(d.path[:len(d.path)-1]...) != ArgumentSet {
			return true
		}
		return !d.declaredDefault()
	case ArgumentNull:
		// The default coercion may replace an explicit null with a default,
		// of the schema or of a variable, so a value in its place is given
		// only with CoercionSpec, where code put it there.
		if isNilValue(value) {
			return true
		}
		config := d.params.exec.Schema.coercionConfig()
		return config != nil && config.Mode == CoercionSpec
	}
	return true
}

// declaredDefault reports whether the argument or input field at the position
// of the decoder has a default value in the schema.
func (d *argDecoder) declaredDefault() bool {
	def := d.params.Info.FieldDefinition()
	if def == nil {
		return false
	}
	if len(d.path) == 1 {
		for _, arg := range def.Args {
			if arg.PrivateName == d.path[0] {
				return arg.DefaultValue != nil || arg.hasNullDefault
			}
		}
		return false
	}
	path := d.path
	d.path = path[:len(path)-1]
	parent, _ := d.declaredType()
	d.path = path
	// A middleware may change Info, so the parent may not be an input object.
	var fields InputObjectFieldMap
	if object, ok := nullableOf(parent).(*InputObject); ok {
		fields = object.Fields()
	}
	name, _ := path[len(path)-1].(string)
	field := fields[name]
	return field != nil && (field.DefaultValue != nil || field.hasNullDefault)
}

// givenMark returns the number of paths given so far, which givenReset goes
// back to.
func (d *argDecoder) givenMark() int {
	if d.given == nil {
		return 0
	}
	return len(*d.given)
}

func (d *argDecoder) givenReset(mark int) {
	if d.given != nil {
		*d.given = (*d.given)[:mark]
	}
}

// enterWhole records that the decoder goes into a value given as a whole, a
// list or the value of a scalar, whose parts are not given fields, and
// returns the function that leaves it.
func (d *argDecoder) enterWhole() func() {
	if d.given == nil {
		return func() {}
	}
	owner := d.owner
	d.owner = -1
	d.givenOff++
	return func() {
		d.owner = owner
		d.givenOff--
	}
}

// maxArgDepth bounds the nesting of the values decoded, so that a value that
// contains itself, which only a custom scalar can produce, is an error
// instead of endless recursion.
const maxArgDepth = 10000

// push moves the decoder to a field or list item of the current value.
func (d *argDecoder) push(key interface{}) error {
	if len(d.path) >= maxArgDepth {
		return d.fail(func(path []interface{}, _ []string) string {
			return fmt.Sprintf("graphql: cannot decode argument %q: nested more than %d levels deep", fmt.Sprint(path[0]), maxArgDepth)
		})
	}
	d.path = append(d.path, key)
	d.wrappers = d.wrappers[:0]
	return nil
}

// argName returns the key of values that holds the value of a struct field,
// and the name of the argument or input field in the operation, which differ
// when values has another letter case than the schema.
func (d *argDecoder) argName(field argField, values map[string]interface{}) (key, name string, err error) {
	if !field.fold {
		return field.name, field.name, nil
	}
	// The schema says which names exist, also for a null that legacy coercion
	// leaves out of Args.
	var others []string
	declared, declaredMatches, declaredExact := "", 0, false
	d.declaredNames(func(candidate string) {
		switch {
		case candidate == field.name:
			declaredExact = true
		case strings.EqualFold(candidate, field.name):
			declared = candidate
			declaredMatches++
			others = append(others, candidate)
		}
	})
	_, givenExact := values[field.name]
	given, givenMatches := "", 0
	if !givenExact {
		for candidate := range values {
			// When the schema declares the field's own name, the other names
			// it declares are other arguments.
			if declaredExact && slices.Contains(others, candidate) {
				continue
			}
			if strings.EqualFold(candidate, field.name) {
				given = candidate
				givenMatches++
			}
		}
	}
	switch {
	case !declaredExact && declaredMatches > 1 || givenMatches > 1:
		return "", "", d.fail(func(path []interface{}, _ []string) string {
			at := "the arguments"
			if len(path) > 0 {
				at = strconv.Quote(argPathString(path))
			}
			return fmt.Sprintf("graphql: field %s matches more than one name in %s; name it in a gql tag", field.name, at)
		})
	case givenExact:
		key = field.name
	case givenMatches == 1:
		key = given
	case !declaredExact && declaredMatches == 1:
		key = declared
	default:
		key = field.name
	}
	switch {
	case declaredExact:
		name = field.name
	case declaredMatches == 1:
		name = declared
	default:
		name = key
	}
	return key, name, nil
}

// declaredNames calls yield with the names that the schema declares at the
// position being decoded: the arguments of the field, or the fields of an
// input object. It calls nothing when the schema does not tell, as on a
// ResolveParams built outside execution.
func (d *argDecoder) declaredNames(yield func(name string)) {
	if !d.inExecution() {
		return
	}
	if len(d.path) == 0 {
		if def := d.params.Info.FieldDefinition(); def != nil {
			for _, arg := range def.Args {
				yield(arg.PrivateName)
			}
		}
		return
	}
	declared, _ := d.declaredType()
	if object, ok := nullableOf(declared).(*InputObject); ok {
		for name := range object.Fields() {
			yield(name)
		}
	}
}

// declaredType returns the type that the schema declares at the position
// being decoded, during execution and below an argument, or nil when it does
// not tell. leaf is not zero when the
// position is inside the value of a scalar or enum, which the operation does
// not describe part by part: the first leaf elements of the path lead to that
// scalar or enum.
func (d *argDecoder) declaredType() (declared Type, leaf int) {
	def := d.params.Info.FieldDefinition()
	if def == nil {
		return nil, 0
	}
	for _, arg := range def.Args {
		if arg.PrivateName == d.path[0] {
			declared = arg.Type
		}
	}
	for i, key := range d.path[1:] {
		switch t := nullableOf(declared).(type) {
		case nil:
			return nil, 0
		case *List:
			if _, isIndex := key.(int); !isIndex {
				return nil, 0
			}
			declared = t.OfType
		case *InputObject:
			name, _ := key.(string)
			field := t.Fields()[name]
			if field == nil {
				return nil, 0
			}
			declared = field.Type
		default:
			return nil, i + 1
		}
	}
	return declared, 0
}

// fieldTarget returns the field at index, allocating embedded pointers on the
// way when alloc is set or the field is an Optional, which is filled even
// when its argument is absent. The Value is invalid when an embedded pointer
// is nil and is not allocated.
func fieldTarget(dst reflect.Value, index []int, alloc bool) (target reflect.Value, isOptional bool) {
	leaf := dst.Type().FieldByIndex(index).Type
	isOptional = isOptionalType(leaf) || leaf.Kind() == reflect.Pointer && isOptionalType(leaf.Elem())
	for i, x := range index {
		if i > 0 && dst.Kind() == reflect.Pointer {
			if dst.IsNil() {
				if !alloc && !isOptional {
					return reflect.Value{}, isOptional
				}
				dst.Set(reflect.New(dst.Type().Elem()))
			}
			dst = dst.Elem()
		}
		dst = dst.Field(x)
	}
	if isOptional {
		dst, _ = optionalIn(dst)
	}
	return dst, isOptional
}

// optionalIn returns the Optional that dst is or points to, and whether there
// is one. It allocates the pointer, so that a nil pointer to an Optional never
// stands for both an omitted value and a null.
func optionalIn(dst reflect.Value) (reflect.Value, bool) {
	t := dst.Type()
	if isOptionalType(t) {
		return dst, true
	}
	if t.Kind() != reflect.Pointer || !isOptionalType(t.Elem()) {
		return dst, false
	}
	if dst.IsNil() {
		dst.Set(reflect.New(t.Elem()))
	}
	return dst.Elem(), true
}

// decodeOptional fills an Optional from value; present tells whether the
// value being decoded holds it.
func (d *argDecoder) decodeOptional(dst reflect.Value, value interface{}, present bool) error {
	state := d.optionalState(value, present)
	optional := dst.Addr().Interface().(optionalTarget)
	optional.setOptionalState(state)
	if isNilValue(value) {
		return nil
	}
	if !d.enter(dst.Type()) {
		return d.doesNotFit(value, dst.Type())
	}
	return d.decode(optional.optionalValue(), value)
}

// optionalState returns the state of the value at the position being
// decoded. It asks the operation, except where the operation does not tell:
// on a ResolveParams built outside execution, and inside the value of a
// custom scalar. There the value tells, unless the operation leaves out the
// scalar itself and its value is a default.
func (d *argDecoder) optionalState(value interface{}, present bool) ArgumentState {
	if d.inExecution() {
		_, leaf := d.declaredType()
		if leaf == 0 {
			return d.params.ArgumentState(d.path...)
		}
		if d.params.ArgumentState(d.path[:leaf]...) != ArgumentSet {
			return ArgumentOmitted
		}
	}
	switch {
	case !present:
		return ArgumentOmitted
	case isNilValue(value):
		return ArgumentNull
	}
	return ArgumentSet
}

// inScalar reports whether the value being decoded is the value of a scalar
// in the schema, or inside one, rather than an input object.
func (d *argDecoder) inScalar() bool {
	if !d.inExecution() || len(d.path) == 0 {
		return false
	}
	declared, leaf := d.declaredType()
	_, isInput := nullableOf(declared).(*InputObject)
	return leaf > 0 || declared != nil && !isInput
}

// parentInScalar reports whether the value that holds the field being
// decoded is the value of a scalar, or inside one.
func (d *argDecoder) parentInScalar() bool {
	path := d.path
	d.path = path[:len(path)-1]
	defer func() { d.path = path }()
	return d.inScalar()
}

// inExecution reports whether the params come from the executor, which has
// the operation and a schema that is already initialized. Params built by
// hand are decoded from Args alone, without touching the types they name.
func (d *argDecoder) inExecution() bool {
	return d.params.exec != nil && len(d.params.Info.FieldASTs) > 0 && d.params.Info.FieldASTs[0] != nil
}

// isNilValue reports whether value is nil or a nil pointer, which is null as
// it is for ArgumentState.
func isNilValue(value interface{}) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// argSharing tells what the value being decoded is part of; zero is a value
// that is not part of a shared one.
type argSharing int

const (
	// sharingLiteral is part of a shared value, which may hold variables.
	sharingLiteral argSharing = iota + 1
	// sharingVariable is part of the value of a variable, which holds none.
	sharingVariable
)

// argValueID identifies a list, an object or a long string by its address,
// which is that of the same value while something refers to it.
type argValueID struct {
	goType  reflect.Type
	address uintptr
	length  int
}

// argValueIDOf returns the identity of a value whose decoding costs more than
// a lookup. ok is false for the others.
func argValueIDOf(src reflect.Value) (id argValueID, ok bool) {
	switch src.Kind() {
	case reflect.Map:
		// The length is left out, since code may add keys to the map.
		return argValueID{goType: src.Type(), address: src.Pointer()}, !src.IsNil()
	case reflect.Slice:
		return argValueID{goType: src.Type(), address: src.Pointer(), length: src.Len()}, src.Len() > 0
	case reflect.String:
		if src.Len() <= maxSmallLiteral {
			return argValueID{}, false
		}
		return argValueID{goType: src.Type(), address: src.Pointer(), length: src.Len()}, true
	}
	return argValueID{}, false
}

// decodedArguments holds the values that ArgsAs and ArgsAsGiven decoded for
// a request. It is safe for concurrent use, since resolvers call them.
type decodedArguments struct {
	mu     sync.Mutex
	values map[decodedArgumentKey]*decodedArgument

	// variables identifies the values of the variables, on first use.
	variablesOnce sync.Once
	variables     map[argValueID]bool
}

// decodedArgumentKey is everything that decoding a value depends on, other
// than its position.
type decodedArgumentKey struct {
	value  argValueID
	goType reflect.Type
	// declared and inScalar are the results of declaredType, and scalarSet
	// tells whether the operation gives the scalar that holds the value.
	declared  Type
	inScalar  bool
	scalarSet bool
	// given tells whether the decoder collects the fields given, and records
	// whether those of the value count; inList and rejectNull are those of
	// the decoder.
	given, records, inList, rejectNull bool
}

type decodedArgument struct {
	once sync.Once
	// source keeps the value decoded, so that its address is not reused.
	source   interface{}
	value    reflect.Value
	panicked interface{}
	err      error
	// path and goPath are the lengths of those of the decoder that found err.
	path, goPath int
	// given is the entry of the value in the fields given.
	given givenField
}

func (a *decodedArguments) entry(key decodedArgumentKey) *decodedArgument {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry := a.values[key]
	if entry == nil {
		if a.values == nil {
			a.values = map[decodedArgumentKey]*decodedArgument{}
		}
		entry = &decodedArgument{}
		a.values[key] = entry
	}
	return entry
}

// isVariable reports whether a value is that of a variable of the request.
func (eCtx *executionContext) isVariable(id argValueID) bool {
	a := &eCtx.decodedArgs
	a.variablesOnce.Do(func() {
		a.variables = map[argValueID]bool{}
		add := func(values map[string]interface{}) {
			for _, value := range values {
				if id, ok := argValueIDOf(reflect.ValueOf(value)); ok {
					a.variables[id] = true
				}
			}
		}
		add(eCtx.VariableValues)
		if eCtx.Schema.coercionConfig() != nil {
			add(eCtx.specVariables())
		}
	})
	return a.variables[id]
}

// decodeShared decodes a list, an object or a long string once for the
// request, for every call that decodes the same value into the same type, and
// copies the result to dst. decoded is false when the value is not shared.
func (d *argDecoder) decodeShared(dst, src reflect.Value, value interface{}) (decoded bool, err error) {
	// A pointer is allocated for each call; what it points to may be shared.
	if d.sharing == sharingVariable || dst.Kind() == reflect.Pointer || dst.Kind() == reflect.String || !d.inExecution() {
		return false, nil
	}
	id, ok := argValueIDOf(src)
	if !ok {
		return false, nil
	}
	exec := d.params.exec
	sharing := sharingLiteral
	if exec.isVariable(id) {
		sharing = sharingVariable
	} else if d.sharing == sharingLiteral {
		return false, nil
	}
	declared, leaf := d.declaredType()
	scalar := leaf
	if _, isInput := nullableOf(declared).(*InputObject); leaf == 0 && !isInput {
		scalar = len(d.path)
	}
	records := d.given != nil && d.givenOff == 0
	entry := exec.decodedArgs.entry(decodedArgumentKey{
		value: id, goType: dst.Type(), declared: declared, inScalar: leaf > 0,
		scalarSet: scalar > 0 && d.params.ArgumentState(d.path[:scalar]...) == ArgumentSet,
		given:     d.given != nil, records: records, inList: d.lists > 0, rejectNull: d.rejectNull,
	})
	entry.once.Do(func() {
		entry.source = value
		entry.value = reflect.New(dst.Type()).Elem()
		entry.path, entry.goPath = len(d.path), len(d.goPath)
		own := *d
		own.sharing = sharing
		if d.given != nil {
			// The first entry stands for the value.
			own.given, own.givenRoot = &[]givenField{{}}, len(d.goPath)
			if records {
				own.owner = 0
			}
		}
		entry.panicked = catchPanicValue(func() { entry.err = own.decodeContents(entry.value, src, value) })
		if records {
			entry.given = (*own.given)[0]
			if nested := (*own.given)[1:]; len(nested) > 0 {
				entry.given.nested = &givenFields{fields: nested}
			}
		}
	})
	if entry.panicked != nil {
		panic(entry.panicked)
	}
	if entry.err != nil {
		if at, ok := entry.err.(*argError); ok {
			moved := *at
			moved.path = slices.Concat(d.path, at.path[entry.path:])
			moved.goPath = slices.Concat(d.goPath, at.goPath[entry.goPath:])
			return true, &moved
		}
		return true, entry.err
	}
	dst.Set(entry.value)
	if records && d.owner >= 0 {
		field := &(*d.given)[d.owner]
		field.partial, field.nested = entry.given.partial, entry.given.nested
	}
	return true, nil
}

var objectMapType = reflect.TypeFor[map[string]interface{}]()

func (d *argDecoder) decode(dst reflect.Value, value interface{}) error {
	if optional, ok := optionalIn(dst); ok {
		return d.decodeOptional(optional, value, true)
	}
	if isNilValue(value) {
		dst.SetZero()
		return nil
	}
	src := reflect.ValueOf(value)
	if src.Type().AssignableTo(dst.Type()) {
		dst.Set(src)
		return nil
	}
	// Args built by hand may hold a pointer to the value.
	if src.Kind() == reflect.Pointer && dst.Kind() != reflect.Pointer {
		src = src.Elem()
		value = src.Interface()
		if isNilValue(value) {
			dst.SetZero()
			return nil
		}
		if src.Type().AssignableTo(dst.Type()) {
			dst.Set(src)
			return nil
		}
	}
	if decoded, err := d.decodeShared(dst, src, value); decoded {
		return err
	}
	return d.decodeContents(dst, src, value)
}

// decodeContents decodes a value that cannot be assigned to dst as it is; src
// is its reflect.Value.
func (d *argDecoder) decodeContents(dst, src reflect.Value, value interface{}) error {
	switch dst.Kind() {
	case reflect.Pointer:
		if d.enter(dst.Type()) {
			elem := reflect.New(dst.Type().Elem())
			if err := d.decode(elem.Elem(), value); err != nil {
				return err
			}
			dst.Set(elem)
			return nil
		}
	case reflect.Struct:
		// A custom scalar may return a named map type.
		if src.Kind() == reflect.Map && src.Type().ConvertibleTo(objectMapType) {
			if d.inScalar() {
				defer d.enterWhole()()
			}
			mark, owner := d.givenMark(), d.owner
			if err := d.decodeStruct(dst, src.Convert(objectMapType).Interface().(map[string]interface{})); err != nil {
				// A value decoded whole has no given fields of its own.
				d.givenReset(mark)
				return d.decodeWhole(dst, value, err)
			}
			if d.given != nil && owner >= 0 {
				// The field's value was given field by field.
				(*d.given)[owner].partial = true
			}
			return nil
		}
	case reflect.Slice:
		if src.Kind() == reflect.Slice {
			defer d.enterWhole()()
			d.lists++
			defer func() { d.lists-- }()
			items := reflect.MakeSlice(dst.Type(), src.Len(), src.Len())
			for i := 0; i < src.Len(); i++ {
				if err := d.push(i); err != nil {
					return err
				}
				err := d.decode(items.Index(i), src.Index(i).Interface())
				d.path = d.path[:len(d.path)-1]
				if err != nil {
					// A slice type with its own Scan, such as a database
					// array, may take the value whole.
					return d.decodeWhole(dst, value, err)
				}
			}
			dst.Set(items)
			return nil
		}
	default:
		if convertScalar(dst, src) {
			return nil
		}
	}
	if decoded, err := d.decodeWithMethod(dst, value); decoded {
		return err
	}
	return d.doesNotFit(value, dst.Type())
}

var (
	scannerType         = reflect.TypeFor[sql.Scanner]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// decodeWithMethod decodes a value that fits neither by assignment nor by a
// conversion of the same kind, through a method of the destination: Scan, as
// for database wrapper types, or, for a string, UnmarshalText. decoded is
// false when the destination has neither method for the value.
func (d *argDecoder) decodeWithMethod(dst reflect.Value, value interface{}) (decoded bool, err error) {
	// The decoder only writes to addressable values: fields of the target,
	// slice items and new pointers.
	target := dst.Addr()
	var call func() error
	switch {
	case target.Type().Implements(scannerType):
		call = func() error {
			converted, ok := driverValue(value)
			if !ok {
				return scanInto(dst, value)
			}
			err := scanInto(dst, converted)
			if err != nil && scanInto(dst, value) == nil {
				// A scanner written for the value as the scalar parsed it.
				return nil
			}
			return err
		}
	case target.Type().Implements(textUnmarshalerType) && reflect.ValueOf(value).Kind() == reflect.String:
		text := reflect.ValueOf(value).String()
		call = func() error { return target.Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(text)) }
	default:
		return false, nil
	}
	defer func() {
		if r := recover(); r != nil {
			cause, isError := r.(error)
			if !isError {
				cause = fmt.Errorf("%v", r)
			}
			decoded, err = true, d.methodFailed(value, dst.Type(), cause)
		}
	}()
	if err := call(); err != nil {
		return true, d.methodFailed(value, dst.Type(), err)
	}
	return true, nil
}

// scanInto scans value into a new value of the type of dst, and sets dst only
// when Scan succeeds, so a rejected value leaves nothing behind.
func scanInto(dst reflect.Value, value interface{}) error {
	fresh := reflect.New(dst.Type())
	if err := fresh.Interface().(sql.Scanner).Scan(value); err != nil {
		return err
	}
	dst.Set(fresh.Elem())
	return nil
}

// driverValue returns value as Scan expects it, a database value, converted
// as database/sql converts query arguments: a named type to its basic type,
// an int to an int64, a driver.Valuer through Value. ok is false when value
// cannot be converted.
func driverValue(value interface{}) (converted interface{}, ok bool) {
	converted, err := driver.DefaultParameterConverter.ConvertValue(value)
	return converted, err == nil
}

func (d *argDecoder) methodFailed(value interface{}, t reflect.Type, err error) error {
	described := describeArg(reflect.ValueOf(value))
	failed := d.fail(func(path []interface{}, _ []string) string {
		return fmt.Sprintf("graphql: cannot decode argument %q: %v into %v: %v", argPathString(path), described, t, err)
	})
	failed.cause = err
	return failed
}

// convertScalar sets dst from a src of the same kind of scalar and reports
// whether it fits: strings, booleans, and numbers that do not overflow. A
// float does not fit an integer, and an integer fits a float only when the
// float holds it exactly.
func convertScalar(dst, src reflect.Value) bool {
	switch {
	case dst.Kind() == reflect.String && src.Kind() == reflect.String:
		dst.SetString(src.String())
	case dst.Kind() == reflect.Bool && src.Kind() == reflect.Bool:
		dst.SetBool(src.Bool())
	case dst.CanInt() && src.CanInt():
		if dst.OverflowInt(src.Int()) {
			return false
		}
		dst.SetInt(src.Int())
	case dst.CanInt() && src.CanUint():
		if src.Uint() > 1<<63-1 || dst.OverflowInt(int64(src.Uint())) {
			return false
		}
		dst.SetInt(int64(src.Uint()))
	case dst.CanUint() && src.CanInt():
		if src.Int() < 0 || dst.OverflowUint(uint64(src.Int())) {
			return false
		}
		dst.SetUint(uint64(src.Int()))
	case dst.CanUint() && src.CanUint():
		if dst.OverflowUint(src.Uint()) {
			return false
		}
		dst.SetUint(src.Uint())
	case dst.CanFloat() && src.CanFloat():
		if dst.OverflowFloat(src.Float()) {
			return false
		}
		dst.SetFloat(src.Float())
	case dst.CanFloat() && src.CanInt():
		dst.SetFloat(float64(src.Int()))
		// Outside the range of int64, the conversion back is not defined.
		if f := dst.Float(); f >= 1<<63 || f < -(1<<63) || int64(f) != src.Int() {
			dst.SetZero()
			return false
		}
	case dst.CanFloat() && src.CanUint():
		dst.SetFloat(float64(src.Uint()))
		if f := dst.Float(); f >= 1<<64 || uint64(f) != src.Uint() {
			dst.SetZero()
			return false
		}
	default:
		return false
	}
	return true
}

func describeArg(src reflect.Value) string {
	switch {
	case src.CanInt(), src.CanUint(), src.CanFloat():
		return fmt.Sprintf("%v %v", src.Type(), src.Interface())
	}
	return src.Type().String()
}

// argPathString formats a path as input.items[2].quantity.
func argPathString(path []interface{}) string {
	var b strings.Builder
	for i, key := range path {
		switch k := key.(type) {
		case int:
			b.WriteString("[" + strconv.Itoa(k) + "]")
		default:
			if i > 0 {
				b.WriteByte('.')
			}
			fmt.Fprint(&b, k)
		}
	}
	return b.String()
}
