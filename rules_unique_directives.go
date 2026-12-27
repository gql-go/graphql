package graphql

import (
	"fmt"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/visitor"
)

// UniqueDirectivesPerLocationRule reports a directive used more than once at
// one location, such as two @include on a field, as the specification's
// "Directives Are Unique Per Location" requires. In a type system document,
// a type definition and its extensions count as one location, and so do all
// schema definitions. A directive declared repeatable may appear more than
// once, and one the schema or the document does not define is left to
// KnownDirectivesRule. A directive defined in the document counts only when
// the schema has none of that name.
func UniqueDirectivesPerLocationRule(context *ValidationContext) *ValidationRuleInstance {
	// Built on the first location with two directives, which most documents
	// never have.
	var unique map[string]bool
	isUnique := func(name string) bool {
		if unique == nil {
			unique = map[string]bool{}
			directives := SpecifiedDirectives
			if schema := context.Schema(); schema != nil {
				directives = schema.Directives()
			}
			for _, directive := range directives {
				unique[directive.Name] = !directive.IsRepeatable
			}
			if doc := context.Document(); doc != nil {
				for _, def := range doc.Definitions {
					if def, ok := def.(*ast.DirectiveDefinition); ok && def.Name != nil {
						// The document cannot redefine a directive of the
						// schema: a request would otherwise make one repeatable.
						if _, ok := unique[def.Name.Value]; !ok || context.sdl && context.Schema() == nil {
							unique[def.Name.Value] = !def.Repeatable
						}
					}
				}
			}
		}
		return unique[name]
	}
	var schemaSeen map[string]*ast.Directive
	var typeSeen map[string]map[string]*ast.Directive

	check := func(p visitor.VisitFuncParams) (string, interface{}) {
		directives, typeName, isSchema := locationDirectives(p.Node)
		if len(directives) == 0 {
			return visitor.ActionNoChange, nil
		}
		var seen map[string]*ast.Directive
		switch {
		case isSchema:
			if schemaSeen == nil {
				schemaSeen = map[string]*ast.Directive{}
			}
			seen = schemaSeen
		case typeName != "":
			if typeSeen == nil {
				typeSeen = map[string]map[string]*ast.Directive{}
			}
			if seen = typeSeen[typeName]; seen == nil {
				seen = map[string]*ast.Directive{}
				typeSeen[typeName] = seen
			}
		case len(directives) < 2:
			// A selection or definition is a location of its own; one
			// directive cannot repeat there.
			return visitor.ActionNoChange, nil
		default:
			seen = map[string]*ast.Directive{}
		}
		for _, directive := range directives {
			if directive == nil || directive.Name == nil || !isUnique(directive.Name.Value) {
				continue
			}
			name := directive.Name.Value
			if first, ok := seen[name]; ok {
				reportRuleError(
					context,
					"UniqueDirectivesPerLocationRule",
					fmt.Sprintf(`The directive "@%v" can only be used once at this location.`, name),
					[]ast.Node{first, directive},
				)
			} else {
				seen[name] = directive
			}
		}
		return visitor.ActionNoChange, nil
	}
	return &ValidationRuleInstance{VisitorOpts: &visitor.VisitorOptions{Enter: check}}
}

// locationDirectives returns the directives of node, and the name of its type
// when it defines or extends one, or whether it is a schema definition, whose
// directives count together.
func locationDirectives(node interface{}) (directives []*ast.Directive, typeName string, isSchema bool) {
	named := func(name *ast.Name) string {
		if name == nil {
			// Never shared with another type: a nameless definition does not
			// parse.
			return ""
		}
		return name.Value
	}
	switch node := node.(type) {
	case *ast.OperationDefinition:
		return node.Directives, "", false
	case *ast.FragmentDefinition:
		return node.Directives, "", false
	case *ast.Field:
		return node.Directives, "", false
	case *ast.FragmentSpread:
		return node.Directives, "", false
	case *ast.InlineFragment:
		return node.Directives, "", false
	case *ast.SchemaDefinition:
		return node.Directives, "", true
	case *ast.ScalarDefinition:
		return node.Directives, named(node.Name), false
	case *ast.ObjectDefinition:
		return node.Directives, named(node.Name), false
	case *ast.InterfaceDefinition:
		return node.Directives, named(node.Name), false
	case *ast.UnionDefinition:
		return node.Directives, named(node.Name), false
	case *ast.EnumDefinition:
		return node.Directives, named(node.Name), false
	case *ast.InputObjectDefinition:
		return node.Directives, named(node.Name), false
	case *ast.FieldDefinition:
		return node.Directives, "", false
	case *ast.InputValueDefinition:
		return node.Directives, "", false
	case *ast.EnumValueDefinition:
		return node.Directives, "", false
	case *ast.VariableDefinition:
		if node.Directives != nil {
			return *node.Directives, "", false
		}
	}
	return nil, "", false
}
