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

	// StrictTags makes DefaultResolveFn and ArgsAs reject a struct with a
	// gql tag that is not in the format of this package, such as gql:"x"
	// for gql:"name:x", as ObjectOf does, instead of ignoring the tag:
	// DefaultResolveFn returns the error for every field of that struct, and
	// ArgsAs returns it.
	StrictTags bool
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

func (gq *Schema) strictTags() bool {
	config := gq.defaultResolverConfig()
	return config != nil && config.StrictTags
}

// tagCheckKey identifies the check of the gql tags of a struct type in one
// role.
type tagCheckKey struct {
	t     reflect.Type
	input bool
}

// tagErrors caches, for a tagCheckKey, the error of the gql tags of the
// fields of the struct type and of the structs it embeds, or nil.
var tagErrors sync.Map

// structTagError returns the error that ObjectOf, for input false, or InputOf,
// for input true, reports for the gql tags of t, or nil.
func structTagError(t reflect.Type, input bool) error {
	key := tagCheckKey{t: t, input: input}
	cached, ok := tagErrors.Load(key)
	if !ok {
		fields, err := promotedFields(t, input, false)
		if err == nil {
			err = checkGQLNames(t, fields)
		}
		cached, _ = tagErrors.LoadOrStore(key, err)
	}
	err, _ := cached.(error)
	return err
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

// findPromoted returns the index path of the field promoted from the embedded
// structs of t that stands for the GraphQL field name, among the fields that
// ObjectOf selects for t: a field hides those with its Go name deeper down,
// two fields with one Go name at the same depth hide each other, and a field
// left out by its tags still hides. It returns nil when no promoted field
// matches, or more than one does. Direct fields are not searched;
// DefaultResolveFn matches them first.
func findPromoted(t reflect.Type, name string) []int {
	// A gql tag in another format is ignored, so there is no error.
	fields, _ := promotedFields(t, false, true)
	var found []int
	for _, f := range fields {
		if len(f.index) < 2 || !fieldMatches(f.field, name) {
			continue
		}
		if found != nil {
			return nil
		}
		found = f.index
	}
	return found
}

// fieldMatches tells whether a field promoted from an embedded struct stands
// for the GraphQL field name, by the rules DefaultResolveFn uses for direct
// fields.
func fieldMatches(field reflect.StructField, name string) bool {
	return strings.EqualFold(field.Name, name) || gqlName(field) == name || tagName(field, "json") == name || tagName(field, "graphql") == name
}

func tagName(field reflect.StructField, key string) string {
	name, _, _ := strings.Cut(field.Tag.Get(key), ",")
	return name
}
