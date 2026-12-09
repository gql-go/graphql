package graphql

import (
	"encoding"
	"fmt"
	"reflect"

	"github.com/gql-go/graphql/language/ast"
)

// ScalarOfConfig configures the scalar that a TypeRegistry gives a Go type,
// through ConfigureType. Scalar is a ready scalar; without one, the scalar is
// derived from the Go type, named Name, or the Go type's name, and described
// by Description, which stay empty with a ready scalar.
//
// A derived scalar serializes and parses a type with MarshalText and
// UnmarshalText as a string, through them, and a defined type of a string,
// boolean, integer or float type, such as type Money int64, as that type,
// converted to the Go type. Any other type needs a ready scalar.
type ScalarOfConfig struct {
	Name        string
	Description string
	Scalar      *Scalar
}

// EnumOfConfig configures the enum that a TypeRegistry gives the Go type T,
// through ConfigureType. Enum is a ready enum, whose values, when it has a Go
// type as TypedEnum gives, are of type T; without one, the enum is derived
// from Values, which maps its names to values of T, named Name, or the Go
// type's name, and described by Description, which stay empty with a ready
// enum. T must be comparable.
type EnumOfConfig[T any] struct {
	Name        string
	Description string
	Values      map[string]T
	Enum        *Enum
}

var textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()

// leafType returns the scalar or enum that config gives to t.
func leafType[T any](t reflect.Type, config any) (Type, error) {
	switch config := config.(type) {
	case ScalarOfConfig:
		if config.Scalar != nil {
			if config.Name != "" || config.Description != "" {
				return nil, fmt.Errorf("graphql: %v: a ready Scalar has its own name and description; leave Name and Description empty", t)
			}
			return config.Scalar, config.Scalar.Error()
		}
		if err := assertDerivedName(leafName(t, config.Name)); err != nil {
			return nil, fmt.Errorf("graphql: %v: %w", t, err)
		}
		return deriveScalar(t, config.Name, config.Description)
	default:
		enumConfig := config.(EnumOfConfig[T])
		if reflect.TypeFor[T]() != t {
			return nil, fmt.Errorf("graphql: the values of an enum are of type %v; use EnumOfConfig[%v]", t, t)
		}
		if !t.Comparable() {
			return nil, fmt.Errorf("graphql: %v is not comparable, so it cannot be the type of enum values", t)
		}
		if enumConfig.Enum != nil {
			if enumConfig.Name != "" || enumConfig.Description != "" || enumConfig.Values != nil {
				return nil, fmt.Errorf("graphql: %v: a ready Enum has its own name, description and values; leave Name, Description and Values empty", t)
			}
			if enumConfig.Enum.goType != nil && enumConfig.Enum.goType != t {
				return nil, fmt.Errorf("graphql: %v: enum %s has values of type %v", t, enumConfig.Enum.Name(), enumConfig.Enum.goType)
			}
			return enumConfig.Enum, enumConfig.Enum.Error()
		}
		if err := assertDerivedName(leafName(t, enumConfig.Name)); err != nil {
			return nil, fmt.Errorf("graphql: %v: %w", t, err)
		}
		values := make(EnumValueConfigMap, len(enumConfig.Values))
		for name, value := range enumConfig.Values {
			values[name] = &EnumValueConfig{Value: value}
		}
		enum := NewEnum(EnumConfig{Name: leafName(t, enumConfig.Name), Description: enumConfig.Description, Values: values})
		enum.goType = t
		return enum, enum.Error()
	}
}

// leafName is the name of a derived scalar or enum: the configured one, else
// the Go type's name.
func leafName(t reflect.Type, name string) string {
	if name == "" {
		return t.Name()
	}
	return name
}

// deriveScalar returns the scalar of the Go type t, through its text methods
// or as the basic type it is defined from.
func deriveScalar(t reflect.Type, name, description string) (*Scalar, error) {
	config := ScalarConfig{Name: leafName(t, name), Description: description}
	switch {
	case t.Implements(textMarshalerType) && reflect.PointerTo(t).Implements(textUnmarshalerType):
		config.Serialize = func(value interface{}) interface{} {
			v, ok := valueOf(value, t)
			if !ok {
				return nil
			}
			text, err := v.Interface().(encoding.TextMarshaler).MarshalText()
			if err != nil {
				return nil
			}
			return string(text)
		}
		parse := func(text string) interface{} {
			v := reflect.New(t)
			if err := v.Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(text)); err != nil {
				return nil
			}
			return v.Elem().Interface()
		}
		config.ParseValue = func(value interface{}) interface{} {
			text, ok := value.(string)
			if !ok {
				return nil
			}
			return parse(text)
		}
		config.ParseLiteral = func(valueAST ast.Value) interface{} {
			text, ok := valueAST.(*ast.StringValue)
			if !ok {
				return nil
			}
			return parse(text.Value)
		}
	default:
		base, ok := scalarOf(t)
		if !ok {
			return nil, fmt.Errorf("graphql: %v has no scalar to derive; give it MarshalText and UnmarshalText, or a ready Scalar", t)
		}
		predeclared := predeclaredTypes[t.Kind()]
		config.Serialize = func(value interface{}) interface{} {
			v, ok := valueOf(value, t)
			if !ok {
				return nil
			}
			return base.Serialize(v.Convert(predeclared).Interface())
		}
		config.ParseValue = func(value interface{}) interface{} {
			return convertParsed(base.ParseValue(value), t)
		}
		config.ParseLiteral = func(valueAST ast.Value) interface{} {
			return convertParsed(base.ParseLiteral(valueAST), t)
		}
	}
	scalar := NewScalar(config)
	return scalar, scalar.Error()
}

// valueOf returns a value of t from value, also from a pointer to one or from
// a value of another type of its kind, such as the string a database null
// type gives for a named string type.
func valueOf(value interface{}, t reflect.Type) (reflect.Value, bool) {
	v := reflect.ValueOf(value)
	for v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != t.Kind() || !v.Type().ConvertibleTo(t) {
		return reflect.Value{}, false
	}
	return v.Convert(t), true
}

// convertParsed converts a value parsed by a built-in scalar to t, the type
// defined from it, or returns nil when it does not fit.
func convertParsed(parsed interface{}, t reflect.Type) interface{} {
	if parsed == nil {
		return nil
	}
	v := reflect.ValueOf(parsed)
	target := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if target.OverflowInt(v.Int()) {
			return nil
		}
		target.SetInt(v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if v.Int() < 0 || target.OverflowUint(uint64(v.Int())) {
			return nil
		}
		target.SetUint(uint64(v.Int()))
	case reflect.Float32, reflect.Float64:
		if target.OverflowFloat(v.Float()) {
			return nil
		}
		target.SetFloat(v.Float())
	default:
		target.Set(v.Convert(t))
	}
	return target.Interface()
}
