package graphql

import (
	"context"
	"database/sql/driver"
	"encoding"
	"fmt"
	"math"
	"reflect"
	"regexp"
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
	var recovered interface{}
	if !isNullish(result) {
		completed, recovered = completeCheckedLeaf(returnType, result)
	}
	var message string
	valid := false
	if recovered != nil {
		message = cannotRepresent(returnType, result)
	} else if !isCheckedLeaf(returnType) {
		valid = true
	} else {
		unwrapped, null, ok := unwrapLeaf(returnType, result)
		switch {
		case !ok:
			message = cannotRepresent(returnType, result)
		case null:
			// A wrapper whose value is null, such as an invalid sql.NullString:
			// strict mode returns null; report mode keeps the lenient result.
			if config.Mode == SerializationStrict {
				return nil
			}
			return completed
		default:
			message, valid = checkSerialization(returnType, result, unwrapped, completed)
		}
	}
	if valid {
		return completed
	}
	if config.OnInvalidValue != nil {
		// ExecutePlan, which every execution goes through, sets a background
		// context when none is given.
		config.OnInvalidValue(eCtx.Context, SerializationError{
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
	if recovered != nil {
		// Report mode keeps the lenient response, which is the field error
		// produced by the panic.
		panic(recovered)
	}
	return completed
}

// completeCheckedLeaf completes a leaf value and, for the built-in scalars and
// enums, returns a panic of the serializer (an enum given an unhashable value)
// instead of letting it unwind. Custom scalars are completed as usual.
func completeCheckedLeaf(t Leaf, value interface{}) (completed, recovered interface{}) {
	if !isCheckedLeaf(t) {
		return completeLeafValue(t, value), nil
	}
	defer func() {
		recovered = recover()
	}()
	return completeLeafValue(t, value), nil
}

func isCheckedLeaf(t Leaf) bool {
	switch t {
	case Int, Float, String, Boolean, ID:
		return true
	}
	_, ok := t.(*Enum)
	return ok
}

func cannotRepresent(t Leaf, value interface{}) string {
	if enum, ok := t.(*Enum); ok {
		return fmt.Sprintf("Enum %q cannot represent value: %s", enum.Name(), inspect(value))
	}
	return fmt.Sprintf("%s cannot represent value: %s", t.Name(), inspect(value))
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

// checkSerialization reports whether a value is valid for a built-in scalar or
// an enum, following graphql-js: the unwrapped value must pass the rules of
// the type, and the lenient result must be its correct serialization, so that
// a value the lenient serializer turns into null or converts differently is
// reported. Messages show the original value, except where graphql-js shows
// the unwrapped one (Int, Float and Boolean).
func checkSerialization(t Leaf, original, unwrapped, lenient interface{}) (string, bool) {
	if enum, ok := t.(*Enum); ok {
		expected := enum.Serialize(unwrapped)
		if isNullish(expected) || isNullish(lenient) || lenient != expected {
			return cannotRepresent(enum, original), false
		}
		return "", true
	}
	var problem string
	switch t {
	case Int:
		problem = checkInt(unwrapped)
	case Float:
		problem = checkFloat(unwrapped)
	case String:
		if checkString(unwrapped) != "" {
			problem = cannotRepresent(t, original)
		}
	case Boolean:
		problem = checkBoolean(unwrapped)
	case ID:
		if checkID(unwrapped) != "" {
			problem = cannotRepresent(t, original)
		}
	}
	if problem != "" {
		return problem, false
	}
	if isNullish(lenient) || !matchesExpected(t, unwrapped, lenient) {
		return cannotRepresent(t, original), false
	}
	return "", true
}

// unwrapLeaf is the counterpart of serializeObject in graphql-js. A
// driver.Valuer is replaced by its value when that value is primitive (like
// valueOf); a null value reports null. For String and ID, a value that is
// still not primitive is replaced by its encoding.TextMarshaler text (like
// toJSON) or, failing that, by its fmt.Stringer text, which graphql-js has no
// counterpart for. ok is false when a method fails or panics.
func unwrapLeaf(t Leaf, value interface{}) (unwrapped interface{}, null, ok bool) {
	switch value.(type) {
	case bool, string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		// Built-in types have no methods to unwrap.
		return value, false, true
	}
	defer func() {
		if recover() != nil {
			unwrapped, null, ok = nil, false, false
		}
	}()
	if valuer, isValuer := value.(driver.Valuer); isValuer {
		v, err := valuer.Value()
		if err != nil {
			return nil, false, false
		}
		if v == nil {
			return nil, true, true
		}
		if b, isBytes := v.([]byte); isBytes {
			return string(b), false, true
		}
		if isPrimitive(v) {
			return v, false, true
		}
	}
	if (t == String || t == ID) && !isPrimitive(value) {
		if marshaler, isMarshaler := value.(encoding.TextMarshaler); isMarshaler {
			text, err := marshaler.MarshalText()
			if err != nil {
				return nil, false, false
			}
			return string(text), false, true
		}
		if stringer, isStringer := value.(fmt.Stringer); isStringer {
			return stringer.String(), false, true
		}
	}
	return value, false, true
}

func isPrimitive(value interface{}) bool {
	switch indirect(value).Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// matchesExpected reports whether the lenient result of a value that passed the
// checks is its correct serialization, so that a lenient conversion that
// differs (a pointer formatted as an address, a named boolean type serialized
// as false) is reported. It compares typed values to avoid allocations.
func matchesExpected(t Leaf, value, lenient interface{}) bool {
	v := indirect(value)
	switch t {
	case Int:
		got, ok := lenient.(int)
		return ok && got == int(numberOf(v))
	case Float:
		got, ok := lenient.(float64)
		return ok && got == numberOf(v)
	case Boolean:
		got, ok := lenient.(bool)
		if v.Kind() == reflect.Bool {
			return ok && got == v.Bool()
		}
		return ok && got == (numberOf(v) != 0)
	default: // String and ID
		got, ok := lenient.(string)
		if v.Kind() == reflect.String {
			return ok && got == v.String()
		}
		return ok && got == fmt.Sprintf("%v", v.Interface())
	}
}

func numberOf(v reflect.Value) float64 {
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return 1
		}
		return 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return float64(v.Uint())
	case reflect.Float32, reflect.Float64:
		return v.Float()
	}
	// Strings; other kinds do not pass the checks.
	f, _ := strconv.ParseFloat(v.String(), 64)
	return f
}

// numericString matches the decimal numbers that JavaScript's Number accepts,
// which graphql-js uses; strconv.ParseFloat also accepts hexadecimal floats.
var numericString = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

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
		if err != nil || !numericString.MatchString(v.String()) {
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
		if err != nil || !numericString.MatchString(v.String()) {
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
