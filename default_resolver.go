package graphql

import (
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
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

// ignoresArguments reports whether nothing sees the arguments of a field of
// parent that the default resolver reads from source: DefaultResolveFn passes
// them on only to a FieldResolver.
func (gq *Schema) ignoresArguments(parent *Object, source interface{}) bool {
	config := gq.defaultResolverConfig()
	if config != nil && config.Resolve != nil && !isIntrospectionObject(parent) {
		return false
	}
	_, resolves := source.(FieldResolver)
	return !resolves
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

// directFields caches, for a struct type, a *directFieldIndexes.
var directFields sync.Map

// directFieldIndexes holds, for the field names looked up so far in one
// struct type, the index of the direct field DefaultResolveFn reads, or -1,
// up to maxDirectFieldNames of them.
type directFieldIndexes struct {
	indexes sync.Map
	count   atomic.Int64
}

// directFieldIndex returns the index of the first exported field of the
// struct type t that stands for the GraphQL field name, by its Go name,
// matched without regard to case, or its gql, json or graphql tag, or -1
// when none does. parent is the type that the field belongs to, and may be
// nil.
func directFieldIndex(t reflect.Type, name string, parent Composite) int {
	cached, ok := directFields.Load(t)
	if !ok {
		cached, _ = directFields.LoadOrStore(t, &directFieldIndexes{})
	}
	d := cached.(*directFieldIndexes)
	if i, ok := d.indexes.Load(name); ok {
		return i.(int)
	}
	i := findDirectField(t, name)
	// Names beyond what a schema asks for, such as those of a caller that
	// passes its own, are looked up without being kept.
	for limit := int64(maxDirectFieldNames(t, parent)); ; {
		n := d.count.Load()
		if n >= limit {
			return i
		}
		if d.count.CompareAndSwap(n, n+1) {
			break
		}
	}
	if _, loaded := d.indexes.LoadOrStore(name, i); loaded {
		// Another lookup of the name stored it first; give the room back.
		d.count.Add(-1)
	}
	return i
}

// maxDirectFieldNames is how many names directFieldIndex keeps for the
// struct type t when parent asks for one: room for each field under several
// names, and for the fields of parent, which the struct may not have.
func maxDirectFieldNames(t reflect.Type, parent Composite) int {
	limit := 4*t.NumField() + 64
	if object, ok := parent.(*Object); ok && object != nil {
		limit += len(object.Fields())
	}
	return limit
}

func findDirectField(t reflect.Type, name string) int {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		// An unexported field cannot be read; skip it, as encoding/json
		// does, so that a later field can still match.
		if !field.IsExported() {
			continue
		}
		if strings.EqualFold(field.Name, name) || gqlName(field) == name || tagName(field, "json") == name || tagName(field, "graphql") == name {
			return i
		}
	}
	return -1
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

// inputTagErrors caches, for a struct type, the error of inputTagError, or
// nil.
var inputTagErrors sync.Map

// inputTagError returns structTagError of t in the input role, or of the first
// struct that its fields reach through pointers, slices, arrays and Optional,
// as InputOf derives them, so that ArgsAs reports a bad tag whether or not
// the arguments give a value for the field that holds it.
func inputTagError(t reflect.Type) error {
	cached, ok := inputTagErrors.Load(t)
	if !ok {
		cached, _ = inputTagErrors.LoadOrStore(t, walkInputTags(t, map[reflect.Type]bool{}))
	}
	err, _ := cached.(error)
	return err
}

func walkInputTags(t reflect.Type, seen map[reflect.Type]bool) error {
	if seen[t] {
		return nil
	}
	seen[t] = true
	if err := structTagError(t, true); err != nil {
		return err
	}
	// The tags are valid, so the lenient selection is the strict one.
	fields, _ := promotedFields(t, true, true)
	for _, f := range fields {
		if inner, ok := inputStruct(f.field.Type); ok {
			if err := walkInputTags(inner, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

// inputStruct returns the struct type that a field of type t holds, through
// pointers, slices, arrays and Optional, if there is one. A type that holds
// itself, such as type R []R, holds none.
func inputStruct(t reflect.Type) (reflect.Type, bool) {
	unwrapped := map[reflect.Type]bool{}
	for {
		if unwrapped[t] {
			return nil, false
		}
		unwrapped[t] = true
		switch {
		case t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array:
			t = t.Elem()
		case isOptionalType(t):
			t = t.Field(0).Type
		default:
			return t, t.Kind() == reflect.Struct
		}
	}
}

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
