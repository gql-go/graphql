package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// SchemaElementKind tells which element of a schema a SchemaElement is.
type SchemaElementKind string

// The kinds of SchemaElement, named as in graphql-js.
const (
	SchemaElementNamedType         SchemaElementKind = "NamedType"
	SchemaElementField             SchemaElementKind = "Field"
	SchemaElementInputField        SchemaElementKind = "InputField"
	SchemaElementEnumValue         SchemaElementKind = "EnumValue"
	SchemaElementFieldArgument     SchemaElementKind = "FieldArgument"
	SchemaElementDirective         SchemaElementKind = "Directive"
	SchemaElementDirectiveArgument SchemaElementKind = "DirectiveArgument"
)

// SchemaElement is the element of a schema that a schema coordinate names.
// Type is the named type, or the type that holds the field, input field or
// enum value; Field, InputField, EnumValue, Argument and Directive are set
// for the kinds that name them, and nil otherwise.
type SchemaElement struct {
	Kind       SchemaElementKind
	Type       Type
	Field      *FieldDefinition
	InputField *InputObjectField
	EnumValue  *EnumValueDefinition
	Argument   *Argument
	Directive  *Directive
}

// ResolveSchemaCoordinate parses a schema coordinate, such as
// Query.books(author:) or @deprecated(reason:), and returns the element of
// schema it names, as graphql-js's resolveSchemaCoordinate does. It returns
// nil and no error when the element does not exist, and an error when the
// coordinate is not valid or the type, field or directive that would hold
// the element does not exist. schema must not be nil.
func ResolveSchemaCoordinate(schema *Schema, coordinate string) (*SchemaElement, error) {
	parsed, err := parser.ParseSchemaCoordinate(parser.ParseParams{Source: coordinate})
	if err != nil {
		return nil, err
	}
	return ResolveASTSchemaCoordinate(schema, parsed)
}

// ResolveASTSchemaCoordinate returns the element of schema that a parsed
// schema coordinate names, as ResolveSchemaCoordinate does. A nil
// coordinate, including a nil *ast.TypeCoordinate or other nil node pointer,
// gives an error; schema must not be nil.
func ResolveASTSchemaCoordinate(schema *Schema, coordinate ast.SchemaCoordinate) (*SchemaElement, error) {
	switch c := coordinate.(type) {
	case *ast.TypeCoordinate:
		if c != nil {
			if t := schema.Type(coordinateName(c.Name)); t != nil {
				return &SchemaElement{Kind: SchemaElementNamedType, Type: t}, nil
			}
			return nil, nil
		}
	case *ast.MemberCoordinate:
		if c != nil {
			return resolveMemberCoordinate(schema, coordinateName(c.Name), coordinateName(c.MemberName))
		}
	case *ast.ArgumentCoordinate:
		if c != nil {
			return resolveArgumentCoordinate(schema, coordinateName(c.Name), coordinateName(c.FieldName), coordinateName(c.ArgumentName))
		}
	case *ast.DirectiveCoordinate:
		if c != nil {
			if d := schema.Directive(coordinateName(c.Name)); d != nil {
				return &SchemaElement{Kind: SchemaElementDirective, Directive: d}, nil
			}
			return nil, nil
		}
	case *ast.DirectiveArgumentCoordinate:
		if c != nil {
			return resolveDirectiveArgumentCoordinate(schema, coordinateName(c.Name), coordinateName(c.ArgumentName))
		}
	}
	// What is left is a nil coordinate, or a type that embeds a node.
	return nil, fmt.Errorf("graphql: nil or unknown schema coordinate %T", coordinate)
}

func resolveDirectiveArgumentCoordinate(schema *Schema, directiveName, argumentName string) (*SchemaElement, error) {
	d := schema.Directive(directiveName)
	if d == nil {
		return nil, invariantf(false, `Expected %q to be defined as a directive in the schema.`, directiveName)
	}
	if arg := argumentNamed(d.Args, argumentName); arg != nil {
		return &SchemaElement{Kind: SchemaElementDirectiveArgument, Directive: d, Argument: arg}, nil
	}
	return nil, nil
}

func resolveMemberCoordinate(schema *Schema, typeName, memberName string) (*SchemaElement, error) {
	t := schema.Type(typeName)
	if t == nil {
		return nil, invariantf(false, `Expected %q to be defined as a type in the schema.`, typeName)
	}
	switch t := t.(type) {
	case *Enum:
		for _, value := range t.Values() {
			if value.Name == memberName {
				return &SchemaElement{Kind: SchemaElementEnumValue, Type: t, EnumValue: value}, nil
			}
		}
		return nil, nil
	case *InputObject:
		if field := t.Fields()[memberName]; field != nil {
			return &SchemaElement{Kind: SchemaElementInputField, Type: t, InputField: field}, nil
		}
		return nil, nil
	case *Object, *Interface:
		if field := fieldsOf(t)[memberName]; field != nil {
			return &SchemaElement{Kind: SchemaElementField, Type: t, Field: field}, nil
		}
		return nil, nil
	}
	return nil, invariantf(false, `Expected %q to be an Enum, Input Object, Object or Interface type.`, typeName)
}

func resolveArgumentCoordinate(schema *Schema, typeName, fieldName, argumentName string) (*SchemaElement, error) {
	t := schema.Type(typeName)
	if t == nil {
		return nil, invariantf(false, `Expected %q to be defined as a type in the schema.`, typeName)
	}
	fields := fieldsOf(t)
	if fields == nil {
		return nil, invariantf(false, `Expected %q to be an object type or interface type.`, typeName)
	}
	field := fields[fieldName]
	if field == nil {
		return nil, invariantf(false, `Expected %q to exist as a field of type %q in the schema.`, fieldName, typeName)
	}
	if arg := argumentNamed(field.Args, argumentName); arg != nil {
		return &SchemaElement{Kind: SchemaElementFieldArgument, Type: t, Field: field, Argument: arg}, nil
	}
	return nil, nil
}

// fieldsOf returns the fields of an object or interface type, and nil for
// another type.
func fieldsOf(t Type) FieldDefinitionMap {
	switch t := t.(type) {
	case *Object:
		return t.Fields()
	case *Interface:
		return t.Fields()
	}
	return nil
}

func argumentNamed(args []*Argument, name string) *Argument {
	for _, arg := range args {
		if arg.Name() == name {
			return arg
		}
	}
	return nil
}

// coordinateName returns the value of a name of a coordinate built by hand,
// which may leave it nil.
func coordinateName(name *ast.Name) string {
	if name == nil {
		return ""
	}
	return name.Value
}
