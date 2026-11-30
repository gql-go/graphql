package graphql

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strconv"

	"github.com/gql-go/graphql/gqlerrors"
)

// SerializationMode selects what happens when a value returned by a resolver
// cannot be serialized to its built-in scalar or enum type.
type SerializationMode int

const (
	// SerializationLenient keeps the historical behaviour: an invalid value
	// becomes null, or is converted as well as possible (for example "12.50"
	// becomes 12 for Int). It is the default.
	SerializationLenient SerializationMode = iota
	// SerializationReport returns the same result as SerializationLenient and
	// calls SerializationConfig.OnInvalidValue for every invalid value.
	SerializationReport
	// SerializationStrict turns every invalid value into a field error, as the
	// GraphQL specification requires, and calls
	// SerializationConfig.OnInvalidValue.
	SerializationStrict
)

// SerializationConfig configures how a schema handles values that cannot be
// serialized to the built-in scalars (Int, Float, String, Boolean, ID) or to
// enums. Custom scalars are not checked.
type SerializationConfig struct {
	Mode SerializationMode

	// OnInvalidValue, when set, is called for every invalid value in the
	// report and strict modes. It may be called concurrently.
	OnInvalidValue func(ctx context.Context, err SerializationError)
}

// SerializationError describes a value that cannot be serialized to its type.
type SerializationError struct {
	// Path is the response path of the field, including list indexes.
	Path       []interface{}
	ParentType string
	FieldName  string
	// Type is the name of the scalar or enum type.
	Type string
	// Value is the value returned by the resolver.
	Value interface{}
	// Message follows the messages of graphql-js.
	Message string
	// LenientResult is the value that SerializationLenient returns.
	LenientResult interface{}
}

// Error returns the message.
func (e SerializationError) Error() string {
	return e.Message
}

func completePlannedLeafValue(eCtx *executionContext, returnType Leaf, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) interface{} {
	config := eCtx.Schema.serialization
	if config == nil {
		return completeLeafValue(returnType, result)
	}
	var completed interface{}
	if !isNullish(result) {
		completed = completeLeafValue(returnType, result)
	}
	message, valid := checkSerialization(returnType, result, completed)
	if valid {
		return completed
	}
	if config.OnInvalidValue != nil {
		ctx := eCtx.Context
		if ctx == nil {
			ctx = context.Background()
		}
		config.OnInvalidValue(ctx, SerializationError{
			Path:          path.AsArray(),
			ParentType:    info.ParentType.Name(),
			FieldName:     info.FieldName,
			Type:          returnType.Name(),
			Value:         result,
			Message:       message,
			LenientResult: completed,
		})
	}
	if config.Mode == SerializationStrict {
		err := NewLocatedErrorWithPath(message, FieldASTsToNodeASTs(fp.fieldASTs), path.AsArray())
		panic(gqlerrors.FormatError(err))
	}
	return completed
}

// reportsNaN reports whether a NaN result must reach the leaf checks instead
// of becoming null: lenient execution treats NaN as null, while graphql-js
// rejects it during serialization.
func reportsNaN(eCtx *executionContext, returnType Type, result interface{}) bool {
	if eCtx.Schema.serialization == nil {
		return false
	}
	switch returnType.(type) {
	case *Scalar, *Enum:
	default:
		return false
	}
	v := indirect(result)
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		return math.IsNaN(v.Float())
	}
	return false
}

// checkSerialization reports whether value is valid for a built-in scalar or
// an enum, following graphql-js. A value the lenient serializer turns into
// null is invalid too, since it would silently become null.
func checkSerialization(t Leaf, value, lenient interface{}) (string, bool) {
	var problem string
	switch t {
	case Int:
		problem = checkInt(value)
	case Float:
		problem = checkFloat(value)
	case String:
		problem = checkString(value)
	case Boolean:
		problem = checkBoolean(value)
	case ID:
		problem = checkID(value)
	default:
		enum, ok := t.(*Enum)
		if !ok {
			return "", true
		}
		if isNullish(lenient) {
			return fmt.Sprintf("Enum %q cannot represent value: %s", enum.Name(), inspect(value)), false
		}
		return "", true
	}
	if problem != "" {
		return problem, false
	}
	if isNullish(lenient) {
		return fmt.Sprintf("%s cannot represent value: %s", t.Name(), inspect(value)), false
	}
	return "", true
}

func checkInt(value interface{}) string {
	v := indirect(value)
	var f float64
	switch v.Kind() {
	case reflect.Bool:
		return ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if n := v.Int(); n < math.MinInt32 || n > math.MaxInt32 {
			return "Int cannot represent non 32-bit signed integer value: " + inspect(value)
		}
		return ""
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if v.Uint() > math.MaxInt32 {
			return "Int cannot represent non 32-bit signed integer value: " + inspect(value)
		}
		return ""
	case reflect.Float32, reflect.Float64:
		f = v.Float()
	case reflect.String:
		parsed, err := strconv.ParseFloat(v.String(), 64)
		if err != nil {
			return "Int cannot represent non-integer value: " + inspect(value)
		}
		f = parsed
	default:
		return "Int cannot represent non-integer value: " + inspect(value)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return "Int cannot represent non-integer value: " + inspect(value)
	}
	if f < math.MinInt32 || f > math.MaxInt32 {
		return "Int cannot represent non 32-bit signed integer value: " + inspect(value)
	}
	return ""
}

func checkFloat(value interface{}) string {
	v := indirect(value)
	var f float64
	switch v.Kind() {
	case reflect.Bool:
		return ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return ""
	case reflect.Float32, reflect.Float64:
		f = v.Float()
	case reflect.String:
		parsed, err := strconv.ParseFloat(v.String(), 64)
		if err != nil {
			return "Float cannot represent non numeric value: " + inspect(value)
		}
		f = parsed
	default:
		return "Float cannot represent non numeric value: " + inspect(value)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "Float cannot represent non numeric value: " + inspect(value)
	}
	return ""
}

func checkString(value interface{}) string {
	v := indirect(value)
	switch v.Kind() {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return ""
	case reflect.Float32, reflect.Float64:
		if f := v.Float(); !math.IsNaN(f) && !math.IsInf(f, 0) {
			return ""
		}
	}
	return "String cannot represent value: " + inspect(value)
}

func checkBoolean(value interface{}) string {
	v := indirect(value)
	switch v.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return ""
	case reflect.Float32, reflect.Float64:
		if f := v.Float(); !math.IsNaN(f) && !math.IsInf(f, 0) {
			return ""
		}
	}
	return "Boolean cannot represent a non boolean value: " + inspect(value)
}

func checkID(value interface{}) string {
	v := indirect(value)
	switch v.Kind() {
	case reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return ""
	case reflect.Float32, reflect.Float64:
		if f := v.Float(); f == math.Trunc(f) && !math.IsInf(f, 0) {
			return ""
		}
	}
	return "ID cannot represent value: " + inspect(value)
}

// indirect follows pointers; nil values never reach the checks.
func indirect(value interface{}) reflect.Value {
	v := reflect.ValueOf(value)
	for v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	return v
}

func inspect(value interface{}) string {
	if v := indirect(value); v.Kind() == reflect.String {
		return strconv.Quote(v.String())
	}
	return fmt.Sprintf("%v", indirect(value))
}
