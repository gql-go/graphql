package graphql

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/gql-go/graphql/language/ast"
)

// Int64 is a scalar for signed 64-bit integers, for a schema that opts in to
// it. It serializes as a JSON number and takes an integer or a decimal string
// as input, giving resolvers an int64. A float64 in a variable that is not
// below 2^53 in magnitude, and that an int64 may have been rounded to when the
// JSON was decoded, is an error that asks for a string; a json.Number and a
// literal are exact.
var Int64 = NewScalar(ScalarConfig{
	Name: "Int64",
	Description: "The `Int64` scalar type represents signed 64-bit whole numeric values. " +
		"It is serialized as a number, and accepts a number or a decimal string. " +
		"Send values of 2^53 or more in magnitude as strings, which keep every digit.",
	Serialize:    func(value interface{}) interface{} { return serializeInteger("Int64", value, parseInt64) },
	ParseValue:   func(value interface{}) interface{} { return parseIntegerValue("Int64", value, parseInt64) },
	ParseLiteral: func(valueAST ast.Value) interface{} { return parseIntegerLiteral(valueAST, parseInt64) },
})

// Uint64 is Int64 for unsigned 64-bit integers, giving resolvers a uint64.
var Uint64 = NewScalar(ScalarConfig{
	Name: "Uint64",
	Description: "The `Uint64` scalar type represents unsigned 64-bit whole numeric values. " +
		"It is serialized as a number, and accepts a number or a decimal string. " +
		"Send values of 2^53 or more as strings, which keep every digit.",
	Serialize:    func(value interface{}) interface{} { return serializeInteger("Uint64", value, parseUint64) },
	ParseValue:   func(value interface{}) interface{} { return parseIntegerValue("Uint64", value, parseUint64) },
	ParseLiteral: func(valueAST ast.Value) interface{} { return parseIntegerLiteral(valueAST, parseUint64) },
})

var (
	errNotInteger     = errors.New("not an integer")
	errRoundedInteger = errors.New("a float of this size may be rounded")

	jsonNumberType = reflect.TypeFor[json.Number]()
)

func parseInt64(text string) (int64, error) { return strconv.ParseInt(text, 10, 64) }

func parseUint64(text string) (uint64, error) { return strconv.ParseUint(text, 10, 64) }

// serializeInteger panics with the error of a value it cannot represent,
// which the executor reports on the field.
func serializeInteger[T int64 | uint64](name string, value interface{}, parse func(string) (T, error)) interface{} {
	if n, ok := value.(T); ok {
		return n
	}
	unwrapped := value
	// A defined number, string or boolean type stands for itself, whatever its
	// Value method returns, so that all its values are read in the same way.
	if _, isValuer := value.(driver.Valuer); isValuer && !isPrimitive(value) {
		inner, null, ok := unwrapLeaf(Int, value)
		if null {
			return nil
		}
		if ok {
			unwrapped = inner
		}
	}
	n, err := convertInteger(unwrapped, parse)
	if err != nil {
		panic(scalarError{fmt.Errorf("%s cannot represent value: %s", name, describeScalarValue(value))})
	}
	return n
}

func parseIntegerValue[T int64 | uint64](name string, value interface{}, parse func(string) (T, error)) interface{} {
	n, err := convertInteger(value, parse)
	if errors.Is(err, errRoundedInteger) {
		panic(scalarError{fmt.Errorf("%s cannot represent %s exactly as a number; send it as a string", name, describeScalarValue(value))})
	}
	if err != nil {
		return nil
	}
	return n
}

func parseIntegerLiteral[T int64 | uint64](valueAST ast.Value, parse func(string) (T, error)) interface{} {
	var text string
	switch valueAST := valueAST.(type) {
	case *ast.IntValue:
		text = valueAST.Value
	case *ast.StringValue:
		text = valueAST.Value
	default:
		return nil
	}
	n, err := convertInteger(text, parse)
	if err != nil {
		return nil
	}
	return n
}

// convertInteger converts an integer, a float with a whole value, a decimal
// string or a pointer to one of them.
func convertInteger[T int64 | uint64](value interface{}, parse func(string) (T, error)) (T, error) {
	text, err := integerText[T](value)
	if err != nil {
		return 0, err
	}
	return parse(text)
}

func integerText[T int64 | uint64](value interface{}) (string, error) {
	v := reflect.ValueOf(value)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.IsValid() && v.Type() == jsonNumberType {
		// A number may be written 1.0 or 1e3; a uint64 has up to 20 digits.
		if text, ok := jsonNumberDigits(json.Number(v.String()), 20); ok {
			return text, nil
		}
		return "", errNotInteger
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		// From this bound on, a float may stand for an integer next to it.
		bound := float64(1 << 53)
		if v.Kind() == reflect.Float32 {
			bound = 1 << 24
		}
		f := v.Float()
		switch {
		case f != math.Trunc(f), !mayBeRounded[T](f):
			return "", errNotInteger
		case math.Abs(f) >= bound:
			return "", errRoundedInteger
		}
		return strconv.FormatInt(int64(f), 10), nil
	case reflect.String:
		// strconv.ParseInt takes a plus sign and ParseUint does not.
		switch text := v.String(); {
		case text == "-0":
			return "0", nil
		case !strings.HasPrefix(text, "+"):
			return text, nil
		}
	}
	return "", errNotInteger
}

// mayBeRounded reports whether an integer of type T converts to f, exactly or
// rounded. The largest integer of each type rounds up to the upper limit.
func mayBeRounded[T int64 | uint64](f float64) bool {
	var zero T
	if zero-1 > 0 {
		return f >= 0 && f <= 1<<64
	}
	return f >= -1<<63 && f <= 1<<63
}

// describeScalarValue writes a value for an error as JSON does, or its type
// when it has no JSON, since fmt never ends on a map that contains itself.
func describeScalarValue(value interface{}) string {
	if f, ok := value.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	if text, err := marshalResult(value); err == nil {
		return string(text)
	}
	return fmt.Sprintf("a value of type %T", value)
}
