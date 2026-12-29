package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// sdlInputLiteralsRule checks the default values and the arguments of
// directives against their types, which it builds from the document. A document
// with a node without a name cannot be built, so it reports those nodes instead.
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
			kinds.Document: {Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
				if reportNodesWithoutName(context) {
					return visitor.ActionSkip, nil
				}
				return visitor.ActionNoChange, nil
			}},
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

// reportNodesWithoutName reports each node of the document that has to have a
// name and does not, up to the limit of errors, and whether the types cannot be
// built. The parser always sets the name, so only a document built or edited in
// Go lacks one.
func reportNodesWithoutName(context *ValidationContext) (found bool) {
	report := func(node ast.Node, name *ast.Name) {
		if name == nil {
			found = true
			reportError(context, node.GetKind()+" has no name.", []ast.Node{node})
		}
	}
	visitor.Visit(context.Document(), &visitor.VisitorOptions{
		ShareAncestors: true,
		Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
			if context.aborted {
				return visitor.ActionBreak, nil
			}
			switch node := p.Node.(type) {
			case sdlNamedDefinition:
				report(node, node.GetName())
			case *ast.DirectiveDefinition:
				report(node, node.Name)
				for _, location := range node.Locations {
					if context.aborted {
						break
					}
					if location == nil {
						found = true
						reportError(context, fmt.Sprintf(`Directive "@%s" has a location without a name.`, sdlName(node.Name)), []ast.Node{node})
					}
				}
			case *ast.FieldDefinition:
				report(node, node.Name)
			case *ast.InputValueDefinition:
				report(node, node.Name)
			case *ast.EnumValueDefinition:
				report(node, node.Name)
			case *ast.Named:
				report(node, node.Name)
			case *ast.Directive:
				report(node, node.Name)
			case *ast.Argument:
				report(node, node.Name)
			case *ast.ObjectField:
				report(node, node.Name)
			}
			return visitor.ActionNoChange, nil
		},
	}, nil)
	return found || context.aborted
}

func sdlLiteralTypes(context *ValidationContext) (*sdlSchemaBuilder, map[string]map[string]Input) {
	builder := newSDLSchemaBuilder()
	builder.validateOnly = true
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
	var enumExtensions []*ast.EnumDefinition
	var directiveDefinitions []*ast.DirectiveDefinition
	for _, definition := range context.Document().Definitions {
		switch definition := definition.(type) {
		case *ast.ScalarDefinition:
			if name := sdlName(definition.Name); name != "" && builder.types[name] == nil {
				// The SDL declaration does not specify literal coercion.
				builder.types[name] = NewScalar(ScalarConfig{
					Name:         name,
					Serialize:    sdlSerializeScalar,
					ParseValue:   sdlSerializeScalar,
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
			switch ext := definition.TypeSystemDefinition.(type) {
			case *ast.InputObjectDefinition:
				inputExtensions = append(inputExtensions, ext)
				if sdlDirective(ext.Directives, "oneOf") != nil {
					builder.oneOfExtensions[sdlName(ext.Name)] = true
				}
			case *ast.EnumDefinition:
				enumExtensions = append(enumExtensions, ext)
			}
		case *ast.DirectiveDefinition:
			directiveDefinitions = append(directiveDefinitions, definition)
		}
	}
	if len(enumExtensions) > 0 {
		mergedEnums := make(map[string]EnumValueConfigMap)
		for _, definition := range enumExtensions {
			name := sdlName(definition.Name)
			values := mergedEnums[name]
			if values == nil {
				existing, ok := builder.types[name].(*Enum)
				if !ok {
					continue
				}
				values = EnumValueConfigMap{}
				for _, value := range existing.Values() {
					values[value.Name] = &EnumValueConfig{Value: value.Value}
				}
				mergedEnums[name] = values
			}
			for _, value := range definition.Values {
				valueName := value.Name.Value
				values[valueName] = &EnumValueConfig{Value: valueName}
			}
		}
		for name, values := range mergedEnums {
			builder.types[name] = NewEnum(EnumConfig{Name: name, Values: values})
		}
		for _, fields := range builder.inputFields {
			for _, field := range fields {
				field.Type = builder.rebindInputType(field.Type)
			}
		}
	}
	for _, definition := range inputs {
		// Type position errors come from sdlKnownTypesRule.
		_ = builder.defineInputFields(definition, false)
	}
	for _, definition := range inputExtensions {
		name := sdlName(definition.Name)
		if _, ok := builder.types[name].(*InputObject); ok {
			_ = builder.defineInputFields(definition, false)
		}
	}
	existingDirectives := SpecifiedDirectives
	if schema := context.Schema(); schema != nil {
		existingDirectives = schema.Directives()
	}
	for _, directive := range existingDirectives {
		args := make(map[string]Input, len(directive.Args))
		for _, arg := range directive.Args {
			args[arg.Name()] = builder.rebindInputType(arg.Type)
		}
		directives[directive.Name] = args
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

func (b *sdlSchemaBuilder) rebindInputType(typ Input) Input {
	switch typ := typ.(type) {
	case *NonNull:
		return NewNonNull(b.rebindInputType(typ.OfType))
	case *List:
		return NewList(b.rebindInputType(typ.OfType))
	default:
		if updated := b.types[typ.Name()]; IsInputType(updated) {
			return updated
		}
		return typ
	}
}
