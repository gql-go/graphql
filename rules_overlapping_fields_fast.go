package graphql

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// overlapResult is what overlapCheck finds about a set of fields.
type overlapResult int

const (
	overlapMergeable overlapResult = iota
	// overlapConflict means that two fields cannot be merged; first holds
	// one such conflict.
	overlapConflict
	// overlapUnknown means that the check went past parser.DefaultMaxDepth
	// and decided nothing.
	overlapUnknown
	// overlapTooMany means that the check examined more fields than
	// ValidationOptions.MaxMergedFields allows and decided nothing.
	overlapTooMany
)

// overlapCheck decides whether the fields of a selection set can be merged,
// as the comparison of every pair of fields in OverlappingFieldsCanBeMergedRule
// decides, without comparing pairs: it groups the fields by response name and
// requires one property to be the same across each group, then checks the
// merged sub-selections of the group, measuring each set of selections once.
//
// Two properties are required, as for a pair:
//   - every field of a group has the same response shape, whatever their
//     parent types (sameResponseShape);
//   - the fields of a group whose parent types may coincide, which are all but
//     those of two different object types, have the same name and arguments
//     (sameForCommonParents).
//
// A selection set or a fragment holds only its own fields and the names of
// the fragments it spreads, and the fields of a set of selections
// are gathered visiting each fragment once, so that a fragment spread in many
// places is not copied into each.
type overlapCheck struct {
	context *ValidationContext

	// sets and fragments hold the own fields and spreads of each selection
	// set and fragment.
	sets      map[*ast.SelectionSet]*overlapSelections
	fragments map[string]*overlapSelections
	selected  int
	// shapes and parents hold the result of each set of selections checked:
	// one selection set or fragment, the common case, by itself, and several
	// by their ids.
	shapes, parents   map[*overlapSelections]overlapMemo
	shapesN, parentsN map[string]overlapMemo

	// depth counts the checks in progress inside each other, which stop past
	// parser.DefaultMaxDepth.
	depth int

	// left is the number of fields the check may still examine, when
	// limited is set by ValidationOptions.MaxMergedFields.
	left    int
	limited bool

	first *conflict

	// grouping counts the groups made, to mark the pairs met in each.
	grouping int
	// groupsN holds the groups of several sets of selections by their ids
	// in order, repetitions included, as overlapSelections holds those of
	// one: gather counts and orders the fields by them.
	groupsN map[string]overlapGroups
}

// overlapGroups are the fields that sets of selections reach, grouped by
// response name, and the fields examined to gather them.
type overlapGroups struct {
	groups [][]*fieldDefPair
	spent  int
}

// overlapMemo is a result kept for a set of selections, with the conflict
// found, so that a later check of the same set reports it too.
type overlapMemo struct {
	result overlapResult
	first  *conflict
}

// overlapSelections holds the fields of a selection set or a fragment,
// inline fragments expanded, and the names of the fragments it spreads.
type overlapSelections struct {
	id      int
	fields  []*fieldDefPair
	spreads []string
	// alone is the slice of this set of selections alone, to check it
	// without allocating one.
	alone []*overlapSelections
	// groups are the fields this set of selections reaches, through the
	// fragments it spreads, grouped by response name, and spent the fields
	// examined to gather them, kept because both properties of the check
	// need them.
	groups [][]*fieldDefPair
	spent  int
}

func newOverlapCheck(context *ValidationContext) *overlapCheck {
	limit := context.options.maxMergedFields()
	return &overlapCheck{
		context: context,
		sets:    map[*ast.SelectionSet]*overlapSelections{},
		shapes:  map[*overlapSelections]overlapMemo{},
		parents: map[*overlapSelections]overlapMemo{},
		left:    limit,
		limited: limit >= 0,
	}
}

// spend counts n more fields examined and reports whether the limit allows
// them.
func (c *overlapCheck) spend(n int) bool {
	if !c.limited {
		return true
	}
	c.left -= n
	return c.left >= 0
}

// selectionSet checks the fields of set, whose parent type is parentType.
func (c *overlapCheck) selectionSet(parentType Named, set *ast.SelectionSet) overlapResult {
	own, ok := c.own(parentType, set)
	if !ok {
		return overlapUnknown
	}
	if r := c.sameResponseShape(own.alone); r != overlapMergeable {
		return r
	}
	return c.sameForCommonParents(own.alone)
}

// enter counts one more level of the check and reports whether it may go on.
func (c *overlapCheck) enter() bool {
	c.depth++
	return c.depth <= parser.DefaultMaxDepth
}

func (c *overlapCheck) leave() {
	c.depth--
}

// own returns the fields of set, whose parent type is parentType, with inline
// fragments expanded, and the fragments it spreads; ok is false past the
// depth limit.
func (c *overlapCheck) own(parentType Named, set *ast.SelectionSet) (*overlapSelections, bool) {
	if cached, found := c.sets[set]; found {
		return cached, true
	}
	own := &overlapSelections{id: c.selected}
	own.alone = []*overlapSelections{own}
	c.selected++
	// The fields of a set are allocated together.
	n := countFields(set, 0)
	own.fields = make([]*fieldDefPair, 0, n)
	pairs := make([]fieldDefPair, n)
	if !c.addOwn(own, &pairs, parentType, set) {
		return nil, false
	}
	own.spreads = distinct(own.spreads)
	c.sets[set] = own
	return own, true
}

// countFields counts the fields of set and of its inline fragments, up to the
// depth limit.
func countFields(set *ast.SelectionSet, depth int) int {
	if depth > parser.DefaultMaxDepth {
		return 0
	}
	n := 0
	for _, selection := range set.Selections {
		switch selection := selection.(type) {
		case *ast.Field:
			n++
		case *ast.InlineFragment:
			if selection.SelectionSet != nil {
				n += countFields(selection.SelectionSet, depth+1)
			}
		}
	}
	return n
}

func (c *overlapCheck) addOwn(own *overlapSelections, pairs *[]fieldDefPair, parentType Named, set *ast.SelectionSet) bool {
	if !c.enter() {
		c.leave()
		return false
	}
	defer c.leave()
	for _, selection := range set.Selections {
		switch selection := selection.(type) {
		case *ast.Field:
			fieldName := ""
			if selection.Name != nil {
				fieldName = selection.Name.Value
			}
			var fieldDef *FieldDefinition
			switch parentType := parentType.(type) {
			case *Object:
				if parentType != nil {
					fieldDef = parentType.Fields()[fieldName]
				}
			case *Interface:
				if parentType != nil {
					fieldDef = parentType.Fields()[fieldName]
				}
			}
			pair := &(*pairs)[0]
			*pairs = (*pairs)[1:]
			*pair = fieldDefPair{ParentType: parentType, Field: selection, FieldDef: fieldDef}
			own.fields = append(own.fields, pair)
		case *ast.InlineFragment:
			inlineFragmentType := parentType
			if selection.TypeCondition != nil {
				if ttype, err := typeFromAST(*c.context.Schema(), selection.TypeCondition); err == nil {
					inlineFragmentType, _ = ttype.(Named)
				}
			}
			if selection.SelectionSet != nil && !c.addOwn(own, pairs, inlineFragmentType, selection.SelectionSet) {
				return false
			}
		case *ast.FragmentSpread:
			if selection.Name != nil {
				own.spreads = append(own.spreads, selection.Name.Value)
			}
		}
	}
	return true
}

// distinct leaves out the repetitions in names, a fragment spread many
// times in one selection set.
func distinct(names []string) []string {
	if len(names) < 2 {
		return names
	}
	seen := make(map[string]bool, len(names))
	out := names[:0]
	for _, name := range names {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// fragment returns the own fields and spreads of the fragment name, or nil
// when it is not defined or its type condition is unknown.
func (c *overlapCheck) fragment(name string) (*overlapSelections, bool) {
	if own, found := c.fragments[name]; found {
		return own, true
	}
	if c.fragments == nil {
		c.fragments = map[string]*overlapSelections{}
	}
	def := c.context.Fragment(name)
	if def == nil || def.SelectionSet == nil {
		c.fragments[name] = nil
		return nil, true
	}
	fragmentType, err := typeFromAST(*c.context.Schema(), def.TypeCondition)
	if err != nil {
		c.fragments[name] = nil
		return nil, true
	}
	own, ok := c.own(fragmentType, def.SelectionSet)
	if !ok {
		return nil, false
	}
	c.fragments[name] = own
	return own, true
}

// gather returns the fields of roots and of the fragments they spread,
// directly or through other fragments, visiting each fragment once, as the
// pairwise rule collects them, or overlapUnknown when a chain of spreads goes
// past the depth limit and overlapTooMany past the limit of fields. The result may be the fields of a root itself, which the
// caller must not change.
func (c *overlapCheck) gather(roots []*overlapSelections) ([]*fieldDefPair, overlapResult) {
	if len(roots) == 1 && len(roots[0].spreads) == 0 {
		if !c.spend(len(roots[0].fields)) {
			return nil, overlapTooMany
		}
		return roots[0].fields, overlapMergeable
	}
	// The sets of selections reached are listed first, so that their
	// fields are copied once into a slice of the right size.
	var reached []*overlapSelections
	var visited map[string]bool
	n := 0
	level := roots
	for depth := 0; len(level) > 0; depth++ {
		if depth > parser.DefaultMaxDepth {
			return nil, overlapUnknown
		}
		var next []*overlapSelections
		for _, own := range level {
			if !c.spend(len(own.fields) + len(own.spreads)) {
				return nil, overlapTooMany
			}
			reached = append(reached, own)
			n += len(own.fields)
			for _, name := range own.spreads {
				if visited[name] {
					continue
				}
				if visited == nil {
					visited = map[string]bool{}
				}
				visited[name] = true
				spread, ok := c.fragment(name)
				if !ok {
					return nil, overlapUnknown
				}
				if spread != nil {
					next = append(next, spread)
				}
			}
		}
		level = next
	}
	fields := make([]*fieldDefPair, 0, n)
	for _, own := range reached {
		fields = append(fields, own.fields...)
	}
	return fields, overlapMergeable
}

// key identifies several sets of selections, whatever their order and
// repetitions.
func key(roots []*overlapSelections) string {
	ids := make([]int, len(roots))
	for i, r := range roots {
		ids[i] = r.id
	}
	sort.Ints(ids)
	var b strings.Builder
	for i, id := range ids {
		if i > 0 && id == ids[i-1] {
			continue
		}
		b.WriteString(strconv.Itoa(id))
		b.WriteByte(',')
	}
	return b.String()
}

// orderedKey identifies several sets of selections in their order,
// repetitions included.
func orderedKey(roots []*overlapSelections) string {
	b := make([]byte, 0, 4*len(roots))
	for _, r := range roots {
		b = strconv.AppendInt(b, int64(r.id), 10)
		b = append(b, ',')
	}
	return string(b)
}

// recall returns the result kept for roots in one, when it is a single set of
// selections, or in many under k, and whether there is one.
func (c *overlapCheck) recall(roots []*overlapSelections, k string, one map[*overlapSelections]overlapMemo, many map[string]overlapMemo) (overlapResult, bool) {
	var m overlapMemo
	var found bool
	if len(roots) == 1 {
		m, found = one[roots[0]]
	} else {
		m, found = many[k]
	}
	if found && m.result == overlapConflict && c.first == nil {
		c.first = m.first
	}
	return m.result, found
}

// overlapReuseGroups is turned off by tests that compare the check with and
// without the groups it keeps.
var overlapReuseGroups = true

// grouped returns the fields that roots reach grouped by response name. They
// are kept and reused, and the fields that gathering them examined are
// counted again, so that the limit of ValidationOptions.MaxMergedFields sees
// the same work as without them.
func (c *overlapCheck) grouped(roots []*overlapSelections) ([][]*fieldDefPair, overlapResult) {
	if !overlapReuseGroups {
		fields, r := c.gather(roots)
		if r != overlapMergeable {
			return nil, r
		}
		return c.groupByResponseName(fields, gathersCopy(roots)), overlapMergeable
	}
	kept, found := overlapGroups{}, false
	var k string
	if len(roots) == 1 {
		kept, found = overlapGroups{roots[0].groups, roots[0].spent}, roots[0].groups != nil
	} else {
		k = orderedKey(roots)
		kept, found = c.groupsN[k]
	}
	if found {
		if !c.spend(kept.spent) {
			return nil, overlapTooMany
		}
		return kept.groups, overlapMergeable
	}
	left := c.left
	fields, r := c.gather(roots)
	if r != overlapMergeable {
		return nil, r
	}
	groups := c.groupByResponseName(fields, gathersCopy(roots))
	if len(roots) == 1 {
		roots[0].groups, roots[0].spent = groups, left-c.left
	} else {
		if c.groupsN == nil {
			c.groupsN = map[string]overlapGroups{}
		}
		c.groupsN[k] = overlapGroups{groups, left - c.left}
	}
	return groups, overlapMergeable
}

// gathersCopy reports whether gather returns a slice of its own for roots,
// which may be reordered; for a single set of selections without spreads it
// returns the fields of that set.
func gathersCopy(roots []*overlapSelections) bool {
	return len(roots) != 1 || len(roots[0].spreads) != 0
}

// groupByResponseName groups fields by response name, leaving out
// repetitions of a node; the groups share one sorted slice, fields itself
// when it may be reordered and a copy otherwise.
func (c *overlapCheck) groupByResponseName(fields []*fieldDefPair, reorder bool) [][]*fieldDefPair {
	if distinctResponseNames(fields) {
		groups := make([][]*fieldDefPair, len(fields))
		for i := range fields {
			groups[i] = fields[i : i+1 : i+1]
		}
		return groups
	}
	sorted := fields
	if !reorder {
		sorted = slices.Clone(fields)
	}
	slices.SortStableFunc(sorted, func(a, b *fieldDefPair) int {
		return strings.Compare(responseName(a), responseName(b))
	})
	groups := make([][]*fieldDefPair, 0, len(sorted))
	for i := 0; i < len(sorted); {
		name := responseName(sorted[i])
		j := i + 1
		for j < len(sorted) && responseName(sorted[j]) == name {
			j++
		}
		group := sorted[i:j:j]
		if len(group) > 1 {
			c.grouping++
			group = withoutRepeatedNodes(group, c.grouping)
		}
		groups = append(groups, group)
		i = j
	}
	return groups
}

// distinctResponseNames reports whether fields, a few, have distinct
// response names, the common case, which needs no grouping.
func distinctResponseNames(fields []*fieldDefPair) bool {
	if len(fields) > 16 {
		return false
	}
	for i := 1; i < len(fields); i++ {
		name := responseName(fields[i])
		for _, f := range fields[:i] {
			if responseName(f) == name {
				return false
			}
		}
	}
	return true
}

// withoutRepeatedNodes leaves out the repetitions of a node in group, in
// place, marking the pairs met with mark, which no earlier group used.
func withoutRepeatedNodes(group []*fieldDefPair, mark int) []*fieldDefPair {
	out := group[:0]
	for _, f := range group {
		if f.seen != mark {
			f.seen = mark
			out = append(out, f)
		}
	}
	return out
}

// mergeChildren returns the sub-selections of fields, to be checked together.
func (c *overlapCheck) mergeChildren(fields []*fieldDefPair) ([]*overlapSelections, bool) {
	if len(fields) == 1 {
		f := fields[0]
		if f.Field.SelectionSet == nil {
			return nil, true
		}
		var parentType Named
		if f.FieldDef != nil {
			parentType = GetNamed(f.FieldDef.Type)
		}
		own, ok := c.own(parentType, f.Field.SelectionSet)
		if !ok {
			return nil, false
		}
		return own.alone, true
	}
	var roots []*overlapSelections
	for _, f := range fields {
		if f.Field.SelectionSet == nil {
			continue
		}
		var parentType Named
		if f.FieldDef != nil {
			parentType = GetNamed(f.FieldDef.Type)
		}
		own, ok := c.own(parentType, f.Field.SelectionSet)
		if !ok {
			return nil, false
		}
		roots = append(roots, own)
	}
	return roots, true
}

func fieldName(f *fieldDefPair) string {
	if f.Field.Name == nil {
		return ""
	}
	return f.Field.Name.Value
}

func responseName(f *fieldDefPair) string {
	if f.Field.Alias != nil {
		return f.Field.Alias.Value
	}
	return fieldName(f)
}

func (c *overlapCheck) conflict(f1, f2 *fieldDefPair, message string) overlapResult {
	if c.first == nil {
		c.first = &conflict{
			Reason:      conflictReason{Name: responseName(f1), Message: message},
			FieldsLeft:  []ast.Node{f1.Field},
			FieldsRight: []ast.Node{f2.Field},
		}
	}
	return overlapConflict
}

// sameResponseShape requires the fields of each response name in roots to
// return the same shape, then checks their sub-selections together.
func (c *overlapCheck) sameResponseShape(roots []*overlapSelections) (result overlapResult) {
	if len(roots) == 0 {
		return overlapMergeable
	}
	if !c.spend(len(roots)) {
		return overlapTooMany
	}
	var k string
	if len(roots) > 1 {
		k = key(roots)
	}
	if r, checked := c.recall(roots, k, c.shapes, c.shapesN); checked {
		return r
	}
	if !c.enter() {
		c.leave()
		return overlapUnknown
	}
	defer func() {
		c.leave()
		switch {
		case result == overlapUnknown || result == overlapTooMany:
		case len(roots) == 1:
			c.shapes[roots[0]] = overlapMemo{result, c.first}
		default:
			if c.shapesN == nil {
				c.shapesN = map[string]overlapMemo{}
			}
			c.shapesN[k] = overlapMemo{result, c.first}
		}
	}()
	groups, r := c.grouped(roots)
	if r != overlapMergeable {
		return r
	}
	for _, group := range groups {
		var known *fieldDefPair
		for _, f := range group {
			if f.FieldDef == nil {
				continue
			}
			if known == nil {
				known = f
				continue
			}
			if doTypesConflict(known.FieldDef.Type, f.FieldDef.Type) {
				return c.conflict(known, f, fmt.Sprintf(`they return conflicting types %v and %v`, known.FieldDef.Type, f.FieldDef.Type))
			}
		}
		children, ok := c.mergeChildren(group)
		if !ok {
			return overlapUnknown
		}
		if r := c.sameResponseShape(children); r != overlapMergeable {
			return r
		}
	}
	return overlapMergeable
}

// splitByParents splits the fields of one response name by parent type:
// the fields of each object type, and those of an interface, a union or an
// unknown type, whose parent may be any object type.
func splitByParents(group []*fieldDefPair) (concrete [][]*fieldDefPair, abstract []*fieldDefPair) {
	// Most groups have one parent, an object type, and need no index.
	if object, ok := group[0].ParentType.(*Object); ok && object != nil {
		same := true
		for _, f := range group[1:] {
			if f.ParentType != group[0].ParentType {
				same = false
				break
			}
		}
		if same {
			return [][]*fieldDefPair{group}, nil
		}
	}
	index := map[*Object]int{}
	for _, f := range group {
		object, ok := f.ParentType.(*Object)
		if !ok || object == nil {
			abstract = append(abstract, f)
			continue
		}
		i, found := index[object]
		if !found {
			i = len(concrete)
			index[object] = i
			concrete = append(concrete, nil)
		}
		concrete[i] = append(concrete[i], f)
	}
	return concrete, abstract
}

// sameField reports, as a conflict, whether f is another field than first
// or has other arguments.
func (c *overlapCheck) sameField(first, f *fieldDefPair) overlapResult {
	if fieldName(f) != fieldName(first) {
		return c.conflict(first, f, fmt.Sprintf(`%v and %v are different fields`, shortName(fieldName(first)), shortName(fieldName(f))))
	}
	if !sameArguments(c.context, first.Field.Arguments, f.Field.Arguments) {
		return c.conflict(first, f, `they have differing arguments`)
	}
	return overlapMergeable
}

// sameForCommonParents requires the fields of each response name in roots
// whose parent types may coincide to be the same field with the same
// arguments, then checks their sub-selections together.
func (c *overlapCheck) sameForCommonParents(roots []*overlapSelections) (result overlapResult) {
	if len(roots) == 0 {
		return overlapMergeable
	}
	if !c.spend(len(roots)) {
		return overlapTooMany
	}
	var k string
	if len(roots) > 1 {
		k = key(roots)
	}
	if r, checked := c.recall(roots, k, c.parents, c.parentsN); checked {
		return r
	}
	if !c.enter() {
		c.leave()
		return overlapUnknown
	}
	defer func() {
		c.leave()
		switch {
		case result == overlapUnknown || result == overlapTooMany:
		case len(roots) == 1:
			c.parents[roots[0]] = overlapMemo{result, c.first}
		default:
			if c.parentsN == nil {
				c.parentsN = map[string]overlapMemo{}
			}
			c.parentsN[k] = overlapMemo{result, c.first}
		}
	}()
	groups, r := c.grouped(roots)
	if r != overlapMergeable {
		return r
	}
	for _, group := range groups {
		if len(group) == 1 {
			if r := c.commonChildren(group); r != overlapMergeable {
				return r
			}
			continue
		}
		// The fields whose parents may coincide are those of each object
		// type with all the abstract ones. Being the same field with the same
		// arguments is transitive, so each is compared with one other.
		concrete, abstract := splitByParents(group)
		for _, f := range abstract[min(1, len(abstract)):] {
			if r := c.sameField(abstract[0], f); r != overlapMergeable {
				return r
			}
		}
		if len(concrete) == 0 {
			if r := c.commonChildren(abstract); r != overlapMergeable {
				return r
			}
			continue
		}
		for _, fields := range concrete {
			for _, f := range fields[1:] {
				if r := c.sameField(fields[0], f); r != overlapMergeable {
					return r
				}
			}
			if len(abstract) > 0 {
				if r := c.sameField(fields[0], abstract[0]); r != overlapMergeable {
					return r
				}
			}
			// The abstract fields join every object type's fields, so that
			// their merged sub-selections are counted for each.
			if !c.spend(len(fields) + len(abstract)) {
				return overlapTooMany
			}
			common := append(fields[:len(fields):len(fields)], abstract...)
			if r := c.commonChildren(common); r != overlapMergeable {
				return r
			}
		}
	}
	return overlapMergeable
}

// commonChildren checks together the sub-selections of fields whose parent
// types may coincide.
func (c *overlapCheck) commonChildren(common []*fieldDefPair) overlapResult {
	children, ok := c.mergeChildren(common)
	if !ok {
		return overlapUnknown
	}
	return c.sameForCommonParents(children)
}
