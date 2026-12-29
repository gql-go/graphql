package graphql

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

type sdlNamedDefinition interface {
	ast.TypeDefinition
	GetName() *ast.Name
}

func sdlStandardTypes() []Type {
	return []Type{String, Boolean, Int, Float, ID, SchemaType, DirectiveType,
		TypeType, FieldType, InputValueType, EnumValueType, TypeKindEnumType, DirectiveLocationEnumType}
}

func sdlKnownTypesRule(context *ValidationContext) *ValidationRuleInstance {
	known := map[string]string{}
	for _, typ := range sdlStandardTypes() {
		known[typ.Name()] = sdlDefinitionKind(typ)
	}
	if schema := context.Schema(); schema != nil {
		for name, typ := range schema.TypeMap() {
			known[name] = sdlDefinitionKind(typ)
		}
	}
	for _, definition := range context.Document().Definitions {
		if typ, ok := definition.(sdlNamedDefinition); ok && typ.GetName() != nil {
			if known[typ.GetName().Value] == "" {
				known[typ.GetName().Value] = typ.GetKind()
			}
		}
	}
	check := func(p visitor.VisitFuncParams) (string, interface{}) {
		named := p.Node.(*ast.Named)
		if named.Name != nil && known[named.Name.Value] == "" {
			return reportError(context, fmt.Sprintf(`Unknown type "%s".`, named.Name.Value), []ast.Node{named})
		}
		return visitor.ActionNoChange, nil
	}
	checkPosition := func(typ ast.Type, location string, allowed ...string) {
		for typ != nil {
			switch node := typ.(type) {
			case *ast.List:
				typ = node.Type
			case *ast.NonNull:
				typ = node.Type
			case *ast.Named:
				name := sdlName(node.Name)
				if kind := known[name]; kind != "" && !slices.Contains(allowed, kind) {
					reportError(context, fmt.Sprintf("%s must have %s, got %s.", location, sdlPositionName(allowed), name), []ast.Node{node})
				}
				return
			default:
				return
			}
		}
	}
	checkList := func(types []*ast.Named, location, allowed string) {
		for _, typ := range types {
			if context.aborted {
				break
			}
			checkPosition(typ, location, allowed)
		}
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Named: {Kind: check},
			kinds.FieldDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				field := p.Node.(*ast.FieldDefinition)
				checkPosition(field.Type, "Field "+sdlName(field.Name), kinds.ObjectDefinition, kinds.InterfaceDefinition, kinds.UnionDefinition, kinds.EnumDefinition, kinds.ScalarDefinition)
				return visitor.ActionNoChange, nil
			}},
			kinds.InputValueDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				field := p.Node.(*ast.InputValueDefinition)
				checkPosition(field.Type, "Input "+sdlName(field.Name), kinds.InputObjectDefinition, kinds.EnumDefinition, kinds.ScalarDefinition)
				return visitor.ActionNoChange, nil
			}},
			kinds.OperationTypeDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				root := p.Node.(*ast.OperationTypeDefinition)
				checkPosition(root.Type, "Schema "+root.Operation+" root", kinds.ObjectDefinition)
				return visitor.ActionNoChange, nil
			}},
			kinds.UnionDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				union := p.Node.(*ast.UnionDefinition)
				checkList(union.Types, "Union "+sdlName(union.Name)+" member", kinds.ObjectDefinition)
				return visitor.ActionNoChange, nil
			}},
			kinds.InterfaceDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				definition := p.Node.(*ast.InterfaceDefinition)
				checkList(definition.Interfaces, "Implemented type of "+sdlName(definition.Name), kinds.InterfaceDefinition)
				return visitor.ActionNoChange, nil
			}},
			kinds.ObjectDefinition: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				definition := p.Node.(*ast.ObjectDefinition)
				checkList(definition.Interfaces, "Implemented type of "+sdlName(definition.Name), kinds.InterfaceDefinition)
				return visitor.ActionNoChange, nil
			}},
		},
	}}
}

func sdlPositionName(allowed []string) string {
	switch {
	case len(allowed) == 1 && allowed[0] == kinds.ObjectDefinition:
		return "an object type"
	case len(allowed) == 1:
		return "an interface type"
	case allowed[0] == kinds.InputObjectDefinition:
		return "an input type"
	default:
		return "an output type"
	}
}

func sdlDefinitionNamesRule(context *ValidationContext) *ValidationRuleInstance {
	definitions := map[string]sdlNamedDefinition{}
	for _, definition := range context.Document().Definitions {
		if typ, ok := definition.(sdlNamedDefinition); ok && typ.GetName() != nil {
			if _, exists := definitions[typ.GetName().Value]; !exists {
				definitions[typ.GetName().Value] = typ
			}
		}
	}
	seenSchema := false
	seenTypes := map[string]*ast.Name{}
	seenOperations := map[string]ast.Node{}
	seenMembers := map[string]map[string]*ast.Name{}
	schema := context.Schema()
	seenSchema = sdlHasSchema(schema)
	report := func(message string, nodes ...ast.Node) {
		reportError(context, message, nodes)
	}
	member := func(owner *ast.Name, name *ast.Name, label string, exists bool) {
		if owner == nil || name == nil || context.aborted {
			return
		}
		sdlReservedName(context, name)
		members := seenMembers[owner.Value]
		if members == nil {
			members = map[string]*ast.Name{}
			seenMembers[owner.Value] = members
		}
		if exists {
			report(fmt.Sprintf(`%s "%s.%s" already exists in the schema. It cannot also be defined in this type extension.`, label, owner.Value, name.Value), name)
		} else if first := members[name.Value]; first != nil {
			report(fmt.Sprintf(`%s "%s.%s" can only be defined once.`, label, owner.Value, name.Value), first, name)
		} else {
			members[name.Value] = name
		}
	}
	check := func(definition ast.Node) {
		var extension bool
		switch node := definition.(type) {
		case *ast.TypeExtensionDefinition:
			extension, definition = true, node.Definition
			if node.Definition == nil {
				return
			}
		case *ast.TypeSystemExtension:
			extension, definition = true, node.TypeSystemDefinition
		}
		var existing Type
		if typ, ok := definition.(sdlNamedDefinition); ok && typ.GetName() != nil {
			name := typ.GetName()
			sdlReservedName(context, name)
			if schema != nil {
				existing = schema.Type(name.Value)
			}
			switch {
			case extension:
				base := definitions[name.Value]
				kind := typ.GetKind()
				if base == nil && existing == nil {
					report(fmt.Sprintf(`Cannot extend type "%s" because it is not defined.`, name.Value), name)
				} else if base != nil && base.GetKind() != kind || existing != nil && sdlDefinitionKind(existing) != kind {
					label := strings.ToLower(strings.TrimSuffix(kind, "Definition"))
					if kind == kinds.InputObjectDefinition {
						label = "input object"
					}
					report(fmt.Sprintf(`Cannot extend non-%s type "%s".`, label, name.Value), typ)
				}
			case existing != nil:
				report(fmt.Sprintf(`Type "%s" already exists in the schema. It cannot also be defined in this type definition.`, name.Value), name)
			case isSpecifiedScalarName(name.Value) && typ.GetKind() != kinds.ScalarDefinition:
				report(fmt.Sprintf(`Cannot define built-in scalar "%s" as a non-scalar type.`, name.Value), name)
			case seenTypes[name.Value] != nil:
				report(fmt.Sprintf(`There can be only one type named "%s".`, name.Value), seenTypes[name.Value], name)
			default:
				seenTypes[name.Value] = name
			}
		}
		switch def := definition.(type) {
		case *ast.SchemaDefinition:
			if !extension && seenSchema {
				message := "Must provide only one schema definition."
				if sdlHasSchema(schema) {
					message = "Cannot define a new schema within a schema extension."
				}
				report(message, def)
			}
			if !extension {
				seenSchema = true
			}
			for _, operation := range def.OperationTypes {
				if context.aborted {
					break
				}
				if sdlExistingRoot(schema, operation.Operation) != nil {
					report(fmt.Sprintf("Type for %s already defined in the schema. It cannot be redefined.", operation.Operation), operation)
				} else if first := seenOperations[operation.Operation]; first != nil {
					report(fmt.Sprintf("There can be only one %s type in schema.", operation.Operation), first, operation)
				} else {
					seenOperations[operation.Operation] = operation
				}
			}
		case *ast.ObjectDefinition:
			base, _ := existing.(*Object)
			for _, field := range def.Fields {
				if context.aborted {
					break
				}
				member(def.Name, field.Name, "Field", extension && base != nil && base.Fields()[sdlName(field.Name)] != nil)
				sdlArgumentDefinitions(context, sdlName(def.Name)+"."+sdlName(field.Name), field.Arguments)
			}
		case *ast.InterfaceDefinition:
			base, _ := existing.(*Interface)
			for _, field := range def.Fields {
				if context.aborted {
					break
				}
				member(def.Name, field.Name, "Field", extension && base != nil && base.Fields()[sdlName(field.Name)] != nil)
				sdlArgumentDefinitions(context, sdlName(def.Name)+"."+sdlName(field.Name), field.Arguments)
			}
		case *ast.InputObjectDefinition:
			base, _ := existing.(*InputObject)
			for _, field := range def.Fields {
				if context.aborted {
					break
				}
				member(def.Name, field.Name, "Field", extension && base != nil && base.Fields()[sdlName(field.Name)] != nil)
			}
		case *ast.EnumDefinition:
			base, _ := existing.(*Enum)
			for _, value := range def.Values {
				if context.aborted {
					break
				}
				if name := sdlName(value.Name); name == "true" || name == "false" || name == "null" {
					report(fmt.Sprintf(`Enum value "%s.%s" cannot be named "%s".`, sdlName(def.Name), name, name), value.Name)
					continue
				}
				member(def.Name, value.Name, "Enum value", extension && base != nil && base.getNameLookup()[sdlName(value.Name)] != nil)
			}
		case *ast.DirectiveDefinition:
			sdlReservedName(context, def.Name)
			sdlArgumentDefinitions(context, "@"+sdlName(def.Name), def.Arguments)
			locations := DirectiveLocationEnumType.getNameLookup()
			seenLocations := make(map[string]*ast.Name, len(def.Locations))
			for _, location := range def.Locations {
				if context.aborted {
					break
				}
				if location == nil {
					// Reported by sdlInputLiteralsRule.
					continue
				}
				if locations[location.Value] == nil {
					report(fmt.Sprintf(`Unknown directive location "%s".`, location.Value), location)
				} else if first := seenLocations[location.Value]; first != nil {
					report(fmt.Sprintf(`Directive "@%s" location "%s" can only be defined once.`, sdlName(def.Name), location.Value), first, location)
				} else {
					seenLocations[location.Value] = location
				}
			}
		}
	}
	enter := func(p visitor.VisitFuncParams) (string, interface{}) {
		for _, definition := range p.Node.(*ast.Document).Definitions {
			check(definition)
			if context.aborted {
				break
			}
		}
		return visitor.ActionSkip, nil
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{kinds.Document: {Kind: enter}},
	}}
}

func sdlDefinitionKind(typ Type) string {
	switch typ.(type) {
	case *Object:
		return kinds.ObjectDefinition
	case *Interface:
		return kinds.InterfaceDefinition
	case *InputObject:
		return kinds.InputObjectDefinition
	case *Scalar:
		return kinds.ScalarDefinition
	case *Union:
		return kinds.UnionDefinition
	case *Enum:
		return kinds.EnumDefinition
	default:
		return ""
	}
}

func sdlHasSchema(schema *Schema) bool {
	return schema != nil && (schema.QueryType() != nil || schema.MutationType() != nil || schema.SubscriptionType() != nil)
}

func isSpecifiedScalarName(name string) bool {
	switch name {
	case Int.Name(), Float.Name(), String.Name(), Boolean.Name(), ID.Name():
		return true
	default:
		return false
	}
}

func sdlExistingRoot(schema *Schema, name string) *Object {
	if schema != nil {
		switch name {
		case ast.OperationTypeQuery:
			return schema.QueryType()
		case ast.OperationTypeMutation:
			return schema.MutationType()
		case ast.OperationTypeSubscription:
			return schema.SubscriptionType()
		}
	}
	return nil
}
func sdlName(name *ast.Name) string {
	if name == nil {
		return ""
	}
	return name.Value
}

func sdlArgumentDefinitions(context *ValidationContext, coordinate string, args []*ast.InputValueDefinition) {
	seen := map[string]*ast.Name{}
	for _, arg := range args {
		if context.aborted {
			break
		}
		if arg.Name == nil {
			continue
		}
		sdlReservedName(context, arg.Name)
		name := arg.Name.Value
		if first := seen[name]; first != nil {
			reportError(context, fmt.Sprintf(`Argument "%s(%s:)" can only be defined once.`, coordinate, name), []ast.Node{first, arg.Name})
		} else {
			seen[name] = arg.Name
		}
	}
}

func sdlReservedName(context *ValidationContext, name *ast.Name) {
	if name != nil && strings.HasPrefix(name.Value, "__") {
		reportError(context, fmt.Sprintf(`Name "%s" must not begin with "__", which is reserved by GraphQL introspection.`, name.Value), []ast.Node{name})
	}
}

type sdlDirectiveArgument struct {
	name     string
	typeName string
}

type sdlDirectiveSignature struct {
	locations map[string]bool
	required  []sdlDirectiveArgument
	argNames  map[string]bool
}

func sdlDirectiveUsesRule(context *ValidationContext) *ValidationRuleInstance {
	directives := map[string]sdlDirectiveSignature{}
	existing := SpecifiedDirectives
	if schema := context.Schema(); schema != nil {
		existing = schema.Directives()
	}
	for _, directive := range existing {
		signature := sdlDirectiveSignature{locations: map[string]bool{}, argNames: map[string]bool{}}
		for _, location := range directive.Locations {
			signature.locations[location] = true
		}
		for _, arg := range directive.Args {
			_, required := arg.Type.(*NonNull)
			if required && arg.DefaultValue == nil {
				signature.required = append(signature.required, sdlDirectiveArgument{arg.Name(), arg.Type.String()})
			}
			signature.argNames[arg.Name()] = true
		}
		directives[directive.Name] = signature
	}
	for _, node := range context.Document().Definitions {
		definition, ok := node.(*ast.DirectiveDefinition)
		if !ok || definition.Name == nil {
			continue
		}
		name := definition.Name.Value
		if _, exists := directives[name]; exists && context.Schema() != nil {
			continue
		}
		signature := sdlDirectiveSignature{locations: map[string]bool{}, argNames: map[string]bool{}}
		for _, location := range definition.Locations {
			signature.locations[sdlName(location)] = true
		}
		for _, arg := range definition.Arguments {
			_, required := arg.Type.(*ast.NonNull)
			argName := sdlName(arg.Name)
			if required && arg.DefaultValue == nil {
				signature.required = append(signature.required, sdlDirectiveArgument{argName, sdlTypeName(arg.Type)})
			}
			signature.argNames[argName] = true
		}
		directives[name] = signature
	}
	check := func(p visitor.VisitFuncParams) (string, interface{}) {
		directive := p.Node.(*ast.Directive)
		name := sdlName(directive.Name)
		signature, ok := directives[name]
		if !ok {
			return reportError(context, fmt.Sprintf(`Unknown directive "@%s".`, name), []ast.Node{directive})
		}
		location := sdlDirectiveLocation(p)
		if !signature.locations[location] {
			reportError(context, fmt.Sprintf(`Directive "@%s" may not be used on %s.`, name, location), []ast.Node{directive})
		}
		provided := make(map[string]bool, len(directive.Arguments))
		for _, argument := range directive.Arguments {
			if context.aborted {
				break
			}
			argName := sdlName(argument.Name)
			provided[argName] = true
			if !signature.argNames[argName] {
				reportError(context, fmt.Sprintf(`Unknown argument "%s" on directive "@%s".`, argName, name), []ast.Node{argument.Name})
			}
		}
		for _, argument := range signature.required {
			if context.aborted {
				break
			}
			if !provided[argument.name] {
				reportError(context, fmt.Sprintf(`Directive "@%s" argument "%s" of type "%s" is required, but it was not provided.`, name, argument.name, argument.typeName), []ast.Node{directive})
			}
		}
		return visitor.ActionNoChange, nil
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Directive: {Kind: check},
			kinds.Variable: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				return reportError(context, "A type system document cannot contain variables.", []ast.Node{p.Node.(ast.Node)})
			}},
		},
	}}
}

func sdlDirectiveLocation(p visitor.VisitFuncParams) string {
	if len(p.Ancestors) > 0 {
		if _, ok := p.Ancestors[len(p.Ancestors)-1].(*ast.InputValueDefinition); ok {
			if len(p.Path) >= 4 && p.Path[len(p.Path)-4] == "Fields" {
				return DirectiveLocationInputFieldDefinition
			}
			return DirectiveLocationArgumentDefinition
		}
	}
	return getDirectiveLocationForASTPath(p.Ancestors)
}

func sdlTypeName(typ ast.Type) string {
	switch typ := typ.(type) {
	case *ast.Named:
		return sdlName(typ.Name)
	case *ast.List:
		return "[" + sdlTypeName(typ.Type) + "]"
	case *ast.NonNull:
		return sdlTypeName(typ.Type) + "!"
	default:
		return ""
	}
}
func sdlDefinitionsRule(context *ValidationContext) *ValidationRuleInstance {
	check := func(p visitor.VisitFuncParams) (string, interface{}) {
		document := p.Node.(*ast.Document)
		for _, definition := range document.Definitions {
			switch definition.(type) {
			case *ast.OperationDefinition, *ast.FragmentDefinition:
				reportError(context, "A type system document cannot contain executable definitions.", []ast.Node{definition})
			}
			if context.aborted {
				break
			}
		}
		return visitor.ActionSkip, nil
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{kinds.Document: {Kind: check}},
	}}
}

// UniqueDirectiveNamesRule reports repeated directive definitions in an SDL
// document and definitions that conflict with directives of an existing schema.
func UniqueDirectiveNamesRule(context *ValidationContext) *ValidationRuleInstance {
	existing := map[string]bool{}
	if schema := context.Schema(); schema != nil {
		for _, directive := range schema.Directives() {
			existing[directive.Name] = true
		}
	}
	defined := map[string]*ast.Name{}
	check := func(p visitor.VisitFuncParams) (string, interface{}) {
		definition := p.Node.(*ast.DirectiveDefinition)
		if definition.Name == nil {
			return visitor.ActionNoChange, nil
		}
		name := definition.Name.Value
		switch {
		case existing[name]:
			return reportRuleError(context, "UniqueDirectiveNamesRule", fmt.Sprintf(`Directive "@%s" already exists in the schema. It cannot be redefined.`, name), []ast.Node{definition.Name})
		case defined[name] != nil:
			return reportRuleError(context, "UniqueDirectiveNamesRule", fmt.Sprintf(`There can be only one directive named "@%s".`, name), []ast.Node{defined[name], definition.Name})
		}
		defined[name] = definition.Name
		return visitor.ActionNoChange, nil
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{kinds.DirectiveDefinition: {Kind: check}},
	}}
}
