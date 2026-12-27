package graphql

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/gql-go/graphql/language/ast"
)

// JSON is a scalar for any JSON value, for a schema that opts in to it. It
// serializes what a resolver returns as encoding/json encodes it, and a value
// that cannot be encoded is a field error. Resolvers get the value as
// encoding/json decodes it into an interface{}: a variable as the request
// decoded it, and a literal with its numbers as float64. A literal cannot
// contain variables; the whole value can be one.
var JSON = NewScalar(ScalarConfig{
	Name: "JSON",
	Description: "The `JSON` scalar type represents any JSON value: " +
		"an object, a list, a string, a number, a boolean or null.",
	Serialize:    func(value interface{}) interface{} { return serializeJSON("JSON", value, false) },
	ParseValue:   func(value interface{}) interface{} { return value },
	ParseLiteral: func(valueAST ast.Value) interface{} { return parseJSONLiteral("JSON", valueAST) },
})

// JSONObject is JSON for objects only: any other value, in a result or an
// input, is an error. Resolvers get a map[string]interface{}.
var JSONObject = NewScalar(ScalarConfig{
	Name:        "JSONObject",
	Description: "The `JSONObject` scalar type represents a JSON object, with any JSON values in its fields.",
	Serialize:   func(value interface{}) interface{} { return serializeJSON("JSONObject", value, true) },
	ParseValue: func(value interface{}) interface{} {
		if object, ok := value.(map[string]interface{}); ok && object != nil {
			return object
		}
		return nil
	},
	ParseLiteral: func(valueAST ast.Value) interface{} {
		if _, ok := valueAST.(*ast.ObjectValue); !ok {
			return nil
		}
		return parseJSONLiteral("JSONObject", valueAST)
	},
})

// serializeJSON returns value, or nil when its JSON is null. It panics with
// the error of a value that has no JSON, which the executor reports on the
// field; left in the result, it would make encoding the whole response fail.
func serializeJSON(name string, value interface{}, objectOnly bool) interface{} {
	kind, err := jsonKind(value, 0)
	if err != nil {
		// Encoding visits map keys in order, so that the error is the same
		// each time when several values have no JSON.
		if _, encodeErr := marshalResult(value); encodeErr != nil {
			err = encodeErr
		}
		panic(scalarError{fmt.Errorf("%s cannot represent value: %w", name, err)})
	}
	if kind == 'n' {
		return nil
	}
	if objectOnly && kind != '{' {
		panic(scalarError{fmt.Errorf("%s cannot represent value: not an object", name)})
	}
	return value
}

// maxJSONDepth bounds the nesting of a JSON result. encoding/json fails for
// some values nested 10000 levels deep, counted from the root of the response,
// so this leaves room for the levels around the field.
const maxJSONDepth = 5000

// jsonKind returns the first byte of the JSON of value, or the error of
// encoding it. It walks the types that encoding/json decodes into, and
// encodes any other value, as well as those nested deep enough that a value
// may contain itself, which encoding reports.
func jsonKind(value interface{}, depth int) (byte, error) {
	const maxWalkDepth = 100
	if depth < maxWalkDepth {
		switch value := value.(type) {
		case nil:
			return 'n', nil
		case bool:
			return 't', nil
		case string:
			return '"', nil
		case float64:
			if !math.IsNaN(value) && !math.IsInf(value, 0) {
				return '0', nil
			}
		case map[string]interface{}:
			if value == nil {
				return 'n', nil
			}
			for _, item := range value {
				if _, err := jsonKind(item, depth+1); err != nil {
					return 0, err
				}
			}
			return '{', nil
		case []interface{}:
			if value == nil {
				return 'n', nil
			}
			for _, item := range value {
				if _, err := jsonKind(item, depth+1); err != nil {
					return 0, err
				}
			}
			return '[', nil
		}
	}
	text, err := marshalResult(value)
	if err != nil {
		return 0, err
	}
	if depth+jsonDepth(text) > maxJSONDepth {
		return 0, fmt.Errorf("nested more than %d levels deep", maxJSONDepth)
	}
	return text[0], nil
}

// marshalResult is json.Marshal for a value of the application, whose
// MarshalJSON may call a library scalar: its scalarError is then a panic of the
// application, and leaves as the error alone.
func marshalResult(value interface{}) ([]byte, error) {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(scalarError); ok {
				r = err.err
			}
			panic(r)
		}
	}()
	return json.Marshal(value)
}

// jsonDepth returns how deep the lists and objects of a valid JSON text are
// nested.
func jsonDepth(text []byte) int {
	depth, deepest, inString := 0, 0, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case inString && c == '\\':
			i++
		case c == '"':
			inString = !inString
		case inString:
		case c == '{' || c == '[':
			depth++
			deepest = max(deepest, depth)
		case c == '}' || c == ']':
			depth--
		}
	}
	return deepest
}

// literalFromJSON returns the literal of a default value of a JSON scalar.
// With check, it returns nil when there is none: a value without JSON, or an
// object with a key that is not a GraphQL name. Without check, it returns a
// node that prints as a text to compare, which may not be valid GraphQL.
func literalFromJSON(scalar *Scalar, value interface{}, check bool) ast.Value {
	var text []byte
	var err error
	if panicked := catchPanic(func() { text, err = json.Marshal(value) }); panicked != nil {
		err = panicked
	}
	if check && (err != nil || catchPanic(func() { scalar.Serialize(value) }) != nil) {
		return nil
	}
	if err != nil {
		return ast.NewEnumValue(&ast.EnumValue{Value: err.Error()})
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber()
	var decoded interface{}
	_ = decoder.Decode(&decoded) // json.Marshal wrote it
	return literalFromDecodedJSON(decoded, check)
}

func literalFromDecodedJSON(value interface{}, check bool) ast.Value {
	switch value := value.(type) {
	case bool:
		return ast.NewBooleanValue(&ast.BooleanValue{Value: value})
	case string:
		return ast.NewStringValue(&ast.StringValue{Value: value})
	case json.Number:
		if _, err := value.Float64(); err != nil && check {
			return nil
		}
		if strings.ContainsAny(string(value), ".eE") {
			return ast.NewFloatValue(&ast.FloatValue{Value: string(value)})
		}
		return ast.NewIntValue(&ast.IntValue{Value: string(value)})
	case []interface{}:
		items := make([]ast.Value, len(value))
		for i, item := range value {
			if items[i] = literalFromDecodedJSON(item, check); items[i] == nil {
				return nil
			}
		}
		return ast.NewListValue(&ast.ListValue{Values: items})
	case map[string]interface{}:
		fields := make([]*ast.ObjectField, 0, len(value))
		for _, name := range slices.Sorted(maps.Keys(value)) {
			item := literalFromDecodedJSON(value[name], check)
			if item == nil {
				return nil
			}
			if !NameRegExp.MatchString(name) {
				if check {
					return nil
				}
				name = strconv.Quote(name)
			}
			fields = append(fields, ast.NewObjectField(&ast.ObjectField{
				Name:  ast.NewName(&ast.Name{Value: name}),
				Value: item,
			}))
		}
		return ast.NewObjectValue(&ast.ObjectValue{Fields: fields})
	}
	return ast.NewNullValue(nil)
}

var errJSONLiteral = errors.New("not a JSON value")

// parseJSONLiteral returns nil for a literal that is not JSON, and panics for
// one that contains a variable, so that the error says why.
func parseJSONLiteral(name string, valueAST ast.Value) interface{} {
	value, err := jsonFromLiteral(name, valueAST)
	if err != nil {
		return nil
	}
	return value
}

func jsonFromLiteral(name string, valueAST ast.Value) (interface{}, error) {
	switch valueAST := valueAST.(type) {
	case *ast.NullValue:
		return nil, nil
	case *ast.StringValue:
		return valueAST.Value, nil
	case *ast.BooleanValue:
		return valueAST.Value, nil
	case *ast.IntValue:
		return strconv.ParseFloat(valueAST.Value, 64)
	case *ast.FloatValue:
		return strconv.ParseFloat(valueAST.Value, 64)
	case *ast.ListValue:
		list := make([]interface{}, len(valueAST.Values))
		for i, item := range valueAST.Values {
			value, err := jsonFromLiteral(name, item)
			if err != nil {
				return nil, err
			}
			list[i] = value
		}
		return list, nil
	case *ast.ObjectValue:
		object := make(map[string]interface{}, len(valueAST.Fields))
		for _, field := range valueAST.Fields {
			if field == nil || field.Name == nil {
				return nil, errJSONLiteral
			}
			value, err := jsonFromLiteral(name, field.Value)
			if err != nil {
				return nil, err
			}
			object[field.Name.Value] = value
		}
		return object, nil
	case *ast.Variable:
		if valueAST == nil || valueAST.Name == nil {
			return nil, errJSONLiteral
		}
		panic(scalarError{fmt.Errorf("a %s literal cannot contain variables, such as $%s; send the whole value as one variable", name, valueAST.Name.Value)})
	}
	return nil, errJSONLiteral
}
