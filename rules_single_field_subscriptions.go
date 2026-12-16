package graphql

import (
	"fmt"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// SingleFieldSubscriptionsRule reports a subscription operation that selects
// more than one root field, or a root field of introspection such as
// __typename, as the specification's "Single Root Field" requires. The root
// fields are those of the operation's selection set and of the fragments it
// spreads, of the schema's subscription type, without those that a literal
// @skip or @include leaves out; one selected twice under one response name
// counts once. It reports nothing when the schema has no subscription type.
func SingleFieldSubscriptionsRule(context *ValidationContext) *ValidationRuleInstance {
	// The summaries of the fragments are kept for the whole document, so
	// that operations spreading the same fragments do not walk them again.
	var summaries *rootFieldSummaries
	visitorOpts := &visitor.VisitorOptions{
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.OperationDefinition: {
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					operation, ok := p.Node.(*ast.OperationDefinition)
					if !ok || operation.Operation != ast.OperationTypeSubscription || operation.SelectionSet == nil {
						return visitor.ActionSkip, nil
					}
					schema := context.Schema()
					if schema == nil || schema.SubscriptionType() == nil {
						return visitor.ActionSkip, nil
					}
					if summaries == nil {
						summaries = &rootFieldSummaries{context: context, subscriptionType: schema.SubscriptionType(), fragments: map[string]*rootFieldSummary{}}
					}
					// A valid operation has one root field that is not of
					// introspection; only an operation with an error is walked
					// in full, to report every field, and ValidationOptions.MaxErrors
					// bounds how many there are.
					var summary rootFieldSummary
					summaries.add(&summary, operation.SelectionSet)
					if len(summary.names) < 2 && (len(summary.fields) == 0 || !isIntrospectionField(summary.fields[0])) {
						return visitor.ActionSkip, nil
					}
					subject := "Anonymous Subscription"
					if operation.Name != nil {
						subject = fmt.Sprintf(`Subscription "%s"`, operation.Name.Value)
					}
					fields := subscriptionRootFields(context, schema.SubscriptionType(), operation.SelectionSet)
					if len(fields) > 1 {
						var extra []ast.Node
						for _, group := range fields[1:] {
							for _, field := range group {
								extra = append(extra, field)
							}
						}
						reportError(context, subject+" must select only one top level field.", extra)
					}
					for _, group := range fields {
						if isIntrospectionField(group[0]) {
							nodes := make([]ast.Node, len(group))
							for i, field := range group {
								nodes[i] = field
							}
							reportError(context, subject+" must not select an introspection top level field.", nodes)
						}
					}
					return visitor.ActionSkip, nil
				},
			},
		},
	}
	return &ValidationRuleInstance{VisitorOpts: visitorOpts}
}

func isIntrospectionField(field *ast.Field) bool {
	return field.Name != nil && strings.HasPrefix(field.Name.Value, "__")
}

// rootFieldSummary holds the first two response names that a set of
// selections selects at the root of a subscription, and the first field of
// each: enough to tell one root field from more than one.
type rootFieldSummary struct {
	names  []string
	fields []*ast.Field
}

func (s *rootFieldSummary) addField(name string, field *ast.Field) {
	if len(s.names) == 2 {
		return
	}
	for _, known := range s.names {
		if known == name {
			return
		}
	}
	s.names = append(s.names, name)
	s.fields = append(s.fields, field)
}

func (s *rootFieldSummary) merge(other *rootFieldSummary) {
	for i, name := range other.names {
		s.addField(name, other.fields[i])
	}
}

// rootFieldSummaries summarizes the fragments of a document once each.
type rootFieldSummaries struct {
	context          *ValidationContext
	subscriptionType *Object
	fragments        map[string]*rootFieldSummary
}

// summaryFrame is a fragment, or an operation's selection set, whose summary
// is being computed: its selections, flattened through the inline fragments
// that apply, and how many of them are done.
type summaryFrame struct {
	summary    *rootFieldSummary
	selections []ast.Selection
	next       int
}

// add adds to summary the root fields of set, with those of the fragments it
// spreads from their summaries. The fragments are walked with a stack of
// their own rather than by recursion, so that a long chain of spreads cannot
// exhaust the goroutine stack. A fragment met again while its own summary is
// being computed, in a cycle, counts as empty there; NoFragmentCyclesRule
// reports the cycle.
func (s *rootFieldSummaries) add(summary *rootFieldSummary, set *ast.SelectionSet) {
	stack := []*summaryFrame{{summary: summary, selections: s.flatten(set, nil)}}
	for len(stack) > 0 {
		frame := stack[len(stack)-1]
		if frame.next == len(frame.selections) {
			stack = stack[:len(stack)-1]
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.summary.merge(frame.summary)
				parent.next++
			}
			continue
		}
		switch selection := frame.selections[frame.next].(type) {
		case *ast.Field:
			name := selection.Name.Value
			if selection.Alias != nil {
				name = selection.Alias.Value
			}
			frame.summary.addField(name, selection)
		case *ast.FragmentSpread:
			name := selection.Name.Value
			if known, found := s.fragments[name]; found {
				frame.summary.merge(known)
				break
			}
			fragmentSummary := &rootFieldSummary{}
			s.fragments[name] = fragmentSummary
			var selections []ast.Selection
			if fragment := s.context.Fragment(name); fragment != nil && fragmentAppliesTo(s.context, fragment.TypeCondition, s.subscriptionType) {
				selections = s.flatten(fragment.SelectionSet, nil)
			}
			stack = append(stack, &summaryFrame{summary: fragmentSummary, selections: selections})
			continue
		}
		frame.next++
	}
}

// flatten appends to selections the fields and fragment spreads of set that
// literal @skip and @include keep, in order, through the inline fragments
// that apply to the subscription type. Inline fragments nest no deeper than
// the document, which ParseOptions.MaxDepth bounds.
func (s *rootFieldSummaries) flatten(set *ast.SelectionSet, selections []ast.Selection) []ast.Selection {
	if set == nil {
		return selections
	}
	for _, selection := range set.Selections {
		if !includedByLiterals(selectionDirectives(selection)) {
			continue
		}
		switch selection := selection.(type) {
		case *ast.Field:
			if selection.Name != nil {
				selections = append(selections, selection)
			}
		case *ast.InlineFragment:
			if fragmentAppliesTo(s.context, selection.TypeCondition, s.subscriptionType) {
				selections = s.flatten(selection.SelectionSet, selections)
			}
		case *ast.FragmentSpread:
			if selection.Name != nil {
				selections = append(selections, selection)
			}
		}
	}
	return selections
}

// subscriptionRootFields returns the fields that set selects on
// subscriptionType, through inline fragments and the fragments it spreads,
// grouped by response name in the order each name first appears. It walks
// the fragments with a stack of its own, as rootFieldSummaries.add does.
func subscriptionRootFields(context *ValidationContext, subscriptionType *Object, set *ast.SelectionSet) [][]*ast.Field {
	walker := &rootFieldSummaries{context: context, subscriptionType: subscriptionType}
	var groups [][]*ast.Field
	index := map[string]int{}
	visited := map[string]bool{}
	type frame struct {
		selections []ast.Selection
		next       int
	}
	stack := []*frame{{selections: walker.flatten(set, nil)}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		if top.next == len(top.selections) {
			stack = stack[:len(stack)-1]
			continue
		}
		selection := top.selections[top.next]
		top.next++
		switch selection := selection.(type) {
		case *ast.Field:
			name := selection.Name.Value
			if selection.Alias != nil {
				name = selection.Alias.Value
			}
			i, found := index[name]
			if !found {
				i = len(groups)
				index[name] = i
				groups = append(groups, nil)
			}
			groups[i] = append(groups[i], selection)
		case *ast.FragmentSpread:
			name := selection.Name.Value
			if visited[name] {
				continue
			}
			visited[name] = true
			if fragment := context.Fragment(name); fragment != nil && fragmentAppliesTo(context, fragment.TypeCondition, subscriptionType) {
				stack = append(stack, &frame{selections: walker.flatten(fragment.SelectionSet, nil)})
			}
		}
	}
	return groups
}

func selectionDirectives(selection ast.Selection) []*ast.Directive {
	switch selection := selection.(type) {
	case *ast.Field:
		return selection.Directives
	case *ast.InlineFragment:
		return selection.Directives
	case *ast.FragmentSpread:
		return selection.Directives
	}
	return nil
}

// includedByLiterals reports whether directives keep a selection: only a
// literal if argument decides, since validation has no variable values.
func includedByLiterals(directives []*ast.Directive) bool {
	for _, directive := range directives {
		if directive.Name == nil {
			continue
		}
		name := directive.Name.Value
		if name != SkipDirective.Name && name != IncludeDirective.Name {
			continue
		}
		for _, arg := range directive.Arguments {
			if arg.Name == nil || arg.Name.Value != "if" {
				continue
			}
			if value, ok := arg.Value.(*ast.BooleanValue); ok && value.Value == (name == SkipDirective.Name) {
				return false
			}
		}
	}
	return true
}

// fragmentAppliesTo reports whether a fragment with typeCondition applies to
// object: no condition, the object itself, or an abstract type it belongs to.
func fragmentAppliesTo(context *ValidationContext, typeCondition *ast.Named, object *Object) bool {
	if typeCondition == nil {
		return true
	}
	conditionType, err := typeFromAST(*context.Schema(), typeCondition)
	if err != nil || conditionType == nil {
		return false
	}
	if conditionType == object {
		return true
	}
	if abstract, ok := conditionType.(Abstract); ok {
		return context.Schema().IsPossibleType(abstract, object)
	}
	return false
}
