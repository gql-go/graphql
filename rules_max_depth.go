package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// MaxDepthRule returns a validation rule that rejects any operation whose
// selection set nests deeper than maxDepth levels. Deeply nested queries are a
// common denial-of-service vector (see https://github.com/gql-go/graphql/issues/20),
// so operators can opt in to a depth budget without changing the default
// SpecifiedRules set.
//
// A non-positive maxDepth disables the rule (no depth is considered too deep).
//
// Depth is measured as the number of enclosing selection-bearing nodes
// (fields, inline fragments and fragment spreads) around a field. Top-level
// fields of an operation therefore have depth 1.
func MaxDepthRule(maxDepth int) ValidationRuleFn {
	return func(context *ValidationContext) *ValidationRuleInstance {
		if maxDepth <= 0 {
			// Disabled: return a rule that never reports.
			return &ValidationRuleInstance{
				VisitorOpts: &visitor.VisitorOptions{
					KindFuncMap: map[string]visitor.NamedVisitFuncs{},
				},
			}
		}

		visitorOpts := &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {
					Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
						node, ok := p.Node.(*ast.Field)
						if !ok {
							return visitor.ActionNoChange, nil
						}
						depth := fieldDepth(p.Ancestors)
						if depth > maxDepth {
							fieldName := ""
							if node.Name != nil {
								fieldName = node.Name.Value
							}
							reportError(
								context,
								fmt.Sprintf(
									`Query exceeds maximum depth of %d at "%s" (depth %d).`,
									maxDepth, fieldName, depth,
								),
								[]ast.Node{node},
							)
						}
						return visitor.ActionNoChange, nil
					},
				},
			},
		}
		return &ValidationRuleInstance{
			VisitorOpts: visitorOpts,
		}
	}
}

// fieldDepth counts how many selection-bearing ancestors (fields, inline
// fragments, fragment spreads) enclose the current field, then adds one for the
// field itself.
func fieldDepth(ancestors []ast.Node) int {
	depth := 1
	for _, a := range ancestors {
		switch a.(type) {
		case *ast.Field, *ast.InlineFragment, *ast.FragmentSpread:
			depth++
		}
	}
	return depth
}