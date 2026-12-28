package graphql

import (
	"fmt"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// SingleFieldSubscriptionsRule reports a subscription operation that does not
// select exactly one root field, that selects a root field of introspection
// such as __typename, or that uses @skip or @include on its root selections,
// as the specification's "Single Root Field" requires. The root fields are
// those of the operation's selection set and of the fragments it spreads, of
// the schema's subscription type; one selected twice under one response name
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
					// introspection, and no @skip or @include; only an operation
					// with an error is walked in full, to report every node, and
					// ValidationOptions.MaxErrors bounds how many there are.
					var summary rootFieldSummary
					summaries.add(&summary, operation.SelectionSet)
					if !summary.forbidden && len(summary.names) == 1 && !isIntrospectionField(summary.fields[0]) {
						return visitor.ActionSkip, nil
					}
					subject := "Anonymous Subscription"
					if operation.Name != nil {
						subject = fmt.Sprintf(`Subscription "%s"`, shortName(operation.Name.Value))
					}
					if !summary.forbidden && len(summary.names) == 0 {
						reportError(context, subject+" must select one top level field.", []ast.Node{operation.SelectionSet})
						return visitor.ActionSkip, nil
					}
					// Through a fragment cycle, which NoFragmentCyclesRule
					// reports, a summary can miss fields, and the walk below
					// could then report nothing, escaping MaxErrors; a
					// directive or two names still make it report.
					if summary.partial && !summary.forbidden && len(summary.names) < 2 {
						return visitor.ActionSkip, nil
					}
					forbidden, fields := subscriptionRootFields(context, schema.SubscriptionType(), operation.SelectionSet)
					if len(forbidden) > 0 {
						nodes := make([]ast.Node, len(forbidden))
						for i, directive := range forbidden {
							nodes[i] = directive
						}
						reportError(context, subject+" must not use `@skip` or `@include` directives in the top level selection.", nodes)
						return visitor.ActionSkip, nil
					}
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
// selections selects at the root of a subscription, the first field of each,
// and whether @skip or @include appears on those selections: enough to tell
// a valid set from one with an error. A summary is partial when it took in
// a fragment whose own summary was not complete yet, in a fragment cycle.
type rootFieldSummary struct {
	names     []rootFieldName
	fields    []*ast.Field
	forbidden bool
	partial   bool
	complete  bool
}

func (s *rootFieldSummary) addField(name rootFieldName, field *ast.Field) {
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
	s.forbidden = s.forbidden || other.forbidden
	s.partial = s.partial || other.partial || !other.complete
	for i, name := range other.names {
		s.addField(name, other.fields[i])
	}
}

// rootFieldName is a response name, or the number of a long one in its document,
// so that comparing two of them does not depend on their length.
type rootFieldName struct {
	short string
	long  int
}

// rootFieldSummaries summarizes the fragments of a document once each.
type rootFieldSummaries struct {
	context          *ValidationContext
	subscriptionType *Object
	fragments        map[string]*rootFieldSummary

	// longNames numbers the long response names from one.
	longNames map[string]int
}

// responseName returns the response name of field.
func (s *rootFieldSummaries) responseName(field *ast.Field) rootFieldName {
	name := getFieldEntryKey(field)
	if len(name) <= 100 {
		return rootFieldName{short: name}
	}
	number, ok := s.longNames[name]
	if !ok {
		if s.longNames == nil {
			s.longNames = map[string]int{}
		}
		number = len(s.longNames) + 1
		s.longNames[name] = number
	}
	return rootFieldName{long: number}
}

// summaryFrame is a fragment, or an operation's selection set, whose summary
// is being computed: its items, as flatten gives them, and how many of them
// are done.
type summaryFrame struct {
	summary *rootFieldSummary
	items   []ast.Node
	next    int
}

// add adds to summary the root fields of set, with those of the fragments it
// spreads from their summaries. The fragments are walked with a stack of
// their own rather than by recursion, so that a long chain of spreads cannot
// exhaust the goroutine stack. A fragment met again while its own summary is
// being computed, in a cycle, makes the summaries that take it in partial;
// NoFragmentCyclesRule reports the cycle.
func (s *rootFieldSummaries) add(summary *rootFieldSummary, set *ast.SelectionSet) {
	stack := []*summaryFrame{{summary: summary, items: s.flatten(set, nil)}}
	for len(stack) > 0 {
		frame := stack[len(stack)-1]
		if frame.next == len(frame.items) {
			frame.summary.complete = true
			stack = stack[:len(stack)-1]
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.summary.merge(frame.summary)
				parent.next++
			}
			continue
		}
		switch item := frame.items[frame.next].(type) {
		case *ast.Directive:
			frame.summary.forbidden = true
		case *ast.Field:
			frame.summary.addField(s.responseName(item), item)
		case *ast.FragmentSpread:
			name := item.Name.Value
			if known, found := s.fragments[name]; found {
				frame.summary.merge(known)
				break
			}
			fragmentSummary := &rootFieldSummary{}
			s.fragments[name] = fragmentSummary
			var items []ast.Node
			if fragment := s.context.Fragment(name); fragment != nil && fragmentAppliesTo(s.context, fragment.TypeCondition, s.subscriptionType) {
				items = s.flatten(fragment.SelectionSet, nil)
			}
			stack = append(stack, &summaryFrame{summary: fragmentSummary, items: items})
			continue
		}
		frame.next++
	}
}

// flatten appends to items, in document order, the fields and fragment
// spreads of set, through the inline fragments that apply to the
// subscription type, and in place of a selection with @skip or @include,
// which is left out as graphql-js does, that directive. Inline fragments
// nest no deeper than the document, which ParseOptions.MaxDepth bounds.
func (s *rootFieldSummaries) flatten(set *ast.SelectionSet, items []ast.Node) []ast.Node {
	if set == nil {
		return items
	}
	for _, selection := range set.Selections {
		switch selection := selection.(type) {
		case *ast.Field:
			if directive := skipOrInclude(selection.Directives); directive != nil {
				items = append(items, directive)
			} else if selection.Name != nil {
				items = append(items, selection)
			}
		case *ast.InlineFragment:
			if directive := skipOrInclude(selection.Directives); directive != nil {
				items = append(items, directive)
			} else if fragmentAppliesTo(s.context, selection.TypeCondition, s.subscriptionType) {
				items = s.flatten(selection.SelectionSet, items)
			}
		case *ast.FragmentSpread:
			if directive := skipOrInclude(selection.Directives); directive != nil {
				items = append(items, directive)
			} else if selection.Name != nil {
				items = append(items, selection)
			}
		}
	}
	return items
}

// subscriptionRootFields returns the @skip and @include directives on the
// selections that set makes on subscriptionType, and the fields it selects,
// through inline fragments and the fragments it spreads, both in the order
// graphql-js meets them, the fields grouped by response name in the order
// each name first appears. It walks the fragments with a stack of its own,
// as rootFieldSummaries.add does.
func subscriptionRootFields(context *ValidationContext, subscriptionType *Object, set *ast.SelectionSet) ([]*ast.Directive, [][]*ast.Field) {
	walker := &rootFieldSummaries{context: context, subscriptionType: subscriptionType}
	var forbidden []*ast.Directive
	var groups [][]*ast.Field
	index := map[string]int{}
	visited := map[string]bool{}
	type frame struct {
		items []ast.Node
		next  int
	}
	stack := []*frame{{items: walker.flatten(set, nil)}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		if top.next == len(top.items) {
			stack = stack[:len(stack)-1]
			continue
		}
		item := top.items[top.next]
		top.next++
		switch item := item.(type) {
		case *ast.Directive:
			forbidden = append(forbidden, item)
		case *ast.Field:
			name := getFieldEntryKey(item)
			i, found := index[name]
			if !found {
				i = len(groups)
				index[name] = i
				groups = append(groups, nil)
			}
			groups[i] = append(groups[i], item)
		case *ast.FragmentSpread:
			name := item.Name.Value
			if visited[name] {
				continue
			}
			visited[name] = true
			if fragment := context.Fragment(name); fragment != nil && fragmentAppliesTo(context, fragment.TypeCondition, subscriptionType) {
				stack = append(stack, &frame{items: walker.flatten(fragment.SelectionSet, nil)})
			}
		}
	}
	return forbidden, groups
}

// skipOrInclude returns the @skip directive among directives, or else the
// @include directive, or nil.
func skipOrInclude(directives []*ast.Directive) *ast.Directive {
	for _, name := range []string{SkipDirective.Name, IncludeDirective.Name} {
		for _, directive := range directives {
			if directive != nil && directive.Name != nil && directive.Name.Value == name {
				return directive
			}
		}
	}
	return nil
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
	if IsAbstractType(conditionType) {
		return context.Schema().IsPossibleType(conditionType.(Abstract), object)
	}
	return false
}
