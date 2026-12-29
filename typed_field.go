package graphql

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// TypedParams is what the resolver of a TypedField receives: the source as an
// S and the arguments decoded into an A, next to the ResolveParams they come
// from.
type TypedParams[S, A any] struct {
	Source  S
	Args    A
	Context context.Context
	Info    ResolveInfo
	// Params is the ResolveParams of the field, as for ArgumentState.
	Params ResolveParams
}

// NoArgs is the arguments type of a TypedField that takes no arguments.
type NoArgs = struct{}

// TypedFieldConfig configures a TypedField. S is the Go type of the source, A
// the struct that the arguments are decoded into, as by ArgsAs, and R the type
// that Resolve returns. The other fields are those of Field.
type TypedFieldConfig[S, A, R any] struct {
	Name string
	Type Output
	Args FieldConfigArgument
	// Resolve returns the value of the field. When it returns an error, the
	// field is null and the value is dropped. A nil Resolve leaves the field
	// to the default resolver.
	Resolve           func(p TypedParams[S, A]) (R, error)
	DeprecationReason string
	Description       string
	Metadata          Metadata
	// CacheHint is the CacheHint of the Field.
	CacheHint *CacheHint
	// Concurrency is the Concurrency of the Field.
	Concurrency FieldConcurrency
}

// TypedField returns a Field whose resolver receives its source and arguments
// with their Go types. A source of another type and arguments that do not fit
// A are field errors. When the schema is built, A is checked against Args:
// NewSchema returns an error when a field of A has no argument, or has a type
// that cannot hold the argument's value.
func TypedField[S, A, R any](config TypedFieldConfig[S, A, R]) *Field {
	field := &Field{
		Name:              config.Name,
		Type:              config.Type,
		Args:              config.Args,
		DeprecationReason: config.DeprecationReason,
		Description:       config.Description,
		Metadata:          config.Metadata,
		CacheHint:         config.CacheHint,
		Concurrency:       config.Concurrency,
	}
	argsType := reflect.TypeFor[A]()
	field.check = func(parent Named, name string, args []*Argument) error {
		return checkTypedArgs(fmt.Sprintf("%v.%v", parent, name), argsType, args)
	}
	resolve := config.Resolve
	if resolve == nil {
		return field
	}
	anySource := reflect.TypeFor[S]().Kind() == reflect.Interface
	field.Resolve = func(p ResolveParams) (interface{}, error) {
		var source S
		// A nil source is a valid value of an interface type.
		if p.Source != nil || !anySource {
			var err error
			if source, err = SourceAs[S](p); err != nil {
				return nil, err
			}
		}
		args, err := ArgsAs[A](p)
		if err != nil {
			return nil, err
		}
		result, err := resolve(TypedParams[S, A]{
			Source:  source,
			Args:    args,
			Context: p.Context,
			Info:    p.Info,
			Params:  p,
		})
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	return field
}

// typedArgCheck checks a Go type against the arguments of a field, for the
// error that NewSchema returns.
type typedArgCheck struct {
	field string
	// visited holds the struct and input object pairs being checked, since
	// input objects may refer to themselves.
	visited map[typedArgPair]bool
}

type typedArgPair struct {
	goType reflect.Type
	object *InputObject
}

func checkTypedArgs(field string, argsType reflect.Type, args []*Argument) error {
	if argsType.Kind() != reflect.Struct {
		return fmt.Errorf("%v: the arguments type of a typed field must be a struct, got %v", field, argsType)
	}
	declared := make(map[string]Input, len(args))
	for _, arg := range args {
		declared[arg.PrivateName] = arg.Type
	}
	c := typedArgCheck{field: field, visited: map[typedArgPair]bool{}}
	return c.checkStruct(argsType, declared, "argument", "")
}

// checkStruct checks the fields of a struct against the names declared at
// one position: the arguments of the field, or the fields of an input
// object. kind and in say which, for the error.
func (c *typedArgCheck) checkStruct(t reflect.Type, declared map[string]Input, kind, in string) error {
	info := argStructOf(t)
	if info.err != nil {
		return fmt.Errorf("%v: %w", c.field, info.err)
	}
	for _, field := range info.fields {
		structField := t.FieldByIndex(field.index)
		name, matches := field.name, 0
		if _, ok := declared[field.name]; ok {
			matches = 1
		} else if field.fold {
			for candidate := range declared {
				if strings.EqualFold(candidate, field.name) {
					name = candidate
					matches++
				}
			}
		}
		switch {
		case matches == 0:
			return fmt.Errorf("%v: field %v of %v has no %v %q%v", c.field, structField.Name, t, kind, field.name, in)
		case matches > 1:
			return fmt.Errorf("%v: field %v of %v matches more than one %v%v; name it in a gql tag", c.field, structField.Name, t, kind, in)
		}
		fits, err := c.fits(structField.Type, declared[name])
		if err != nil {
			return err
		}
		if !fits {
			return fmt.Errorf("%v: field %v of %v has type %v, which cannot hold %v %q of type %v",
				c.field, structField.Name, t, structField.Type, kind, name, declared[name])
		}
	}
	return nil
}

// fits reports whether a value of the declared type can be decoded into t.
// It follows what the decoder accepts, and accepts what it cannot tell, such
// as the value of a custom scalar. The error is that of a struct that does
// not match its input object.
func (c *typedArgCheck) fits(t reflect.Type, declared Input) (bool, error) {
	for wrappers := 0; ; wrappers++ {
		switch {
		case isOptionalType(t):
			t = t.Field(0).Type
		case t.Kind() == reflect.Pointer:
			t = t.Elem()
		default:
			return c.fitsValue(t, declared)
		}
		// A type that wraps itself never reaches a value.
		if wrappers > maxTypedWrappers {
			return false, nil
		}
	}
}

const maxTypedWrappers = 100

func (c *typedArgCheck) fitsValue(t reflect.Type, declared Input) (bool, error) {
	if nonNull, ok := declared.(*NonNull); ok && nonNull != nil {
		declared, _ = nonNull.OfType.(Input)
	}
	if isNilValue(declared) {
		// The schema reports it when it is built, unless it is set by then. An
		// input object, whatever its fields, needs a struct or a map.
		_, isObject := declared.(*InputObject)
		return !isObject || t.Kind() == reflect.Struct || objectMapType.AssignableTo(t), nil
	}
	// An interface with methods is checked like any other type: the value of
	// a built-in scalar, a list or an input object does not implement it.
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
		return true, nil
	}
	// What a Scan or UnmarshalText method accepts is only known when it runs;
	// UnmarshalText is only called for strings.
	if pt := reflect.PointerTo(t); pt.Implements(scannerType) {
		switch nullableOf(declared).(type) {
		case *Scalar, *Enum:
			return true, nil
		}
	} else if pt.Implements(textUnmarshalerType) && givesStrings(declared) {
		return true, nil
	}
	switch declared := nullableOf(declared).(type) {
	case *List:
		item, ok := declared.OfType.(Input)
		if t.Kind() != reflect.Slice || !ok {
			return false, nil
		}
		return c.fits(t.Elem(), item)
	case *InputObject:
		if t.Kind() != reflect.Struct {
			return objectMapType.AssignableTo(t), nil
		}
		pair := typedArgPair{goType: t, object: declared}
		if c.visited[pair] {
			return true, nil
		}
		c.visited[pair] = true
		fields := make(map[string]Input, len(declared.Fields()))
		for name, field := range declared.Fields() {
			fields[name] = field.Type
		}
		if err := c.checkStruct(t, fields, "field", " in "+declared.Name()); err != nil {
			return false, err
		}
		return true, nil
	case *Enum:
		for _, value := range declared.Values() {
			if value.Value != nil && !scalarTypeFits(t, reflect.TypeOf(value.Value)) {
				return false, nil
			}
		}
		return true, nil
	case *Scalar:
		switch declared {
		case Int:
			return scalarTypeFits(t, reflect.TypeFor[int]()), nil
		case Float:
			return scalarTypeFits(t, reflect.TypeFor[float64]()), nil
		case String, ID:
			return scalarTypeFits(t, reflect.TypeFor[string]()), nil
		case Boolean:
			return scalarTypeFits(t, reflect.TypeFor[bool]()), nil
		case DateTime:
			return reflect.TypeFor[time.Time]().AssignableTo(t), nil
		}
	}
	return true, nil
}

// givesStrings reports whether the values of a scalar or enum type can be
// strings: those of String and ID, of an enum whose values are all strings,
// and possibly those of a custom scalar.
func givesStrings(declared Input) bool {
	switch declared := nullableOf(declared).(type) {
	case *Scalar:
		switch declared {
		case Int, Float, Boolean, DateTime:
			return false
		}
		return true
	case *Enum:
		for _, value := range declared.Values() {
			if reflect.ValueOf(value.Value).Kind() != reflect.String {
				return false
			}
		}
		return true
	}
	return false
}

// scalarTypeFits reports whether some value of type src can be decoded into
// a dst, as convertScalar does for a value.
func scalarTypeFits(dst, src reflect.Type) bool {
	if src.AssignableTo(dst) {
		return true
	}
	number := func(kind reflect.Kind) bool {
		return kind >= reflect.Int && kind <= reflect.Float64 && kind != reflect.Uintptr
	}
	integer := func(kind reflect.Kind) bool {
		return kind >= reflect.Int && kind <= reflect.Uint64
	}
	switch {
	case dst.Kind() == reflect.String:
		return src.Kind() == reflect.String
	case dst.Kind() == reflect.Bool:
		return src.Kind() == reflect.Bool
	case integer(dst.Kind()):
		return integer(src.Kind())
	case number(dst.Kind()):
		return number(src.Kind())
	}
	return false
}
