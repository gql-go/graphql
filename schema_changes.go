package graphql

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/printer"
)

// SchemaChangeKind identifies the kind of a breaking or dangerous schema change.
type SchemaChangeKind string

const (
	// SchemaTypeRemoved identifies a type that is absent from the new schema.
	SchemaTypeRemoved SchemaChangeKind = "TYPE_REMOVED"
	// SchemaTypeChangedKind identifies a type with a different kind.
	SchemaTypeChangedKind SchemaChangeKind = "TYPE_CHANGED_KIND"
	// SchemaRootTypeChanged identifies a root operation removed or assigned a different type.
	SchemaRootTypeChanged SchemaChangeKind = "ROOT_TYPE_CHANGED"
	// SchemaTypeRemovedFromUnion identifies a union member that was removed.
	SchemaTypeRemovedFromUnion SchemaChangeKind = "TYPE_REMOVED_FROM_UNION"
	// SchemaValueRemovedFromEnum identifies an enum value that was removed.
	SchemaValueRemovedFromEnum SchemaChangeKind = "VALUE_REMOVED_FROM_ENUM"
	// SchemaRequiredInputFieldAdded identifies a newly required input object field.
	SchemaRequiredInputFieldAdded SchemaChangeKind = "REQUIRED_INPUT_FIELD_ADDED"
	// SchemaInputObjectBecameOneOf identifies a new OneOf constraint on an existing input object.
	SchemaInputObjectBecameOneOf SchemaChangeKind = "INPUT_OBJECT_BECAME_ONE_OF"
	// SchemaImplementedInterfaceRemoved identifies an interface a type no longer implements.
	SchemaImplementedInterfaceRemoved SchemaChangeKind = "IMPLEMENTED_INTERFACE_REMOVED"
	// SchemaFieldRemoved identifies a field that was removed.
	SchemaFieldRemoved SchemaChangeKind = "FIELD_REMOVED"
	// SchemaFieldChangedKind identifies an incompatible change to a field type.
	SchemaFieldChangedKind SchemaChangeKind = "FIELD_CHANGED_KIND"
	// SchemaRequiredArgAdded identifies a newly required field argument.
	SchemaRequiredArgAdded SchemaChangeKind = "REQUIRED_ARG_ADDED"
	// SchemaArgRemoved identifies a field argument that was removed.
	SchemaArgRemoved SchemaChangeKind = "ARG_REMOVED"
	// SchemaArgChangedKind identifies an incompatible change to a field argument type.
	SchemaArgChangedKind SchemaChangeKind = "ARG_CHANGED_KIND"
	// SchemaDirectiveRemoved identifies a directive that was removed.
	SchemaDirectiveRemoved SchemaChangeKind = "DIRECTIVE_REMOVED"
	// SchemaDirectiveArgRemoved identifies a directive argument that was removed.
	SchemaDirectiveArgRemoved SchemaChangeKind = "DIRECTIVE_ARG_REMOVED"
	// SchemaDirectiveArgChangedKind identifies an incompatible change to a directive argument type.
	SchemaDirectiveArgChangedKind SchemaChangeKind = "DIRECTIVE_ARG_CHANGED_KIND"
	// SchemaRequiredDirectiveArgAdded identifies a newly required directive argument.
	SchemaRequiredDirectiveArgAdded SchemaChangeKind = "REQUIRED_DIRECTIVE_ARG_ADDED"
	// SchemaDirectiveRepeatableRemoved identifies a directive that can no longer repeat.
	SchemaDirectiveRepeatableRemoved SchemaChangeKind = "DIRECTIVE_REPEATABLE_REMOVED"
	// SchemaDirectiveLocationRemoved identifies a location where a directive can no longer appear.
	SchemaDirectiveLocationRemoved SchemaChangeKind = "DIRECTIVE_LOCATION_REMOVED"
	// SchemaValueAddedToEnum identifies an enum value that was added.
	SchemaValueAddedToEnum SchemaChangeKind = "VALUE_ADDED_TO_ENUM"
	// SchemaTypeAddedToUnion identifies a union member that was added.
	SchemaTypeAddedToUnion SchemaChangeKind = "TYPE_ADDED_TO_UNION"
	// SchemaOptionalInputFieldAdded identifies an optional input object field that was added.
	SchemaOptionalInputFieldAdded SchemaChangeKind = "OPTIONAL_INPUT_FIELD_ADDED"
	// SchemaOptionalArgAdded identifies an optional field argument that was added.
	SchemaOptionalArgAdded SchemaChangeKind = "OPTIONAL_ARG_ADDED"
	// SchemaImplementedInterfaceAdded identifies an interface a type now implements.
	SchemaImplementedInterfaceAdded SchemaChangeKind = "IMPLEMENTED_INTERFACE_ADDED"
	// SchemaArgDefaultValueChange identifies an added, changed or removed argument default.
	SchemaArgDefaultValueChange SchemaChangeKind = "ARG_DEFAULT_VALUE_CHANGE"
	// SchemaInputFieldDefaultValueChange identifies an added, changed or removed input field default.
	SchemaInputFieldDefaultValueChange SchemaChangeKind = "INPUT_FIELD_DEFAULT_VALUE_CHANGE"
)

// SchemaChange describes a change between an older and a newer schema.
type SchemaChange struct {
	Kind        SchemaChangeKind `json:"kind"`
	Description string           `json:"description"`
}

// FindBreakingChanges reports changes in newSchema that can invalidate
// operations valid against oldSchema. Results are in deterministic order.
func FindBreakingChanges(oldSchema, newSchema Schema) []SchemaChange {
	return detectSchemaChanges(oldSchema, newSchema).breaking
}

// FindDangerousChanges reports compatible changes in newSchema that can
// affect existing clients. Results are in deterministic order.
func FindDangerousChanges(oldSchema, newSchema Schema) []SchemaChange {
	return detectSchemaChanges(oldSchema, newSchema).dangerous
}

type schemaChanges struct {
	breaking  []SchemaChange
	dangerous []SchemaChange
}

func (c *schemaChanges) addBreaking(kind SchemaChangeKind, format string, args ...interface{}) {
	c.breaking = append(c.breaking, SchemaChange{Kind: kind, Description: fmt.Sprintf(format, args...)})
}

func (c *schemaChanges) addDangerous(kind SchemaChangeKind, format string, args ...interface{}) {
	c.dangerous = append(c.dangerous, SchemaChange{Kind: kind, Description: fmt.Sprintf(format, args...)})
}

func detectSchemaChanges(oldSchema, newSchema Schema) schemaChanges {
	var changes schemaChanges
	for _, operation := range []string{ast.OperationTypeQuery, ast.OperationTypeMutation, ast.OperationTypeSubscription} {
		oldRoot := sdlExistingRoot(&oldSchema, operation)
		if oldRoot == nil {
			continue
		}
		newRoot := sdlExistingRoot(&newSchema, operation)
		if newRoot == nil {
			changes.addBreaking(SchemaRootTypeChanged, "The %s root was removed.", operation)
		} else if oldRoot.Name() != newRoot.Name() {
			changes.addBreaking(SchemaRootTypeChanged, "The %s root changed from %s to %s.", operation, oldRoot.Name(), newRoot.Name())
		}
	}
	oldTypes, newTypes := oldSchema.TypeMap(), newSchema.TypeMap()
	for _, name := range slices.Sorted(maps.Keys(oldTypes)) {
		oldType, newType := oldTypes[name], newTypes[name]
		if newType == nil {
			changes.addBreaking(SchemaTypeRemoved, "Type %s was removed.", name)
			continue
		}
		oldKind, newKind := sdlDefinitionKind(oldType), sdlDefinitionKind(newType)
		if oldKind != newKind {
			changes.addBreaking(SchemaTypeChangedKind, "%s changed from %s to %s.", name,
				strings.TrimSuffix(oldKind, "Definition"), strings.TrimSuffix(newKind, "Definition"))
			continue
		}
		switch oldType := oldType.(type) {
		case *Object:
			newType := newType.(*Object)
			changes.compareFields(name, oldType.Fields(), newType.Fields())
			changes.compareInterfaces(name, oldType.Interfaces(), newType.Interfaces())
		case *Interface:
			newType := newType.(*Interface)
			changes.compareFields(name, oldType.Fields(), newType.Fields())
			changes.compareInterfaces(name, oldType.Interfaces(), newType.Interfaces())
		case *InputObject:
			changes.compareInputFields(oldType, newType.(*InputObject))
		case *Union:
			changes.compareUnion(oldType, newType.(*Union))
		case *Enum:
			changes.compareEnum(oldType, newType.(*Enum))
		}
	}
	changes.compareDirectives(oldSchema.Directives(), newSchema.Directives())
	return changes
}

func (c *schemaChanges) compareFields(typeName string, oldFields, newFields FieldDefinitionMap) {
	for _, name := range slices.Sorted(maps.Keys(oldFields)) {
		coordinate := typeName + "." + name
		oldField, newField := oldFields[name], newFields[name]
		if newField == nil {
			c.addBreaking(SchemaFieldRemoved, "%s was removed.", coordinate)
			continue
		}
		c.compareArguments(coordinate, oldField.Args, newField.Args, false)
		if !schemaTypeFits(newField.Type, oldField.Type) {
			c.addBreaking(SchemaFieldChangedKind, "%s changed type from %s to %s.", coordinate, oldField.Type, newField.Type)
		}
	}
}

func (c *schemaChanges) compareArguments(coordinate string, oldArgs, newArgs []*Argument, directive bool) {
	if len(oldArgs)+len(newArgs) == 0 {
		return
	}
	oldByName := make(map[string]*Argument, len(oldArgs))
	newByName := make(map[string]*Argument, len(newArgs))
	for _, arg := range oldArgs {
		oldByName[arg.Name()] = arg
	}
	for _, arg := range newArgs {
		newByName[arg.Name()] = arg
	}
	removed, changed, required := SchemaArgRemoved, SchemaArgChangedKind, SchemaRequiredArgAdded
	if directive {
		removed, changed, required = SchemaDirectiveArgRemoved, SchemaDirectiveArgChangedKind, SchemaRequiredDirectiveArgAdded
	}
	for _, name := range slices.Sorted(maps.Keys(oldByName)) {
		oldArg, newArg := oldByName[name], newByName[name]
		argCoordinate := coordinate + "(" + name + ":)"
		if newArg == nil {
			c.addBreaking(removed, "%s was removed.", argCoordinate)
			continue
		}
		if !schemaTypeFits(oldArg.Type, newArg.Type) {
			c.addBreaking(changed, "%s changed type from %s to %s.", argCoordinate, oldArg.Type, newArg.Type)
			continue
		}
		if !isRequiredInput(oldArg.Type, oldArg.DefaultValue) && isRequiredInput(newArg.Type, newArg.DefaultValue) {
			c.addBreaking(required, "%s became required.", argCoordinate)
			continue
		}
		if !directive {
			c.compareDefaults(SchemaArgDefaultValueChange, argCoordinate,
				oldArg.DefaultValue, oldArg.hasNullDefault, oldArg.Type,
				newArg.DefaultValue, newArg.hasNullDefault, newArg.Type)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(newByName)) {
		if oldByName[name] != nil {
			continue
		}
		arg := newByName[name]
		if isRequiredInput(arg.Type, arg.DefaultValue) {
			c.addBreaking(required, "Required argument %s(%s:) was added.", coordinate, name)
		} else if !directive {
			c.addDangerous(SchemaOptionalArgAdded, "Optional argument %s(%s:) was added.", coordinate, name)
		}
	}
}

func (c *schemaChanges) compareInputFields(oldType, newType *InputObject) {
	name := oldType.Name()
	if !oldType.IsOneOf() && newType.IsOneOf() {
		c.addBreaking(SchemaInputObjectBecameOneOf, "Input object %s became a OneOf input object.", name)
	}
	oldFields, newFields := oldType.Fields(), newType.Fields()
	for _, field := range slices.Sorted(maps.Keys(oldFields)) {
		coordinate := name + "." + field
		oldField, newField := oldFields[field], newFields[field]
		switch {
		case newField == nil:
			c.addBreaking(SchemaFieldRemoved, "%s was removed.", coordinate)
		case !schemaTypeFits(oldField.Type, newField.Type):
			c.addBreaking(SchemaFieldChangedKind, "%s changed type from %s to %s.", coordinate, oldField.Type, newField.Type)
		case !isRequiredInput(oldField.Type, oldField.DefaultValue) && isRequiredInput(newField.Type, newField.DefaultValue):
			c.addBreaking(SchemaRequiredInputFieldAdded, "%s became required.", coordinate)
		default:
			c.compareDefaults(SchemaInputFieldDefaultValueChange, coordinate,
				oldField.DefaultValue, oldField.hasNullDefault, oldField.Type,
				newField.DefaultValue, newField.hasNullDefault, newField.Type)
		}
	}
	for _, field := range slices.Sorted(maps.Keys(newFields)) {
		if oldFields[field] != nil {
			continue
		}
		if isRequiredInput(newFields[field].Type, newFields[field].DefaultValue) {
			c.addBreaking(SchemaRequiredInputFieldAdded, "Required input field %s.%s was added.", name, field)
		} else {
			c.addDangerous(SchemaOptionalInputFieldAdded, "Optional input field %s.%s was added.", name, field)
		}
	}
}

func (c *schemaChanges) compareDirectives(oldDirectives, newDirectives []*Directive) {
	oldByName := make(map[string]*Directive, len(oldDirectives))
	newByName := make(map[string]*Directive, len(newDirectives))
	for _, directive := range oldDirectives {
		oldByName[directive.Name] = directive
	}
	for _, directive := range newDirectives {
		newByName[directive.Name] = directive
	}
	for _, name := range slices.Sorted(maps.Keys(oldByName)) {
		oldDirective, newDirective := oldByName[name], newByName[name]
		if newDirective == nil {
			c.addBreaking(SchemaDirectiveRemoved, "Directive @%s was removed.", name)
			continue
		}
		c.compareArguments("@"+name, oldDirective.Args, newDirective.Args, true)
		if oldDirective.IsRepeatable && !newDirective.IsRepeatable {
			c.addBreaking(SchemaDirectiveRepeatableRemoved, "Directive @%s is no longer repeatable.", name)
		}
		oldLocations := make(map[string]bool, len(oldDirective.Locations))
		for _, location := range oldDirective.Locations {
			oldLocations[location] = true
		}
		newLocations := make(map[string]bool, len(newDirective.Locations))
		for _, location := range newDirective.Locations {
			newLocations[location] = true
		}
		removedLocations, _ := schemaNameDifference(oldLocations, newLocations)
		for _, location := range removedLocations {
			c.addBreaking(SchemaDirectiveLocationRemoved, "Location %s was removed from directive @%s.", location, name)
		}
	}
}

func (c *schemaChanges) compareUnion(oldType, newType *Union) {
	removed, added := schemaNameDifference(schemaNames(oldType.Types()), schemaNames(newType.Types()))
	for _, name := range removed {
		c.addBreaking(SchemaTypeRemovedFromUnion, "%s was removed from union %s.", name, oldType.Name())
	}
	for _, name := range added {
		c.addDangerous(SchemaTypeAddedToUnion, "%s was added to union %s.", name, oldType.Name())
	}
}

func (c *schemaChanges) compareEnum(oldType, newType *Enum) {
	removed, added := schemaNameDifference(oldType.getNameLookup(), newType.getNameLookup())
	for _, name := range removed {
		c.addBreaking(SchemaValueRemovedFromEnum, "%s was removed from enum %s.", name, oldType.Name())
	}
	for _, name := range added {
		c.addDangerous(SchemaValueAddedToEnum, "%s was added to enum %s.", name, oldType.Name())
	}
}

func (c *schemaChanges) compareInterfaces(typeName string, oldInterfaces, newInterfaces []*Interface) {
	removed, added := schemaNameDifference(schemaNames(oldInterfaces), schemaNames(newInterfaces))
	for _, name := range removed {
		c.addBreaking(SchemaImplementedInterfaceRemoved, "%s no longer implements %s.", typeName, name)
	}
	for _, name := range added {
		c.addDangerous(SchemaImplementedInterfaceAdded, "%s now implements %s.", typeName, name)
	}
}

func schemaNames[T interface{ Name() string }](types []T) map[string]bool {
	names := make(map[string]bool, len(types))
	for _, typ := range types {
		names[typ.Name()] = true
	}
	return names
}

func schemaNameDifference[T any](oldNames, newNames map[string]T) (removed, added []string) {
	for _, name := range slices.Sorted(maps.Keys(oldNames)) {
		if _, exists := newNames[name]; !exists {
			removed = append(removed, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(newNames)) {
		if _, exists := oldNames[name]; !exists {
			added = append(added, name)
		}
	}
	return removed, added
}

// schemaTypeFits reports whether values of narrow fit in broad. Output
// changes narrow the result type and input changes widen the accepted type.
func schemaTypeFits(narrow, broad Type) bool {
	if nonNull, ok := narrow.(*NonNull); ok {
		narrow = nonNull.OfType
		if nonNull, ok := broad.(*NonNull); ok {
			broad = nonNull.OfType
		}
	} else if _, nonNull := broad.(*NonNull); nonNull {
		return false
	}
	narrowList, narrowIsList := narrow.(*List)
	broadList, broadIsList := broad.(*List)
	if narrowIsList || broadIsList {
		return narrowIsList && broadIsList && schemaTypeFits(narrowList.OfType, broadList.OfType)
	}
	return narrow.Name() == broad.Name()
}

func (c *schemaChanges) compareDefaults(kind SchemaChangeKind, coordinate string, oldValue interface{}, oldNull bool, oldType Input, newValue interface{}, newNull bool, newType Input) {
	if oldValue == nil && !oldNull {
		if newValue != nil || newNull {
			c.addDangerous(kind, "The default value for %s was set to %s.", coordinate, schemaDefaultText(newValue, newNull, newType))
		}
		return
	}
	if newValue == nil && !newNull {
		c.addDangerous(kind, "The default value for %s was removed.", coordinate)
		return
	}
	oldText := schemaDefaultText(oldValue, oldNull, oldType)
	newText := schemaDefaultText(newValue, newNull, newType)
	if oldText != newText {
		c.addDangerous(kind, "The default value for %s changed from %s to %s.", coordinate, oldText, newText)
	}
}

func schemaDefaultText(value interface{}, explicitNull bool, typ Input) string {
	if explicitNull && value == nil {
		return "null"
	}
	node := astFromValueSeen(value, typ, false, nil)
	if node == unrepresentableValue {
		// Not printed, but still a default that execution uses, so a
		// change between two such values is reported. %#v quotes strings,
		// so an empty one stays visible.
		return fmt.Sprintf("%#v", value)
	}
	if node != nil {
		if text, ok := printer.Print(node).(string); ok {
			return text
		}
	}
	return "null"
}
