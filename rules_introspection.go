package graphql

import (
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// maxIntrospectionLists is how many lists of introspection fields may nest: a
// third one would multiply the answer once more by the size of a type.
const maxIntrospectionLists = 2

// maxIntrospectionDepthRule rejects a query of __schema or __type that nests
// three lists among fields, interfaces, possibleTypes and inputFields,
// following fragment spreads, as MaxIntrospectionDepthRule of graphql-js does.
// Each such list multiplies the size of the answer, and tools ask for one.
func maxIntrospectionDepthRule(context *ValidationContext) *ValidationRuleInstance {
	d := &introspectionDepth{context: context, fragments: map[string]int{}}
	return &ValidationRuleInstance{
		VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {
					Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
						field, ok := p.Node.(*ast.Field)
						if !ok || !readsSchema(field, context.Type()) {
							return visitor.ActionNoChange, nil
						}
						if d.selectionSet(field.SelectionSet) > maxIntrospectionLists {
							reportError(context, "Maximum introspection depth exceeded", []ast.Node{field})
						}
						// The fields below are measured already.
						return visitor.ActionSkip, nil
					},
				},
			},
		},
	}
}

// introspectionDepth measures how many lists of introspection fields nest in
// selection sets with their fragments expanded. It measures each fragment
// once, so its work is the size of the document.
type introspectionDepth struct {
	context *ValidationContext
	// fragments holds the measure of each fragment, or -1 while it is being
	// measured, so that a cycle, which NoFragmentCyclesRule reports, adds
	// nothing.
	fragments map[string]int
}

// selectionSet measures set, and stops past maxIntrospectionLists.
func (d *introspectionDepth) selectionSet(set *ast.SelectionSet) int {
	if set == nil {
		return 0
	}
	depth := 0
	for _, selection := range set.Selections {
		n := 0
		switch s := selection.(type) {
		case *ast.Field:
			n = d.selectionSet(s.SelectionSet)
			if isIntrospectionList(s) {
				n++
			}
		case *ast.InlineFragment:
			n = d.selectionSet(s.SelectionSet)
		case *ast.FragmentSpread:
			n = d.fragment(s)
		}
		if n > depth {
			depth = n
		}
		if depth > maxIntrospectionLists {
			break
		}
	}
	return depth
}

// readsSchema reports whether a field of type t is __schema or __type. The type
// tells them from fields of the application with the same names.
func readsSchema(field *ast.Field, t Type) bool {
	if field.Name == nil || field.Name.Value != SchemaMetaFieldDef.Name && field.Name.Value != TypeMetaFieldDef.Name {
		return false
	}
	named := GetNamed(t)
	return named == SchemaType || named == TypeType
}

func isIntrospectionList(field *ast.Field) bool {
	if field.Name == nil {
		return false
	}
	switch field.Name.Value {
	case "fields", "interfaces", "possibleTypes", "inputFields":
		return true
	}
	return false
}

// fragment measures the fragment of a spread after every fragment it spreads,
// keeping its own stack instead of recursing, so that a long chain of
// fragments cannot exhaust the goroutine's stack.
func (d *introspectionDepth) fragment(spread *ast.FragmentSpread) int {
	if spread.Name == nil {
		return 0
	}
	if n, seen := d.fragments[spread.Name.Value]; seen {
		if n < 0 {
			return 0
		}
		return n
	}
	stack := []string{spread.Name.Value}
	for len(stack) > 0 {
		name := stack[len(stack)-1]
		n, seen := d.fragments[name]
		def := d.context.Fragment(name)
		switch {
		case seen && n >= 0:
			stack = stack[:len(stack)-1]
		case def == nil || def.SelectionSet == nil:
			d.fragments[name] = 0
			stack = stack[:len(stack)-1]
		case !seen:
			// First visit: measure the fragments it spreads first.
			d.fragments[name] = -1
			for _, inner := range d.context.FragmentSpreads(def.SelectionSet) {
				if inner.Name == nil {
					continue
				}
				if _, seen := d.fragments[inner.Name.Value]; !seen {
					stack = append(stack, inner.Name.Value)
				}
			}
		default:
			d.fragments[name] = d.selectionSet(def.SelectionSet)
			stack = stack[:len(stack)-1]
		}
	}
	return d.fragments[spread.Name.Value]
}
