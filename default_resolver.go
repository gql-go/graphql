package graphql

import (
	"reflect"
	"strings"
	"sync"
)

// DefaultResolverConfig configures how a schema resolves fields that have no
// Resolve function. The zero value keeps DefaultResolveFn as it is.
type DefaultResolverConfig struct {
	// EmbeddedFields makes DefaultResolveFn also find fields promoted from
	// embedded structs, following Go's promotion rules, when no direct field
	// of the source matches.
	EmbeddedFields bool

	// Resolve, when set, is called instead of DefaultResolveFn for every
	// field without its own Resolve, except those of the built-in
	// introspection types, such as __Type. It may call DefaultResolveFn for
	// the cases it does not handle. It is called concurrently.
	Resolve FieldResolveFn
}

func (gq *Schema) defaultResolverConfig() *DefaultResolverConfig {
	if gq.options == nil {
		return nil
	}
	return gq.options.defaultResolver
}

// defaultResolveFn returns the resolver for a field of parent without
// Resolve. Introspection types keep DefaultResolveFn, since their sources are
// the library's own.
func (gq *Schema) defaultResolveFn(parent *Object) FieldResolveFn {
	config := gq.defaultResolverConfig()
	if config == nil || config.Resolve == nil || isIntrospectionObject(parent) {
		return DefaultResolveFn
	}
	return config.Resolve
}

// isIntrospectionObject reports whether o is one of the library's
// introspection types, by identity, so that an application type with a name
// that starts with "__" is not taken for one.
func isIntrospectionObject(o *Object) bool {
	switch o {
	case SchemaType, TypeType, FieldType, InputValueType, EnumValueType, DirectiveType:
		return true
	}
	return false
}

func (gq *Schema) embeddedFields() bool {
	config := gq.defaultResolverConfig()
	return config != nil && config.EmbeddedFields
}

// promotedKey identifies the lookup of a field name in a struct type.
type promotedKey struct {
	t    reflect.Type
	name string
}

// promotedPaths caches, for a promotedKey, the index path of the promoted
// field, or nil when there is none or the name is ambiguous. Concurrent first
// lookups may compute it more than once, with the same result.
var promotedPaths sync.Map

// promotedField returns the value of the field named name that the struct v
// promotes from its embedded structs, and whether there is one.
func promotedField(v reflect.Value, name string) (interface{}, bool) {
	key := promotedKey{t: v.Type(), name: name}
	cached, ok := promotedPaths.Load(key)
	if !ok {
		cached, _ = promotedPaths.LoadOrStore(key, findPromoted(v.Type(), name))
	}
	path := cached.([]int)
	if path == nil {
		return nil, false
	}
	field, err := v.FieldByIndexErr(path)
	if err != nil {
		// A nil embedded pointer on the way.
		return nil, true
	}
	return field.Interface(), true
}

// findPromoted searches the embedded structs of t level by level, as Go
// promotes fields: the shallowest match wins, and two matches at the same
// depth, also through the same type embedded twice, are ambiguous. Direct
// fields are not searched; DefaultResolveFn matches them first.
func findPromoted(t reflect.Type, name string) []int {
	// Types met at a shallower depth hide their fields deeper down, which also
	// ends a cycle of embedded pointers.
	seen := map[reflect.Type]bool{t: true}
	level := groupEmbedded(nil, embeddedStructs(t, nil), 1)
	for len(level) > 0 {
		var found []int
		matches := 0
		var next []*embeddedGroup
		for _, g := range level {
			if seen[g.t] {
				continue
			}
			for i := 0; i < g.t.NumField(); i++ {
				if fieldMatches(g.t.Field(i), name) {
					// A type reached by two paths counts twice.
					matches += g.count
					found = append(append([]int(nil), g.index...), i)
				}
			}
			next = groupEmbedded(next, embeddedStructs(g.t, g.index), g.count)
		}
		switch {
		case matches == 1:
			if leftOut(t, found) {
				// It still hides the fields deeper down, as for ObjectOf.
				return nil
			}
			return found
		case matches > 1:
			return nil
		}
		for _, g := range level {
			seen[g.t] = true
		}
		level = next
	}
	return nil
}

// embeddedGroup is an embedded struct type at one depth, with the first index
// path that reaches it and how many paths do, up to two, so that a type
// embedded many times is searched once.
type embeddedGroup struct {
	t     reflect.Type
	index []int
	count int
}

func groupEmbedded(groups []*embeddedGroup, candidates []embeddedCandidate, count int) []*embeddedGroup {
	for _, c := range candidates {
		var group *embeddedGroup
		for _, g := range groups {
			if g.t == c.t {
				group = g
				break
			}
		}
		if group == nil {
			group = &embeddedGroup{t: c.t, index: c.index}
			groups = append(groups, group)
		}
		group.count = min(group.count+count, 2)
	}
	return groups
}

// embeddedCandidate is an embedded struct to search, with the index path
// that reaches it.
type embeddedCandidate struct {
	t     reflect.Type
	index []int
}

// embeddedStructs returns the embedded structs of t that promote their
// fields: those without a json or graphql name, as in encoding/json, where a
// tagged embedded struct is a named field.
func embeddedStructs(t reflect.Type, index []int) []embeddedCandidate {
	var out []embeddedCandidate
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.Anonymous || gqlName(field) != "" || tagName(field, "json") != "" || tagName(field, "graphql") != "" {
			continue
		}
		ft := field.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() != reflect.Struct {
			continue
		}
		out = append(out, embeddedCandidate{t: ft, index: append(append([]int(nil), index...), i)})
	}
	return out
}

// fieldMatches tells whether a field of an embedded struct stands for the
// GraphQL field name, by the rules DefaultResolveFn uses for direct fields.
// Unexported fields, which cannot be read, do not match.
func fieldMatches(field reflect.StructField, name string) bool {
	if !field.IsExported() {
		return false
	}
	if tagName(field, "json") == "-" || tagName(field, "graphql") == "-" {
		return false
	}
	return strings.EqualFold(field.Name, name) || gqlName(field) == name || tagName(field, "json") == name || tagName(field, "graphql") == name
}

// leftOut reports whether a gql tag on the way to the field at path, on an
// embedded struct or on the field itself, leaves it out of object types.
func leftOut(t reflect.Type, path []int) bool {
	for _, i := range path {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		field := t.Field(i)
		if tag := field.Tag.Get("gql"); tag != "" {
			if options, err := parseGQLTag(tag); err == nil && options.omitted(field, false) {
				return true
			}
		}
		t = field.Type
	}
	return false
}

func tagName(field reflect.StructField, key string) string {
	name, _, _ := strings.Cut(field.Tag.Get(key), ",")
	return name
}
