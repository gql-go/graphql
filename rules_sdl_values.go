package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

func sdlInputLiteralsRule(context *ValidationContext) *ValidationRuleInstance {
	var builder *sdlSchemaBuilder
	var directives map[string]map[string]Input
	check := func(node ast.Value, typeNode ast.Type, typ Input, label string) {
		if node == nil || context.aborted {
			return
		}
		if typ == nil {
			typ = builder.resolveType(typeNode)
		}
		if !IsInputType(typ) {
			return
		}
		if _, err := builder.literal(node, typ); err != nil {
			reportError(context, fmt.Sprintf("%s: %v.", label, err), []ast.Node{node})
		}
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.InputValueDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				field := p.Node.(*ast.InputValueDefinition)
				if field.DefaultValue != nil {
					if builder == nil {
						builder, directives = sdlLiteralTypes(context)
					}
					check(field.DefaultValue, field.Type, nil, "Invalid default value for "+sdlName(field.Name))
				}
				return visitor.ActionNoChange, nil
			}},
			kinds.Directive: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				directive := p.Node.(*ast.Directive)
				if len(directive.Arguments) == 0 {
					return visitor.ActionNoChange, nil
				}
				if builder == nil {
					builder, directives = sdlLiteralTypes(context)
				}
				name := sdlName(directive.Name)
				for _, argument := range directive.Arguments {
					argName := sdlName(argument.Name)
					if typ := directives[name][argName]; typ != nil {
						check(argument.Value, nil, typ, fmt.Sprintf(`Invalid value for directive "@%s" argument "%s"`, name, argName))
					}
					if context.aborted {
						break
					}
				}
				return visitor.ActionNoChange, nil
			}},
		},
	}}
}

func sdlLiteralTypes(context *ValidationContext) (*sdlSchemaBuilder, map[string]map[string]Input) {
	builder := newSDLSchemaBuilder()
	builder.oneOfExtensions = map[string]bool{}
	directives := map[string]map[string]Input{}
	if schema := context.Schema(); schema != nil {
		for name, typ := range schema.TypeMap() {
			builder.types[name] = typ
			if input, ok := typ.(*InputObject); ok {
				fields := make(InputObjectConfigFieldMap, len(input.Fields()))
				for fieldName, field := range input.Fields() {
					fields[fieldName] = &InputObjectFieldConfig{Type: field.Type, DefaultValue: field.DefaultValue, hasNullDefault: field.hasNullDefault}
				}
				builder.inputFields[name] = fields
			}
		}
	}
	var inputs []*ast.InputObjectDefinition
	var inputExtensions []*ast.InputObjectDefinition
	var directiveDefinitions []*ast.DirectiveDefinition
	for _, definition := range context.Document().Definitions {
		switch definition := definition.(type) {
		case *ast.ScalarDefinition:
			if name := sdlName(definition.Name); name != "" && builder.types[name] == nil {
				// The SDL declaration does not specify literal coercion.
				builder.types[name] = NewScalar(ScalarConfig{
					Name: name, Serialize: sdlSerializeScalar,
					ParseValue:   func(value interface{}) interface{} { return value },
					ParseLiteral: func(value ast.Value) interface{} { return value },
				})
			}
		case *ast.EnumDefinition:
			if name := sdlName(definition.Name); name != "" && builder.types[name] == nil {
				builder.types[name] = builder.declare(definition, BuildSchemaOptions{})
			}
		case *ast.InputObjectDefinition:
			if name := sdlName(definition.Name); name != "" && builder.types[name] == nil {
				builder.types[name] = builder.declare(definition, BuildSchemaOptions{})
				inputs = append(inputs, definition)
			}
		case *ast.TypeSystemExtension:
			if input, ok := definition.TypeSystemDefinition.(*ast.InputObjectDefinition); ok {
				inputExtensions = append(inputExtensions, input)
				if sdlDirective(input.Directives, "oneOf") != nil {
					builder.oneOfExtensions[sdlName(input.Name)] = true
				}
			}
		case *ast.DirectiveDefinition:
			directiveDefinitions = append(directiveDefinitions, definition)
		}
	}
	for _, definition := range inputs {
		// Type position errors come from sdlKnownTypesRule.
		_ = builder.defineInputFields(definition)
	}
	for _, definition := range inputExtensions {
		name := sdlName(definition.Name)
		if _, ok := builder.types[name].(*InputObject); ok {
			_ = builder.defineInputFields(definition)
		}
	}
	for _, definition := range directiveDefinitions {
		name := sdlName(definition.Name)
		if schema := context.Schema(); schema != nil && schema.Directive(name) != nil {
			continue
		}
		args := make(map[string]Input, len(definition.Arguments))
		for _, arg := range definition.Arguments {
			typ := builder.resolveType(arg.Type)
			if IsInputType(typ) {
				args[sdlName(arg.Name)] = typ
			}
		}
		directives[name] = args
	}
	return builder, directives
}
