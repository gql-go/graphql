package graphql

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/internal/errkind"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/visitor"
)

// SpecifiedRules set includes all validation rules defined by the GraphQL spec.
var SpecifiedRules = []ValidationRuleFn{
	ArgumentsOfCorrectTypeRule,
	DefaultValuesOfCorrectTypeRule,
	ExecutableDefinitionsRule,
	FieldsOnCorrectTypeRule,
	FragmentsOnCompositeTypesRule,
	KnownArgumentNamesRule,
	KnownDirectivesRule,
	KnownFragmentNamesRule,
	KnownTypeNamesRule,
	LoneAnonymousOperationRule,
	NoFragmentCyclesRule,
	NoUndefinedVariablesRule,
	NoUnusedFragmentsRule,
	NoUnusedVariablesRule,
	OverlappingFieldsCanBeMergedRule,
	PossibleFragmentSpreadsRule,
	ProvidedNonNullArgumentsRule,
	ScalarLeafsRule,
	SingleFieldSubscriptionsRule,
	UniqueArgumentNamesRule,
	UniqueDirectivesPerLocationRule,
	UniqueFragmentNamesRule,
	UniqueInputFieldNamesRule,
	UniqueOperationNamesRule,
	UniqueVariableNamesRule,
	VariablesAreInputTypesRule,
	VariablesInAllowedPositionRule,
	MaxIntrospectionDepthRule,
}

type ValidationRuleInstance struct {
	VisitorOpts *visitor.VisitorOptions

	// Name is what gqlerrors.FormattedError.Rule returns for the errors that
	// the rule reports with ValidationContext.ReportError.
	Name string
}
type ValidationRuleFn func(context *ValidationContext) *ValidationRuleInstance

func newValidationError(message string, nodes []ast.Node) *gqlerrors.Error {
	return gqlerrors.NewError(
		message,
		nodes,
		"",
		nil,
		[]int{},
		nil, // TODO: this is interim, until we port "better-error-messages-for-inputs"
	)
}

func reportError(context *ValidationContext, message string, nodes []ast.Node) (string, interface{}) {
	return reportRuleError(context, "", message, nodes)
}

// reportRuleError is reportError for the library's rule with the given name.
func reportRuleError(context *ValidationContext, rule, message string, nodes []ast.Node) (string, interface{}) {
	context.report(rule, newValidationError(message, nodes))
	return visitor.ActionNoChange, nil
}

// reportLiteralError is reportRuleError for a literal with what m lists about
// it. The error keeps apart the texts of panics, for MaskErrors.
func reportLiteralError(context *ValidationContext, rule, message string, m *inputMessages, literal ast.Value) {
	reported := len(context.errors)
	reportRuleError(context, rule, message+"\n"+strings.Join(m.messages, "\n"), []ast.Node{literal})
	if len(m.panics) == 0 || len(context.errors) == reported || context.aborted {
		return
	}
	for i := range m.panics {
		m.panics[i].Line++
	}
	errkind.SetMask(&context.errors[reported], errkind.Mask{
		Lines:  append([]string{message}, m.messages...),
		Panics: m.panics,
	})
}

// ArgumentsOfCorrectTypeRule Argument values of correct type
//
// A GraphQL document is only valid if all field argument literal values are
// of the type expected by their position.
func ArgumentsOfCorrectTypeRule(context *ValidationContext) *ValidationRuleInstance {
	return argumentsOfCorrectTypeVisits.instance(context)
}

var argumentsOfCorrectTypeVisits = ruleVisits{
	kinds.Argument: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if argAST, ok := p.Node.(*ast.Argument); ok {
				if argDef := context.Argument(); argDef != nil {
					var m inputMessages
					if m.checkLiteral(argDef.Type, argAST.Value); len(m.messages) > 0 {
						var argNameValue string
						if argAST.Name != nil {
							argNameValue = argAST.Name.Value
						}

						reportLiteralError(
							context,
							"ArgumentsOfCorrectTypeRule",
							fmt.Sprintf(`Argument "%v" has invalid value %v.`,
								argNameValue, printer.Print(argAST.Value)),
							&m,
							argAST.Value,
						)
					}

				}
			}
			return visitor.ActionSkip, nil
		},
	},
}

// DefaultValuesOfCorrectTypeRule Variable default values of correct type
//
// A GraphQL document is only valid if all variable default values are of the
// type expected by their definition.
func DefaultValuesOfCorrectTypeRule(context *ValidationContext) *ValidationRuleInstance {
	return defaultValuesOfCorrectTypeVisits.instance(context)
}

var defaultValuesOfCorrectTypeVisits = ruleVisits{
	kinds.VariableDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if varDefAST, ok := p.Node.(*ast.VariableDefinition); ok {
				var (
					name         string
					defaultValue = varDefAST.DefaultValue
					m            inputMessages
				)
				if varDefAST.Variable != nil && varDefAST.Variable.Name != nil {
					name = varDefAST.Variable.Name.Value
				}
				ttype := context.InputType()

				// when input variable value must be nonNull, and set default value is unnecessary
				if ttype, ok := ttype.(*NonNull); ok && defaultValue != nil {
					reportRuleError(
						context,
						"DefaultValuesOfCorrectTypeRule",
						fmt.Sprintf(`Variable "$%v" of type "%v" is required and will not use the default value. Perhaps you meant to use type "%v".`,
							name, ttype, ttype.OfType),
						[]ast.Node{defaultValue},
					)
				}
				if m.checkLiteral(ttype, defaultValue); len(m.messages) > 0 && defaultValue != nil {
					reportLiteralError(
						context,
						"DefaultValuesOfCorrectTypeRule",
						fmt.Sprintf(`Variable "$%v" has invalid default value: %v.`,
							name, printer.Print(defaultValue)),
						&m,
						defaultValue,
					)
				}
			}
			return visitor.ActionSkip, nil
		},
	},
	kinds.SelectionSet: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
	kinds.FragmentDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
}

func quoteStrings(slice []string) []string {
	quoted := []string{}
	for _, s := range slice {
		quoted = append(quoted, fmt.Sprintf(`"%v"`, s))
	}
	return quoted
}

// quotedOrList Given [ A, B, C ] return '"A", "B", or "C"'.
// Notice oxford comma
func quotedOrList(slice []string) string {
	maxLength := 5
	if len(slice) == 0 {
		return ""
	}
	quoted := quoteStrings(slice)
	if maxLength > len(quoted) {
		maxLength = len(quoted)
	}
	if maxLength > 2 {
		return fmt.Sprintf("%v, or %v", strings.Join(quoted[0:maxLength-1], ", "), quoted[maxLength-1])
	}
	if maxLength > 1 {
		return fmt.Sprintf("%v or %v", strings.Join(quoted[0:maxLength-1], ", "), quoted[maxLength-1])
	}
	return quoted[0]
}
func UndefinedFieldMessage(fieldName string, ttypeName string, suggestedTypeNames []string, suggestedFieldNames []string) string {
	message := fmt.Sprintf(`Cannot query field "%v" on type "%v".`, fieldName, ttypeName)
	if len(suggestedTypeNames) > 0 {
		message = fmt.Sprintf(`%v Did you mean to use an inline fragment on %v?`, message, quotedOrList(suggestedTypeNames))
	} else if len(suggestedFieldNames) > 0 {
		message = fmt.Sprintf(`%v Did you mean %v?`, message, quotedOrList(suggestedFieldNames))
	}
	return message
}

// FieldsOnCorrectTypeRule Fields on correct type
//
// A GraphQL document is only valid if all fields selected are defined by the
// parent type, or are an allowed meta field such as __typenamme
func FieldsOnCorrectTypeRule(context *ValidationContext) *ValidationRuleInstance {
	return fieldsOnCorrectTypeVisits.instance(context)
}

var fieldsOnCorrectTypeVisits = ruleVisits{
	kinds.Field: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			var action = visitor.ActionNoChange
			if node, ok := p.Node.(*ast.Field); ok {
				var ttype Composite
				if ttype = context.ParentType(); ttype == nil {
					return action, nil
				}
				switch ttype.(type) {
				case *Object, *Interface, *Union:
					if reflect.ValueOf(ttype).IsNil() {
						return action, nil
					}
				}
				fieldDef := context.FieldDef()
				if fieldDef == nil {
					// This field doesn't exist, lets look for suggestions.
					var nodeName string
					if node.Name != nil {
						nodeName = node.Name.Value
					}
					var suggestedTypeNames, suggestedFieldNames []string
					if !context.options.HideSuggestions {
						// First determine if there are any suggested types to condition on.
						suggestedTypeNames = getSuggestedTypeNames(context.Schema(), ttype, nodeName)

						// If there are no suggested types, then perhaps this was a typo?
						if len(suggestedTypeNames) == 0 {
							suggestedFieldNames = getSuggestedFieldNames(context.Schema(), ttype, nodeName)
						}
					}
					reportRuleError(
						context,
						"FieldsOnCorrectTypeRule",
						UndefinedFieldMessage(nodeName, ttype.Name(), suggestedTypeNames, suggestedFieldNames),
						[]ast.Node{node},
					)
				}
			}
			return action, nil
		},
	},
}

// getSuggestedTypeNames Go through all of the implementations of type, as well as the interfaces
// that they implement. If any of those types include the provided field,
// suggest them, sorted by how often the type is referenced,  starting
// with Interfaces.
func getSuggestedTypeNames(schema *Schema, ttype Output, fieldName string) []string {
	var (
		suggestedObjectTypes = []string{}
		suggestedInterfaces  = []*suggestedInterface{}
		// stores a map of interface name => index in suggestedInterfaces
		suggestedInterfaceMap = map[string]int{}
		// stores a maps of object name => true to remove duplicates from results
		suggestedObjectMap = map[string]bool{}
	)
	possibleTypes := schema.PossibleTypes(ttype)

	for _, possibleType := range possibleTypes {
		if field, ok := possibleType.Fields()[fieldName]; !ok || field == nil {
			continue
		}
		// This object type defines this field.
		suggestedObjectTypes = append(suggestedObjectTypes, possibleType.Name())
		suggestedObjectMap[possibleType.Name()] = true

		for _, possibleInterface := range possibleType.Interfaces() {
			if field, ok := possibleInterface.Fields()[fieldName]; !ok || field == nil {
				continue
			}

			// This interface type defines this field.

			// - find the index of the suggestedInterface and retrieving the interface
			// - increase count
			index, ok := suggestedInterfaceMap[possibleInterface.Name()]
			if !ok {
				suggestedInterfaces = append(suggestedInterfaces, &suggestedInterface{
					name:  possibleInterface.Name(),
					count: 0,
				})
				index = len(suggestedInterfaces) - 1
				suggestedInterfaceMap[possibleInterface.Name()] = index
			}
			if index < len(suggestedInterfaces) {
				s := suggestedInterfaces[index]
				if s.name == possibleInterface.Name() {
					s.count++
				}
			}
		}
	}

	// sort results (by count usage for interfaces, alphabetical order for objects)
	sort.Sort(suggestedInterfaceSortedSlice(suggestedInterfaces))
	sort.Sort(sort.StringSlice(suggestedObjectTypes))

	// return concatenated slices of both interface and object type names
	// and removing duplicates
	// ordered by: interface (sorted) and object (sorted)
	results := []string{}
	for _, s := range suggestedInterfaces {
		if _, ok := suggestedObjectMap[s.name]; !ok {
			results = append(results, s.name)

		}
	}
	results = append(results, suggestedObjectTypes...)
	return results
}

// getSuggestedFieldNames For the field name provided, determine if there are any similar field names
// that may be the result of a typo.
func getSuggestedFieldNames(schema *Schema, ttype Output, fieldName string) []string {

	fields := FieldDefinitionMap{}
	switch ttype := ttype.(type) {
	case *Object:
		fields = ttype.Fields()
	case *Interface:
		fields = ttype.Fields()
	default:
		return []string{}
	}

	possibleFieldNames := []string{}
	for possibleFieldName := range fields {
		possibleFieldNames = append(possibleFieldNames, possibleFieldName)
	}
	return suggestionList(fieldName, possibleFieldNames)
}

// suggestedInterface an internal struct to sort interface by usage count
type suggestedInterface struct {
	name  string
	count int
}
type suggestedInterfaceSortedSlice []*suggestedInterface

func (s suggestedInterfaceSortedSlice) Len() int {
	return len(s)
}
func (s suggestedInterfaceSortedSlice) Swap(i, j int) {
	s[i], s[j] = s[j], s[i]
}
func (s suggestedInterfaceSortedSlice) Less(i, j int) bool {
	if s[i].count == s[j].count {
		return s[i].name < s[j].name
	}
	return s[i].count > s[j].count
}

// FragmentsOnCompositeTypesRule Fragments on composite type
//
// Fragments use a type condition to determine if they apply, since fragments
// can only be spread into a composite type (object, interface, or union), the
// type condition must also be a composite type.
func FragmentsOnCompositeTypesRule(context *ValidationContext) *ValidationRuleInstance {
	return fragmentsOnCompositeTypesVisits.instance(context)
}

var fragmentsOnCompositeTypesVisits = ruleVisits{
	kinds.InlineFragment: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.InlineFragment); ok {
				ttype := context.Type()
				if node.TypeCondition != nil && ttype != nil && !IsCompositeType(ttype) {
					reportRuleError(
						context,
						"FragmentsOnCompositeTypesRule",
						fmt.Sprintf(`Fragment cannot condition on non composite type "%v".`, ttype),
						[]ast.Node{node.TypeCondition},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.FragmentDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.FragmentDefinition); ok {
				ttype := context.Type()
				if ttype != nil && !IsCompositeType(ttype) {
					nodeName := ""
					if node.Name != nil {
						nodeName = node.Name.Value
					}
					reportRuleError(
						context,
						"FragmentsOnCompositeTypesRule",
						fmt.Sprintf(`Fragment "%v" cannot condition on non composite type "%v".`, nodeName, printer.Print(node.TypeCondition)),
						[]ast.Node{node.TypeCondition},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

func unknownArgMessage(argName string, fieldName string, parentTypeName string, suggestedArgs []string) string {
	message := fmt.Sprintf(`Unknown argument "%v" on field "%v" of type "%v".`, argName, fieldName, parentTypeName)

	if len(suggestedArgs) > 0 {
		message = fmt.Sprintf(`%v Did you mean %v?`, message, quotedOrList(suggestedArgs))
	}

	return message
}

func unknownDirectiveArgMessage(argName string, directiveName string, suggestedArgs []string) string {
	message := fmt.Sprintf(`Unknown argument "%v" on directive "@%v".`, argName, directiveName)

	if len(suggestedArgs) > 0 {
		message = fmt.Sprintf(`%v Did you mean %v?`, message, quotedOrList(suggestedArgs))
	}

	return message
}

// KnownArgumentNamesRule Known argument names
//
// A GraphQL field is only valid if all supplied arguments are defined by
// that field.
func KnownArgumentNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return knownArgumentNamesVisits.instance(context)
}

var knownArgumentNamesVisits = ruleVisits{
	kinds.Argument: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			var action = visitor.ActionNoChange
			if node, ok := p.Node.(*ast.Argument); ok {
				var argumentOf ast.Node
				if len(p.Ancestors) > 0 {
					argumentOf = p.Ancestors[len(p.Ancestors)-1]
				}
				if argumentOf == nil {
					return action, nil
				}
				//  verify node, if the node's name exists in Arguments{Field, Directive}
				var (
					fieldArgDef    *Argument
					fieldDef       = context.FieldDef()
					directive      = context.Directive()
					argName        = argumentName(node)
					argNames       []string
					parentTypeName string
				)
				switch argumentOf.GetKind() {
				case kinds.Field:
					// get field definition
					if fieldDef == nil {
						return action, nil
					}
					for _, arg := range fieldDef.Args {
						if arg.Name() == argName {
							fieldArgDef = arg
							break
						}
						argNames = append(argNames, arg.Name())
					}
					if fieldArgDef == nil {
						parentType := context.ParentType()
						if parentType != nil {
							parentTypeName = parentType.Name()
						}
						reportRuleError(
							context,
							"KnownArgumentNamesRule",
							unknownArgMessage(
								argName,
								fieldDef.Name,
								parentTypeName, context.suggestions(argName, argNames),
							),
							[]ast.Node{node},
						)
					}
				case kinds.Directive:
					if directive = context.Directive(); directive == nil {
						return action, nil
					}
					for _, arg := range directive.Args {
						if arg.Name() == argName {
							fieldArgDef = arg
							break
						}
						argNames = append(argNames, arg.Name())
					}
					if fieldArgDef == nil {
						reportRuleError(
							context,
							"KnownArgumentNamesRule",
							unknownDirectiveArgMessage(
								argName,
								directive.Name,
								context.suggestions(argName, argNames),
							),
							[]ast.Node{node},
						)
					}
				}
			}
			return action, nil
		},
	},
}

func MisplaceDirectiveMessage(directiveName string, location string) string {
	return fmt.Sprintf(`Directive "%v" may not be used on %v.`, directiveName, location)
}

// KnownDirectivesRule Known directives
//
// A GraphQL document is only valid if all `@directives` are known by the
// schema and legally positioned.
func KnownDirectivesRule(context *ValidationContext) *ValidationRuleInstance {
	return knownDirectivesVisits.instance(context)
}

var knownDirectivesVisits = ruleVisits{
	kinds.Directive: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			var action = visitor.ActionNoChange
			var result interface{}
			if node, ok := p.Node.(*ast.Directive); ok {

				nodeName := ""
				if node.Name != nil {
					nodeName = node.Name.Value
				}

				var directiveDef *Directive
				for _, def := range context.Schema().Directives() {
					if def.Name == nodeName {
						directiveDef = def
					}
				}
				if directiveDef == nil {
					return reportRuleError(
						context,
						"KnownDirectivesRule",
						fmt.Sprintf(`Unknown directive "%v".`, nodeName),
						[]ast.Node{node},
					)
				}

				candidateLocation := getDirectiveLocationForASTPath(p.Ancestors)

				directiveHasLocation := false
				for _, loc := range directiveDef.Locations {
					if loc == candidateLocation {
						directiveHasLocation = true
						break
					}
				}

				if candidateLocation == "" {
					reportRuleError(
						context,
						"KnownDirectivesRule",
						MisplaceDirectiveMessage(nodeName, node.GetKind()),
						[]ast.Node{node},
					)
				} else if !directiveHasLocation {
					reportRuleError(
						context,
						"KnownDirectivesRule",
						MisplaceDirectiveMessage(nodeName, candidateLocation),
						[]ast.Node{node},
					)
				}

			}
			return action, result
		},
	},
}

func getDirectiveLocationForASTPath(ancestors []ast.Node) string {
	var appliedTo ast.Node
	if len(ancestors) > 0 {
		appliedTo = ancestors[len(ancestors)-1]
	}
	if appliedTo == nil {
		return ""
	}
	kind := appliedTo.GetKind()
	if kind == kinds.OperationDefinition {
		appliedTo, _ := appliedTo.(*ast.OperationDefinition)
		if appliedTo.Operation == ast.OperationTypeQuery {
			return DirectiveLocationQuery
		}
		if appliedTo.Operation == ast.OperationTypeMutation {
			return DirectiveLocationMutation
		}
		if appliedTo.Operation == ast.OperationTypeSubscription {
			return DirectiveLocationSubscription
		}
	}
	if kind == kinds.Field {
		return DirectiveLocationField
	}
	if kind == kinds.FragmentSpread {
		return DirectiveLocationFragmentSpread
	}
	if kind == kinds.InlineFragment {
		return DirectiveLocationInlineFragment
	}
	if kind == kinds.FragmentDefinition {
		return DirectiveLocationFragmentDefinition
	}
	if kind == kinds.VariableDefinition {
		return DirectiveLocationVariableDefinition
	}
	if kind == kinds.SchemaDefinition {
		return DirectiveLocationSchema
	}
	if kind == kinds.ScalarDefinition {
		return DirectiveLocationScalar
	}
	if kind == kinds.ObjectDefinition {
		return DirectiveLocationObject
	}
	if kind == kinds.FieldDefinition {
		return DirectiveLocationFieldDefinition
	}
	if kind == kinds.InterfaceDefinition {
		return DirectiveLocationInterface
	}
	if kind == kinds.UnionDefinition {
		return DirectiveLocationUnion
	}
	if kind == kinds.EnumDefinition {
		return DirectiveLocationEnum
	}
	if kind == kinds.EnumValueDefinition {
		return DirectiveLocationEnumValue
	}
	if kind == kinds.InputObjectDefinition {
		return DirectiveLocationInputObject
	}
	if kind == kinds.InputValueDefinition {
		var parentNode ast.Node
		if len(ancestors) >= 3 {
			parentNode = ancestors[len(ancestors)-3]
		}
		if parentNode.GetKind() == kinds.InputObjectDefinition {
			return DirectiveLocationInputFieldDefinition
		} else {
			return DirectiveLocationArgumentDefinition
		}
	}
	return ""
}

// KnownFragmentNamesRule Known fragment names
//
// A GraphQL document is only valid if all `...Fragment` fragment spreads refer
// to fragments defined in the same document.
func KnownFragmentNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return knownFragmentNamesVisits.instance(context)
}

var knownFragmentNamesVisits = ruleVisits{
	kinds.FragmentSpread: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			var action = visitor.ActionNoChange
			var result interface{}
			if node, ok := p.Node.(*ast.FragmentSpread); ok {

				fragmentName := ""
				if node.Name != nil {
					fragmentName = node.Name.Value
				}

				fragment := context.Fragment(fragmentName)
				if fragment == nil {
					reportRuleError(
						context,
						"KnownFragmentNamesRule",
						fmt.Sprintf(`Unknown fragment "%v".`, fragmentName),
						[]ast.Node{node.Name},
					)
				}
			}
			return action, result
		},
	},
}

func unknownTypeMessage(typeName string, suggestedTypes []string) string {
	message := fmt.Sprintf(`Unknown type "%v".`, typeName)
	if len(suggestedTypes) > 0 {
		message = fmt.Sprintf(`%v Did you mean %v?`, message, quotedOrList(suggestedTypes))
	}

	return message
}

// KnownTypeNamesRule Known type names
//
// A GraphQL document is only valid if referenced types (specifically
// variable definitions and fragment conditions) are defined by the type schema.
func KnownTypeNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return knownTypeNamesVisits.instance(context)
}

var knownTypeNamesVisits = ruleVisits{
	kinds.ObjectDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
	kinds.InterfaceDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
	kinds.UnionDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
	kinds.InputObjectDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
	kinds.Named: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.Named); ok {
				typeNameValue := ""
				typeName := node.Name
				if typeName != nil {
					typeNameValue = typeName.Value
				}
				ttype := context.Schema().Type(typeNameValue)
				if ttype == nil {
					suggestedTypes := []string{}
					if !context.options.HideSuggestions {
						for key := range context.Schema().TypeMap() {
							suggestedTypes = append(suggestedTypes, key)
						}
					}
					reportRuleError(
						context,
						"KnownTypeNamesRule",
						unknownTypeMessage(typeNameValue, context.suggestions(typeNameValue, suggestedTypes)),
						[]ast.Node{node},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// LoneAnonymousOperationRule Lone anonymous operation
//
// A GraphQL document is only valid if when it contains an anonymous operation
// (the query short-hand) that it contains only that one operation definition.
func LoneAnonymousOperationRule(context *ValidationContext) *ValidationRuleInstance {
	return loneAnonymousOperationVisits.instance(context)
}

var loneAnonymousOperationVisits = ruleVisits{
	kinds.Document: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(*ast.Document); ok {
				rule.operationCount = 0
				for _, definition := range node.Definitions {
					if definition.GetKind() == kinds.OperationDefinition {
						rule.operationCount++
					}
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.OperationDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.OperationDefinition); ok {
				if node.Name == nil && rule.operationCount > 1 {
					reportRuleError(
						context,
						"LoneAnonymousOperationRule",
						`This anonymous operation must be the only defined operation.`,
						[]ast.Node{node},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// maxCycleSpreads is the largest number of spreads that the errors of
// NoFragmentCyclesRule list in a document, which may close the same long path
// many times. Past it, an error leaves out the path of its cycle.
const maxCycleSpreads = 10000

// shortName returns name as the errors that repeat it many times show it: past
// 100 bytes, only its start.
func shortName(name string) string {
	const limit = 100
	if len(name) <= limit {
		return name
	}
	return name[:limit] + "..."
}

func CycleErrorMessage(fragName string, spreadNames []string) string {
	via := ""
	if len(spreadNames) > 0 {
		via = " via " + strings.Join(spreadNames, ", ")
	}
	return fmt.Sprintf(`Cannot spread fragment "%v" within itself%v.`, fragName, via)
}

// NoFragmentCyclesRule No fragment cycles
func NoFragmentCyclesRule(context *ValidationContext) *ValidationRuleInstance {
	return noFragmentCyclesVisits.instance(context)
}

var noFragmentCyclesVisits = ruleVisits{
	kinds.OperationDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
	kinds.FragmentDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(*ast.FragmentDefinition); ok && node != nil {
				nodeName := ""
				if node.Name != nil {
					nodeName = node.Name.Value
				}
				if _, ok := rule.visitedFragments[nodeName]; !ok {
					rule.detectCycles(node)
				}
			}
			return visitor.ActionSkip, nil
		},
	},
}

// cycleFrame is a fragment that detectCycles is in.
type cycleFrame struct {
	name    string
	spreads []*ast.FragmentSpread
	next    int
}

// detectCycles does a straight-forward DFS to find cycles.
// It does not terminate when a cycle was found but continues to explore
// the graph to find all possible cycles. The DFS keeps its own stack
// instead of recursing, so that a long chain of fragments cannot exhaust
// the goroutine's stack.
func (rule *ruleState) detectCycles(fragment *ast.FragmentDefinition) {
	context := rule.context
	var stack []*cycleFrame
	// enter marks fragment as visited and pushes a frame for its
	// spreads, if it has any.
	enter := func(fragment *ast.FragmentDefinition) bool {
		fragmentName := ""
		if fragment.Name != nil {
			fragmentName = fragment.Name.Value
		}
		setName(&rule.visitedFragments, fragmentName, true)

		spreadNodes := context.FragmentSpreads(fragment.SelectionSet)
		if len(spreadNodes) == 0 {
			return false
		}
		setName(&rule.spreadIndexes, fragmentName, len(rule.spreadPath))
		stack = append(stack, &cycleFrame{name: fragmentName, spreads: spreadNodes})
		return true
	}
	enter(fragment)
	for len(stack) > 0 {
		frame := stack[len(stack)-1]
		if frame.next == len(frame.spreads) {
			delete(rule.spreadIndexes, frame.name)
			stack = stack[:len(stack)-1]
			if len(stack) > 0 {
				// The spread that led to the finished fragment.
				rule.spreadPath = rule.spreadPath[:len(rule.spreadPath)-1]
			}
			continue
		}
		spreadNode := frame.spreads[frame.next]
		frame.next++

		spreadName := ""
		if spreadNode.Name != nil {
			spreadName = spreadNode.Name.Value
		}
		cycleIndex, ok := rule.spreadIndexes[spreadName]
		if !ok {
			rule.spreadPath = append(rule.spreadPath, spreadNode)
			if visited, ok := rule.visitedFragments[spreadName]; !ok || !visited {
				spreadFragment := context.Fragment(spreadName)
				if spreadFragment != nil && enter(spreadFragment) {
					continue
				}
			}
			rule.spreadPath = rule.spreadPath[:len(rule.spreadPath)-1]
		} else {
			cyclePath := rule.spreadPath[cycleIndex:]
			if rule.cycleSpreads+len(cyclePath) > maxCycleSpreads {
				cyclePath = nil
			}
			rule.cycleSpreads += len(cyclePath)

			spreadNames := []string{}
			for _, s := range cyclePath {
				name := ""
				if s.Name != nil {
					name = shortName(s.Name.Value)
				}
				spreadNames = append(spreadNames, name)
			}

			nodes := []ast.Node{}
			for _, c := range cyclePath {
				nodes = append(nodes, c)
			}
			nodes = append(nodes, spreadNode)

			reportRuleError(
				context,
				"NoFragmentCyclesRule",
				CycleErrorMessage(spreadName, spreadNames),
				nodes,
			)
		}
	}
}

func UndefinedVarMessage(varName string, opName string) string {
	if opName != "" {
		return fmt.Sprintf(`Variable "$%v" is not defined by operation "%v".`, varName, opName)
	}
	return fmt.Sprintf(`Variable "$%v" is not defined.`, varName)
}

// NoUndefinedVariablesRule No undefined variables
//
// A GraphQL operation is only valid if all variables encountered, both directly
// and via fragment spreads, are defined by that operation.
func NoUndefinedVariablesRule(context *ValidationContext) *ValidationRuleInstance {
	return noUndefinedVariablesVisits.instance(context)
}

var noUndefinedVariablesVisits = ruleVisits{
	kinds.OperationDefinition: {
		Enter: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			rule.definedVariables = nil
			return visitor.ActionNoChange, nil
		},
		Leave: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if operation, ok := p.Node.(*ast.OperationDefinition); ok && operation != nil {
				usages, ok := context.variableUsagesOf("NoUndefinedVariablesRule", operation)
				if !ok {
					return visitor.ActionNoChange, nil
				}

				for _, usage := range usages {
					if usage == nil {
						continue
					}
					if usage.Node == nil {
						continue
					}
					varName := ""
					if usage.Node.Name != nil {
						varName = usage.Node.Name.Value
					}
					opName := ""
					if operation.Name != nil {
						opName = operation.Name.Value
					}
					if res, ok := rule.definedVariables[varName]; !ok || !res {
						reportRuleError(
							context,
							"NoUndefinedVariablesRule",
							UndefinedVarMessage(shortName(varName), shortName(opName)),
							[]ast.Node{usage.Node, operation},
						)
					}
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.VariableDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(*ast.VariableDefinition); ok && node != nil {
				variableName := ""
				if node.Variable != nil && node.Variable.Name != nil {
					variableName = node.Variable.Name.Value
				}
				setName(&rule.definedVariables, variableName, true)
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// NoUnusedFragmentsRule No unused fragments
//
// A GraphQL document is only valid if all fragment definitions are spread
// within operations, or spread within other fragments spread within operations.
func NoUnusedFragmentsRule(context *ValidationContext) *ValidationRuleInstance {
	return noUnusedFragmentsVisits.instance(context)
}

var noUnusedFragmentsVisits = ruleVisits{
	kinds.OperationDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(*ast.OperationDefinition); ok && node != nil {
				rule.operationDefinitions = append(rule.operationDefinitions, node)
			}
			return visitor.ActionSkip, nil
		},
	},
	kinds.FragmentDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(*ast.FragmentDefinition); ok && node != nil {
				rule.fragmentDefinitions = append(rule.fragmentDefinitions, node)
			}
			return visitor.ActionSkip, nil
		},
	},
	kinds.Document: {
		Leave: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			fragmentNameUsed := map[string]bool{}
			context.markUsedFragments(rule.operationDefinitions, fragmentNameUsed)

			for _, def := range rule.fragmentDefinitions {
				defName := ""
				if def.Name != nil {
					defName = def.Name.Value
				}

				isFragNameUsed, ok := fragmentNameUsed[defName]
				if !ok || !isFragNameUsed {
					reportRuleError(
						context,
						"NoUnusedFragmentsRule",
						fmt.Sprintf(`Fragment "%v" is never used.`, defName),
						[]ast.Node{def},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

func UnusedVariableMessage(varName string, opName string) string {
	if opName != "" {
		return fmt.Sprintf(`Variable "$%v" is never used in operation "%v".`, varName, opName)
	}
	return fmt.Sprintf(`Variable "$%v" is never used.`, varName)
}

// NoUnusedVariablesRule No unused variables
//
// A GraphQL operation is only valid if all variables defined by an operation
// are used, either directly or within a spread fragment.
func NoUnusedVariablesRule(context *ValidationContext) *ValidationRuleInstance {
	return noUnusedVariablesVisits.instance(context)
}

var noUnusedVariablesVisits = ruleVisits{
	kinds.OperationDefinition: {
		Enter: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			rule.variableDefinitions = nil
			return visitor.ActionNoChange, nil
		},
		Leave: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if operation, ok := p.Node.(*ast.OperationDefinition); ok && operation != nil {
				variableNameUsed := map[string]bool{}
				usages, ok := context.variableUsagesOf("NoUnusedVariablesRule", operation)
				if !ok {
					return visitor.ActionNoChange, nil
				}

				for _, usage := range usages {
					varName := ""
					if usage != nil && usage.Node != nil && usage.Node.Name != nil {
						varName = usage.Node.Name.Value
					}
					if varName != "" {
						variableNameUsed[varName] = true
					}
				}
				for _, variableDef := range rule.variableDefinitions {
					variableName := ""
					if variableDef != nil && variableDef.Variable != nil && variableDef.Variable.Name != nil {
						variableName = variableDef.Variable.Name.Value
					}
					opName := ""
					if operation.Name != nil {
						opName = operation.Name.Value
					}
					if res, ok := variableNameUsed[variableName]; !ok || !res {
						reportRuleError(
							context,
							"NoUnusedVariablesRule",
							UnusedVariableMessage(variableName, shortName(opName)),
							[]ast.Node{variableDef},
						)
					}
				}

			}

			return visitor.ActionNoChange, nil
		},
	},
	kinds.VariableDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if def, ok := p.Node.(*ast.VariableDefinition); ok && def != nil {
				rule.variableDefinitions = append(rule.variableDefinitions, def)
			}
			return visitor.ActionNoChange, nil
		},
	},
}

func getFragmentType(context *ValidationContext, name string) Type {
	frag := context.Fragment(name)
	if frag == nil {
		return nil
	}
	if context.untypedFragments[frag] {
		return nil
	}
	ttype, _ := typeFromAST(*context.Schema(), frag.TypeCondition)
	if ttype == nil {
		// Each lookup of an unknown type reads its whole name.
		if context.untypedFragments == nil {
			context.untypedFragments = map[*ast.FragmentDefinition]bool{}
		}
		context.untypedFragments[frag] = true
	}
	return ttype
}

func doTypesOverlap(schema *Schema, t1 Type, t2 Type) bool {
	if t1 == t2 {
		return true
	}
	if _, ok := t1.(*Object); ok {
		if _, ok := t2.(*Object); ok {
			return false
		}
		if t2, ok := t2.(Abstract); ok {
			for _, ttype := range schema.PossibleTypes(t2) {
				if ttype == t1 {
					return true
				}
			}
			return false
		}
	}
	if t1, ok := t1.(Abstract); ok {
		if _, ok := t2.(*Object); ok {
			for _, ttype := range schema.PossibleTypes(t1) {
				if ttype == t2 {
					return true
				}
			}
			return false
		}
		t1TypeNames := map[string]bool{}
		for _, ttype := range schema.PossibleTypes(t1) {
			t1TypeNames[ttype.Name()] = true
		}
		if t2, ok := t2.(Abstract); ok {
			for _, ttype := range schema.PossibleTypes(t2) {
				if hasT1TypeName, _ := t1TypeNames[ttype.Name()]; hasT1TypeName {
					return true
				}
			}
			return false
		}
	}
	return false
}

// PossibleFragmentSpreadsRule Possible fragment spread
//
// A fragment spread is only valid if the type condition could ever possibly
// be true: if there is a non-empty intersection of the possible parent types,
// and possible types which pass the type condition.
func PossibleFragmentSpreadsRule(context *ValidationContext) *ValidationRuleInstance {
	return possibleFragmentSpreadsVisits.instance(context)
}

var possibleFragmentSpreadsVisits = ruleVisits{
	kinds.InlineFragment: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.InlineFragment); ok && node != nil {
				var fragType Type = context.Type()
				if node.TypeCondition == nil {
					fragType, _ = GetNamed(fragType).(Type)
				}
				parentType, _ := context.ParentType().(Type)

				if fragType != nil && parentType != nil && !doTypesOverlap(context.Schema(), fragType, parentType) {
					reportRuleError(
						context,
						"PossibleFragmentSpreadsRule",
						fmt.Sprintf(`Fragment cannot be spread here as objects of `+
							`type "%v" can never be of type "%v".`, parentType, fragType),
						[]ast.Node{node},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.FragmentSpread: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.FragmentSpread); ok && node != nil {
				fragName := ""
				if node.Name != nil {
					fragName = node.Name.Value
				}
				fragType := getFragmentType(context, fragName)
				parentType, _ := context.ParentType().(Type)
				if fragType != nil && parentType != nil && !doTypesOverlap(context.Schema(), fragType, parentType) {
					reportRuleError(
						context,
						"PossibleFragmentSpreadsRule",
						fmt.Sprintf(`Fragment "%v" cannot be spread here as objects of `+
							`type "%v" can never be of type "%v".`, fragName, parentType, fragType),
						[]ast.Node{node},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// ProvidedNonNullArgumentsRule Provided required arguments
//
// A field or directive is only valid if all required arguments have been
// provided. An argument is required when its type is non-null and it has no
// default value.
func ProvidedNonNullArgumentsRule(context *ValidationContext) *ValidationRuleInstance {
	return providedNonNullArgumentsVisits.instance(context)
}

var providedNonNullArgumentsVisits = ruleVisits{
	kinds.Field: {
		Leave: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			// Validate on leave to allow for deeper errors to appear first.
			if fieldAST, ok := p.Node.(*ast.Field); ok && fieldAST != nil {
				fieldDef := context.FieldDef()
				if fieldDef == nil {
					return visitor.ActionSkip, nil
				}

				argASTs := fieldAST.Arguments

				argASTMap := map[string]*ast.Argument{}
				for _, arg := range argASTs {
					name := ""
					if arg.Name != nil {
						name = arg.Name.Value
					}
					argASTMap[name] = arg
				}
				for _, argDef := range fieldDef.Args {
					argAST, _ := argASTMap[argDef.Name()]
					if argAST == nil && argDef.DefaultValue == nil {
						if argDefType, ok := argDef.Type.(*NonNull); ok {
							fieldName := ""
							if fieldAST.Name != nil {
								fieldName = fieldAST.Name.Value
							}
							reportRuleError(
								context,
								"ProvidedNonNullArgumentsRule",
								fmt.Sprintf(`Field "%v" argument "%v" of type "%v" `+
									`is required but not provided.`, fieldName, argDef.Name(), argDefType),
								[]ast.Node{fieldAST},
							)
						}
					}
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.Directive: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			// Validate on leave to allow for deeper errors to appear first.

			if directiveAST, ok := p.Node.(*ast.Directive); ok && directiveAST != nil {
				directiveDef := context.Directive()
				if directiveDef == nil {
					return visitor.ActionSkip, nil
				}
				argASTs := directiveAST.Arguments

				argASTMap := map[string]*ast.Argument{}
				for _, arg := range argASTs {
					name := ""
					if arg.Name != nil {
						name = arg.Name.Value
					}
					argASTMap[name] = arg
				}

				for _, argDef := range directiveDef.Args {
					argAST, _ := argASTMap[argDef.Name()]
					if argAST == nil && argDef.DefaultValue == nil {
						if argDefType, ok := argDef.Type.(*NonNull); ok {
							directiveName := ""
							if directiveAST.Name != nil {
								directiveName = directiveAST.Name.Value
							}
							reportRuleError(
								context,
								"ProvidedNonNullArgumentsRule",
								fmt.Sprintf(`Directive "@%v" argument "%v" of type `+
									`"%v" is required but not provided.`, directiveName, argDef.Name(), argDefType),
								[]ast.Node{directiveAST},
							)
						}
					}
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// ScalarLeafsRule Scalar leafs
//
// A GraphQL document is valid only if all leaf fields (fields without
// sub selections) are of scalar or enum types.
func ScalarLeafsRule(context *ValidationContext) *ValidationRuleInstance {
	return scalarLeafsVisits.instance(context)
}

var scalarLeafsVisits = ruleVisits{
	kinds.Field: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.Field); ok && node != nil {
				nodeName := ""
				if node.Name != nil {
					nodeName = node.Name.Value
				}
				ttype := context.Type()
				if ttype != nil {
					if IsLeafType(ttype) {
						if node.SelectionSet != nil {
							reportRuleError(
								context,
								"ScalarLeafsRule",
								fmt.Sprintf(`Field "%v" of type "%v" must not have a sub selection.`, nodeName, ttype),
								[]ast.Node{node.SelectionSet},
							)
						}
					} else if node.SelectionSet == nil {
						reportRuleError(
							context,
							"ScalarLeafsRule",
							fmt.Sprintf(`Field "%v" of type "%v" must have a sub selection.`, nodeName, ttype),
							[]ast.Node{node},
						)
					}
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// UniqueArgumentNamesRule Unique argument names
//
// A GraphQL field or directive is only valid if all supplied arguments are
// uniquely named.
func UniqueArgumentNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return uniqueArgumentNamesVisits.instance(context)
}

var uniqueArgumentNamesVisits = ruleVisits{
	kinds.Field: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			rule.argumentNames = nil
			return visitor.ActionNoChange, nil
		},
	},
	kinds.Directive: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			rule.argumentNames = nil
			return visitor.ActionNoChange, nil
		},
	},
	kinds.Argument: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.Argument); ok {
				argName := ""
				if node.Name != nil {
					argName = node.Name.Value
				}
				if nameAST, ok := rule.argumentNames[argName]; ok {
					reportRuleError(
						context,
						"UniqueArgumentNamesRule",
						fmt.Sprintf(`There can be only one argument named "%v".`, argName),
						[]ast.Node{nameAST, node.Name},
					)
				} else {
					setName(&rule.argumentNames, argName, node.Name)
				}
			}
			return visitor.ActionSkip, nil
		},
	},
}

// UniqueFragmentNamesRule Unique fragment names
//
// A GraphQL document is only valid if all defined fragments have unique names.
func UniqueFragmentNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return uniqueFragmentNamesVisits.instance(context)
}

var uniqueFragmentNamesVisits = ruleVisits{
	kinds.OperationDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
	kinds.FragmentDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.FragmentDefinition); ok && node != nil {
				fragmentName := ""
				if node.Name != nil {
					fragmentName = node.Name.Value
				}
				if nameAST, ok := rule.fragmentNames[fragmentName]; ok {
					reportRuleError(
						context,
						"UniqueFragmentNamesRule",
						fmt.Sprintf(`There can only be one fragment named "%v".`, fragmentName),
						[]ast.Node{nameAST, node.Name},
					)
				} else {
					setName(&rule.fragmentNames, fragmentName, node.Name)
				}
			}
			return visitor.ActionSkip, nil
		},
	},
}

// UniqueInputFieldNamesRule Unique input field names
//
// A GraphQL input object value is only valid if all supplied fields are
// uniquely named.
func UniqueInputFieldNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return uniqueInputFieldNamesVisits.instance(context)
}

var uniqueInputFieldNamesVisits = ruleVisits{
	kinds.ObjectValue: {
		Enter: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			rule.outerInputFieldNames = append(rule.outerInputFieldNames, rule.inputFieldNames)
			rule.inputFieldNames = nil
			return visitor.ActionNoChange, nil
		},
		Leave: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			// pop
			rule.inputFieldNames, rule.outerInputFieldNames = rule.outerInputFieldNames[len(rule.outerInputFieldNames)-1], rule.outerInputFieldNames[:len(rule.outerInputFieldNames)-1]
			return visitor.ActionNoChange, nil
		},
	},
	kinds.ObjectField: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.ObjectField); ok {
				fieldName := ""
				if node.Name != nil {
					fieldName = node.Name.Value
				}
				if knownNameAST, ok := rule.inputFieldNames[fieldName]; ok {
					reportRuleError(
						context,
						"UniqueInputFieldNamesRule",
						fmt.Sprintf(`There can be only one input field named "%v".`, fieldName),
						[]ast.Node{knownNameAST, node.Name},
					)
				} else {
					setName(&rule.inputFieldNames, fieldName, node.Name)
				}

			}
			return visitor.ActionNoChange, nil
		},
	},
}

// UniqueOperationNamesRule Unique operation names
//
// A GraphQL document is only valid if all defined operations have unique names.
func UniqueOperationNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return uniqueOperationNamesVisits.instance(context)
}

var uniqueOperationNamesVisits = ruleVisits{
	kinds.OperationDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.OperationDefinition); ok && node != nil {
				operationName := ""
				if node.Name != nil {
					operationName = node.Name.Value
				}
				var errNode ast.Node = node
				if node.Name != nil {
					errNode = node.Name
				}
				if nameAST, ok := rule.operationNames[operationName]; ok {
					reportRuleError(
						context,
						"UniqueOperationNamesRule",
						fmt.Sprintf(`There can only be one operation named "%v".`, operationName),
						[]ast.Node{nameAST, errNode},
					)
				} else {
					setName(&rule.operationNames, operationName, errNode)
				}
			}
			return visitor.ActionSkip, nil
		},
	},
	kinds.FragmentDefinition: {
		Kind: func(_ *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			return visitor.ActionSkip, nil
		},
	},
}

// UniqueVariableNamesRule Unique variable names
//
// A GraphQL operation is only valid if all its variables are uniquely named.
func UniqueVariableNamesRule(context *ValidationContext) *ValidationRuleInstance {
	return uniqueVariableNamesVisits.instance(context)
}

var uniqueVariableNamesVisits = ruleVisits{
	kinds.OperationDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(*ast.OperationDefinition); ok && node != nil {
				rule.variableNames = nil
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.VariableDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.VariableDefinition); ok && node != nil {
				variableName := ""
				var variableNameAST *ast.Name
				if node.Variable != nil && node.Variable.Name != nil {
					variableNameAST = node.Variable.Name
					variableName = node.Variable.Name.Value
				}
				if nameAST, ok := rule.variableNames[variableName]; ok {
					reportRuleError(
						context,
						"UniqueVariableNamesRule",
						fmt.Sprintf(`There can only be one variable named "%v".`, variableName),
						[]ast.Node{nameAST, variableNameAST},
					)
				} else {
					setName(&rule.variableNames, variableName, variableNameAST)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// VariablesAreInputTypesRule Variables are input types
//
// A GraphQL operation is only valid if all the variables it defines are of
// input types (scalar, enum, or input object).
func VariablesAreInputTypesRule(context *ValidationContext) *ValidationRuleInstance {
	return variablesAreInputTypesVisits.instance(context)
}

var variablesAreInputTypesVisits = ruleVisits{
	kinds.VariableDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.VariableDefinition); ok && node != nil {
				ttype, _ := typeFromAST(*context.Schema(), node.Type)

				// If the variable type is not an input type, return an error.
				if ttype != nil && !IsInputType(ttype) {
					variableName := ""
					if node.Variable != nil && node.Variable.Name != nil {
						variableName = node.Variable.Name.Value
					}
					reportRuleError(
						context,
						"VariablesAreInputTypesRule",
						fmt.Sprintf(`Variable "$%v" cannot be non-input type "%v".`,
							variableName, printer.Print(node.Type)),
						[]ast.Node{node.Type},
					)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// If a variable definition has a default value, it's effectively non-null.
func effectiveType(varType Type, varDef *ast.VariableDefinition) Type {
	if varDef.DefaultValue == nil {
		return varType
	}
	if _, isNull := varDef.DefaultValue.(*ast.NullValue); isNull {
		return varType
	}
	if _, ok := varType.(*NonNull); ok {
		return varType
	}
	return NewNonNull(varType)
}

// isVariableUsageAllowed reports whether a variable of varType may be used at
// usage. A nullable variable may be used in a non-null position that has a
// default value, which applies when the variable is not sent.
func isVariableUsageAllowed(schema *Schema, varType Type, usage *VariableUsage) bool {
	if locationType, ok := usage.Type.(*NonNull); ok && usage.hasLocationDefault {
		if _, ok := varType.(*NonNull); !ok {
			return isTypeSubTypeOf(schema, varType, locationType.OfType)
		}
	}
	return isTypeSubTypeOf(schema, varType, usage.Type)
}

// definedVariable is a variable of the operation that
// VariablesInAllowedPositionRule checks. Its type is resolved, and printed for
// the errors, once for all the uses.
type definedVariable struct {
	definition    *ast.VariableDefinition
	resolved      bool
	ttype         Type
	effectiveType Type
	typeName      string
}

// resolve sets the type of the variable, which stays nil when it is unknown.
func (v *definedVariable) resolve(schema *Schema) {
	if v.resolved {
		return
	}
	v.resolved = true
	if ttype, err := typeFromAST(*schema, v.definition.Type); err == nil && ttype != nil {
		v.ttype, v.effectiveType = ttype, effectiveType(ttype, v.definition)
	}
}

// name returns the type of the variable as the errors show it.
func (v *definedVariable) name() string {
	if v.typeName == "" {
		v.typeName = shortName(v.ttype.String())
	}
	return v.typeName
}

// VariablesInAllowedPositionRule Variables passed to field arguments conform to type
func VariablesInAllowedPositionRule(context *ValidationContext) *ValidationRuleInstance {
	return variablesInAllowedPositionVisits.instance(context)
}

var variablesInAllowedPositionVisits = ruleVisits{
	kinds.OperationDefinition: {
		Enter: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			rule.variableDefinitionsByName = nil
			return visitor.ActionNoChange, nil
		},
		Leave: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if operation, ok := p.Node.(*ast.OperationDefinition); ok {

				usages, ok := context.variableUsagesOf("VariablesInAllowedPositionRule", operation)
				if !ok {
					return visitor.ActionNoChange, nil
				}
				for _, usage := range usages {
					varName := ""
					if usage != nil && usage.Node != nil && usage.Node.Name != nil {
						varName = usage.Node.Name.Value
					}
					variable := rule.variableDefinitionsByName[varName]
					if variable != nil && usage.Type != nil {
						variable.resolve(context.Schema())
						varDef, varType := variable.definition, variable.ttype
						if varType != nil && !isVariableUsageAllowed(context.Schema(), variable.effectiveType, usage) {
							reportRuleError(
								context,
								"VariablesInAllowedPositionRule",
								fmt.Sprintf(`Variable "$%v" of type "%v" used in position `+
									`expecting type "%v".`, varName, variable.name(), usage.Type),
								[]ast.Node{varDef, usage.Node},
							)
						}
						// The specification asks for a non-null variable in a field
						// of a OneOf Input Object, also one in a non-null position,
						// which graphql-js does not check.
						if parent := usage.parentObject; parent != nil && parent.IsOneOf() {
							if _, nonNull := varType.(*NonNull); varType != nil && !nonNull {
								reportRuleError(
									context,
									"VariablesInAllowedPositionRule",
									fmt.Sprintf(`Variable "$%v" is of type "%v" but must be non-nullable `+
										`to be used for OneOf Input Object "%v".`, varName, variable.name(), parent),
									[]ast.Node{varDef, usage.Node},
								)
							}
						}
					}
				}

			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.VariableDefinition: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			if varDefAST, ok := p.Node.(*ast.VariableDefinition); ok {
				defName := ""
				if varDefAST.Variable != nil && varDefAST.Variable.Name != nil {
					defName = varDefAST.Variable.Name.Value
				}
				if defName != "" {
					setName(&rule.variableDefinitionsByName, defName, &definedVariable{definition: varDefAST})
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// Utility for validators which determines if a value literal AST is valid given
// an input type.
//
// Note that this only validates literal values, variables are assumed to
// provide values of the correct type.
func isValidLiteralValue(ttype Input, valueAST ast.Value) (bool, []string) {
	var m inputMessages
	m.checkLiteral(ttype, valueAST)
	return len(m.messages) == 0, m.messages
}

func (m *inputMessages) checkLiteral(ttype Input, valueAST ast.Value) {
	if _, isNull := valueAST.(*ast.NullValue); isNull {
		// The null literal is valid wherever the type is nullable.
		if nonNull, ok := ttype.(*NonNull); ok {
			m.add(`Expected "%v", found null.`, nonNull)
		}
		return
	}
	if _, ok := ttype.(*NonNull); !ok {
		if valueAST == nil {
			return
		}

		// This function only tests literals, and assumes variables will provide
		// values of the correct type.
		if valueAST.GetKind() == kinds.Variable {
			return
		}
	}
	switch ttype := ttype.(type) {
	case *NonNull:
		// A value must be provided if the type is non-null.
		if e := ttype.Error(); e != nil {
			m.add("%s", e.Error())
			return
		}
		if valueAST == nil {
			if ttype.OfType.Name() != "" {
				m.add(`Expected "%v!", found null.`, ttype.OfType.Name())
			} else {
				m.add("Expected non-null value, found null.")
			}
			return
		}
		ofType, _ := ttype.OfType.(Input)
		m.checkLiteral(ofType, valueAST)
	case *List:
		// Lists accept a non-list value as a list of one.
		itemType, _ := ttype.OfType.(Input)
		list, ok := valueAST.(*ast.ListValue)
		if !ok {
			m.checkLiteral(itemType, valueAST)
			return
		}
		for index, value := range list.Values {
			if m.full {
				return
			}
			m.enter(index)
			m.checkLiteral(itemType, value)
			m.leave()
		}
	case *InputObject:
		// Input objects check each defined field and look for undefined fields.
		valueAST, ok := valueAST.(*ast.ObjectValue)
		if !ok {
			m.add(`Expected "%v", found not an object.`, ttype.Name())
			return
		}
		fields := ttype.Fields()

		// Ensure every provided field is defined.
		fieldASTMap := map[string]*ast.ObjectField{}
		for _, fieldAST := range valueAST.Fields {
			name := ""
			if fieldAST.Name != nil {
				name = fieldAST.Name.Value
			}
			fieldASTMap[name] = fieldAST
			field, ok := fields[name]
			if !ok || field == nil {
				m.enter(name)
				m.add("Unknown field.")
				m.leave()
			}
		}
		// Ensure every defined field is valid, in a stable order.
		for _, fieldName := range sortedFieldNames(fields) {
			if m.full {
				return
			}
			field := fields[fieldName]
			var fieldASTValue ast.Value
			if fieldAST := fieldASTMap[fieldName]; fieldAST != nil {
				fieldASTValue = fieldAST.Value
			} else if field.DefaultValue != nil {
				continue
			}
			m.enter(fieldName)
			m.checkLiteral(field.Type, fieldASTValue)
			m.leave()
		}
		if ttype.IsOneOf() {
			if len(fieldASTMap) != 1 {
				m.add(`OneOf Input Object "%v" must specify exactly one key.`, ttype.Name())
			} else {
				for fieldName, fieldAST := range fieldASTMap {
					if _, isNull := fieldAST.Value.(*ast.NullValue); isNull || fieldAST.Value == nil {
						m.add(`Field "%v.%v" must be non-null.`, ttype.Name(), fieldName)
					}
				}
			}
		}
	case *Scalar:
		var parsed interface{}
		if err := catchPanic(func() { parsed = ttype.ParseLiteral(valueAST) }); err != nil {
			m.addPanic(ttype, fmt.Sprint(printer.Print(valueAST)), err)
			return
		}
		if isNullish(parsed) {
			m.add(`Expected type "%v", found %v.`, ttype.Name(), printer.Print(valueAST))
		}
	case *Enum:
		if isNullish(ttype.ParseLiteral(valueAST)) {
			m.add(`Expected type "%v", found %v.`, ttype.Name(), printer.Print(valueAST))
		}
	}
}

// Internal struct to sort results from suggestionList()
type suggestionListResult struct {
	Options   []string
	Distances []float64
}

func (s suggestionListResult) Len() int {
	return len(s.Options)
}
func (s suggestionListResult) Swap(i, j int) {
	s.Options[i], s.Options[j] = s.Options[j], s.Options[i]
	s.Distances[i], s.Distances[j] = s.Distances[j], s.Distances[i]
}
func (s suggestionListResult) Less(i, j int) bool {
	if s.Distances[i] != s.Distances[j] {
		return s.Distances[i] < s.Distances[j]
	}
	// The options come from maps, in random order: names at the same
	// distance are ordered by name, as graphql-js does, so that the
	// suggestions are the same on every run.
	return naturalCompare(s.Options[i], s.Options[j]) < 0
}

// naturalCompare compares a and b as graphql-js does, with runs of digits
// compared by their value, so that "a2" comes before "a10", and a zero that
// starts a run taken alone. It returns a negative number when a comes first,
// a positive one when b does, and zero only when a and b are equal.
func naturalCompare(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if isDigit(a[i]) && isDigit(b[j]) {
			ea, eb := digitRunEnd(a, i), digitRunEnd(b, j)
			// Runs have no leading zeros, so the longer one is larger; the
			// values are compared exactly, where graphql-js rounds them past
			// 2^53.
			if c := (ea - i) - (eb - j); c != 0 {
				return c
			}
			if c := strings.Compare(a[i:ea], b[j:eb]); c != 0 {
				return c
			}
			i, j = ea, eb
			continue
		}
		if a[i] != b[j] {
			return int(a[i]) - int(b[j])
		}
		i++
		j++
	}
	return len(a) - len(b)
}

// digitRunEnd returns the end of the run of digits of s that starts at i: a
// zero alone, or every digit up to the next non-digit.
func digitRunEnd(s string, i int) int {
	if s[i] == '0' {
		return i + 1
	}
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return i
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// suggestions is suggestionList, unless ValidationOptions.HideSuggestions.
func (ctx *ValidationContext) suggestions(input string, options []string) []string {
	if ctx.options.HideSuggestions {
		return nil
	}
	return suggestionList(input, options)
}

// suggestionList Given an invalid input string and a list of valid options, returns a filtered
// list of valid options sorted based on their similarity with the input.
func suggestionList(input string, options []string) []string {
	dists := []float64{}
	filteredOpts := []string{}
	// As graphql-js: an option is suggested when at most about 40% of the
	// input has to change to reach it.
	threshold := len(input)*2/5 + 1
	inputLower := strings.ToLower(input)

	for _, opt := range options {
		if dist, ok := lexicalDistance(input, inputLower, opt, threshold); ok {
			filteredOpts = append(filteredOpts, opt)
			dists = append(dists, float64(dist))
		}
	}
	//sort results
	suggested := suggestionListResult{filteredOpts, dists}
	sort.Sort(suggested)
	return suggested.Options
}

// lexicalDistance returns the number of edits that turn input into option,
// as graphql-js measures it, and whether it is at most threshold. An edit
// inserts, deletes or substitutes a character or swaps two adjacent ones;
// letters are compared without case, and names that differ only in case are
// one edit apart. inputLower is input in lower case.
func lexicalDistance(input, inputLower, option string, threshold int) (int, bool) {
	if input == option {
		return 0, true
	}
	optionLower := strings.ToLower(option)
	if inputLower == optionLower {
		return 1, threshold >= 1
	}
	a, b := optionLower, inputLower
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) > threshold {
		return 0, false
	}
	// Three rows of the edit matrix: the current one and the two before it,
	// which a swap of adjacent characters reads.
	var rows [3][]int
	for i := range rows {
		rows[i] = make([]int, len(b)+1)
	}
	for j := range rows[0] {
		rows[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		up, current := rows[(i-1)%3], rows[i%3]
		current[0] = i
		smallest := i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cell := min(up[j]+1, current[j-1]+1, up[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cell = min(cell, rows[(i-2)%3][j-2]+1)
			}
			smallest = min(smallest, cell)
			current[j] = cell
		}
		// No cell of a later row is smaller than the smallest of this one.
		if smallest > threshold {
			return 0, false
		}
	}
	distance := rows[len(a)%3][len(b)]
	return distance, distance <= threshold
}
