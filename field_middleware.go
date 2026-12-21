package graphql

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// FieldMiddleware wraps the resolver of a field of a schema. next is the
// field's resolver, the default one for a field without Resolve, or the next
// middleware of the chain. The schema calls it once per field, when it is
// built, with the field's parent type and definition, so that it decides
// there which fields to wrap and reads their configuration, such as their
// Metadata, once: returning next leaves the field unwrapped, at no cost. An
// error, or a panic, makes NewSchema or AppendType fail with it. The function
// it returns runs for every resolution of the field, with the same
// ResolveParams as the resolver; it may change them, such as Args, before it
// calls next, or return without calling it. For a field with a BatchResolve,
// next adds the call to its batch and returns a value that stands for its
// result, to be returned as it is, and never an error.
type FieldMiddleware func(parent *Object, field *FieldDefinition, next FieldResolveFn) (FieldResolveFn, error)

// fieldMiddleware holds the middleware chain of a schema and the resolvers it
// wrapped, by field definition, since a type can belong to several schemas.
type fieldMiddleware struct {
	chain []FieldMiddleware
	// built holds the resolvers wrapped when the schema was built or a type
	// was appended; during execution it is only read.
	built map[*FieldDefinition]FieldResolveFn
	// late holds those of fields defined after that, as by AddFieldConfig,
	// wrapped on first use.
	late sync.Map // *FieldDefinition to *lateResolver
}

// lateResolver is a resolver wrapped on first use, once whatever the number
// of requests that use it first at the same time.
type lateResolver struct {
	once    sync.Once
	resolve FieldResolveFn
}

func (gq *Schema) fieldMiddleware() *fieldMiddleware {
	if gq.options == nil {
		return nil
	}
	return gq.options.middleware
}

// wrapFields wraps the fields of the objects among names in the type map,
// for recordWrapped once the schema, or the type appended, is accepted.
func (gq *Schema) wrapFields(names []string) (map[*FieldDefinition]FieldResolveFn, error) {
	m := gq.fieldMiddleware()
	if m == nil {
		return nil, nil
	}
	wrapped := map[*FieldDefinition]FieldResolveFn{}
	for _, name := range slices.Sorted(slices.Values(names)) {
		object, ok := gq.typeMap[name].(*Object)
		if !ok || isIntrospectionObject(object) {
			continue
		}
		fields := object.Fields()
		for _, fieldName := range slices.Sorted(maps.Keys(fields)) {
			resolve, err := gq.wrap(object, fields[fieldName])
			if err != nil {
				return nil, err
			}
			wrapped[fields[fieldName]] = resolve
		}
	}
	return wrapped, nil
}

// recordWrapped keeps the resolvers that wrapFields returned.
func (gq *Schema) recordWrapped(wrapped map[*FieldDefinition]FieldResolveFn) {
	if m := gq.fieldMiddleware(); m != nil {
		maps.Copy(m.built, wrapped)
	}
}

// wrap runs the middleware chain on a field, from the last middleware to the
// first, which ends outermost.
func (gq *Schema) wrap(parent *Object, field *FieldDefinition) (resolve FieldResolveFn, err error) {
	resolve = field.Resolve
	if resolve == nil {
		resolve = gq.defaultResolveFn(parent)
	}
	if field.BatchResolve != nil {
		resolve = batchResolver(field)
	}
	defer func() {
		if r := recover(); r != nil {
			resolve, err = nil, fmt.Errorf("graphql: field middleware for %s.%s: %v", parent.Name(), field.Name, r)
		}
	}()
	chain := gq.fieldMiddleware().chain
	for i := len(chain) - 1; i >= 0; i-- {
		next, err := chain[i](parent, field, resolve)
		if err != nil {
			return nil, fmt.Errorf("graphql: field middleware for %s.%s: %w", parent.Name(), field.Name, err)
		}
		if next == nil {
			return nil, fmt.Errorf("graphql: field middleware for %s.%s: %w", parent.Name(), field.Name, errNoResolver)
		}
		resolve = next
	}
	return resolve, nil
}

var errNoResolver = errors.New("returned no resolver and no error")

// resolverOf returns the resolver to call for a field of parent in a schema
// with field middleware: resolve, its own or the default one, for an
// introspection field, else the chain around it.
func (gq *Schema) resolverOf(parent *Object, field *FieldDefinition, resolve FieldResolveFn) FieldResolveFn {
	m := gq.fieldMiddleware()
	if wrapped, ok := m.built[field]; ok {
		return wrapped
	}
	if isIntrospectionObject(parent) || field == SchemaMetaFieldDef || field == TypeMetaFieldDef || field == TypeNameMetaFieldDef {
		return resolve
	}
	entry, _ := m.late.LoadOrStore(field, &lateResolver{})
	late := entry.(*lateResolver)
	late.once.Do(func() {
		wrapped, err := gq.wrap(parent, field)
		if err != nil {
			// Too late to fail the schema: the field fails instead.
			wrapped = func(ResolveParams) (interface{}, error) { return nil, err }
		}
		late.resolve = wrapped
	})
	return late.resolve
}
