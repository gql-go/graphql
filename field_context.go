package graphql

// FieldContextMode selects how far the context returned by an extension's
// ResolveFieldDidStart reaches.
type FieldContextMode int

const (
	// FieldContextShared keeps the context returned by ResolveFieldDidStart
	// for the rest of the execution: every field resolved after it, siblings
	// and other branches included, starts from it. It is the default.
	FieldContextShared FieldContextMode = iota
	// FieldContextScoped applies the context returned by ResolveFieldDidStart
	// to that field only: its resolver, the resolution of its abstract type
	// and its sub-fields. The next field starts from its parent's context.
	FieldContextScoped
)
