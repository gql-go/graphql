package graphql

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

const (
	TypeKindScalar      = "SCALAR"
	TypeKindObject      = "OBJECT"
	TypeKindInterface   = "INTERFACE"
	TypeKindUnion       = "UNION"
	TypeKindEnum        = "ENUM"
	TypeKindInputObject = "INPUT_OBJECT"
	TypeKindList        = "LIST"
	TypeKindNonNull     = "NON_NULL"
)

// SchemaType is type definition for __Schema
var SchemaType *Object

// DirectiveType is type definition for __Directive
var DirectiveType *Object

// TypeType is type definition for __Type
var TypeType *Object

// FieldType is type definition for __Field
var FieldType *Object

// InputValueType is type definition for __InputValue
var InputValueType *Object

// EnumValueType is type definition for __EnumValue
var EnumValueType *Object

// TypeKindEnumType is type definition for __TypeKind
var TypeKindEnumType *Enum

// DirectiveLocationEnumType is type definition for __DirectiveLocation
var DirectiveLocationEnumType *Enum

// Meta-field definitions.

// SchemaMetaFieldDef Meta field definition for Schema
var SchemaMetaFieldDef *FieldDefinition

// TypeMetaFieldDef Meta field definition for types
var TypeMetaFieldDef *FieldDefinition

// TypeNameMetaFieldDef Meta field definition for type names
var TypeNameMetaFieldDef *FieldDefinition

func init() {

	TypeKindEnumType = NewEnum(EnumConfig{
		Name:        "__TypeKind",
		Description: "An enum describing what kind of type a given `__Type` is.",
		Values: EnumValueConfigMap{
			"SCALAR": &EnumValueConfig{
				Value:       TypeKindScalar,
				Description: "Indicates this type is a scalar.",
			},
			"OBJECT": &EnumValueConfig{
				Value: TypeKindObject,
				Description: "Indicates this type is an object. " +
					"`fields` and `interfaces` are valid fields.",
			},
			"INTERFACE": &EnumValueConfig{
				Value: TypeKindInterface,
				Description: "Indicates this type is an interface. " +
					"`fields` and `possibleTypes` are valid fields.",
			},
			"UNION": &EnumValueConfig{
				Value: TypeKindUnion,
				Description: "Indicates this type is a union. " +
					"`possibleTypes` is a valid field.",
			},
			"ENUM": &EnumValueConfig{
				Value: TypeKindEnum,
				Description: "Indicates this type is an enum. " +
					"`enumValues` is a valid field.",
			},
			"INPUT_OBJECT": &EnumValueConfig{
				Value: TypeKindInputObject,
				Description: "Indicates this type is an input object. " +
					"`inputFields` is a valid field.",
			},
			"LIST": &EnumValueConfig{
				Value: TypeKindList,
				Description: "Indicates this type is a list. " +
					"`ofType` is a valid field.",
			},
			"NON_NULL": &EnumValueConfig{
				Value: TypeKindNonNull,
				Description: "Indicates this type is a non-null. " +
					"`ofType` is a valid field.",
			},
		},
	})

	DirectiveLocationEnumType = NewEnum(EnumConfig{
		Name: "__DirectiveLocation",
		Description: "A Directive can be adjacent to many parts of the GraphQL language, a " +
			"__DirectiveLocation describes one such possible adjacencies.",
		Values: EnumValueConfigMap{
			"QUERY": &EnumValueConfig{
				Value:       DirectiveLocationQuery,
				Description: "Location adjacent to a query operation.",
			},
			"MUTATION": &EnumValueConfig{
				Value:       DirectiveLocationMutation,
				Description: "Location adjacent to a mutation operation.",
			},
			"SUBSCRIPTION": &EnumValueConfig{
				Value:       DirectiveLocationSubscription,
				Description: "Location adjacent to a subscription operation.",
			},
			"FIELD": &EnumValueConfig{
				Value:       DirectiveLocationField,
				Description: "Location adjacent to a field.",
			},
			"FRAGMENT_DEFINITION": &EnumValueConfig{
				Value:       DirectiveLocationFragmentDefinition,
				Description: "Location adjacent to a fragment definition.",
			},
			"FRAGMENT_SPREAD": &EnumValueConfig{
				Value:       DirectiveLocationFragmentSpread,
				Description: "Location adjacent to a fragment spread.",
			},
			"INLINE_FRAGMENT": &EnumValueConfig{
				Value:       DirectiveLocationInlineFragment,
				Description: "Location adjacent to an inline fragment.",
			},
			"VARIABLE_DEFINITION": &EnumValueConfig{
				Value:       DirectiveLocationVariableDefinition,
				Description: "Location adjacent to a variable definition.",
			},
			"SCHEMA": &EnumValueConfig{
				Value:       DirectiveLocationSchema,
				Description: "Location adjacent to a schema definition.",
			},
			"SCALAR": &EnumValueConfig{
				Value:       DirectiveLocationScalar,
				Description: "Location adjacent to a scalar definition.",
			},
			"OBJECT": &EnumValueConfig{
				Value:       DirectiveLocationObject,
				Description: "Location adjacent to an object type definition.",
			},
			"FIELD_DEFINITION": &EnumValueConfig{
				Value:       DirectiveLocationFieldDefinition,
				Description: "Location adjacent to a field definition.",
			},
			"ARGUMENT_DEFINITION": &EnumValueConfig{
				Value:       DirectiveLocationArgumentDefinition,
				Description: "Location adjacent to an argument definition.",
			},
			"INTERFACE": &EnumValueConfig{
				Value:       DirectiveLocationInterface,
				Description: "Location adjacent to an interface definition.",
			},
			"UNION": &EnumValueConfig{
				Value:       DirectiveLocationUnion,
				Description: "Location adjacent to a union definition.",
			},
			"ENUM": &EnumValueConfig{
				Value:       DirectiveLocationEnum,
				Description: "Location adjacent to an enum definition.",
			},
			"ENUM_VALUE": &EnumValueConfig{
				Value:       DirectiveLocationEnumValue,
				Description: "Location adjacent to an enum value definition.",
			},
			"INPUT_OBJECT": &EnumValueConfig{
				Value:       DirectiveLocationInputObject,
				Description: "Location adjacent to an input object type definition.",
			},
			"INPUT_FIELD_DEFINITION": &EnumValueConfig{
				Value:       DirectiveLocationInputFieldDefinition,
				Description: "Location adjacent to an input object field definition.",
			},
		},
	})

	// Note: some fields (for e.g "fields", "interfaces") are defined later due to cyclic reference
	TypeType = NewObject(ObjectConfig{
		Name: "__Type",
		Description: "The fundamental unit of any GraphQL Schema is the type. There are " +
			"many kinds of types in GraphQL as represented by the `__TypeKind` enum." +
			"\n\nDepending on the kind of a type, certain fields describe " +
			"information about that type. Scalar types provide no information " +
			"beyond a name and description, while Enum types provide their values. " +
			"Object and Interface types provide the fields they describe. Abstract " +
			"types, Union and Interface, provide the Object types possible " +
			"at runtime. List and NonNull types compose other types.",

		Fields: Fields{
			"kind": &Field{
				Type: NewNonNull(TypeKindEnumType),
				Resolve: func(p ResolveParams) (interface{}, error) {
					switch p.Source.(type) {
					case *Scalar:
						return TypeKindScalar, nil
					case *Object:
						return TypeKindObject, nil
					case *Interface:
						return TypeKindInterface, nil
					case *Union:
						return TypeKindUnion, nil
					case *Enum:
						return TypeKindEnum, nil
					case *InputObject:
						return TypeKindInputObject, nil
					case *List:
						return TypeKindList, nil
					case *NonNull:
						return TypeKindNonNull, nil
					}
					return nil, fmt.Errorf("Unknown kind of type: %v", p.Source)
				},
			},
			"name": &Field{
				Type: String,
			},
			"description": &Field{
				Type: String,
			},
			"fields":        &Field{},
			"interfaces":    &Field{},
			"possibleTypes": &Field{},
			"enumValues":    &Field{},
			"inputFields":   &Field{},
			"ofType":        &Field{},
		},
	})

	InputValueType = NewObject(ObjectConfig{
		Name: "__InputValue",
		Description: "Arguments provided to Fields or Directives and the input fields of an " +
			"InputObject are represented as Input Values which describe their type " +
			"and optionally a default value.",
		Fields: Fields{
			"name": &Field{
				Type: NewNonNull(String),
			},
			"description": &Field{
				Type: String,
			},
			"type": &Field{
				Type: NewNonNull(TypeType),
			},
			"defaultValue": &Field{
				Type: String,
				Description: "A GraphQL-formatted string representing the default value for this " +
					"input value.",
				Resolve: func(p ResolveParams) (interface{}, error) {
					if inputVal, ok := p.Source.(*Argument); ok {
						if inputVal.DefaultValue == nil {
							if inputVal.hasNullDefault {
								return "null", nil
							}
							return nil, nil
						}
						if isNullish(inputVal.DefaultValue) {
							return nil, nil
						}
						astVal := astFromValue(inputVal.DefaultValue, inputVal.Type)
						if astVal == nil {
							return nil, nil
						}
						return printer.Print(astVal), nil
					}
					if inputVal, ok := p.Source.(*InputObjectField); ok {
						if inputVal.DefaultValue == nil {
							if inputVal.hasNullDefault {
								return "null", nil
							}
							return nil, nil
						}
						if isNullish(inputVal.DefaultValue) {
							return nil, nil
						}
						astVal := astFromValue(inputVal.DefaultValue, inputVal.Type)
						if astVal == nil {
							return nil, nil
						}
						return printer.Print(astVal), nil
					}
					return nil, nil
				},
			},
			"isDeprecated": &Field{
				Type: NewNonNull(Boolean),
				Resolve: func(p ResolveParams) (interface{}, error) {
					return inputValueDeprecationKind(p.Source).isDeprecated(inputValueDeprecationReason(p.Source)), nil
				},
			},
			"deprecationReason": &Field{
				Type: String,
				Resolve: func(p ResolveParams) (interface{}, error) {
					return inputValueDeprecationKind(p.Source).reason(inputValueDeprecationReason(p.Source)), nil
				},
			},
		},
	})

	FieldType = NewObject(ObjectConfig{
		Name: "__Field",
		Description: "Object and Interface types are described by a list of Fields, each of " +
			"which has a name, potentially a list of arguments, and a return type.",
		Fields: Fields{
			"name": &Field{
				Type: NewNonNull(String),
			},
			"description": &Field{
				Type: String,
			},
			"args": &Field{
				Type: NewNonNull(NewList(NewNonNull(InputValueType))),
				Args: includeDeprecatedArgs(),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if field, ok := p.Source.(*FieldDefinition); ok {
						return argumentsShown(field.Args, p), nil
					}
					return []interface{}{}, nil
				},
			},
			"type": &Field{
				Type: NewNonNull(TypeType),
			},
			"isDeprecated": &Field{
				Type: NewNonNull(Boolean),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if field, ok := p.Source.(*FieldDefinition); ok {
						return field.sdlDeprecation.isDeprecated(field.DeprecationReason), nil
					}
					return false, nil
				},
			},
			"deprecationReason": &Field{
				Type: String,
				Resolve: func(p ResolveParams) (interface{}, error) {
					if field, ok := p.Source.(*FieldDefinition); ok {
						return field.sdlDeprecation.reason(field.DeprecationReason), nil
					}
					return nil, nil
				},
			},
		},
	})

	DirectiveType = NewObject(ObjectConfig{
		Name: "__Directive",
		Description: "A Directive provides a way to describe alternate runtime execution and " +
			"type validation behavior in a GraphQL document." +
			"\n\nIn some cases, you need to provide options to alter GraphQL's " +
			"execution behavior in ways field arguments will not suffice, such as " +
			"conditionally including or skipping a field. Directives provide this by " +
			"describing additional information to the executor.",
		Fields: Fields{
			"name": &Field{
				Type: NewNonNull(String),
			},
			"description": &Field{
				Type: String,
			},
			"locations": &Field{
				Type: NewNonNull(NewList(
					NewNonNull(DirectiveLocationEnumType),
				)),
			},
			"args": &Field{
				Type: NewNonNull(NewList(
					NewNonNull(InputValueType),
				)),
				Args: includeDeprecatedArgs(),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if dir, ok := p.Source.(*Directive); ok {
						return argumentsShown(dir.Args, p), nil
					}
					return []interface{}{}, nil
				},
			},
			"isRepeatable": &Field{
				Type: NewNonNull(Boolean),
			},
			// NOTE: the following three fields are deprecated and are no longer part
			// of the GraphQL specification.
			"onOperation": &Field{
				DeprecationReason: "Use `locations`.",
				Type:              NewNonNull(Boolean),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if dir, ok := p.Source.(*Directive); ok {
						res := false
						for _, loc := range dir.Locations {
							if loc == DirectiveLocationQuery ||
								loc == DirectiveLocationMutation ||
								loc == DirectiveLocationSubscription {
								res = true
								break
							}
						}
						return res, nil
					}
					return false, nil
				},
			},
			"onFragment": &Field{
				DeprecationReason: "Use `locations`.",
				Type:              NewNonNull(Boolean),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if dir, ok := p.Source.(*Directive); ok {
						res := false
						for _, loc := range dir.Locations {
							if loc == DirectiveLocationFragmentSpread ||
								loc == DirectiveLocationInlineFragment ||
								loc == DirectiveLocationFragmentDefinition {
								res = true
								break
							}
						}
						return res, nil
					}
					return false, nil
				},
			},
			"onField": &Field{
				DeprecationReason: "Use `locations`.",
				Type:              NewNonNull(Boolean),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if dir, ok := p.Source.(*Directive); ok {
						res := false
						for _, loc := range dir.Locations {
							if loc == DirectiveLocationField {
								res = true
								break
							}
						}
						return res, nil
					}
					return false, nil
				},
			},
		},
	})

	SchemaType = NewObject(ObjectConfig{
		Name: "__Schema",
		Description: `A GraphQL Schema defines the capabilities of a GraphQL server. ` +
			`It exposes all available types and directives on the server, as well as ` +
			`the entry points for query, mutation, and subscription operations.`,
		Fields: Fields{
			"types": &Field{
				Description: "A list of all types supported by this server.",
				Type: NewNonNull(NewList(
					NewNonNull(TypeType),
				)),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if schema, ok := p.Source.(Schema); ok {
						results := []Type{}
						for _, ttype := range schema.TypeMap() {
							results = append(results, ttype)
						}
						slices.SortFunc(results, func(a, b Type) int { return strings.Compare(a.Name(), b.Name()) })
						return results, nil
					}
					return []Type{}, nil
				},
			},
			"queryType": &Field{
				Description: "The type that query operations will be rooted at.",
				Type:        NewNonNull(TypeType),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if schema, ok := p.Source.(Schema); ok {
						return schema.QueryType(), nil
					}
					return nil, nil
				},
			},
			"mutationType": &Field{
				Description: `If this server supports mutation, the type that ` +
					`mutation operations will be rooted at.`,
				Type: TypeType,
				Resolve: func(p ResolveParams) (interface{}, error) {
					if schema, ok := p.Source.(Schema); ok {
						if schema.MutationType() != nil {
							return schema.MutationType(), nil
						}
					}
					return nil, nil
				},
			},
			"subscriptionType": &Field{
				Description: `If this server support subscription, the type that ` +
					`subscription operations will be rooted at.`,
				Type: TypeType,
				Resolve: func(p ResolveParams) (interface{}, error) {
					if schema, ok := p.Source.(Schema); ok {
						if schema.SubscriptionType() != nil {
							return schema.SubscriptionType(), nil
						}
					}
					return nil, nil
				},
			},
			"description": &Field{
				Type: String,
				Resolve: func(p ResolveParams) (interface{}, error) {
					if schema, ok := p.Source.(Schema); ok && schema.Description() != "" {
						return schema.Description(), nil
					}
					return nil, nil
				},
			},
			"directives": &Field{
				Description: `A list of all directives supported by this server.`,
				Type: NewNonNull(NewList(
					NewNonNull(DirectiveType),
				)),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if schema, ok := p.Source.(Schema); ok {
						return schema.Directives(), nil
					}
					return nil, nil
				},
			},
		},
	})

	EnumValueType = NewObject(ObjectConfig{
		Name: "__EnumValue",
		Description: "One possible value for a given Enum. Enum values are unique values, not " +
			"a placeholder for a string or numeric value. However an Enum value is " +
			"returned in a JSON response as a string.",
		Fields: Fields{
			"name": &Field{
				Type: NewNonNull(String),
			},
			"description": &Field{
				Type: String,
			},
			"isDeprecated": &Field{
				Type: NewNonNull(Boolean),
				Resolve: func(p ResolveParams) (interface{}, error) {
					if field, ok := p.Source.(*EnumValueDefinition); ok {
						return field.sdlDeprecation.isDeprecated(field.DeprecationReason), nil
					}
					return false, nil
				},
			},
			"deprecationReason": &Field{
				Type: String,
				Resolve: func(p ResolveParams) (interface{}, error) {
					if field, ok := p.Source.(*EnumValueDefinition); ok {
						return field.sdlDeprecation.reason(field.DeprecationReason), nil
					}
					return nil, nil
				},
			},
		},
	})

	// Again, adding field configs to __Type that have cyclic reference here
	// because golang don't like them too much during init/compile-time
	TypeType.AddFieldConfig("fields", &Field{
		Type: NewList(NewNonNull(FieldType)),
		Args: FieldConfigArgument{
			"includeDeprecated": &ArgumentConfig{
				Type:         Boolean,
				DefaultValue: false,
			},
		},
		Resolve: func(p ResolveParams) (interface{}, error) {
			includeDeprecated, _ := p.Args["includeDeprecated"].(bool)
			switch ttype := p.Source.(type) {
			case *Object:
				if ttype == nil {
					return nil, nil
				}
				fields := []*FieldDefinition{}
				var fieldNames sort.StringSlice
				for name, field := range ttype.Fields() {
					if !includeDeprecated && field.sdlDeprecation.isDeprecated(field.DeprecationReason) {
						continue
					}
					fieldNames = append(fieldNames, name)
				}
				sort.Sort(fieldNames)
				for _, name := range fieldNames {
					fields = append(fields, ttype.Fields()[name])
				}
				return fields, nil
			case *Interface:
				if ttype == nil {
					return nil, nil
				}
				fields := []*FieldDefinition{}
				for _, field := range ttype.Fields() {
					if !includeDeprecated && field.sdlDeprecation.isDeprecated(field.DeprecationReason) {
						continue
					}
					fields = append(fields, field)
				}
				slices.SortFunc(fields, func(a, b *FieldDefinition) int { return strings.Compare(a.Name, b.Name) })
				return fields, nil
			}
			return nil, nil
		},
	})
	TypeType.AddFieldConfig("interfaces", &Field{
		Type: NewList(NewNonNull(TypeType)),
		Resolve: func(p ResolveParams) (interface{}, error) {
			switch ttype := p.Source.(type) {
			case *Object:
				return ttype.Interfaces(), nil
			case *Interface:
				return ttype.Interfaces(), nil
			}
			return nil, nil
		},
	})
	TypeType.AddFieldConfig("possibleTypes", &Field{
		Type: NewList(NewNonNull(TypeType)),
		Resolve: func(p ResolveParams) (interface{}, error) {
			switch ttype := p.Source.(type) {
			case *Interface:
				return p.Info.Schema.PossibleTypes(ttype), nil
			case *Union:
				return p.Info.Schema.PossibleTypes(ttype), nil
			}
			return nil, nil
		},
	})
	TypeType.AddFieldConfig("enumValues", &Field{
		Type: NewList(NewNonNull(EnumValueType)),
		Args: FieldConfigArgument{
			"includeDeprecated": &ArgumentConfig{
				Type:         Boolean,
				DefaultValue: false,
			},
		},
		Resolve: func(p ResolveParams) (interface{}, error) {
			includeDeprecated, _ := p.Args["includeDeprecated"].(bool)
			if ttype, ok := p.Source.(*Enum); ok {
				if includeDeprecated {
					return ttype.Values(), nil
				}
				values := []*EnumValueDefinition{}
				for _, value := range ttype.Values() {
					if value.sdlDeprecation.isDeprecated(value.DeprecationReason) {
						continue
					}
					values = append(values, value)
				}
				return values, nil
			}
			return nil, nil
		},
	})
	TypeType.AddFieldConfig("inputFields", &Field{
		Type: NewList(NewNonNull(InputValueType)),
		Args: includeDeprecatedArgs(),
		Resolve: func(p ResolveParams) (interface{}, error) {
			if ttype, ok := p.Source.(*InputObject); ok {
				includeDeprecated, _ := p.Args["includeDeprecated"].(bool)
				fields := []*InputObjectField{}
				for _, field := range ttype.Fields() {
					if includeDeprecated || !field.sdlDeprecation.isDeprecated(field.DeprecationReason) {
						fields = append(fields, field)
					}
				}
				slices.SortFunc(fields, func(a, b *InputObjectField) int { return strings.Compare(a.PrivateName, b.PrivateName) })
				return fields, nil
			}
			return nil, nil
		},
	})
	TypeType.AddFieldConfig("ofType", &Field{
		Type: TypeType,
	})
	TypeType.AddFieldConfig("specifiedByURL", &Field{
		Type: String,
		Resolve: func(p ResolveParams) (interface{}, error) {
			if scalar, ok := p.Source.(*Scalar); ok && scalar.SpecifiedByURL() != "" {
				return scalar.SpecifiedByURL(), nil
			}
			return nil, nil
		},
	})
	TypeType.AddFieldConfig("isOneOf", &Field{
		Type: Boolean,
		Resolve: func(p ResolveParams) (interface{}, error) {
			if object, ok := p.Source.(*InputObject); ok {
				return object.IsOneOf(), nil
			}
			return nil, nil
		},
	})

	for _, object := range []*Object{SchemaType, DirectiveType, TypeType, FieldType, InputValueType, EnumValueType} {
		for _, field := range object.typeConfig.Fields.(Fields) {
			if field.Resolve != nil {
				field.reader = codePointer(field.Resolve)
			}
		}
	}

	SchemaType.ensureCache()
	DirectiveType.ensureCache()
	TypeType.ensureCache()
	FieldType.ensureCache()
	InputValueType.ensureCache()
	EnumValueType.ensureCache()

	// Note that these are FieldDefinition and not FieldConfig,
	// so the format for args is different.
	SchemaMetaFieldDef = &FieldDefinition{
		Name:        "__schema",
		Type:        NewNonNull(SchemaType),
		Description: "Access the current type schema of this server.",
		Args:        []*Argument{},
		Resolve: func(p ResolveParams) (interface{}, error) {
			return p.Info.Schema, nil
		},
	}
	TypeMetaFieldDef = &FieldDefinition{
		Name:        "__type",
		Type:        TypeType,
		Description: "Request the type information of a single type.",
		Args: []*Argument{
			{
				PrivateName: "name",
				Type:        NewNonNull(String),
			},
		},
		Resolve: func(p ResolveParams) (interface{}, error) {
			name, ok := p.Args["name"].(string)
			if !ok {
				return nil, nil
			}
			return p.Info.Schema.Type(name), nil
		},
	}

	TypeNameMetaFieldDef = &FieldDefinition{
		Name:        "__typename",
		Type:        NewNonNull(String),
		Description: "The name of the current Object type at runtime.",
		Args:        []*Argument{},
		Resolve: func(p ResolveParams) (interface{}, error) {
			return p.Info.ParentType.Name(), nil
		},
	}
	for _, field := range []*FieldDefinition{SchemaMetaFieldDef, TypeMetaFieldDef, TypeNameMetaFieldDef} {
		field.reader = codePointer(field.Resolve)
	}
}

// Produces a GraphQL Value AST given a Golang value.
//
// Optionally, a GraphQL type may be provided, which will be used to
// disambiguate between value primitives.
//
// | JSON Value    | GraphQL Value        |
// | ------------- | -------------------- |
// | Object        | Input Object         |
// | Array         | List                 |
// | Boolean       | Boolean              |
// | String        | String / Enum Value  |
// | Number        | Int / Float          |

type astValueVisit struct {
	ptr     uintptr
	typ     reflect.Type
	length  int
	gqlType Type
	// field and omittable record inputFieldOmittable's decision for a field
	// for the rest of one top-level call.
	field     *InputObjectField
	omittable bool
}

func astFromValue(value interface{}, ttype Type) ast.Value {
	return astFromValueWithCompoundScalars(value, ttype, false)
}

func astFromValueWithCompoundScalars(value interface{}, ttype Type, compoundScalars bool) ast.Value {
	// Created here so that every nested call shares the decisions recorded
	// by inputFieldOmittable.
	node := astFromValueSeen(value, ttype, compoundScalars, true, map[astValueVisit]bool{})
	if node == unrepresentableValue {
		return nil
	}
	return node
}

// unrepresentableValue marks a value that has no valid literal of its type,
// such as a Go value that is not one of an enum's values. The field or list
// holding it is left out, and a default made of it is not printed.
var unrepresentableValue ast.Value = &ast.NullValue{}

// astFromValueSeen returns unrepresentableValue when check is set and the
// literal built for an enum or a specified scalar is not valid for that type,
// or the type is a scalar of the library that cannot serialize the value.
func astFromValueSeen(value interface{}, ttype Type, compoundScalars, check bool, seen map[astValueVisit]bool) ast.Value {
	node := astFromValueUnchecked(value, ttype, compoundScalars, check, seen)
	if !check || node == nil || node == unrepresentableValue {
		return node
	}
	switch leaf := ttype.(type) {
	case *Enum:
		// By name, since an enum value may hold a nil internal value.
		if name, ok := node.(*ast.EnumValue); !ok || leaf.getNameLookup()[name.Value] == nil {
			return unrepresentableValue
		}
	case *Scalar:
		if leaf == ID {
			// ID prints numbers as given, and a whole float such as 1.0
			// prints as 1, a valid ID; only other texts have no ID literal.
			switch node := node.(type) {
			case *ast.BooleanValue:
				return unrepresentableValue
			case *ast.FloatValue:
				if strings.ContainsAny(node.Value, ".eEIN") {
					return unrepresentableValue
				}
			}
			return node
		}
		if isSpecifiedScalarName(leaf.Name()) {
			if valid, _ := isValidLiteralValue(leaf, node); !valid {
				return unrepresentableValue
			}
			// Float.ParseLiteral accepts "+Inf", which is not a GraphQL token.
			if float, ok := node.(*ast.FloatValue); ok {
				if f, err := strconv.ParseFloat(float.Value, 64); err != nil || math.IsInf(f, 0) {
					return unrepresentableValue
				}
			}
		}
	}
	return node
}

func astFromValueUnchecked(value interface{}, ttype Type, compoundScalars, check bool, seen map[astValueVisit]bool) ast.Value {
	if ttype, ok := ttype.(*NonNull); ok {
		// Note: we're not checking that the result is non-null.
		// This function is not responsible for validating the input value.
		val := astFromValueSeen(value, ttype.OfType, compoundScalars, check, seen)
		if _, isNull := val.(*ast.NullValue); isNull && check && (ttype.OfType == JSON || ttype.OfType == JSONObject) {
			// A value whose JSON is null, such as a nil map.
			return unrepresentableValue
		}
		return val
	}
	if isNullish(value) {
		return nil
	}
	valueVal := reflect.ValueOf(value)
	var pushed []astValueVisit
	defer func() {
		for _, key := range pushed {
			delete(seen, key)
		}
	}()
	for valueVal.Kind() == reflect.Pointer || valueVal.Kind() == reflect.Interface {
		if valueVal.IsNil() {
			return nil
		}
		if valueVal.Kind() == reflect.Pointer {
			key := astValueVisit{ptr: valueVal.Pointer(), typ: valueVal.Type(), gqlType: ttype}
			if seen[key] {
				return nil
			}
			if seen == nil {
				seen = map[astValueVisit]bool{}
			}
			seen[key] = true
			pushed = append(pushed, key)
		}
		valueVal = valueVal.Elem()
	}

	// Convert Golang slice or array to GraphQL list. If the Type is a list, but
	// the value is not a list-like sequence (or is a scalar-like array such as a
	// [16]byte UUID implementing fmt.Stringer), convert the value using the list's
	// item type.
	if ttype, ok := ttype.(*List); ok {
		if isListOfValues(valueVal) {
			if valueVal.Kind() == reflect.Slice && valueVal.Len() > 0 {
				key := astValueVisit{ptr: valueVal.Pointer(), typ: valueVal.Type(), length: valueVal.Len()}
				if seen[key] {
					return nil
				}
				if seen == nil {
					seen = map[astValueVisit]bool{}
				}
				seen[key] = true
				defer delete(seen, key)
			}
			itemType := ttype.OfType
			values := []ast.Value{}
			for i := 0; i < valueVal.Len(); i++ {
				item := valueVal.Index(i).Interface()
				itemAST := astFromValueSeen(item, itemType, compoundScalars, check, seen)
				if itemAST == unrepresentableValue {
					// Dropping the item would print a different list.
					return unrepresentableValue
				}
				if itemAST == nil {
					// Keeps the position of a nil item.
					itemAST = ast.NewNullValue(&ast.NullValue{})
				}
				values = append(values, itemAST)
			}
			return ast.NewListValue(&ast.ListValue{
				Values: values,
			})
		}
		// Because GraphQL will accept single values as a "list of one" when
		// expecting a list, if there's a non-array value and an expected list type,
		// create an AST using the list's item type. Release the pointer visits
		// added for this wrapper so the recursive call sees the original value
		// (preserving pointer-receiver Serialize methods) without false cycles.
		for _, key := range pushed {
			delete(seen, key)
		}
		pushed = nil
		val := astFromValueSeen(value, ttype.OfType, compoundScalars, check, seen)
		return val
	}

	if ttype, ok := ttype.(*InputObject); ok && valueVal.Kind() == reflect.Map && valueVal.Type().Key().Kind() == reflect.String {
		if valueVal.Len() > 0 {
			key := astValueVisit{ptr: valueVal.Pointer(), typ: valueVal.Type(), gqlType: ttype}
			if seen[key] {
				return nil
			}
			if seen == nil {
				seen = map[astValueVisit]bool{}
			}
			seen[key] = true
			defer delete(seen, key)
		}
		fields := ttype.Fields()
		var objectFields []*ast.ObjectField
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			fieldValue := valueVal.MapIndex(reflect.ValueOf(name).Convert(valueVal.Type().Key()))
			if !fieldValue.IsValid() {
				if !absentFieldValid(ttype, fields[name], compoundScalars, check, seen) {
					return unrepresentableValue
				}
				continue
			}
			fieldAST := astFromValueSeen(fieldValue.Interface(), fields[name].Type, compoundScalars, check, seen)
			if fieldAST == unrepresentableValue {
				if !inputFieldOmittable(ttype, fields[name], compoundScalars, seen) {
					return unrepresentableValue
				}
				continue
			}
			if fieldAST == nil {
				// A key present with a nil value is an explicit null, unlike
				// a missing key.
				fieldAST = ast.NewNullValue(&ast.NullValue{})
			}
			objectFields = append(objectFields, ast.NewObjectField(&ast.ObjectField{
				Name:  ast.NewName(&ast.Name{Value: name}),
				Value: fieldAST,
			}))
		}
		return ast.NewObjectValue(&ast.ObjectValue{Fields: objectFields})
	}

	if ttype, ok := ttype.(*InputObject); ok && valueVal.Kind() == reflect.Struct {
		structFields, _ := promotedFields(valueVal.Type(), true, true)
		fields := ttype.Fields()
		var objectFields []*ast.ObjectField
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			fieldValue, ok := inputStructFieldValue(valueVal, structFields, name)
			if !ok {
				if !absentFieldValid(ttype, fields[name], compoundScalars, check, seen) {
					return unrepresentableValue
				}
				continue
			}
			fieldDef := fields[name]
			_, isNonNull := fieldDef.Type.(*NonNull)
			emitNullForNil := !ttype.IsOneOf() && !isNonNull && (fieldDef.DefaultValue != nil || fieldDef.hasNullDefault)
			fieldAST, emit := astFromStructField(fieldValue, fieldDef.Type, compoundScalars, check, emitNullForNil, seen)
			if !emit {
				if !absentFieldValid(ttype, fieldDef, compoundScalars, check, seen) {
					return unrepresentableValue
				}
				continue
			}
			if fieldAST == unrepresentableValue {
				if !inputFieldOmittable(ttype, fieldDef, compoundScalars, seen) {
					return unrepresentableValue
				}
				continue
			}
			objectFields = append(objectFields, ast.NewObjectField(&ast.ObjectField{
				Name:  ast.NewName(&ast.Name{Value: name}),
				Value: fieldAST,
			}))
		}
		return ast.NewObjectValue(&ast.ObjectValue{Fields: objectFields})
	}

	if ttype == JSON || ttype == JSONObject {
		if node := literalFromJSON(ttype.(*Scalar), value, check); node != nil {
			return node
		}
		return unrepresentableValue
	}

	// ID is printed as given: its Serialize turns an int into a string, and
	// both 123 and "123" are valid ID literals that were printed as such.
	if ttype, ok := ttype.(Leaf); ok && ttype != ID {
		serializeInput := value
		if scalar, isScalar := ttype.(*Scalar); isScalar && isSpecifiedScalarName(scalar.Name()) && valueVal.IsValid() && len(pushed) > 0 {
			switch valueVal.Kind() {
			case reflect.Bool,
				reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
				reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
				reflect.Float32, reflect.Float64,
				reflect.String:
				serializeInput = valueVal.Interface()
			}
		}
		serialized := serializeDefault(ttype, serializeInput)
		if serialized == nil && valueVal.IsValid() && len(pushed) > 0 && serializeInput == value {
			serialized = serializeDefault(ttype, valueVal.Interface())
		}
		if serialized == nil && check && (ttype == Int64 || ttype == Uint64) {
			// Before fmt, which never ends on a map that contains itself.
			return unrepresentableValue
		}
		if serialized != nil {
			if _, isEnum := ttype.(*Enum); isEnum {
				if name, ok := serialized.(string); ok {
					return ast.NewEnumValue(&ast.EnumValue{Value: name})
				}
			}
			value = serialized
			valueVal = reflect.ValueOf(value)
			var serSeen map[astValueVisit]bool
			for valueVal.IsValid() && (valueVal.Kind() == reflect.Pointer || valueVal.Kind() == reflect.Interface) {
				if valueVal.IsNil() {
					return nil
				}
				if valueVal.Kind() == reflect.Pointer {
					key := astValueVisit{ptr: valueVal.Pointer(), typ: valueVal.Type()}
					if serSeen[key] {
						return nil
					}
					if serSeen == nil {
						serSeen = map[astValueVisit]bool{}
					}
					serSeen[key] = true
				}
				valueVal = valueVal.Elem()
			}
		}
	}

	if compoundScalars {
		if scalar, isScalar := ttype.(*Scalar); isScalar && !isSpecifiedScalarName(scalar.Name()) {
			if node := schemaASTCompoundScalar(valueVal, nil); node != nil {
				return node
			}
			if node := schemaASTScalarFloat(valueVal); node != nil {
				return node
			}
		}
	}

	// Dereference pointers to primitive values (for example *string or *int on
	// ID) while keeping pointer receivers (such as *big.Int) intact for fmt.Stringer.
	if valueVal.IsValid() {
		switch valueVal.Kind() {
		case reflect.Bool,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Float32, reflect.Float64,
			reflect.String:
			value = valueVal.Interface()
		}
	}

	if value, ok := value.(bool); ok {
		return ast.NewBooleanValue(&ast.BooleanValue{
			Value: value,
		})
	}
	// Through reflect, so that a named integer type with a String method
	// still prints as a number.
	switch rv := reflect.ValueOf(value); rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return ast.NewIntValue(&ast.IntValue{Value: strconv.FormatInt(rv.Int(), 10)})
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return ast.NewIntValue(&ast.IntValue{Value: strconv.FormatUint(rv.Uint(), 10)})
	}
	if value, ok := value.(float32); ok {
		return ast.NewFloatValue(&ast.FloatValue{
			Value: fmt.Sprintf("%v", value),
		})
	}
	if value, ok := value.(float64); ok {
		return ast.NewFloatValue(&ast.FloatValue{
			Value: fmt.Sprintf("%v", value),
		})
	}

	if value, ok := value.(string); ok {
		if enum, ok := ttype.(*Enum); ok && enum.getNameLookup()[value] != nil {
			return ast.NewEnumValue(&ast.EnumValue{
				Value: fmt.Sprintf("%v", value),
			})
		}
		return ast.NewStringValue(&ast.StringValue{
			Value: fmt.Sprintf("%v", value),
		})
	}

	// fallback, treat as string
	return ast.NewStringValue(&ast.StringValue{
		Value: fmt.Sprintf("%v", value),
	})
}

// isListOfValues reports whether v, a default value of a list type, is a list
// and not a single item.
func isListOfValues(v reflect.Value) bool {
	isArrayList := v.Kind() == reflect.Array &&
		v.Type().Elem().Kind() != reflect.Uint8 &&
		!v.Type().Implements(reflect.TypeFor[fmt.Stringer]()) &&
		!reflect.PointerTo(v.Type()).Implements(reflect.TypeFor[fmt.Stringer]())
	return v.Kind() == reflect.Slice || isArrayList
}

// serializeDefault serializes a default value with its type, as graphql-js
// does before printing it. It returns nil when the type cannot serialize the
// value, so that the caller keeps the value as given instead of dropping it.
func serializeDefault(t Leaf, value interface{}) (serialized interface{}) {
	if catchPanic(func() { serialized = t.Serialize(value) }) != nil {
		return nil
	}
	return serialized
}

func inputStructFieldMatches(field reflect.StructField, options gqlTag, name string) bool {
	if options.name != "" {
		return options.name == name
	}
	if n := tagName(field, "graphql"); n != "" && n != "-" {
		return n == name
	}
	if n := tagName(field, "json"); n != "" && n != "-" {
		return n == name
	}
	return strings.EqualFold(field.Name, name)
}

func inputStructFieldValue(v reflect.Value, fields []structField, name string) (reflect.Value, bool) {
	for _, f := range fields {
		if !inputStructFieldMatches(f.field, f.options, name) {
			continue
		}
		field, err := v.FieldByIndexErr(f.index)
		if err != nil || !field.CanInterface() {
			return reflect.Value{}, false
		}
		return field, true
	}
	// Fallback for an anonymous embedded struct modeled as a nested input field.
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.Anonymous || !sf.IsExported() {
			continue
		}
		options, err := parseGQLTag(sf.Tag.Get("gql"))
		if err != nil {
			options = gqlTag{}
		}
		if options.omitted(sf, true) {
			continue
		}
		if !inputStructFieldMatches(sf, options, name) {
			continue
		}
		return v.Field(i), true
	}
	return reflect.Value{}, false
}

// inputFieldOmittable reports whether an input object literal stays valid
// without field: the object is not a OneOf and the field is nullable or has a
// default that is printed.
func inputFieldOmittable(object *InputObject, field *InputObjectField, compoundScalars bool, seen map[astValueVisit]bool) bool {
	if object.IsOneOf() {
		return false
	}
	if _, isNonNull := field.Type.(*NonNull); !isNonNull {
		return true
	}
	if field.DefaultValue == nil {
		return field.hasNullDefault
	}
	// Each field is decided once per call, which keeps a chain of such
	// defaults linear; a field met again while being decided, through a
	// default that leads back to itself, is not omittable.
	visit := astValueVisit{field: field}
	if seen[visit] {
		return seen[astValueVisit{field: field, omittable: true}]
	}
	seen[visit] = true
	node := astFromValueSeen(field.DefaultValue, field.Type, compoundScalars, true, seen)
	omittable := node != nil && node != unrepresentableValue
	if omittable {
		seen[astValueVisit{field: field, omittable: true}] = true
	}
	return omittable
}

// absentFieldValid reports whether an input object literal that does not
// set field is still valid. A non-null field with a Go default relies on that
// default, which is valid only if it is printed; other fields keep the
// output they always had.
func absentFieldValid(object *InputObject, field *InputObjectField, compoundScalars, check bool, seen map[astValueVisit]bool) bool {
	if _, isNonNull := field.Type.(*NonNull); !check || !isNonNull || field.DefaultValue == nil || object.IsOneOf() {
		return true
	}
	return inputFieldOmittable(object, field, compoundScalars, seen)
}

func astFromStructField(fieldValue reflect.Value, fieldType Type, compoundScalars, check, emitNullForNil bool, seen map[astValueVisit]bool) (ast.Value, bool) {
	if fieldValue.Kind() == reflect.Pointer && isOptionalType(fieldValue.Type().Elem()) {
		if fieldValue.IsNil() {
			return nil, false
		}
		fieldValue = fieldValue.Elem()
	}
	if isOptionalType(fieldValue.Type()) {
		ptr := reflect.New(fieldValue.Type())
		ptr.Elem().Set(fieldValue)
		state := ptr.Interface().(interface{ State() ArgumentState }).State()
		switch state {
		case ArgumentOmitted:
			return nil, false
		case ArgumentNull:
			return ast.NewNullValue(&ast.NullValue{}), true
		default:
			inner := ptr.Interface().(optionalTarget).optionalValue().Interface()
			fieldAST := astFromValueSeen(inner, fieldType, compoundScalars, check, seen)
			if fieldAST == nil {
				fieldAST = ast.NewNullValue(&ast.NullValue{})
			}
			return fieldAST, true
		}
	}
	switch fieldValue.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		if fieldValue.IsNil() {
			if emitNullForNil {
				return ast.NewNullValue(&ast.NullValue{}), true
			}
			return nil, false
		}
	}
	fieldAST := astFromValueSeen(fieldValue.Interface(), fieldType, compoundScalars, check, seen)
	if fieldAST == nil {
		return nil, false
	}
	return fieldAST, true
}

// includeDeprecatedArgs returns the includeDeprecated argument of the
// introspection fields that list arguments and input fields.
func includeDeprecatedArgs() FieldConfigArgument {
	return FieldConfigArgument{
		"includeDeprecated": &ArgumentConfig{
			Type:         Boolean,
			DefaultValue: false,
		},
	}
}

// argumentsShown returns args without the deprecated ones, unless the
// includeDeprecated argument of p is true.
func argumentsShown(args []*Argument, p ResolveParams) []*Argument {
	if includeDeprecated, _ := p.Args["includeDeprecated"].(bool); includeDeprecated {
		return args
	}
	shown := make([]*Argument, 0, len(args))
	for _, arg := range args {
		if !arg.sdlDeprecation.isDeprecated(arg.DeprecationReason) {
			shown = append(shown, arg)
		}
	}
	return shown
}

// inputValueDeprecationReason returns the deprecation reason of an argument
// or input field, and "" for any other value.
func inputValueDeprecationReason(source interface{}) string {
	switch value := source.(type) {
	case *Argument:
		return value.DeprecationReason
	case *InputObjectField:
		return value.DeprecationReason
	}
	return ""
}

func inputValueDeprecationKind(source interface{}) sdlDeprecationKind {
	switch value := source.(type) {
	case *Argument:
		return value.sdlDeprecation
	case *InputObjectField:
		return value.sdlDeprecation
	default:
		return sdlNotDeprecated
	}
}
