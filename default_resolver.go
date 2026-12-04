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
	// field without its own Resolve. It may call DefaultResolveFn for the
	// cases it does not handle. It is called concurrently.
	Resolve FieldResolveFn
}

func (gq *Schema) defaultResolverConfig() *DefaultResolverConfig {
	if gq.options == nil {
		return nil
	}
	return gq.options.defaultResolver
}

// defaultResolveFn returns the resolver for a field without Resolve.
func (gq *Schema) defaultResolveFn() FieldResolveFn {
	if config := gq.defaultResolverConfig(); config != nil && config.Resolve != nil {
		return config.Resolve
	}
	return DefaultResolveFn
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
// field, or nil when there is none or the name is ambiguous.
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

// findPromoted searches the embedded structs of t breadth first, as Go
// promotes fields: the shallowest match wins, and two matches at the same
// depth, also through the same type embedded twice, are ambiguous. Direct
// fields are not searched; DefaultResolveFn matches them first.
func findPromoted(t reflect.Type, name string) []int {
	// Types met at a shallower depth hide their fields deeper down, which also
	// ends a cycle of embedded pointers.
	seen := map[reflect.Type]bool{t: true}
	for level := embeddedStructs(t, nil); len(level) > 0; {
		var found []int
		matches := 0
		var next []embeddedCandidate
		for _, c := range level {
			if seen[c.t] {
				continue
			}
			for i := 0; i < c.t.NumField(); i++ {
				if fieldMatches(c.t.Field(i), name) {
					matches++
					found = append(append([]int(nil), c.index...), i)
				}
			}
			next = append(next, embeddedStructs(c.t, c.index)...)
		}
		switch {
		case matches == 1:
			return found
		case matches > 1:
			return nil
		}
		for _, c := range level {
			seen[c.t] = true
		}
		level = next
	}
	return nil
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
		if !field.Anonymous || tagName(field, "json") != "" || tagName(field, "graphql") != "" {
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
	return strings.EqualFold(field.Name, name) || tagName(field, "json") == name || tagName(field, "graphql") == name
}

func tagName(field reflect.StructField, key string) string {
	name, _, _ := strings.Cut(field.Tag.Get(key), ",")
	return name
}
