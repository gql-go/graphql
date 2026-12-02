package graphql

import "sort"

// Metadata holds values that an application attaches to a schema element,
// for tooling, middleware or generic resolvers; it is the equivalent of
// extensions in graphql-js. The library does not interpret it, expose it in
// introspection or print it in SDL. Metadata is immutable and safe for
// concurrent use, and its zero value is empty. Empty Metadata values are all
// equal; non-empty ones are equal only when they come from the same call to
// NewMetadata.
type Metadata struct {
	values *metadataValues
}

type metadataValues struct {
	m map[string]interface{}
}

// NewMetadata returns Metadata holding a copy of values. The copy is shallow:
// the values themselves are shared, so values that resolvers may modify
// should not be stored. A nil or empty map gives the zero value.
func NewMetadata(values map[string]interface{}) Metadata {
	if len(values) == 0 {
		return Metadata{}
	}
	m := make(map[string]interface{}, len(values))
	for key, value := range values {
		m[key] = value
	}
	return Metadata{values: &metadataValues{m: m}}
}

// Get returns the value stored under key and whether it is present.
func (m Metadata) Get(key string) (interface{}, bool) {
	if m.values == nil {
		return nil, false
	}
	value, ok := m.values.m[key]
	return value, ok
}

// Keys returns the keys in sorted order, or nil when m is empty.
func (m Metadata) Keys() []string {
	if m.values == nil {
		return nil
	}
	keys := make([]string, 0, len(m.values.m))
	for key := range m.values.m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// MetadataValue returns the value of m stored under key as a T, and whether it
// is present with that type. A missing key and a value of another type both
// return the zero value of T and false.
func MetadataValue[T any](m Metadata, key string) (T, bool) {
	value, ok := m.Get(key)
	if !ok {
		var zero T
		return zero, false
	}
	typed, ok := value.(T)
	return typed, ok
}
