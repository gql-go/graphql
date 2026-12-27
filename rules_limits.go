package graphql

import (
	"fmt"
	"math"

	"github.com/gql-go/graphql/internal/errlimit"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// MaxDepthRule returns a validation rule that rejects an operation whose
// fields nest more than limit levels, following fragment spreads: { a { b } }
// is two levels deep, and fragment spreads and inline fragments add no level
// of their own. The error is located at the first field past the limit, or at
// the fragment spread that leads to it. A limit of zero rejects every
// operation, a negative one counts as zero, and one above math.MaxInt-1 counts
// as math.MaxInt-1.
func MaxDepthRule(limit int) ValidationRuleFn {
	limit = clampLimit(limit)
	return func(context *ValidationContext) *ValidationRuleInstance {
		m := &fragmentMeasure{context: context, limit: limit, levels: true}
		return operationRule(func(op *ast.OperationDefinition) {
			if m.selectionSet(op.SelectionSet) <= limit {
				return
			}
			reportLimitError(context, "MaxDepthRule", ErrMaxOperationDepth,
				fmt.Sprintf("Operation is nested more than %d levels deep.", limit),
				[]ast.Node{m.past(op.SelectionSet, 0)})
		})
	}
}

// MaxAliasesRule returns a validation rule that rejects an operation with more
// than limit aliases once its fragments are expanded, so that a fragment with
// five aliases spread ten times counts fifty. The error is located at the
// operation. A limit of zero rejects every alias, a negative one counts as
// zero, and one above math.MaxInt-1 counts as math.MaxInt-1.
func MaxAliasesRule(limit int) ValidationRuleFn {
	limit = clampLimit(limit)
	return func(context *ValidationContext) *ValidationRuleInstance {
		m := &fragmentMeasure{context: context, limit: limit}
		return operationRule(func(op *ast.OperationDefinition) {
			if m.selectionSet(op.SelectionSet) > limit {
				reportLimitError(context, "MaxAliasesRule", ErrMaxAliases,
					fmt.Sprintf("Operation has more than %d aliases.", limit),
					[]ast.Node{op})
			}
		})
	}
}

// reportLimitError is reportRuleError with the sentinel of a document limit.
func reportLimitError(context *ValidationContext, rule string, limit error, message string, nodes []ast.Node) {
	err := newValidationError(message, nodes)
	errlimit.Tag(err, limit)
	context.report(rule, err)
}

// NoSchemaIntrospectionRule rejects the fields whose type is an introspection
// type, such as __schema and __type, as the rule of the same purpose in
// graphql-js does; __typename stays allowed.
func NoSchemaIntrospectionRule(context *ValidationContext) *ValidationRuleInstance {
	return noSchemaIntrospectionVisits.instance(context)
}

var noSchemaIntrospectionVisits = ruleVisits{
	kinds.Field: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			field, ok := p.Node.(*ast.Field)
			if !ok || field.Name == nil || !isIntrospectionType(GetNamed(context.Type())) {
				return visitor.ActionNoChange, nil
			}
			return reportRuleError(context, "NoSchemaIntrospectionRule",
				fmt.Sprintf(`GraphQL introspection has been disabled, but the requested query contained the field "%s".`, field.Name.Value),
				[]ast.Node{field})
		},
	},
}

func isIntrospectionType(t Named) bool {
	switch t := t.(type) {
	case *Object:
		return isIntrospectionObject(t)
	case *Enum:
		return t == TypeKindEnumType || t == DirectiveLocationEnumType
	}
	return false
}

// maxIntrospectionLists is how many lists of introspection fields may nest: a
// third one would multiply the answer once more by the size of a type.
const maxIntrospectionLists = 2

// MaxIntrospectionDepthRule rejects a query of __schema or __type that nests
// three lists among fields, interfaces, possibleTypes and inputFields,
// following fragment spreads, as the rule of the same name in graphql-js does.
// Each such list multiplies the size of the answer, and tools ask for one.
func MaxIntrospectionDepthRule(context *ValidationContext) *ValidationRuleInstance {
	return maxIntrospectionDepthVisits.instance(context)
}

var maxIntrospectionDepthVisits = ruleVisits{
	kinds.Field: {
		Kind: func(rule *ruleState, p visitor.VisitFuncParams) (string, interface{}) {
			context := rule.context
			field, ok := p.Node.(*ast.Field)
			if !ok || !readsSchema(field, context.Type()) {
				return visitor.ActionNoChange, nil
			}
			if rule.introspection == nil {
				rule.introspection = &fragmentMeasure{context: context, limit: maxIntrospectionLists, levels: true, counts: isIntrospectionList}
			}
			if rule.introspection.selectionSet(field.SelectionSet) > maxIntrospectionLists {
				reportRuleError(context, "MaxIntrospectionDepthRule", "Maximum introspection depth exceeded", []ast.Node{field})
			}
			// The fields below are measured already.
			return visitor.ActionSkip, nil
		},
	},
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

// operationRule returns a rule instance that calls check for each operation
// of the document.
func operationRule(check func(op *ast.OperationDefinition)) *ValidationRuleInstance {
	return &ValidationRuleInstance{
		VisitorOpts: &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.OperationDefinition: {
					Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
						if op, ok := p.Node.(*ast.OperationDefinition); ok {
							check(op)
						}
						return visitor.ActionSkip, nil
					},
				},
			},
		},
	}
}

// fragmentMeasure measures selection sets with their fragments expanded: the
// levels of fields they nest when levels is set, and their aliases otherwise.
// It measures each fragment once, whatever it is spread from, and stops
// counting past limit, so that its work grows with the size of the document
// rather than with the number of times fragments are spread.
type fragmentMeasure struct {
	context *ValidationContext
	limit   int
	levels  bool
	// counts tells which fields are a level; every field is when it is nil.
	counts func(*ast.Field) bool
	// fragments holds the measure of each fragment, or -1 while it is being
	// measured, so that a cycle, which NoFragmentCyclesRule reports, adds
	// nothing.
	fragments map[string]int
}

// selectionSet measures set, whose fragment spreads are measured through
// fragment, so that it recurses only into the selections written inside set.
func (m *fragmentMeasure) selectionSet(set *ast.SelectionSet) int {
	if set == nil {
		return 0
	}
	total := 0
	for _, selection := range set.Selections {
		var n int
		switch s := selection.(type) {
		case *ast.Field:
			n = m.selectionSet(s.SelectionSet)
			if m.levels && (m.counts == nil || m.counts(s)) || !m.levels && s.Alias != nil {
				n = m.add(n, 1)
			}
		case *ast.InlineFragment:
			n = m.selectionSet(s.SelectionSet)
		case *ast.FragmentSpread:
			n = m.fragment(s)
		}
		if m.levels {
			total = max(total, n)
		} else {
			total = m.add(total, n)
		}
		if total > m.limit {
			return total
		}
	}
	return total
}

// add returns a+b, or limit+1 when the sum goes past the limit, without
// overflowing: measures are between zero and limit+1, which stands for any
// count past the limit.
func (m *fragmentMeasure) add(a, b int) int {
	if a > m.limit || b > m.limit-a {
		return m.limit + 1
	}
	return a + b
}

// clampLimit makes a negative limit zero, and keeps limit+1, which stands for
// any count past the limit, an int.
func clampLimit(limit int) int {
	return min(max(limit, 0), math.MaxInt-1)
}

func (m *fragmentMeasure) fragment(spread *ast.FragmentSpread) int {
	if spread.Name == nil {
		return 0
	}
	if _, measured := m.fragments[spread.Name.Value]; !measured {
		m.measureFragments(spread.Name.Value)
	}
	return max(m.fragments[spread.Name.Value], 0)
}

// measureFragments measures the fragment name after every fragment it
// spreads, keeping its own stack instead of recursing, so that a long chain
// of fragments cannot exhaust the goroutine's stack.
func (m *fragmentMeasure) measureFragments(name string) {
	if m.fragments == nil {
		m.fragments = map[string]int{}
	}
	stack := []string{name}
	for len(stack) > 0 {
		name := stack[len(stack)-1]
		n, seen := m.fragments[name]
		if seen && n >= 0 {
			stack = stack[:len(stack)-1]
			continue
		}
		def := m.context.Fragment(name)
		if def == nil || def.SelectionSet == nil {
			m.fragments[name] = 0
			stack = stack[:len(stack)-1]
			continue
		}
		if !seen {
			// First visit: measure the fragments it spreads first.
			m.fragments[name] = -1
			for _, spread := range m.context.FragmentSpreads(def.SelectionSet) {
				if spread.Name == nil {
					continue
				}
				if _, seen := m.fragments[spread.Name.Value]; !seen {
					stack = append(stack, spread.Name.Value)
				}
			}
			continue
		}
		m.fragments[name] = m.selectionSet(def.SelectionSet)
		stack = stack[:len(stack)-1]
	}
}

// past returns the first field of set, at level levels below the operation,
// that goes past the limit on levels, or the fragment spread that leads to it.
// It is called only for a selection set that does go past the limit.
func (m *fragmentMeasure) past(set *ast.SelectionSet, level int) ast.Node {
	for _, selection := range set.Selections {
		switch s := selection.(type) {
		case *ast.Field:
			if level+1 > m.limit {
				return s
			}
			if s.SelectionSet != nil && level+1+m.selectionSet(s.SelectionSet) > m.limit {
				return m.past(s.SelectionSet, level+1)
			}
		case *ast.InlineFragment:
			if level+m.selectionSet(s.SelectionSet) > m.limit {
				return m.past(s.SelectionSet, level)
			}
		case *ast.FragmentSpread:
			if level+m.fragment(s) > m.limit {
				return s
			}
		}
	}
	// Reached only if no selection goes past the limit, which the caller's
	// check rules out.
	return set
}
