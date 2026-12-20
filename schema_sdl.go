package graphql

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/visitor"
)

// SDLFieldResolver holds the Go resolvers for a field declared in SDL.
type SDLFieldResolver struct {
	Resolve   FieldResolveFn
	Subscribe FieldResolveFn
}

// BuildSchemaOptions supplies Go implementations for the types and fields
// declared in SDL. Omitted field resolvers use the schema's default resolver.
type BuildSchemaOptions struct {
	// Fields maps object and field names to resolvers.
	Fields map[string]map[string]SDLFieldResolver
	// ResolveTypes maps interface and union names to runtime type resolvers.
	ResolveTypes map[string]ResolveTypeFn
	// IsTypeOf maps object names to runtime type predicates.
	IsTypeOf map[string]IsTypeOfFn
	// Scalars maps custom scalar names to their Go coercion functions.
	// The name, description and specification URL come from SDL.
	Scalars map[string]ScalarConfig
	// ParseOptions configures parsing of the SDL document.
	ParseOptions parser.ParseOptions
	// Coercion configures how the built schema coerces request arguments.
	Coercion CoercionConfig
}

// BuildSchema parses and validates SDL, then builds a schema with the supplied
// Go implementations. It returns an error for invalid SDL or an invalid schema.
func BuildSchema(sdl string, options BuildSchemaOptions) (Schema, error) {
	document, err := parser.ParseSDL(parser.ParseParams{Source: sdl, Options: options.ParseOptions})
	if err != nil {
		return Schema{}, err
	}
	result := ValidateSDL(nil, document, nil)
	if !result.IsValid {
		errs := make([]error, len(result.Errors))
		for i, err := range result.Errors {
			errs[i] = err
		}
		return Schema{}, errors.Join(errs...)
	}
	return buildSDLSchema(document, options)
}

type sdlSchemaBuilder struct {
	types               map[string]Type
	objectFields        map[string]Fields
	inputFields         map[string]InputObjectConfigFieldMap
	interfaces          map[string][]*Interface
	unionTypes          map[string][]*Object
	defaults            map[string]map[string]*sdlInputDefault
	oneOfExtensions     map[string]bool
	validateOnly        bool
	inputCheckFields    map[string][]string
	inputRequiredFields map[string][]string
	uncheckedDefaults   map[string][]string
}

type sdlInputDefault struct {
	field    *ast.InputValueDefinition
	value    interface{}
	visiting bool
	complete bool
}

func buildSDLSchema(document *ast.Document, options BuildSchemaOptions) (Schema, error) {
	builder := newSDLSchemaBuilder()
	var definitions []sdlNamedDefinition
	byName := map[string]sdlNamedDefinition{}
	var directives []*ast.DirectiveDefinition
	var schemaDefinition *ast.SchemaDefinition
	var schemaExtensions []*ast.SchemaDefinition
	var extensions []sdlNamedDefinition
	for _, node := range document.Definitions {
		switch node := node.(type) {
		case sdlNamedDefinition:
			definitions = append(definitions, node)
			byName[node.GetName().Value] = node
		case *ast.DirectiveDefinition:
			directives = append(directives, node)
		case *ast.SchemaDefinition:
			schemaDefinition = node
		case *ast.TypeExtensionDefinition:
			extensions = append(extensions, node.Definition)
		case *ast.TypeSystemExtension:
			switch definition := node.TypeSystemDefinition.(type) {
			case *ast.SchemaDefinition:
				schemaExtensions = append(schemaExtensions, definition)
			case sdlNamedDefinition:
				extensions = append(extensions, definition)
			}
		}
	}
	for _, extension := range extensions {
		mergeSDLTypeExtension(byName[extension.GetName().Value], extension)
	}
	return builder.build(document, definitions, directives, schemaDefinition, schemaExtensions, options)
}

func newSDLSchemaBuilder() *sdlSchemaBuilder {
	builder := &sdlSchemaBuilder{
		types: map[string]Type{}, objectFields: map[string]Fields{},
		inputFields: map[string]InputObjectConfigFieldMap{}, interfaces: map[string][]*Interface{},
		unionTypes: map[string][]*Object{}, defaults: map[string]map[string]*sdlInputDefault{},
		inputCheckFields: map[string][]string{}, inputRequiredFields: map[string][]string{},
		uncheckedDefaults: map[string][]string{},
	}
	for _, typ := range sdlStandardTypes() {
		builder.types[typ.Name()] = typ
	}
	return builder
}

func (builder *sdlSchemaBuilder) build(document *ast.Document, definitions []sdlNamedDefinition, directives []*ast.DirectiveDefinition, schemaDefinition *ast.SchemaDefinition, schemaExtensions []*ast.SchemaDefinition, options BuildSchemaOptions) (Schema, error) {
	types := make([]Type, 0, len(definitions))
	for _, definition := range definitions {
		name := definition.GetName().Value
		if typ := builder.types[name]; typ != nil {
			_, isScalar := definition.(*ast.ScalarDefinition)
			if _, builtin := typ.(*Scalar); isScalar && builtin {
				types = append(types, typ)
				continue
			}
			return Schema{}, fmt.Errorf("cannot define reserved type %q", name)
		}
		typ := builder.declare(definition, options)
		builder.types[name] = typ
		types = append(types, typ)
		if err := typ.Error(); err != nil {
			return Schema{}, err
		}
	}
	for _, definition := range definitions {
		if input, ok := definition.(*ast.InputObjectDefinition); ok {
			if err := builder.defineInputFields(input, true); err != nil {
				return Schema{}, err
			}
		}
	}
	for _, definition := range definitions {
		if input, ok := definition.(*ast.InputObjectDefinition); ok {
			if err := builder.defineInputDefaults(input); err != nil {
				return Schema{}, err
			}
		}
	}
	for _, definition := range definitions {
		name := definition.GetName().Value
		switch definition := definition.(type) {
		case *ast.ObjectDefinition:
			if err := builder.defineInterfaces(name, definition.Interfaces); err != nil {
				return Schema{}, err
			}
			if err := builder.defineFields(name, definition.Fields, options.Fields[name]); err != nil {
				return Schema{}, err
			}
		case *ast.InterfaceDefinition:
			if err := builder.defineInterfaces(name, definition.Interfaces); err != nil {
				return Schema{}, err
			}
			if err := builder.defineFields(name, definition.Fields, nil); err != nil {
				return Schema{}, err
			}
		case *ast.UnionDefinition:
			seen := map[string]bool{}
			for i, named := range definition.Types {
				memberName := named.Name.Value
				member, ok := builder.types[memberName].(*Object)
				if !ok {
					return Schema{}, fmt.Errorf("union %s member %s must be an object type", name, memberName)
				}
				if seen[memberName] {
					return Schema{}, fmt.Errorf("union %s can include %s only once", name, memberName)
				}
				seen[memberName] = true
				builder.unionTypes[name][i] = member
			}
		}
	}
	if err := builder.checkResolvers(options); err != nil {
		return Schema{}, err
	}
	directiveTypes, err := builder.directives(directives)
	if err != nil {
		return Schema{}, err
	}
	if len(options.Scalars) > 0 {
		if err := builder.validateDirectives(document, directiveTypes); err != nil {
			return Schema{}, err
		}
	}
	config, err := builder.config(schemaDefinition, schemaExtensions)
	if err != nil {
		return Schema{}, err
	}
	config.Types = types
	config.Directives = directiveTypes
	config.Coercion = options.Coercion
	return NewSchema(config)
}

func mergeSDLTypeExtension(definition, extension sdlNamedDefinition) {
	switch base := definition.(type) {
	case *ast.ObjectDefinition:
		extension := extension.(*ast.ObjectDefinition)
		base.Fields = append(base.Fields, extension.Fields...)
		base.Interfaces = append(base.Interfaces, extension.Interfaces...)
	case *ast.InterfaceDefinition:
		extension := extension.(*ast.InterfaceDefinition)
		base.Fields = append(base.Fields, extension.Fields...)
		base.Interfaces = append(base.Interfaces, extension.Interfaces...)
	case *ast.InputObjectDefinition:
		extension := extension.(*ast.InputObjectDefinition)
		base.Fields = append(base.Fields, extension.Fields...)
		base.Directives = append(base.Directives, extension.Directives...)
	case *ast.UnionDefinition:
		base.Types = append(base.Types, extension.(*ast.UnionDefinition).Types...)
	case *ast.EnumDefinition:
		base.Values = append(base.Values, extension.(*ast.EnumDefinition).Values...)
	case *ast.ScalarDefinition:
		base.Directives = append(base.Directives, extension.(*ast.ScalarDefinition).Directives...)
	}
}

func (b *sdlSchemaBuilder) declare(definition sdlNamedDefinition, options BuildSchemaOptions) Type {
	name := definition.GetName().Value
	description := sdlDescription(definition.GetDescription())
	switch definition := definition.(type) {
	case *ast.ObjectDefinition:
		fields := Fields{}
		b.objectFields[name] = fields
		interfaces := make([]*Interface, len(definition.Interfaces))
		b.interfaces[name] = interfaces
		return NewObject(ObjectConfig{
			Name: name, Description: description, Fields: fields,
			Interfaces: interfaces, IsTypeOf: options.IsTypeOf[name],
		})
	case *ast.InterfaceDefinition:
		fields := Fields{}
		interfaces := make([]*Interface, len(definition.Interfaces))
		b.objectFields[name], b.interfaces[name] = fields, interfaces
		return NewInterface(InterfaceConfig{
			Name: name, Description: description, Fields: fields,
			Interfaces: interfaces, ResolveType: sdlTypeResolver(name, options.ResolveTypes[name]),
		})
	case *ast.UnionDefinition:
		members := make([]*Object, len(definition.Types))
		b.unionTypes[name] = members
		return NewUnion(UnionConfig{Name: name, Description: description, Types: members, ResolveType: sdlTypeResolver(name, options.ResolveTypes[name])})
	case *ast.EnumDefinition:
		values := EnumValueConfigMap{}
		for _, value := range definition.Values {
			valueName := value.Name.Value
			reason, deprecation := sdlDeprecation(value.Directives)
			values[valueName] = &EnumValueConfig{
				Value: valueName, Description: sdlDescription(value.Description),
				DeprecationReason: reason, sdlDeprecation: deprecation,
			}
		}
		return NewEnum(EnumConfig{Name: name, Description: description, Values: values})
	case *ast.InputObjectDefinition:
		fields := InputObjectConfigFieldMap{}
		b.inputFields[name] = fields
		return NewInputObject(InputObjectConfig{
			Name: name, Description: description, Fields: fields,
			IsOneOf: sdlDirective(definition.Directives, "oneOf") != nil,
		})
	case *ast.ScalarDefinition:
		config, hasImplementation := options.Scalars[name]
		if !hasImplementation {
			config.Serialize = sdlSerializeScalar
			config.ParseValue = func(value interface{}) interface{} { return value }
			config.ParseLiteral = sdlUntypedValue
		}
		config.Name = name
		config.Description = description
		config.SpecifiedByURL = sdlStringArgument(sdlDirective(definition.Directives, "specifiedBy"), "url")
		return NewScalar(config)
	default:
		return nil
	}
}

func sdlTypeResolver(name string, resolver ResolveTypeFn) ResolveTypeFn {
	if resolver != nil {
		return resolver
	}
	return func(p ResolveTypeParams) *Object {
		if source, ok := p.Value.(map[string]interface{}); ok {
			if typename, ok := source["__typename"].(string); ok {
				object, _ := p.Info.Schema.Type(typename).(*Object)
				return object
			}
		}
		abstract, _ := p.Info.Schema.Type(name).(Abstract)
		return defaultResolveTypeFn(p, abstract)
	}
}

func sdlSerializeScalar(value interface{}) interface{} {
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return value
	case reflect.Float32, reflect.Float64:
		if number := rv.Float(); !math.IsNaN(number) && !math.IsInf(number, 0) {
			return value
		}
	}
	return nil
}

func (b *sdlSchemaBuilder) defineInterfaces(name string, names []*ast.Named) error {
	interfaces := b.interfaces[name]
	seen := make(map[string]bool, len(names))
	for i, named := range names {
		interfaceName := named.Name.Value
		typ, ok := b.types[interfaceName].(*Interface)
		if !ok {
			return fmt.Errorf("%s can only implement interface types, got %s", name, interfaceName)
		}
		if seen[interfaceName] {
			return fmt.Errorf("%s can implement %s only once", name, interfaceName)
		}
		seen[interfaceName] = true
		interfaces[i] = typ
	}
	return nil
}

func (b *sdlSchemaBuilder) defineFields(name string, definitions []*ast.FieldDefinition, resolvers map[string]SDLFieldResolver) error {
	for _, definition := range definitions {
		fieldName := definition.Name.Value
		typ := b.resolveType(definition.Type)
		if !IsOutputType(typ) {
			return fmt.Errorf("%s.%s must have an output type, got %s", name, fieldName, sdlTypeName(definition.Type))
		}
		arguments, err := b.arguments(name+"."+fieldName, definition.Arguments)
		if err != nil {
			return err
		}
		resolver := resolvers[fieldName]
		reason, deprecation := sdlDeprecation(definition.Directives)
		b.objectFields[name][fieldName] = &Field{
			Type: typ, Args: arguments, Description: sdlDescription(definition.Description),
			DeprecationReason: reason, sdlDeprecation: deprecation,
			Resolve: resolver.Resolve, Subscribe: resolver.Subscribe,
		}
	}
	return nil
}

func (b *sdlSchemaBuilder) resolveType(node ast.Type) Type {
	switch node := node.(type) {
	case *ast.Named:
		return b.types[sdlName(node.Name)]
	case *ast.List:
		return NewList(b.resolveType(node.Type))
	case *ast.NonNull:
		return NewNonNull(b.resolveType(node.Type))
	default:
		return nil
	}
}

func (b *sdlSchemaBuilder) checkResolvers(options BuildSchemaOptions) error {
	for _, name := range slices.Sorted(maps.Keys(options.Fields)) {
		if _, ok := b.types[name].(*Object); !ok || b.objectFields[name] == nil {
			return fmt.Errorf("field resolvers refer to unknown object %q", name)
		}
		for _, field := range slices.Sorted(maps.Keys(options.Fields[name])) {
			if b.objectFields[name][field] == nil {
				return fmt.Errorf("resolver refers to unknown field %s.%s", name, field)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(options.ResolveTypes)) {
		if !IsAbstractType(b.types[name]) {
			return fmt.Errorf("type resolver refers to unknown interface or union %q", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(options.IsTypeOf)) {
		if _, ok := b.types[name].(*Object); !ok || b.objectFields[name] == nil {
			return fmt.Errorf("type predicate refers to unknown object %q", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(options.Scalars)) {
		scalar, ok := b.types[name].(*Scalar)
		if !ok || slices.Contains([]*Scalar{Int, Float, String, Boolean, ID}, scalar) {
			return fmt.Errorf("scalar implementation refers to unknown custom scalar %q", name)
		}
	}
	return nil
}

func (b *sdlSchemaBuilder) directives(definitions []*ast.DirectiveDefinition) ([]*Directive, error) {
	directives := make([]*Directive, 0, len(definitions)+len(SpecifiedDirectives))
	defined := make(map[string]bool, len(definitions))
	for _, definition := range definitions {
		name := definition.Name.Value
		args, err := b.arguments("@"+name, definition.Arguments)
		if err != nil {
			return nil, err
		}
		locations := make([]string, 0, len(definition.Locations))
		for _, location := range definition.Locations {
			locations = append(locations, location.Value)
		}
		directives = append(directives, NewDirective(DirectiveConfig{
			Name: name, Description: sdlDescription(definition.Description), IsRepeatable: definition.Repeatable,
			Args: args, Locations: locations,
		}))
		defined[name] = true
	}
	for _, directive := range SpecifiedDirectives {
		if !defined[directive.Name] {
			directives = append(directives, directive)
		}
	}
	return directives, nil
}

func (b *sdlSchemaBuilder) validateDirectives(document *ast.Document, directives []*Directive) error {
	argsByDirective := make(map[string]map[string]Input, len(directives))
	for _, directive := range directives {
		if len(directive.Args) == 0 {
			continue
		}
		args := make(map[string]Input, len(directive.Args))
		for _, arg := range directive.Args {
			args[arg.Name()] = arg.Type
		}
		argsByDirective[directive.Name] = args
	}
	var visitErr error
	visitor.Visit(document, &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Directive: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				directive := p.Node.(*ast.Directive)
				args := argsByDirective[directive.Name.Value]
				for _, arg := range directive.Arguments {
					if typ := args[arg.Name.Value]; typ != nil {
						if _, err := b.literal(arg.Value, typ); err != nil {
							visitErr = fmt.Errorf("directive @%s(%s:): %w", directive.Name.Value, arg.Name.Value, err)
							return visitor.ActionBreak, nil
						}
					}
				}
				return visitor.ActionNoChange, nil
			}},
		},
	}, nil)
	return visitErr
}

func (b *sdlSchemaBuilder) config(definition *ast.SchemaDefinition, extensions []*ast.SchemaDefinition) (SchemaConfig, error) {
	var config SchemaConfig
	var rootDefinitions []*ast.OperationTypeDefinition
	if definition != nil {
		config.Description = sdlDescription(definition.Description)
		rootDefinitions = append(rootDefinitions, definition.OperationTypes...)
	}
	for _, extension := range extensions {
		rootDefinitions = append(rootDefinitions, extension.OperationTypes...)
	}
	for _, operation := range rootDefinitions {
		name := operation.Type.Name.Value
		object, ok := b.types[name].(*Object)
		if !ok {
			return SchemaConfig{}, fmt.Errorf("schema %s root must be an object type, got %s", operation.Operation, name)
		}
		switch operation.Operation {
		case ast.OperationTypeQuery:
			config.Query = object
		case ast.OperationTypeMutation:
			config.Mutation = object
		case ast.OperationTypeSubscription:
			config.Subscription = object
		}
	}
	if definition == nil {
		for _, root := range []struct {
			name string
			dest **Object
		}{{"Query", &config.Query}, {"Mutation", &config.Mutation}, {"Subscription", &config.Subscription}} {
			if *root.dest != nil || b.types[root.name] == nil {
				continue
			}
			object, ok := b.types[root.name].(*Object)
			if !ok {
				return SchemaConfig{}, fmt.Errorf("implicit schema root %s must be an object type", root.name)
			}
			*root.dest = object
		}
	}
	if config.Query != nil && (config.Query == config.Mutation || config.Query == config.Subscription) ||
		config.Mutation != nil && config.Mutation == config.Subscription {
		return SchemaConfig{}, fmt.Errorf("schema root operation types must be distinct")
	}
	return config, nil
}

func sdlDescription(description *ast.StringValue) string {
	if description == nil {
		return ""
	}
	return description.Value
}

func sdlDirective(directives []*ast.Directive, name string) *ast.Directive {
	for _, directive := range directives {
		if directive.Name.Value == name {
			return directive
		}
	}
	return nil
}

type sdlDeprecationKind uint8

const (
	sdlNotDeprecated sdlDeprecationKind = iota
	sdlDeprecatedWithReason
	sdlDeprecatedWithoutReason
)

func (kind sdlDeprecationKind) isDeprecated(reason string) bool {
	return kind != sdlNotDeprecated || reason != ""
}

func (kind sdlDeprecationKind) reason(value string) interface{} {
	if value != "" || kind == sdlDeprecatedWithReason {
		return value
	}
	return nil
}

func sdlDeprecation(directives []*ast.Directive) (string, sdlDeprecationKind) {
	directive := sdlDirective(directives, "deprecated")
	if directive == nil {
		return "", sdlNotDeprecated
	}
	for _, argument := range directive.Arguments {
		if argument.Name.Value == "reason" {
			if reason, ok := argument.Value.(*ast.StringValue); ok {
				return reason.Value, sdlDeprecatedWithReason
			}
			return "", sdlDeprecatedWithoutReason
		}
	}
	return DefaultDeprecationReason, sdlDeprecatedWithReason
}

func sdlStringArgument(directive *ast.Directive, name string) string {
	if directive != nil {
		for _, argument := range directive.Arguments {
			if value, ok := argument.Value.(*ast.StringValue); argument.Name.Value == name && ok {
				return value.Value
			}
		}
	}
	return ""
}
