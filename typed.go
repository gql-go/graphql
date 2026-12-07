package graphql

import (
	"database/sql"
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
// takes the argument named by its graphql tag, else by its json tag, else the
// one that matches its name without regard to case. It returns an error when
// T is not a struct, when its fields do not tell which argument each one
// takes, or when a value does not fit its field.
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
	info.collect(t, nil, map[reflect.Type]bool{})
	if info.err == nil {
		info.err = info.duplicate(t)
	}
	cached, _ := argStructs.LoadOrStore(t, info)
	return cached.(*argStruct)
}

func (s *argStruct) collect(t reflect.Type, index []int, embedded map[reflect.Type]bool) {
	if embedded[t] {
		return
	}
	embedded[t] = true
	defer delete(embedded, t)
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		name, tagged, skip := argFieldName(field)
		if skip {
			continue
		}
		fieldIndex := append(append([]int(nil), index...), i)
		if field.Anonymous && !tagged {
			inner := field.Type
			if inner.Kind() == reflect.Pointer {
				inner = inner.Elem()
			}
			if inner.Kind() == reflect.Struct && !isOptionalType(inner) {
				// A pointer to an unexported embedded struct cannot be allocated.
				if field.IsExported() || field.Type.Kind() != reflect.Pointer {
					s.collect(inner, fieldIndex, embedded)
				}
				continue
			}
		}
		if !field.IsExported() {
			continue
		}
		s.fields = append(s.fields, argField{name: name, fold: !tagged, index: fieldIndex})
	}
}

// argFieldName returns the argument name a struct field asks for, and whether
// it comes from a tag. A gql tag in the format of this package comes first,
// and decides whether the field is left out of inputs, as for InputOf.
func argFieldName(field reflect.StructField) (name string, tagged bool, skip bool) {
	options, err := parseGQLTag(field.Tag.Get("gql"))
	ours := field.Tag.Get("gql") != "" && err == nil
	if ours {
		if options.omitted(field, true) {
			return "", false, true
		}
		if options.name != "" {
			return options.name, true, false
		}
	}
	for _, key := range []string{"graphql", "json"} {
		tag, _, _ := strings.Cut(field.Tag.Get(key), ",")
		if tag == "-" {
			if ours {
				// The gql tag keeps the field in inputs: gql:"nooutput".
				continue
			}
			return "", false, true
		}
		if tag != "" {
			return tag, true, false
		}
	}
	return field.Name, false, false
}

// duplicate leaves out the fields hidden by a shallower field for the same
// argument, as Go hides the fields of embedded structs, and reports two
// fields for one argument at the same depth.
func (s *argStruct) duplicate(t reflect.Type) error {
	var kept []argField
	for i, field := range s.fields {
		hidden := false
		for j, other := range s.fields {
			if i == j || !sameArgument(field, other) {
				continue
			}
			switch {
			case len(other.index) < len(field.index):
				hidden = true
			case len(other.index) == len(field.index) && j < i:
				return fmt.Errorf("graphql: %v has more than one field for argument %q", t, other.name)
			}
		}
		if !hidden {
			kept = append(kept, field)
		}
	}
	s.fields = kept
	return nil
}

// sameArgument reports whether two fields take the same argument.
func sameArgument(a, b argField) bool {
	if a.fold || b.fold {
		return strings.EqualFold(a.name, b.name)
	}
	return a.name == b.name
}

// argDecoder decodes the arguments of one field; path is the position of the
// value being decoded.
type argDecoder struct {
	params ResolveParams
	path   []interface{}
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
	return notFitError{fmt.Sprintf("graphql: cannot decode argument %q: %v does not fit %v", argPathString(d.path), describeArg(reflect.ValueOf(value)), t)}
}

// notFitError is a value whose shape does not fit its field, as opposed to
// one that a Scan or UnmarshalText method rejected.
type notFitError struct{ message string }

func (e notFitError) Error() string { return e.message }

// decodeWhole gives a value that did not fit a slice or struct type item by
// item or field by field to the type's own Scan or UnmarshalText, on a new
// value so that it sees no partial result. A rejection by a method of an item
// or field stands.
func (d *argDecoder) decodeWhole(dst reflect.Value, value interface{}, err error) error {
	// Only the decoder's own error, not one a method wrapped: a method that
	// rejects a value rejects it whatever it says.
	if _, notFit := err.(notFitError); !notFit {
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
		if !present && !isOptional {
			continue
		}
		if err := d.push(name); err != nil {
			return err
		}
		if isOptional {
			err = d.decodeOptional(target, value, present)
		} else {
			err = d.decode(target, value)
		}
		d.path = d.path[:len(d.path)-1]
		if err != nil {
			return err
		}
	}
	return nil
}

// maxArgDepth bounds the nesting of the values decoded, so that a value that
// contains itself, which only a custom scalar can produce, is an error
// instead of endless recursion.
const maxArgDepth = 10000

// push moves the decoder to a field or list item of the current value.
func (d *argDecoder) push(key interface{}) error {
	if len(d.path) >= maxArgDepth {
		return fmt.Errorf("graphql: cannot decode argument %q: nested more than %d levels deep", fmt.Sprint(d.path[0]), maxArgDepth)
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
		at := "the arguments"
		if len(d.path) > 0 {
			at = strconv.Quote(argPathString(d.path))
		}
		return "", "", fmt.Errorf("graphql: field %s matches more than one name in %s; give it a graphql tag", field.name, at)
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
			if err := d.decodeStruct(dst, src.Convert(objectMapType).Interface().(map[string]interface{})); err != nil {
				return d.decodeWhole(dst, value, err)
			}
			return nil
		}
	case reflect.Slice:
		if src.Kind() == reflect.Slice {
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
		call = func() error { return target.Interface().(sql.Scanner).Scan(value) }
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

func (d *argDecoder) methodFailed(value interface{}, t reflect.Type, err error) error {
	return fmt.Errorf("graphql: cannot decode argument %q: %v into %v: %w", argPathString(d.path), describeArg(reflect.ValueOf(value)), t, err)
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
