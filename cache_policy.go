package graphql

import (
	"crypto/sha256"
	"slices"
	"time"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// CacheScope names who may share a cached value of a field. Besides
// CachePerCaller and CacheShared, an application defines levels of its own,
// such as CacheScope("tenant"), and gives each a function in
// ResponseCacheConfig.Scopes.
type CacheScope string

const (
	// CachePerCaller is the scope of a value that only its caller may see.
	// It is the zero value, so that a hint without a scope is never shared.
	CachePerCaller CacheScope = ""
	// CacheShared is the scope of a value that is the same for every
	// caller. It adds nothing to the key of a response.
	CacheShared CacheScope = "shared"
)

// CacheHint tells a ResponseCache how long the value of a field may be
// served and who may share it. A field without a hint takes the hint of the
// object type that declares it, and a field with neither makes every
// response that selects it not cacheable. Do not change a hint after the
// schema is built.
type CacheHint struct {
	// MaxAge is how long a response with the field may be served. Zero and
	// negative values make the field, and every response that selects it,
	// not cacheable.
	MaxAge time.Duration
	// Scope is who may share the value. The zero value is CachePerCaller.
	Scope CacheScope
}

// CachePolicy is the policy of the responses of a plan: the most restrictive
// among the hints of the fields its operation selects.
type CachePolicy struct {
	// MaxAge is the smallest MaxAge among the selected fields, and zero
	// when the plan is not cacheable.
	MaxAge time.Duration
	// Scopes holds, sorted, the scope levels of the selected fields other
	// than CacheShared. It is empty when every field is shared, and when
	// the plan is not cacheable.
	Scopes []CacheScope
	// Blocker is empty for a cacheable plan. Otherwise it is the schema
	// coordinate of a field without a hint, or whose hint has no MaxAge, or
	// the reason no response of the plan is cacheable.
	Blocker string
}

// Cacheable reports whether responses of the plan may be cached.
func (p CachePolicy) Cacheable() bool {
	return p.Blocker == "" && p.MaxAge > 0
}

// CacheSelection lists what the operation of a plan selects, whatever its
// @include and @skip directives say. A field selected on an interface or a
// union counts for each of its possible types.
type CacheSelection struct {
	// Types holds, sorted, the names of the object types whose fields the
	// operation selects or that its fields may return.
	Types []string
	// Fields holds, sorted, the schema coordinates of the selected fields,
	// such as "Query.user".
	Fields []string
}

// planCacheInfo is what a ResponseCache needs of a plan, computed once for
// each generation of its schema.
type planCacheInfo struct {
	// generation is the schema generation the policy was computed for: a
	// plan the application keeps runs after AppendType, with the possible
	// types it added.
	generation planCacheSchemaKey
	policy     CachePolicy
	selection  CacheSelection
	// document is the hash of the fingerprint of the plan's document.
	document [sha256.Size]byte
}

// CachePolicy returns the cache policy of the plan's responses, computed on
// first use from the operation and the fragments it reaches, and again after
// Schema.AppendType. It is safe for concurrent use.
func (p *Plan) CachePolicy() CachePolicy {
	policy := p.cacheInfo().policy
	policy.Scopes = slices.Clone(policy.Scopes)
	return policy
}

// CacheSelection returns the object types and fields the plan's operation
// selects, computed with CachePolicy. It is safe for concurrent use.
func (p *Plan) CacheSelection() CacheSelection {
	selection := p.cacheInfo().selection
	return CacheSelection{Types: slices.Clone(selection.Types), Fields: slices.Clone(selection.Fields)}
}

func (p *Plan) cacheInfo() *planCacheInfo {
	generation := schemaGeneration(p.schema)
	if info := p.cache.Load(); info != nil && info.generation == generation {
		return info
	}
	// Requests that arrive together may each compute it; the results are
	// the same.
	info := p.computeCacheInfo()
	info.generation = generation
	p.cache.Store(info)
	return info
}

func (p *Plan) computeCacheInfo() *planCacheInfo {
	w := cacheWalker{
		schema:  p.schema,
		types:   map[string]struct{}{},
		fields:  map[string]struct{}{},
		scopes:  map[CacheScope]struct{}{},
		visited: map[string]bool{},
	}
	switch {
	case p.isMutation:
		w.block("mutations are not cached")
	case p.operation.GetOperation() != ast.OperationTypeQuery:
		w.block("subscriptions are not cached")
	}
	w.walk(p.rootType, p.operation.GetSelectionSet(), 0)
	// Fragments are walked from a list, each one once, so that a chain
	// of spreads costs no stack and no repeated work.
	for len(w.pending) > 0 {
		name := w.pending[len(w.pending)-1]
		w.pending = w.pending[:len(w.pending)-1]
		fragment, ok := p.fragments[name].(*ast.FragmentDefinition)
		if !ok || fragment.TypeCondition == nil || fragment.TypeCondition.Name == nil {
			w.block("unknown fragment " + name)
			continue
		}
		w.walk(p.schema.Type(fragment.TypeCondition.Name.Value), fragment.GetSelectionSet(), 0)
	}
	info := &planCacheInfo{
		selection: CacheSelection{Types: sortedKeys(w.types), Fields: sortedKeys(w.fields)},
		document:  sha256.Sum256([]byte(fingerprintDocument(p.document, p.operation, p.operationName))),
	}
	switch {
	case w.blocker != "":
		info.policy.Blocker = w.blocker
	case !w.hinted:
		info.policy.Blocker = "no selected field has a cache hint"
	default:
		info.policy.MaxAge = w.maxAge
		info.policy.Scopes = sortedKeys(w.scopes)
	}
	return info
}

func sortedKeys[K ~string](set map[K]struct{}) []K {
	if len(set) == 0 {
		return nil
	}
	keys := make([]K, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// cacheWalker combines the hints of the fields of an operation.
type cacheWalker struct {
	schema  *Schema
	types   map[string]struct{}
	fields  map[string]struct{}
	scopes  map[CacheScope]struct{}
	maxAge  time.Duration
	hinted  bool
	blocker string
	// visited and pending hold the fragments spread so far and those still
	// to walk.
	visited map[string]bool
	pending []string
}

// block records the first reason the plan is not cacheable.
func (w *cacheWalker) block(reason string) {
	if w.blocker == "" {
		w.blocker = reason
	}
}

// walk visits the selections of one definition under parent, an object, an
// interface or a union. Its work is linear in the selections, times the
// possible types of an abstract parent.
func (w *cacheWalker) walk(parent Type, selectionSet *ast.SelectionSet, depth int) {
	if selectionSet == nil {
		return
	}
	// A document that was not parsed with the default limit could exhaust
	// the stack.
	if depth > parser.DefaultMaxDepth {
		w.block("the operation is nested too deep")
		return
	}
	for _, selection := range selectionSet.Selections {
		switch selection := selection.(type) {
		case *ast.Field:
			w.field(parent, selection, depth)
		case *ast.InlineFragment:
			on := parent
			if selection.TypeCondition != nil && selection.TypeCondition.Name != nil {
				on = w.schema.Type(selection.TypeCondition.Name.Value)
			}
			w.walk(on, selection.SelectionSet, depth+1)
		case *ast.FragmentSpread:
			name := ""
			if selection.Name != nil {
				name = selection.Name.Value
			}
			if !w.visited[name] {
				w.visited[name] = true
				w.pending = append(w.pending, name)
			}
		}
	}
}

func (w *cacheWalker) field(parent Type, node *ast.Field, depth int) {
	name := ""
	if node.Name != nil {
		name = node.Name.Value
	}
	if name == TypeNameMetaFieldDef.Name {
		return
	}
	var (
		objects    []*Object
		returnType Output
	)
	switch parent := parent.(type) {
	case *Object:
		if parent == w.schema.QueryType() && (name == SchemaMetaFieldDef.Name || name == TypeMetaFieldDef.Name) {
			w.block("introspection is not cached")
			return
		}
		objects = []*Object{parent}
		if def := parent.Fields()[name]; def != nil {
			returnType = def.Type
		}
	case *Interface:
		// The interface gives the type the selection set is walked with,
		// once, and each possible type gives its own hint.
		objects = w.schema.PossibleTypes(parent)
		if def := parent.Fields()[name]; def != nil {
			returnType = def.Type
		}
	}
	if returnType == nil {
		w.block("unknown field " + name)
		return
	}
	// The smallest coordinate, so that the blocker reported does not depend
	// on the order of the possible types.
	blocked := ""
	for _, object := range objects {
		coordinate := object.Name() + "." + name
		w.types[object.Name()] = struct{}{}
		w.fields[coordinate] = struct{}{}
		hint, transparent := object.typeConfig.CacheHint, false
		if def := object.Fields()[name]; def != nil {
			transparent = def.cacheTransparent
			if def.CacheHint != nil {
				hint = def.CacheHint
			}
		}
		switch {
		case hint == nil && transparent:
		case hint == nil || hint.MaxAge <= 0:
			if blocked == "" || coordinate < blocked {
				blocked = coordinate
			}
		default:
			if !w.hinted || hint.MaxAge < w.maxAge {
				w.maxAge = hint.MaxAge
			}
			w.hinted = true
			if hint.Scope != CacheShared {
				w.scopes[hint.Scope] = struct{}{}
			}
		}
	}
	if blocked != "" {
		w.block(blocked)
	}
	named := unwrapNamedType(returnType)
	switch named := named.(type) {
	case *Object:
		w.types[named.Name()] = struct{}{}
	case *Interface, *Union:
		for _, object := range w.schema.PossibleTypes(named.(Abstract)) {
			w.types[object.Name()] = struct{}{}
		}
	default:
		return
	}
	w.walk(named, node.SelectionSet, depth+1)
}
