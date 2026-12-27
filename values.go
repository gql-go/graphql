package graphql

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/printer"
)

// Prepares an object map of variableValues of the correct type based on the
// provided variable definitions and arbitrary input. If the input cannot be
// parsed to match the variable definitions, a GraphQLError will be returned.
func getVariableValues(
	schema Schema,
	definitionASTs []*ast.VariableDefinition,
	inputs map[string]interface{}) (map[string]interface{}, error) {
	values := map[string]interface{}{}
	for _, defAST := range definitionASTs {
		if defAST == nil || defAST.Variable == nil || defAST.Variable.Name == nil {
			continue
		}
		varName := defAST.Variable.Name.Value
		if varValue, err := getVariableValue(schema, defAST, inputs[varName]); err != nil {
			return values, err
		} else {
			values[varName] = varValue
		}
	}
	return values, nil
}

// Prepares an object map of argument values given a list of argument
// definitions and list of argument AST nodes.
func getArgumentValues(
	argDefs []*Argument, argASTs []*ast.Argument,
	variableValues map[string]interface{}) map[string]interface{} {

	argASTMap := map[string]*ast.Argument{}
	for _, argAST := range argASTs {
		if argAST.Name != nil {
			argASTMap[argAST.Name.Value] = argAST
		}
	}
	results := map[string]interface{}{}
	for _, argDef := range argDefs {
		var (
			tmp   interface{}
			value ast.Value
		)
		if tmpValue, ok := argASTMap[argDef.PrivateName]; ok {
			value = tmpValue.Value
		}
		if tmp = valueFromAST(value, argDef.Type, variableValues); isNullish(tmp) {
			tmp = argDef.DefaultValue
		}
		if !isNullish(tmp) {
			results[argDef.PrivateName] = tmp
		}
	}
	return results
}

// Given a variable definition, and any value of input, return a value which
// adheres to the variable definition, or throw an error.
func getVariableValue(schema Schema, definitionAST *ast.VariableDefinition, input interface{}) (interface{}, error) {
	ttype, err := typeFromAST(schema, definitionAST.Type)
	if err != nil {
		return nil, err
	}
	variable := definitionAST.Variable

	if ttype == nil || !IsInputType(ttype) {
		return "", gqlerrors.NewError(
			fmt.Sprintf(`Variable "$%v" expected value of type `+
				`"%v" which cannot be used as an input type.`, variable.Name.Value, printer.Print(definitionAST.Type)),
			[]ast.Node{definitionAST},
			"",
			nil,
			[]int{},
			nil,
		)
	}

	isValid, messages := isValidInputValue(input, ttype)
	if isValid {
		if isNullish(input) {
			if definitionAST.DefaultValue != nil {
				return valueFromAST(definitionAST.DefaultValue, ttype, nil), nil
			}
		}
		return coerceValue(ttype, input), nil
	}
	if isNullish(input) {
		return "", gqlerrors.NewError(
			fmt.Sprintf(`Variable "$%v" of required type `+
				`"%v" was not provided.`, variable.Name.Value, printer.Print(definitionAST.Type)),
			[]ast.Node{definitionAST},
			"",
			nil,
			[]int{},
			nil,
		)
	}
	// convert input interface into string for error message
	bts, _ := json.Marshal(input)
	var (
		inputStr = string(bts)
		msg      string
	)
	if len(messages) > 0 {
		msg = "\n" + strings.Join(messages, "\n")
	}

	return "", gqlerrors.NewError(
		fmt.Sprintf(`Variable "$%v" got invalid value `+
			`%v.%v`, variable.Name.Value, inputStr, msg),
		[]ast.Node{definitionAST},
		"",
		nil,
		[]int{},
		nil,
	)
}

// Given a type and any value, return a runtime value coerced to match the type.
func coerceValue(ttype Input, value interface{}) interface{} {
	if isNullish(value) {
		return nil
	}
	switch ttype := ttype.(type) {
	case *NonNull:
		return coerceValue(ttype.OfType, value)
	case *List:
		var values = []interface{}{}
		valType := reflect.ValueOf(value)
		if valType.Kind() == reflect.Slice {
			for i := 0; i < valType.Len(); i++ {
				val := valType.Index(i).Interface()
				values = append(values, coerceValue(ttype.OfType, val))
			}
			return values
		}
		return append(values, coerceValue(ttype.OfType, value))
	case *InputObject:
		var obj = map[string]interface{}{}
		valueMap, _ := value.(map[string]interface{})
		if valueMap == nil {
			valueMap = map[string]interface{}{}
		}

		for name, field := range ttype.Fields() {
			fieldValue := coerceValue(field.Type, valueMap[name])
			if isNullish(fieldValue) {
				fieldValue = field.DefaultValue
			}
			if !isNullish(fieldValue) {
				obj[name] = fieldValue
			}
		}
		return obj
	case *Scalar:
		if parsed := ttype.ParseValue(value); !isNullish(parsed) {
			return parsed
		}
	case *Enum:
		if parsed := ttype.ParseValue(value); !isNullish(parsed) {
			return parsed
		}
	}

	return nil
}

// addOneOfInput adds the errors of a variable value of a OneOf Input Object,
// with graphql-js's messages: it must give exactly one of the object's fields,
// and that field must not be null. Unknown fields are reported apart and not
// counted.
func (m *inputMessages) addOneOfInput(ttype *InputObject, valueMap map[string]interface{}) {
	fields := ttype.Fields()
	given := ""
	count := 0
	for fieldName := range valueMap {
		if _, ok := fields[fieldName]; ok {
			given = fieldName
			count++
		}
	}
	if count != 1 {
		m.add(`Exactly one key must be specified for OneOf type "%v".`, ttype.Name())
	} else if isNullish(valueMap[given]) {
		m.add(`Field "%v" must be non-null.`, given)
	}
}

// graphql-js/src/utilities.js`
// TODO: figure out where to organize utils
// TODO: change to *Schema
func typeFromAST(schema Schema, inputTypeAST ast.Type) (Type, error) {
	switch inputTypeAST := inputTypeAST.(type) {
	case *ast.List:
		innerType, err := typeFromAST(schema, inputTypeAST.Type)
		if err != nil {
			return nil, err
		}
		return NewList(innerType), nil
	case *ast.NonNull:
		innerType, err := typeFromAST(schema, inputTypeAST.Type)
		if err != nil {
			return nil, err
		}
		return NewNonNull(innerType), nil
	case *ast.Named:
		nameValue := ""
		if inputTypeAST.Name != nil {
			nameValue = inputTypeAST.Name.Value
		}
		ttype := schema.Type(nameValue)
		return ttype, nil
	default:
		return nil, invariant(inputTypeAST.GetKind() == kinds.Named, "Must be a named type.")
	}
}

// maxInputMessages is the largest number of errors listed for one value, the
// maxCoercionErrors of graphql-js.
const maxInputMessages = 50

// inputMessages collects what is wrong with an input value. Each message starts
// with the path to the part of the value it is about, which is written only
// once the message is added, so the cost of a message is the depth of that part.
type inputMessages struct {
	path     []interface{}
	messages []string
	// full is set past maxInputMessages: the rest of the value is not checked.
	full bool

	// masked holds, by index, the messages with the text of a panic as clients
	// may see them; panicked is set when one leaves that text out.
	masked   map[int]string
	panicked bool
}

func (m *inputMessages) add(format string, args ...interface{}) {
	if m.full {
		return
	}
	if len(m.messages) == maxInputMessages {
		m.full = true
		m.messages = append(m.messages, "Too many errors, error limit reached.")
		return
	}
	m.messages = append(m.messages, m.located(format, args...))
}

// located returns a message that starts with the current path.
func (m *inputMessages) located(format string, args ...interface{}) string {
	var b strings.Builder
	for _, key := range m.path {
		if index, ok := key.(int); ok {
			fmt.Fprintf(&b, "In element #%d: ", index)
		} else {
			fmt.Fprintf(&b, `In field "%v": `, key)
		}
	}
	fmt.Fprintf(&b, format, args...)
	return b.String()
}

// addPanic adds the message of a scalar that panicked with err for a literal.
func (m *inputMessages) addPanic(name, literal string, err error) {
	m.add(`Expected type "%v", found %v; %v`, name, literal, err)
	if _, ok := err.(scalarError); ok || m.full {
		return
	}
	if m.masked == nil {
		m.masked = map[int]string{}
	}
	at := len(m.messages) - 1
	if message, ok := clientMessage(err); ok {
		m.masked[at] = m.located(`Expected type "%v", found %v; %v`, name, literal, message)
		return
	}
	m.masked[at] = m.located(`Expected type "%v", found %v.`, name, literal)
	m.panicked = true
}

// maskedMessages returns the messages as clients may see them.
func (m *inputMessages) maskedMessages() []string {
	messages := slices.Clone(m.messages)
	for i, message := range m.masked {
		messages[i] = message
	}
	return messages
}

// enter goes into the list item or input field at key, and leave back out.
func (m *inputMessages) enter(key interface{}) { m.path = append(m.path, key) }

func (m *inputMessages) leave() { m.path = m.path[:len(m.path)-1] }

// sortedFieldNames returns the keys of an input object in a stable order.
func sortedFieldNames[V any](object map[string]V) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// isValidInputValue alias isValidJSValue
// Given a value and a GraphQL type, determine if the value will be
// accepted for that type. This is primarily useful for validating the
// runtime values of query variables.
func isValidInputValue(value interface{}, ttype Input) (bool, []string) {
	var m inputMessages
	m.checkValue(value, ttype)
	return len(m.messages) == 0, m.messages
}

func (m *inputMessages) checkValue(value interface{}, ttype Input) {
	if isNullish(value) {
		if ttype, ok := ttype.(*NonNull); ok {
			if ttype.OfType.Name() != "" {
				m.add(`Expected "%v!", found null.`, ttype.OfType.Name())
			} else {
				m.add("Expected non-null value, found null.")
			}
		}
		return
	}
	switch ttype := ttype.(type) {
	case *NonNull:
		m.checkValue(value, ttype.OfType)
	case *List:
		valType := reflect.ValueOf(value)
		if valType.Kind() == reflect.Ptr {
			valType = valType.Elem()
		}
		if valType.Kind() != reflect.Slice {
			m.checkValue(value, ttype.OfType)
			return
		}
		for i := 0; i < valType.Len() && !m.full; i++ {
			m.enter(i)
			m.checkValue(valType.Index(i).Interface(), ttype.OfType)
			m.leave()
		}
	case *InputObject:
		valueMap, ok := value.(map[string]interface{})
		if !ok {
			m.add(`Expected "%v", found not an object.`, ttype.Name())
			return
		}
		fields := ttype.Fields()

		// Ensure every provided field is defined, in a stable order.
		for _, fieldName := range sortedFieldNames(valueMap) {
			if _, ok := fields[fieldName]; !ok {
				m.enter(fieldName)
				m.add("Unknown field.")
				m.leave()
			}
		}

		// Ensure every defined field is valid.
		for _, fieldName := range sortedFieldNames(fields) {
			if m.full {
				return
			}
			fieldValue, present := valueMap[fieldName]
			if !present && fields[fieldName].DefaultValue != nil {
				continue
			}
			m.enter(fieldName)
			m.checkValue(fieldValue, fields[fieldName].Type)
			m.leave()
		}
		if ttype.IsOneOf() {
			m.addOneOfInput(ttype, valueMap)
		}
	case *Scalar:
		if parsedVal := ttype.ParseValue(value); isNullish(parsedVal) {
			m.add(`Expected type "%v", found "%v".`, ttype.Name(), value)
		}
	case *Enum:
		if parsedVal := ttype.ParseValue(value); isNullish(parsedVal) {
			m.add(`Expected type "%v", found "%v".`, ttype.Name(), value)
		}
	}
}

// Returns true if a value is null, undefined, or NaN.
func isNullish(src interface{}) bool {
	if src == nil {
		return true
	}
	value := reflect.ValueOf(src)
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return true
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.String:
		// if src is ptr type and len(string)=0, it returns false
		if !value.IsValid() {
			return true
		}
	case reflect.Int:
		return math.IsNaN(float64(value.Int()))
	case reflect.Float32, reflect.Float64:
		return math.IsNaN(float64(value.Float()))
	}
	return false
}

// Returns true if src is a slice or an array
func isIterable(src interface{}) bool {
	if src == nil {
		return false
	}
	t := reflect.TypeOf(src)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t.Kind() == reflect.Slice || t.Kind() == reflect.Array
}

/**
 * Produces a value given a GraphQL Value AST.
 *
 * A GraphQL type must be provided, which will be used to interpret different
 * GraphQL Value literals.
 *
 * | GraphQL Value        | JSON Value    |
 * | -------------------- | ------------- |
 * | Input Object         | Object        |
 * | List                 | Array         |
 * | Boolean              | Boolean       |
 * | String / Enum Value  | String        |
 * | Int / Float          | Number        |
 *
 */
// catchPanic runs f and returns a panic in it as an error. Validation,
// planning and normalization call custom scalars' ParseLiteral outside field
// execution, which has no recover of its own.
func catchPanic(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	f()
	return nil
}

func valueFromAST(valueAST ast.Value, ttype Input, variables map[string]interface{}) interface{} {
	if valueAST == nil {
		return nil
	}
	if _, isNull := valueAST.(*ast.NullValue); isNull {
		return nil
	}
	// precedence: value > type
	if valueAST, ok := valueAST.(*ast.Variable); ok {
		if valueAST.Name == nil || variables == nil {
			return nil
		}
		// Note: we're not doing any checking that this variable is correct. We're
		// assuming that this query has been validated and the variable usage here
		// is of the correct type.
		return variables[valueAST.Name.Value]
	}
	switch ttype := ttype.(type) {
	case *NonNull:
		return valueFromAST(valueAST, ttype.OfType, variables)
	case *List:
		values := []interface{}{}
		if valueAST, ok := valueAST.(*ast.ListValue); ok {
			for _, itemAST := range valueAST.Values {
				values = append(values, valueFromAST(itemAST, ttype.OfType, variables))
			}
			return values
		}
		return append(values, valueFromAST(valueAST, ttype.OfType, variables))
	case *InputObject:
		var (
			ok bool
			ov *ast.ObjectValue
			of *ast.ObjectField
		)
		if ov, ok = valueAST.(*ast.ObjectValue); !ok {
			return nil
		}
		fieldASTs := map[string]*ast.ObjectField{}
		for _, of = range ov.Fields {
			if of == nil || of.Name == nil {
				continue
			}
			fieldASTs[of.Name.Value] = of
		}
		obj := map[string]interface{}{}
		for name, field := range ttype.Fields() {
			var value interface{}
			if of, ok = fieldASTs[name]; ok {
				value = valueFromAST(of.Value, field.Type, variables)
				// A non-null field gets null only from a variable that was not
				// sent, which validation allows only when the field has a default.
				if _, nonNull := field.Type.(*NonNull); nonNull && isNullish(value) {
					value = field.DefaultValue
				}
			} else {
				value = field.DefaultValue
			}
			if !isNullish(value) {
				obj[name] = value
			}
		}
		// A OneOf value that is not exactly one non-null field has no value,
		// as in graphql-js; validation rejects it before execution.
		if ttype.IsOneOf() && (len(fieldASTs) != 1 || len(obj) != 1) {
			return nil
		}
		return obj
	case *Scalar:
		return ttype.ParseLiteral(valueAST)
	case *Enum:
		return ttype.ParseLiteral(valueAST)
	}

	return nil
}

func invariant(condition bool, message string) error {
	if !condition {
		return gqlerrors.NewFormattedError(message)
	}
	return nil
}

func invariantf(condition bool, format string, a ...interface{}) error {
	if !condition {
		return gqlerrors.NewFormattedError(fmt.Sprintf(format, a...))
	}
	return nil
}
