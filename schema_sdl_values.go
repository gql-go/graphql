package graphql

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/gql-go/graphql/language/ast"
)

func (b *sdlSchemaBuilder) defineInputFields(definition *ast.InputObjectDefinition, stopOnError bool) error {
	name := definition.Name.Value
	fields := b.inputFields[name]
	defaults := b.defaults[name]
	if defaults == nil {
		defaults = map[string]*sdlInputDefault{}
		b.defaults[name] = defaults
	}
	for _, field := range definition.Fields {
		fieldName := field.Name.Value
		typ := b.resolveType(field.Type)
		if !IsInputType(typ) {
			if stopOnError {
				return fmt.Errorf("%s.%s must have an input type, got %s", name, fieldName, sdlTypeName(field.Type))
			}
			continue
		}
		if field.DefaultValue != nil {
			if b.isOneOf(b.types[name].(*InputObject)) {
				if stopOnError {
					return fmt.Errorf("OneOf input field %s.%s cannot have a default value", name, fieldName)
				}
			} else {
				defaults[fieldName] = &sdlInputDefault{field: field}
			}
		}
		reason, deprecation := sdlDeprecation(field.Directives)
		fields[fieldName] = &InputObjectFieldConfig{
			Type: typ, Description: sdlDescription(field.Description), DeprecationReason: reason, sdlDeprecation: deprecation,
		}
		_, fields[fieldName].hasNullDefault = field.DefaultValue.(*ast.NullValue)
	}
	return nil
}

func (b *sdlSchemaBuilder) defineInputDefaults(definition *ast.InputObjectDefinition) error {
	name := definition.Name.Value
	for _, field := range definition.Fields {
		fieldName := field.Name.Value
		if b.defaults[name][fieldName] == nil {
			continue
		}
		value, err := b.inputDefault(name, fieldName)
		if err != nil {
			return err
		}
		b.inputFields[name][fieldName].DefaultValue = value
	}
	return nil
}

func (b *sdlSchemaBuilder) inputDefault(typeName, fieldName string) (interface{}, error) {
	def := b.defaults[typeName][fieldName]
	if def.complete {
		return def.value, nil
	}
	if def.visiting {
		return nil, fmt.Errorf("input field %s.%s has a circular default value", typeName, fieldName)
	}
	def.visiting = true
	defer func() { def.visiting = false }()
	value, err := b.literal(def.field.DefaultValue, b.inputFields[typeName][fieldName].Type)
	if err != nil {
		return nil, fmt.Errorf("default value of %s.%s: %w", typeName, fieldName, err)
	}
	def.value, def.complete = value, true
	return value, nil
}

func (b *sdlSchemaBuilder) arguments(coordinate string, definitions []*ast.InputValueDefinition) (FieldConfigArgument, error) {
	args := make(FieldConfigArgument, len(definitions))
	for _, definition := range definitions {
		name := definition.Name.Value
		typ := b.resolveType(definition.Type)
		if !IsInputType(typ) {
			return nil, fmt.Errorf("%s(%s:) must have an input type, got %s", coordinate, name, sdlTypeName(definition.Type))
		}
		var value interface{}
		if definition.DefaultValue != nil {
			var err error
			value, err = b.literal(definition.DefaultValue, typ)
			if err != nil {
				return nil, fmt.Errorf("default value of %s(%s:): %w", coordinate, name, err)
			}
		}
		reason, deprecation := sdlDeprecation(definition.Directives)
		args[name] = &ArgumentConfig{
			Type: typ, DefaultValue: value, Description: sdlDescription(definition.Description),
			DeprecationReason: reason, sdlDeprecation: deprecation,
		}
		_, args[name].hasNullDefault = definition.DefaultValue.(*ast.NullValue)
	}
	return args, nil
}

func (b *sdlSchemaBuilder) literal(node ast.Value, typ Input) (interface{}, error) {
	if nonNull, ok := typ.(*NonNull); ok {
		if _, null := node.(*ast.NullValue); null {
			return nil, fmt.Errorf("expected %s, found null", typ)
		}
		return b.literal(node, nonNull.OfType)
	}
	if _, null := node.(*ast.NullValue); null {
		return nil, nil
	}
	var value interface{}
	switch typ := typ.(type) {
	case *List:
		nodes := []ast.Value{node}
		if list, ok := node.(*ast.ListValue); ok {
			nodes = list.Values
		}
		values := make([]interface{}, len(nodes))
		for i, item := range nodes {
			parsed, err := b.literal(item, typ.OfType)
			if err != nil {
				return nil, err
			}
			values[i] = parsed
		}
		return values, nil
	case *InputObject:
		if object, ok := node.(*ast.ObjectValue); ok {
			return b.objectLiteral(object, typ)
		}
	case *Scalar:
		if err := catchPanic(func() { value = typ.ParseLiteral(node) }); err != nil {
			return nil, err
		}
	case *Enum:
		value = typ.ParseLiteral(node)
	}
	if isNullish(value) {
		return nil, fmt.Errorf("expected a literal of type %s, got %s", typ, node.GetKind())
	}
	return value, nil
}

func (b *sdlSchemaBuilder) objectLiteral(node *ast.ObjectValue, typ *InputObject) (interface{}, error) {
	name := typ.Name()
	fields := b.inputFields[name]
	oneOf := b.isOneOf(typ)
	if oneOf && len(node.Fields) != 1 {
		return nil, fmt.Errorf("oneOf input object %s requires one field", name)
	}
	value := make(map[string]interface{}, len(node.Fields))
	for _, field := range node.Fields {
		key := field.Name.Value
		config := fields[key]
		if config == nil {
			return nil, fmt.Errorf("unknown input field %s.%s", name, key)
		}
		item, err := b.literal(field.Value, config.Type)
		if err != nil {
			return nil, err
		}
		if oneOf && isNullish(item) {
			return nil, fmt.Errorf("oneOf input field %s.%s must not be null", name, key)
		}
		value[key] = item
	}
	if b.validateOnly {
		unchecked, ok := b.uncheckedDefaults[name]
		if !ok {
			unchecked = slices.Sorted(maps.Keys(b.defaults[name]))
			b.uncheckedDefaults[name] = unchecked
		}
		if len(unchecked) > 0 {
			var remaining []string
			for i, key := range unchecked {
				if _, given := value[key]; given {
					remaining = append(remaining, key)
					continue
				}
				if _, err := b.inputDefault(name, key); err != nil {
					b.uncheckedDefaults[name] = append(remaining, unchecked[i:]...)
					return nil, err
				}
			}
			b.uncheckedDefaults[name] = remaining
		}
		for _, key := range b.requiredInputFields(name) {
			if _, given := value[key]; !given {
				return nil, fmt.Errorf("required input field %s.%s was not provided", name, key)
			}
		}
		return value, nil
	}
	for _, key := range b.checkInputFields(name) {
		if _, given := value[key]; given {
			continue
		}
		if b.defaults[name][key] != nil {
			item, err := b.inputDefault(name, key)
			if err != nil {
				return nil, err
			}
			value[key] = item
		} else {
			return nil, fmt.Errorf("required input field %s.%s was not provided", name, key)
		}
	}
	return value, nil
}

func (b *sdlSchemaBuilder) requiredInputFields(name string) []string {
	if cached, ok := b.inputRequiredFields[name]; ok {
		return cached
	}
	var keys []string
	defaults := b.defaults[name]
	for key, field := range b.inputFields[name] {
		if defaults[key] != nil || field.DefaultValue != nil || field.hasNullDefault {
			continue
		}
		if _, required := field.Type.(*NonNull); required {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	b.inputRequiredFields[name] = keys
	return keys
}

func (b *sdlSchemaBuilder) checkInputFields(name string) []string {
	if cached, ok := b.inputCheckFields[name]; ok {
		return cached
	}
	var keys []string
	defaults := b.defaults[name]
	for key, field := range b.inputFields[name] {
		_, required := field.Type.(*NonNull)
		if required || defaults[key] != nil {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	b.inputCheckFields[name] = keys
	return keys
}

func (b *sdlSchemaBuilder) isOneOf(typ *InputObject) bool {
	return typ.IsOneOf() || b.oneOfExtensions[typ.Name()]
}

func sdlUntypedValue(node ast.Value) interface{} {
	switch node := node.(type) {
	case *ast.StringValue:
		return node.Value
	case *ast.BooleanValue:
		return node.Value
	case *ast.EnumValue:
		return node.Value
	case *ast.IntValue:
		if integer, err := strconv.Atoi(node.Value); err == nil {
			return integer
		}
		return node.Value
	case *ast.FloatValue:
		if number, err := strconv.ParseFloat(node.Value, 64); err == nil {
			return number
		}
		return nil
	case *ast.ListValue:
		values := make([]interface{}, len(node.Values))
		for i, value := range node.Values {
			values[i] = sdlUntypedValue(value)
		}
		return values
	case *ast.ObjectValue:
		fields := make(map[string]interface{}, len(node.Fields))
		for _, field := range node.Fields {
			fields[field.Name.Value] = sdlUntypedValue(field.Value)
		}
		return fields
	default:
		return nil
	}
}
