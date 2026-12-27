package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// ExecutableDefinitionsRule reports each definition other than an operation
// or a fragment in a document sent for execution.
func ExecutableDefinitionsRule(context *ValidationContext) *ValidationRuleInstance {
	visitorOpts := &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Document: {
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					if document, ok := p.Node.(*ast.Document); ok {
						for _, definition := range document.Definitions {
							switch definition.(type) {
							case *ast.OperationDefinition, *ast.FragmentDefinition, nil:
								continue
							}
							reportRuleError(context, "ExecutableDefinitionsRule", fmt.Sprintf("The %s definition is not executable.", definitionSubject(definition)), []ast.Node{definition})
							if context.aborted {
								break
							}
						}
					}
					return visitor.ActionSkip, nil
				},
			},
		},
	}
	return &ValidationRuleInstance{VisitorOpts: visitorOpts}
}

// definitionSubject names a definition in the error of
// ExecutableDefinitionsRule: "schema" for a schema definition, the quoted
// name for one that has a name, and its kind otherwise.
func definitionSubject(definition ast.Node) string {
	var name *ast.Name
	switch definition := definition.(type) {
	case *ast.SchemaDefinition:
		return "schema"
	case *ast.TypeExtensionDefinition:
		if definition.Definition != nil {
			name = definition.Definition.Name
		}
	case *ast.TypeSystemExtension:
		if definition.TypeSystemDefinition != nil {
			return definitionSubject(definition.TypeSystemDefinition)
		}
	case *ast.DirectiveDefinition:
		name = definition.Name
	case interface{ GetName() *ast.Name }:
		name = definition.GetName()
	}
	if name == nil {
		return definition.GetKind()
	}
	return `"` + name.Value + `"`
}
