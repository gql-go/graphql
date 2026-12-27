package graphql

import (
	"context"
	"database/sql/driver"
	"encoding"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gql-go/graphql/gqlerrors"
)

// SerializationMode selects how values returned by resolvers are serialized
// to the built-in scalars (Int, Float, String, Boolean, ID) and to enums.
type SerializationMode int

const (
	// SerializationLenient keeps the historical behaviour: a value that cannot
	// be serialized becomes null or is converted as well as possible (for
	// example "12.50" becomes 12 for Int). It is the default.
	SerializationLenient SerializationMode = iota
	// SerializationReport returns the same result as SerializationLenient and
	// calls SerializationConfig.OnInvalidValue for every value that
	// SerializationStrict would handle differently.
	SerializationReport
	// SerializationStrict serializes values as the GraphQL specification and
	// graphql-js do: a value with a valid serialization returns it, and a value
	// without one becomes a field error. Values are unwrapped first: a
	// driver.Valuer becomes its value, and for String and ID an
	// encoding.TextMarshaler or fmt.Stringer becomes its text.
	//
	// Enabling it can change responses that are accepted today: a time.Time
	// becomes RFC 3339 instead of the fmt format, and values that lenient mode
	// returns as null or wrong (such as a valid null wrapper) return their
	// value. Run SerializationReport first and review the SerializationCorrected
	// and SerializationInvalid events before switching.
	SerializationStrict
)

// SerializationConfig configures how a schema serializes values to the
// built-in scalars and to enums. Custom scalars are not checked.
type SerializationConfig struct {
	Mode SerializationMode

	// OnInvalidValue, when set, is called in the report and strict modes for
	// every value that strict mode handles differently from lenient mode. It
	// may be called concurrently.
	OnInvalidValue func(ctx context.Context, err SerializationError)
}

// SerializationErrorKind tells what strict mode does with a value that it
// handles differently from lenient mode.
type SerializationErrorKind int

const (
	// SerializationInvalid means the value has no valid serialization: strict
	// mode returns a field error.
	SerializationInvalid SerializationErrorKind = iota + 1
	// SerializationCorrected means strict mode returns a valid serialization
	// that differs from the lenient result.
	SerializationCorrected
)

// String returns "invalid" or "corrected".
func (k SerializationErrorKind) String() string {
	switch k {
	case SerializationInvalid:
		return "invalid"
	case SerializationCorrected:
		return "corrected"
	}
	return "SerializationErrorKind(" + strconv.Itoa(int(k)) + ")"
}

// SerializationError describes a value that strict mode handles differently
// from lenient mode.
type SerializationError struct {
	Kind SerializationErrorKind
	// Path is the response path of the field, including list indexes.
	Path       []interface{}
	ParentType string
	FieldName  string
	// Type is the name of the scalar or enum type.
	Type string
	// Value is the value returned by the resolver.
	Value interface{}
	// Message follows graphql-js for invalid values and describes the change
	// for corrected ones.
	Message string
	// LenientResult is the value that SerializationLenient returns.
	LenientResult interface{}
	// StrictResult is the value that SerializationStrict returns; nil for
	// invalid values.
	StrictResult interface{}
}

// Error returns the message.
func (e SerializationError) Error() string {
	return e.Message
}

func completePlannedLeafValue(eCtx *executionContext, returnType Leaf, fp *fieldPlan, info ResolveInfo, path *ResponsePath, result interface{}) interface{} {
	config := eCtx.Schema.serializationConfig()
	if config == nil {
		return completeLeafValue(returnType, result)
	}
	var completed, recovered interface{}
	if !isNullish(result) {
		completed, recovered = completeCheckedLeaf(returnType, result)
	}
	if !isCheckedLeaf(returnType) {
		return completed
	}
	kind, strictResult, message := evaluateLeaf(returnType, result, completed, recovered)
	if kind == 0 {
		return completed
	}
	if config.OnInvalidValue != nil {
		// ExecutePlan, which every execution goes through, sets a background
		// context when none is given.
		config.OnInvalidValue(eCtx.Context, SerializationError{
			Kind:          kind,
			Path:          path.AsArray(),
			ParentType:    info.ParentType.Name(),
			FieldName:     info.FieldName,
			Type:          returnType.Name(),
			Value:         result,
			Message:       message,
			LenientResult: completed,
			StrictResult:  strictResult,
		})
	}
	if config.Mode == SerializationStrict {
		if kind == SerializationInvalid {
			err := NewLocatedErrorWithPath(message, FieldASTsToNodeASTs(fp.fieldASTs), path.AsArray())
			panic(raised{value: gqlerrors.FormatError(err), kind: gqlerrors.KindExecution})
		}
		return strictResult
	}
	if recovered != nil {
		// Report mode keeps the lenient response, which is the field error
		// produced by the panic.
		panic(recovered)
	}
	return completed
}

// evaluateLeaf compares the strict serialization of a value with its lenient
// result. kind is zero when both agree.
func evaluateLeaf(t Leaf, value, lenient, recovered interface{}) (kind SerializationErrorKind, strictResult interface{}, message string) {
	if recovered != nil {
		return SerializationInvalid, nil, cannotRepresent(t, value)
	}
	if _, isEnum := t.(*Enum); isEnum && !isNullish(lenient) {
		// The original value matches an enum value by identity, as in
		// graphql-js; unwrapping it could change the lookup key.
		return 0, nil, ""
	}
	unwrapped, null, ok := unwrapLeaf(t, value)
	if !ok {
		return SerializationInvalid, nil, cannotRepresent(t, value)
	}
	if null {
		// A wrapper holding null, such as an invalid sql.NullString.
		if isNullish(lenient) {
			return 0, nil, ""
		}
		return SerializationCorrected, nil, changeMessage(t, lenient, nil)
	}
	strictResult, changed, problem := strictSerialize(t, value, unwrapped, lenient)
	if problem != "" {
		return SerializationInvalid, nil, problem
	}
	if !changed {
		return 0, nil, ""
	}
	return SerializationCorrected, strictResult, changeMessage(t, lenient, strictResult)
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

// serializeConverted looks up a value of another Go type than the enum value
// it stands for, with the same kind, such as a string for a value of a named
// string type. A TypedEnum converts it to the type of its values; another
// enum converts it to the type of each value of another type. It must then
// equal exactly one value; ambiguous lists the names when it equals more.
func (gt *Enum) serializeConverted(value interface{}) (name interface{}, ambiguous []string) {
	v := reflect.ValueOf(value)
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if !v.IsValid() || !v.Type().Comparable() {
		return nil, nil
	}
	if gt.goType != nil && (v.Kind() != gt.goType.Kind() || !v.Type().ConvertibleTo(gt.goType)) {
		return nil, nil
	}
	var matches []string
	for _, def := range gt.Values() {
		ev := reflect.ValueOf(def.Value)
		if !ev.IsValid() || ev.Type() == v.Type() || ev.Kind() != v.Kind() || !v.Type().ConvertibleTo(ev.Type()) {
			continue
		}
		// Two names of a TypedEnum may share a value; that is ambiguous too.
		if v.Convert(ev.Type()).Interface() == def.Value {
			matches = append(matches, def.Name)
		}
	}
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return matches[0], nil
	}
	sort.Strings(matches)
	return nil, matches
}

func cannotRepresent(t Leaf, value interface{}) string {
	return fmt.Sprintf("%s cannot represent value: %s", typeLabel(t), inspect(value))
}

func changeMessage(t Leaf, lenient, strict interface{}) string {
	return fmt.Sprintf("%s value changes from %s to %s", typeLabel(t), showResult(lenient), showResult(strict))
}

func typeLabel(t Leaf) string {
	if enum, ok := t.(*Enum); ok {
		return fmt.Sprintf("Enum %q", enum.Name())
	}
	return t.Name()
}

func showResult(value interface{}) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(value)
	}
	return fmt.Sprintf("%v", value)
}

// reportsNaN reports whether a NaN result must reach the leaf checks instead
// of becoming null: lenient execution treats NaN as null, while graphql-js
// rejects it during serialization.
func reportsNaN(eCtx *executionContext, returnType Type, result interface{}) bool {
	if eCtx.Schema.serializationConfig() == nil {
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

// strictSerialize serializes an unwrapped value following graphql-js. problem
// is set when the value has no valid serialization; otherwise changed tells
// whether the result differs from the lenient one. Results equal to the
// lenient one are returned as the lenient value, which avoids allocations.
// Messages show the original value, except where graphql-js shows the
// unwrapped one (Int, Float and Boolean).
func strictSerialize(t Leaf, original, unwrapped, lenient interface{}) (result interface{}, changed bool, problem string) {
	if enum, ok := t.(*Enum); ok {
		// The original value did not match (evaluateLeaf returns early when it
		// does), so a match of the unwrapped value is a correction.
		name := enum.Serialize(unwrapped)
		if isNullish(name) {
			var ambiguous []string
			if name, ambiguous = enum.serializeConverted(unwrapped); name == nil {
				problem := cannotRepresent(enum, original)
				if len(ambiguous) > 0 {
					problem += " (ambiguous: " + strings.Join(ambiguous, ", ") + ")"
				}
				return nil, false, problem
			}
		}
		return name, true, ""
	}
	v := indirect(unwrapped)
	switch t {
	case Int:
		if problem := checkInt(unwrapped); problem != "" {
			return nil, false, problem
		}
		n := int(numberOf(v))
		if got, ok := lenient.(int); ok && got == n {
			return lenient, false, ""
		}
		return n, true, ""
	case Float:
		if problem := checkFloat(unwrapped); problem != "" {
			return nil, false, problem
		}
		f := numberOf(v)
		switch got := lenient.(type) {
		case float64:
			if got == f {
				return lenient, false, ""
			}
		case float32:
			// coerceFloat keeps float32 values, which JSON encodes with 32-bit
			// precision; returning the lenient value preserves that.
			if float64(got) == f {
				return lenient, false, ""
			}
		}
		return f, true, ""
	case Boolean:
		if problem := checkBoolean(unwrapped); problem != "" {
			return nil, false, problem
		}
		b := numberOf(v) != 0
		if got, ok := lenient.(bool); ok && got == b {
			return lenient, false, ""
		}
		return b, true, ""
	}
	// String and ID.
	check := checkString
	if t == ID {
		check = checkID
	}
	if check(unwrapped) != "" {
		return nil, false, cannotRepresent(t, original)
	}
	text := stringOf(v)
	if got, ok := lenient.(string); ok && got == text {
		return lenient, false, ""
	}
	return text, true, ""
}

// stringOf converts a value that passed the String or ID checks the way
// graphql-js does.
func stringOf(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(v.Uint(), 10)
	}
	return jsNumberString(v.Float())
}

// jsNumberString formats a finite number like JavaScript's Number.toString:
// plain decimal notation, and exponent notation without leading exponent
// zeros below 1e-6 and from 1e21.
func jsNumberString(f float64) string {
	if f == 0 {
		return "0"
	}
	if abs := math.Abs(f); abs >= 1e21 || abs < 1e-6 {
		mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
		return mantissa + "e" + exponent[:1] + strings.TrimLeft(exponent[1:], "0")
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// unwrapLeaf is the counterpart of serializeObject in graphql-js. A
// driver.Valuer is replaced by its value when that value is primitive (like
// valueOf); a null value reports null. For String and ID, a value that is
// still not primitive is replaced by its encoding.TextMarshaler text (like
// toJSON) or, failing that, by its fmt.Stringer text, which graphql-js has no
// counterpart for; a non-primitive Value() result is tried last. ok is false
// when a method fails or panics.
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
	var inner interface{}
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
		inner = v
	}
	if (t == String || t == ID) && !isPrimitive(value) {
		// The original value's text methods come first, as graphql-js falls
		// back from valueOf to toJSON of the original object; a non-primitive
		// Value() result (such as a time.Time) is the last source.
		for _, candidate := range []interface{}{value, inner} {
			if text, found, ok := textOf(candidate); found {
				return text, false, ok
			}
		}
	}
	return value, false, true
}

// textOf returns the encoding.TextMarshaler text of a value or, failing that,
// its fmt.Stringer text. found is false when the value has neither.
func textOf(value interface{}) (text string, found, ok bool) {
	if marshaler, isMarshaler := value.(encoding.TextMarshaler); isMarshaler {
		b, err := marshaler.MarshalText()
		if err != nil {
			return "", true, false
		}
		return string(b), true, true
	}
	if stringer, isStringer := value.(fmt.Stringer); isStringer {
		return stringer.String(), true, true
	}
	return "", false, true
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
		// A json.Number is a number, not text, so its exact value decides.
		if n, ok := v.Interface().(json.Number); ok && parsed == math.Trunc(parsed) {
			if _, exact := jsonNumberToInt(n); !exact && parsed >= math.MinInt32 && parsed <= math.MaxInt32 {
				return "Int cannot represent non-integer value: " + inspect(value)
			}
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
