package graphql

import "reflect"

// CompletionConfig configures how a schema completes the values that
// resolvers return for their field types.
type CompletionConfig struct {
	// NilMapAsNull completes a nil map returned for an object, interface or
	// union field as null, as a nil pointer is, instead of as an object
	// whose fields resolve against the nil map. A non-null field that gets a
	// nil map then reports a field error.
	NilMapAsNull bool
}

// completesAsNull reports whether config completes result, a value that
// is not nullish, as null for a field of type returnType.
func completesAsNull(config CompletionConfig, returnType Type, result reflect.Value) bool {
	if !config.NilMapAsNull || result.Kind() != reflect.Map || !result.IsNil() {
		return false
	}
	switch returnType.(type) {
	case *Object, *Interface, *Union:
		return true
	}
	return false
}
