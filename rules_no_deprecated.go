package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// NoDeprecatedRule rejects each use of a deprecated field, argument, input
// field or enum value in the document, as NoDeprecatedCustomRule in graphql-js
// does. It is not one of SpecifiedRules. It does not see the values of the
// variables of a request, nor the default values of the schema.
func NoDeprecatedRule(context *ValidationContext) *ValidationRuleInstance {
	return noDeprecatedVisits.instance(context)
}

var noDeprecatedVisits = ruleVisits{
	kinds.Field: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			node, ok := p.Node.(*ast.Field)
			if field := context.FieldDef(); ok && field != nil && field.sdlDeprecation.isDeprecated(field.DeprecationReason) {
				reportDeprecated(context, node, field.DeprecationReason, "The field %v.%s", context.ParentType(), field.Name)
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.Argument: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.Argument); ok {
				if arg := context.Argument(); arg != nil && arg.sdlDeprecation.isDeprecated(arg.DeprecationReason) {
					if directive := context.Directive(); directive != nil {
						reportDeprecated(context, node, arg.DeprecationReason, `Directive "@%s" argument "%s"`, directive.Name, arg.Name())
					} else {
						reportDeprecated(context, node, arg.DeprecationReason, `Field "%v.%s" argument "%s"`, context.ParentType(), context.FieldDef().Name, arg.Name())
					}
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.ObjectField: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			if node, ok := p.Node.(*ast.ObjectField); ok {
				if object := context.typeInfo.parentInputObject(); object != nil && node.Name != nil {
					if field := object.Fields()[node.Name.Value]; field != nil && field.sdlDeprecation.isDeprecated(field.DeprecationReason) {
						reportDeprecated(context, node, field.DeprecationReason, "The input field %v.%s", object, field.Name())
					}
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
	kinds.EnumValue: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			node, _ := p.Node.(*ast.EnumValue)
			if enum, ok := GetNamed(context.InputType()).(*Enum); ok && node != nil {
				if value := enum.getNameLookup()[node.Value]; value != nil && value.sdlDeprecation.isDeprecated(value.DeprecationReason) {
					reportDeprecated(context, node, value.DeprecationReason, `The enum value "%v.%s"`, enum, value.Name)
				}
			}
			return visitor.ActionNoChange, nil
		},
	},
}

// reportDeprecated reports the use, at node, of what format and args name.
func reportDeprecated(context *ValidationContext, node ast.Node, reason, format string, args ...interface{}) {
	message := fmt.Sprintf(format, args...) + " is deprecated."
	if reason != "" {
		message += " " + reason
	}
	reportRuleError(context, "NoDeprecatedRule", message, []ast.Node{node})
}
