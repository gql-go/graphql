package graphql

import "math"

// plainKind is the Go type of the values that a scalar of the library
// serializes to themselves.
type plainKind uint8

const (
	notPlain plainKind = iota
	plainString
	plainInt
	plainFloat
	plainBoolean
)

func init() {
	String.plain, ID.plain = plainString, plainString
	Int.plain, Float.plain, Boolean.plain = plainInt, plainFloat, plainBoolean
}

// isPlainValue reports whether value completes as itself for a field or a
// list item of type t, with any SerializationConfig, so that the executor
// can take it without completePlannedValue.
func isPlainValue(t Type, value interface{}) bool {
	if nonNull, ok := t.(*NonNull); ok {
		t = nonNull.OfType
	}
	scalar, ok := t.(*Scalar)
	if !ok {
		return false
	}
	switch value := value.(type) {
	case string:
		return scalar.plain == plainString
	case int:
		return scalar.plain == plainInt && value >= math.MinInt32 && value <= math.MaxInt32
	case float64:
		return scalar.plain == plainFloat && !math.IsNaN(value) && !math.IsInf(value, 0)
	case bool:
		return scalar.plain == plainBoolean
	}
	return false
}
