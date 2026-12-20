package graphql

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

// PrintSchema returns a schema as SDL. It includes user-defined types and
// directive definitions and omits introspection types, specified scalars,
// and unchanged specified directives. Types and fields are ordered by name.
func PrintSchema(schema Schema) string {
	definitions := make([]ast.Node, 0, len(schema.TypeMap()))
	if root := printSchemaRootDefinition(schema); root != nil {
		definitions = append(definitions, root)
	}
	directives := slices.Clone(schema.Directives())
	slices.SortFunc(directives, func(a, b *Directive) int { return strings.Compare(a.Name, b.Name) })
	for _, directive := range directives {
		if slices.Contains(SpecifiedDirectives, directive) {
			continue
		}
		locations := make([]*ast.Name, 0, len(directive.Locations))
		for _, location := range directive.Locations {
			locations = append(locations, schemaASTName(location))
		}
		definitions = append(definitions, ast.NewDirectiveDefinition(&ast.DirectiveDefinition{
			Name: schemaASTName(directive.Name), Description: schemaASTDescription(directive.Description),
			Arguments: printSchemaArguments(directive.Args), Locations: locations, Repeatable: directive.IsRepeatable,
		}))
	}
	types := schema.TypeMap()
	for _, name := range slices.Sorted(maps.Keys(types)) {
		if strings.HasPrefix(name, "__") || isSpecifiedScalarName(name) {
			continue
		}
		if definition := printSchemaType(types[name]); definition != nil {
			definitions = append(definitions, definition)
		}
	}
	output, _ := printer.Print(ast.NewDocument(&ast.Document{Definitions: definitions})).(string)
	return strings.TrimSuffix(output, "\n")
}

func printSchemaRootDefinition(schema Schema) *ast.SchemaDefinition {
	roots := []struct {
		operation   string
		defaultName string
		typ         *Object
	}{
		{ast.OperationTypeQuery, "Query", schema.QueryType()},
		{ast.OperationTypeMutation, "Mutation", schema.MutationType()},
		{ast.OperationTypeSubscription, "Subscription", schema.SubscriptionType()},
	}
	needsDefinition := schema.Description() != ""
	var operations []*ast.OperationTypeDefinition
	for _, root := range roots {
		if root.typ == nil {
			// An ordinary type with a conventional name must stay ordinary
			// when the printed SDL is built again.
			needsDefinition = needsDefinition || schema.Type(root.defaultName) != nil
			continue
		}
		needsDefinition = needsDefinition || root.typ.Name() != root.defaultName
		operations = append(operations, ast.NewOperationTypeDefinition(&ast.OperationTypeDefinition{
			Operation: root.operation, Type: schemaASTNamed(root.typ.Name()),
		}))
	}
	if !needsDefinition {
		return nil
	}
	return ast.NewSchemaDefinition(&ast.SchemaDefinition{
		Description: schemaASTDescription(schema.Description()), OperationTypes: operations,
	})
}

func printSchemaType(typ Type) ast.Node {
	name := schemaASTName(typ.Name())
	description := schemaASTDescription(typ.Description())
	switch typ := typ.(type) {
	case *Scalar:
		var directives []*ast.Directive
		if url := typ.SpecifiedByURL(); url != "" {
			directives = []*ast.Directive{schemaASTDirective("specifiedBy", "url", ast.NewStringValue(&ast.StringValue{Value: url}))}
		}
		return ast.NewScalarDefinition(&ast.ScalarDefinition{Name: name, Description: description, Directives: directives})
	case *Object:
		return ast.NewObjectDefinition(&ast.ObjectDefinition{
			Name: name, Description: description, Interfaces: schemaASTNamedTypes(typ.Interfaces()), Fields: printSchemaFields(typ.Fields()),
		})
	case *Interface:
		return ast.NewInterfaceDefinition(&ast.InterfaceDefinition{
			Name: name, Description: description, Interfaces: schemaASTNamedTypes(typ.Interfaces()), Fields: printSchemaFields(typ.Fields()),
		})
	case *Union:
		return ast.NewUnionDefinition(&ast.UnionDefinition{
			Name: name, Description: description, Types: schemaASTNamedTypes(typ.Types()),
		})
	case *Enum:
		values := make([]*ast.EnumValueDefinition, 0, len(typ.Values()))
		for _, value := range typ.Values() {
			values = append(values, ast.NewEnumValueDefinition(&ast.EnumValueDefinition{
				Name: schemaASTName(value.Name), Description: schemaASTDescription(value.Description),
				Directives: printSchemaDeprecation(value.DeprecationReason, value.sdlDeprecation),
			}))
		}
		return ast.NewEnumDefinition(&ast.EnumDefinition{Name: name, Description: description, Values: values})
	case *InputObject:
		var directives []*ast.Directive
		if typ.IsOneOf() {
			directives = []*ast.Directive{schemaASTDirective("oneOf", "", nil)}
		}
		fields := typ.Fields()
		input := make([]*ast.InputValueDefinition, 0, len(fields))
		for _, fieldName := range slices.Sorted(maps.Keys(fields)) {
			field := fields[fieldName]
			input = append(input, printSchemaInputValue(fieldName, field.Description(), field.Type,
				field.DefaultValue, field.hasNullDefault, field.DeprecationReason, field.sdlDeprecation))
		}
		return ast.NewInputObjectDefinition(&ast.InputObjectDefinition{
			Name: name, Description: description, Directives: directives, Fields: input,
		})
	default:
		return nil
	}
}

func printSchemaFields(fields FieldDefinitionMap) []*ast.FieldDefinition {
	definitions := make([]*ast.FieldDefinition, 0, len(fields))
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		field := fields[name]
		definitions = append(definitions, ast.NewFieldDefinition(&ast.FieldDefinition{
			Name: schemaASTName(name), Description: schemaASTDescription(field.Description),
			Type: schemaASTType(field.Type), Arguments: printSchemaArguments(field.Args),
			Directives: printSchemaDeprecation(field.DeprecationReason, field.sdlDeprecation),
		}))
	}
	return definitions
}

func printSchemaArguments(args []*Argument) []*ast.InputValueDefinition {
	definitions := make([]*ast.InputValueDefinition, 0, len(args))
	for _, arg := range args {
		definitions = append(definitions, printSchemaInputValue(arg.Name(), arg.Description(), arg.Type,
			arg.DefaultValue, arg.hasNullDefault, arg.DeprecationReason, arg.sdlDeprecation))
	}
	return definitions
}

func printSchemaInputValue(name, description string, typ Input, value interface{}, nullDefault bool, reason string, deprecation sdlDeprecationKind) *ast.InputValueDefinition {
	valueAST := astFromValueWithCompoundScalars(value, typ, true)
	if valueAST == nil && nullDefault {
		valueAST = ast.NewNullValue(nil)
	}
	return ast.NewInputValueDefinition(&ast.InputValueDefinition{
		Name: schemaASTName(name), Description: schemaASTDescription(description), Type: schemaASTType(typ),
		DefaultValue: valueAST, Directives: printSchemaDeprecation(reason, deprecation),
	})
}

func printSchemaDeprecation(reason string, deprecation sdlDeprecationKind) []*ast.Directive {
	if !deprecation.isDeprecated(reason) {
		return nil
	}
	switch deprecation.reason(reason) {
	case DefaultDeprecationReason:
		return []*ast.Directive{schemaASTDirective("deprecated", "", nil)}
	case nil:
		return []*ast.Directive{schemaASTDirective("deprecated", "reason", ast.NewNullValue(nil))}
	default:
		return []*ast.Directive{schemaASTDirective("deprecated", "reason", ast.NewStringValue(&ast.StringValue{Value: reason}))}
	}
}

func schemaASTDirective(name, argument string, value ast.Value) *ast.Directive {
	directive := ast.Directive{Name: schemaASTName(name)}
	if argument != "" {
		directive.Arguments = []*ast.Argument{ast.NewArgument(&ast.Argument{Name: schemaASTName(argument), Value: value})}
	}
	return ast.NewDirective(&directive)
}

func schemaASTDescription(description string) *ast.StringValue {
	if description == "" {
		return nil
	}
	return ast.NewStringValue(&ast.StringValue{Value: description})
}

func schemaASTNamed(name string) *ast.Named {
	return ast.NewNamed(&ast.Named{Name: schemaASTName(name)})
}

func schemaASTName(name string) *ast.Name {
	return ast.NewName(&ast.Name{Value: name})
}

func schemaASTNamedTypes[T interface{ Name() string }](types []T) []*ast.Named {
	result := make([]*ast.Named, 0, len(types))
	for _, typ := range types {
		result = append(result, schemaASTNamed(typ.Name()))
	}
	return result
}

func schemaASTType(typ Type) ast.Type {
	switch typ := typ.(type) {
	case *NonNull:
		return ast.NewNonNull(&ast.NonNull{Type: schemaASTType(typ.OfType)})
	case *List:
		return ast.NewList(&ast.List{Type: schemaASTType(typ.OfType)})
	default:
		return schemaASTNamed(typ.Name())
	}
}

type schemaScalarVisit struct {
	pointer uintptr
	length  int
	kind    reflect.Kind
}

func schemaASTCompoundScalar(value reflect.Value, path map[schemaScalarVisit]bool) ast.Value {
	if value.IsValid() && value.Kind() == reflect.Pointer && !value.IsNil() {
		value = value.Elem()
	}
	if value.Kind() == reflect.Map || value.Kind() == reflect.Slice {
		key := schemaScalarVisit{uintptr(value.UnsafePointer()), value.Len(), value.Kind()}
		if path[key] {
			return ast.NewNullValue(nil)
		}
		if path == nil {
			path = map[schemaScalarVisit]bool{}
		}
		path[key] = true
		defer delete(path, key)
	}
	switch value.Kind() {
	case reflect.Map:
		if value.Type().Key().Kind() != reflect.String {
			return nil
		}
		keys := value.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
		fields := make([]*ast.ObjectField, 0, len(keys))
		for _, key := range keys {
			if assertValidName(key.String()) != nil {
				return nil
			}
			fields = append(fields, ast.NewObjectField(&ast.ObjectField{
				Name: schemaASTName(key.String()), Value: schemaASTScalarItem(value.MapIndex(key).Interface(), path),
			}))
		}
		return ast.NewObjectValue(&ast.ObjectValue{Fields: fields})
	case reflect.Slice, reflect.Array:
		items := make([]ast.Value, 0, value.Len())
		for i := 0; i < value.Len(); i++ {
			items = append(items, schemaASTScalarItem(value.Index(i).Interface(), path))
		}
		return ast.NewListValue(&ast.ListValue{Values: items})
	default:
		return nil
	}
}

func schemaASTScalarItem(value interface{}, path map[schemaScalarVisit]bool) ast.Value {
	if isNullish(value) {
		return ast.NewNullValue(nil)
	}
	if node := schemaASTCompoundScalar(reflect.ValueOf(value), path); node != nil {
		return node
	}
	if node := schemaASTScalarFloat(reflect.ValueOf(value)); node != nil {
		return node
	}
	return astFromValue(value, nil)
}

func schemaASTScalarFloat(value reflect.Value) ast.Value {
	if value.IsValid() && value.Kind() == reflect.Pointer && !value.IsNil() {
		value = value.Elem()
	}
	if value.Kind() != reflect.Float32 && value.Kind() != reflect.Float64 {
		return nil
	}
	if math.IsNaN(value.Float()) || math.IsInf(value.Float(), 0) {
		return ast.NewNullValue(nil)
	}
	text := strconv.FormatFloat(value.Float(), 'g', -1, value.Type().Bits())
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return ast.NewFloatValue(&ast.FloatValue{Value: text})
}
