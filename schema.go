package graphql

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
)

type SchemaConfig struct {
	Query        *Object
	Mutation     *Object
	Subscription *Object
	Types        []Type
	Directives   []*Directive
	Extensions   []Extension

	// Serialization configures how values that cannot be serialized to the
	// built-in scalars or to enums are handled. The default is lenient.
	Serialization SerializationConfig

	// Coercion configures whether input values reach ResolveParams.Args
	// coerced with the legacy rules or with the rules of the specification.
	// The default is the legacy rules.
	Coercion CoercionConfig

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata

	// DefaultResolver configures how fields without a Resolve function are
	// resolved. The default is DefaultResolveFn as it is.
	DefaultResolver DefaultResolverConfig

	// FieldMiddleware wraps the resolvers of the schema's fields, the default
	// resolver included and the introspection fields excluded, on every
	// execution path; the first middleware is the outermost. Subscribe is not
	// wrapped; Resolve is, for each event of a subscription.
	FieldMiddleware []FieldMiddleware

	// Concurrency configures the resolvers that run in a goroutine of
	// their own. The default is none, except the fields whose
	// Field.Concurrency is FieldConcurrencyOn.
	Concurrency ConcurrencyConfig

	// ErrorPresenter presents each error of every result of the schema, from
	// Do, Execute, ExecutePlan and subscriptions. A call can replace it with
	// its own, in Params or ExecuteParams.
	ErrorPresenter ErrorPresenter

	// PanicHandler is told about each panic of the application's code in the
	// executions of the schema, from Do, Execute, ExecutePlan and
	// subscriptions. A call can replace it with its own, in Params or
	// ExecuteParams.
	PanicHandler PanicHandler

	// Description describes the schema. Introspection reports it in
	// __Schema.description; empty means none.
	Description string

	// Completion configures how resolved values are completed for their
	// field types. By default a nil map is not null: it is completed as any
	// other value.
	Completion CompletionConfig

	// AllowInvalidDefaultValues makes NewSchema and AppendType accept default
	// values that are not valid for their types, which they otherwise report.
	// Resolvers receive such a default as it is, and PrintSchema and
	// introspection may leave it out or print a literal that is not valid.
	AllowInvalidDefaultValues bool
}

type TypeMap map[string]Type

// Schema Definition
// A Schema is created by supplying the root types of each type of operation,
// query, mutation (optional) and subscription (optional). A schema definition is then supplied to the
// validator and executor.
// Example:
//     myAppSchema, err := NewSchema(SchemaConfig({
//       Query: MyAppQueryRootType,
//       Mutation: MyAppMutationRootType,
//       Subscription: MyAppSubscriptionRootType,
//     });
// Note: If an array of `directives` are provided to GraphQLSchema, that will be
// the exact list of directives represented and allowed. If `directives` is not
// provided then a default set of the specified directives (e.g. @include and
// @skip) will be used. If you wish to provide *additional* directives to these
// specified directives, you must explicitly declare them. Example:
//
//     const MyAppSchema = new GraphQLSchema({
//       ...
//       directives: specifiedDirectives.concat([ myCustomDirective ]),
//     })
type Schema struct {
	typeMap    TypeMap
	directives []*Directive

	queryType        *Object
	mutationType     *Object
	subscriptionType *Object
	implementations  map[string][]*Object
	extensions       []Extension
	// possibleTypes is shared by every copy of the schema, like typeMap and
	// implementations, so a copy made before AppendType sees its result.
	possibleTypes *possibleTypeIndex
	// options holds the opt-in settings behind one pointer, so that Schema,
	// which ResolveInfo embeds by value, stays small.
	options *schemaOptions
}

type schemaOptions struct {
	serialization *SerializationConfig
	coercion      *CoercionConfig
	metadata      Metadata
	// defaultResolver is a pointer because the config holds a function, which
	// would make schemaOptions incomparable.
	defaultResolver *DefaultResolverConfig
	middleware      *fieldMiddleware
	// errorPresenter is a pointer for the same reason as defaultResolver.
	errorPresenter *ErrorPresenter
	panicHandler   *PanicHandler
	description    string
	concurrency    *concurrencyOptions
	completion     CompletionConfig
	// allowInvalidDefaults is SchemaConfig.AllowInvalidDefaultValues.
	allowInvalidDefaults bool
}

func (gq *Schema) concurrencyOptions() *concurrencyOptions {
	if gq.options == nil {
		return nil
	}
	return gq.options.concurrency
}

func (gq *Schema) serializationConfig() *SerializationConfig {
	if gq.options == nil {
		return nil
	}
	return gq.options.serialization
}

func (gq *Schema) completionConfig() CompletionConfig {
	if gq.options == nil {
		return CompletionConfig{}
	}
	return gq.options.completion
}

func (gq *Schema) allowsInvalidDefaults() bool {
	return gq.options != nil && gq.options.allowInvalidDefaults
}

func (gq *Schema) coercionConfig() *CoercionConfig {
	if gq.options == nil {
		return nil
	}
	return gq.options.coercion
}

// Description returns SchemaConfig.Description, or "" when the schema has none.
func (gq *Schema) Description() string {
	if gq.options == nil {
		return ""
	}
	return gq.options.description
}

// Metadata returns the metadata given in SchemaConfig.
func (gq *Schema) Metadata() Metadata {
	if gq.options == nil {
		return Metadata{}
	}
	return gq.options.metadata
}

func NewSchema(config SchemaConfig) (Schema, error) {
	var err error

	schema := Schema{}

	if err = invariant(config.Query != nil, "Schema query must be Object Type but got: nil."); err != nil {
		return schema, err
	}

	// if schema config contains error at creation time, return those errors
	if config.Query != nil && config.Query.Error() != nil {
		return schema, config.Query.Error()
	}
	if config.Mutation != nil && config.Mutation.Error() != nil {
		return schema, config.Mutation.Error()
	}

	schema.queryType = config.Query
	schema.mutationType = config.Mutation
	schema.subscriptionType = config.Subscription

	// Provide specified directives (e.g. @include and @skip) by default.
	schema.directives = config.Directives
	if len(schema.directives) == 0 {
		schema.directives = SpecifiedDirectives
	}
	// Ensure directive definitions are error-free
	for _, dir := range schema.directives {
		if dir.err != nil {
			return schema, dir.err
		}
	}
	// Directive names are unique: validation and execution look a directive
	// up by name, and two definitions would give different answers.
	directiveNames := make(map[string]bool, len(schema.directives))
	for _, dir := range schema.directives {
		if err = invariantf(!directiveNames[dir.Name], `There can be only one directive named "@%v".`, dir.Name); err != nil {
			return schema, err
		}
		directiveNames[dir.Name] = true
	}

	// Build type map now to detect any errors within this schema.
	typeMap := TypeMap{}
	initialTypes := []Type{}
	if schema.QueryType() != nil {
		initialTypes = append(initialTypes, schema.QueryType())
	}
	if schema.MutationType() != nil {
		initialTypes = append(initialTypes, schema.MutationType())
	}
	if schema.SubscriptionType() != nil {
		initialTypes = append(initialTypes, schema.SubscriptionType())
	}
	if SchemaType != nil {
		initialTypes = append(initialTypes, SchemaType)
	}

	initialTypes = append(initialTypes, config.Types...)

	for _, ttype := range initialTypes {
		if err = assertSchemaType(ttype); err != nil {
			return schema, err
		}
		if typeMap, err = typeMapReducer(&schema, typeMap, ttype, nil); err != nil {
			return schema, err
		}
	}
	// The types of directive arguments belong to the schema too, as in
	// graphql-js, so that variables of those types validate.
	for _, dir := range schema.directives {
		for _, arg := range dir.Args {
			if isNilValue(arg.Type) || hasNilPointer(arg.Type) {
				return schema, directiveArgTypeError(dir, arg)
			}
			if typeMap, err = typeMapReducer(&schema, typeMap, arg.Type, nil); err != nil {
				return schema, err
			}
		}
	}

	schema.typeMap = typeMap

	// Keep track of all implementations by interface name.
	schema.implementations = collectImplementations(schema.typeMap, nil)

	// Enforce correct interface implementations
	if err := assertImplementations(&schema); err != nil {
		return schema, err
	}
	// No value can fill an input object that requires itself.
	if err := assertNoInputCycles(schema.typeMap, slices.Collect(maps.Keys(schema.typeMap))); err != nil {
		return schema, err
	}
	if err := assertTypePositions(schema.typeMap, slices.Collect(maps.Keys(schema.typeMap)), schema.directives); err != nil {
		return schema, err
	}
	if !config.AllowInvalidDefaultValues {
		if err := assertDefaultValues(schema.typeMap, slices.Collect(maps.Keys(schema.typeMap)), schema.directives); err != nil {
			return schema, err
		}
	}
	schema.possibleTypes = &possibleTypeIndex{}
	schema.possibleTypes.store(buildPossibleTypeMap(&schema))

	// Add extensions from config
	if len(config.Extensions) != 0 {
		schema.extensions = config.Extensions
	}
	options := schemaOptions{metadata: config.Metadata, description: config.Description, completion: config.Completion, allowInvalidDefaults: config.AllowInvalidDefaultValues}
	if config.Coercion.Mode != CoercionLegacy {
		coercion := config.Coercion
		options.coercion = &coercion
	}
	if config.Serialization.Mode != SerializationLenient {
		serialization := config.Serialization
		options.serialization = &serialization
	}
	if config.DefaultResolver.EmbeddedFields || config.DefaultResolver.Resolve != nil || config.DefaultResolver.StrictTags {
		defaultResolver := config.DefaultResolver
		options.defaultResolver = &defaultResolver
	}
	if config.ErrorPresenter != nil {
		presenter := config.ErrorPresenter
		options.errorPresenter = &presenter
	}
	if config.PanicHandler != nil {
		handler := config.PanicHandler
		options.panicHandler = &handler
	}
	if len(config.FieldMiddleware) > 0 {
		options.middleware = &fieldMiddleware{chain: slices.Clone(config.FieldMiddleware), built: map[*FieldDefinition]FieldResolveFn{}}
	}
	if config.Concurrency != (ConcurrencyConfig{}) {
		options.concurrency = newConcurrencyOptions(config.Concurrency)
	}
	if options != (schemaOptions{}) {
		schema.options = &options
	}
	// With the options, which give the default resolver.
	wrapped, err := schema.wrapFields(slices.Collect(maps.Keys(schema.typeMap)))
	if err != nil {
		return schema, err
	}
	schema.recordWrapped(wrapped)

	return schema, nil
}

//Added Check implementation of interfaces at runtime..
//Add Implementations at Runtime..
func (gq *Schema) AddImplementation() error {
	// Validate against a private candidate, so nothing shared with other copies
	// of the schema changes unless validation succeeds. The candidate holds the
	// rebuilt implementations and possible types, since checking a field type
	// can ask whether an appended object implements an interface. Rebuilding
	// instead of appending keeps each type listed once.
	candidate := *gq
	candidate.implementations = collectImplementations(gq.typeMap, gq.implementations)
	candidate.possibleTypes = &possibleTypeIndex{}
	candidate.possibleTypes.store(buildPossibleTypeMap(&candidate))

	// Enforce correct interface implementations
	if err := assertImplementations(&candidate); err != nil {
		return err
	}

	gq.replaceImplementations(candidate.implementations)
	if gq.possibleTypes == nil {
		gq.possibleTypes = &possibleTypeIndex{}
	}
	gq.possibleTypes.store(candidate.possibleTypes.load())
	return nil
}

// replaceImplementations writes impls into the implementations map in place,
// since every copy of the schema shares it. Entries are overwritten, never
// cleared first, so no interface is missing in between; none needs deleting,
// as the type map only grows.
func (gq *Schema) replaceImplementations(impls map[string][]*Object) {
	if gq.implementations == nil {
		gq.implementations = map[string][]*Object{}
	}
	for name, objects := range impls {
		gq.implementations[name] = objects
	}
}

// collectImplementations returns the object types of typeMap that implement
// each interface, keyed by interface name, each type once. Types listed in
// previous keep their order and come first, since default type resolution
// picks the first type whose IsTypeOf matches; the others follow, sorted by
// name.
func collectImplementations(typeMap TypeMap, previous map[string][]*Object) map[string][]*Object {
	current := map[string][]*Object{}
	isCurrent := map[string]map[*Object]bool{}
	for _, ttype := range typeMap {
		if object, ok := ttype.(*Object); ok {
			for _, iface := range object.Interfaces() {
				name := iface.Name()
				if isCurrent[name] == nil {
					isCurrent[name] = map[*Object]bool{}
				}
				if !isCurrent[name][object] {
					isCurrent[name][object] = true
					current[name] = append(current[name], object)
				}
			}
		}
	}
	impls := make(map[string][]*Object, len(current))
	for name, objects := range current {
		slices.SortStableFunc(objects, func(a, b *Object) int { return strings.Compare(a.Name(), b.Name()) })
		listed := map[*Object]bool{}
		ordered := make([]*Object, 0, len(objects))
		for _, object := range previous[name] {
			if isCurrent[name][object] && !listed[object] {
				listed[object] = true
				ordered = append(ordered, object)
			}
		}
		for _, object := range objects {
			if !listed[object] {
				ordered = append(ordered, object)
			}
		}
		impls[name] = ordered
	}
	return impls
}

// ErrAppendTypeInProgress is returned by Schema.AppendType when it is called
// while another AppendType is in progress on the same schema, as from the
// fields thunk of a type being appended. Append the type from outside type
// definitions instead. It is not a lock: AppendType is still not safe to call
// from several goroutines at once, or while queries run.
var ErrAppendTypeInProgress = errors.New("graphql: AppendType called while another AppendType is in progress on the same schema")

//Edited. To check add Types at RunTime..
//Append Runtime schema to typeMap
func (gq *Schema) AppendType(objectType Type) error {
	if gq.possibleTypes == nil {
		gq.possibleTypes = &possibleTypeIndex{}
	}
	// A definition callback, such as a fields thunk, runs while its type is
	// being appended; an AppendType from there would see a schema in the
	// middle of a change.
	index := gq.possibleTypes
	if index.appending {
		return ErrAppendTypeInProgress
	}
	// The flag is cleared on the index it was set on, which a callback cannot
	// swap out, and it covers Error too, which a Type may implement.
	index.appending = true
	defer func() { index.appending = false }()
	if err := assertSchemaType(objectType); err != nil {
		return err
	}
	// After Error, which may have changed the schema value.
	if gq.typeMap == nil {
		gq.typeMap = TypeMap{}
	}

	// The types added to the type map are taken out again when the type is
	// rejected, so that the schema is left as it was.
	var added []string
	_, err := typeMapReducer(gq, gq.typeMap, objectType, &added)
	if err == nil {
		err = assertNoInputCycles(gq.typeMap, slices.Clone(added))
	}
	if err == nil {
		err = assertTypePositions(gq.typeMap, slices.Clone(added), nil)
	}
	if err == nil && !gq.allowsInvalidDefaults() {
		err = assertDefaultValues(gq.typeMap, slices.Clone(added), nil)
	}
	var wrapped map[*FieldDefinition]FieldResolveFn
	if err == nil {
		wrapped, err = gq.wrapFields(slices.Clone(added))
	}
	if err == nil {
		//Now Add interface implementation..
		err = gq.AddImplementation()
	}
	if err != nil {
		// By the name each type was added under, which a definition callback
		// may have changed since.
		for _, name := range added {
			delete(gq.typeMap, name)
		}
		return err
	}
	// Only once the type is accepted, so that a rejected one leaves nothing.
	gq.recordWrapped(wrapped)
	return nil
}

func (gq *Schema) QueryType() *Object {
	return gq.queryType
}

func (gq *Schema) MutationType() *Object {
	return gq.mutationType
}

func (gq *Schema) SubscriptionType() *Object {
	return gq.subscriptionType
}

func (gq *Schema) Directives() []*Directive {
	return gq.directives
}

func (gq *Schema) Directive(name string) *Directive {
	for _, directive := range gq.Directives() {
		if directive.Name == name {
			return directive
		}
	}
	return nil
}

func (gq *Schema) TypeMap() TypeMap {
	return gq.typeMap
}

func (gq *Schema) Type(name string) Type {
	return gq.TypeMap()[name]
}

func (gq *Schema) PossibleTypes(abstractType Abstract) []*Object {
	switch abstractType := abstractType.(type) {
	case *Union:
		return abstractType.Types()
	case *Interface:
		if impls, ok := gq.implementations[abstractType.Name()]; ok {
			return impls
		}
	}
	return []*Object{}
}
func (gq *Schema) IsPossibleType(abstractType Abstract, possibleType *Object) bool {
	if entry, ok := gq.possibleTypes.load()[abstractType.Name()]; ok && entry.abstractType == abstractType {
		return entry.names[possibleType.Name()]
	}
	// An abstract type outside the schema, even one named like a schema type,
	// or a Schema not built by NewSchema:
	// answer without caching, since the map must stay read-only.
	for _, ttype := range gq.PossibleTypes(abstractType) {
		if ttype.Name() == possibleType.Name() {
			return true
		}
	}
	return false
}

// possibleTypeIndex holds the possible type names of each union and interface
// in a schema. NewSchema and AddImplementation replace the map atomically and
// nothing writes to a published map, so concurrent executions can read it.
type possibleTypeIndex struct {
	names atomic.Pointer[map[string]possibleTypeEntry]
	// appending tells that an AppendType is in progress on the schema. It
	// lives here because this struct is what the copies of a schema share.
	appending bool
}

// possibleTypeEntry records the abstract type it was built from, so that a
// different type with the same name is not answered from it.
type possibleTypeEntry struct {
	abstractType Abstract
	names        map[string]bool
}

func (idx *possibleTypeIndex) store(names map[string]possibleTypeEntry) {
	idx.names.Store(&names)
}

// load returns the published map, or nil for a nil index or before any store.
func (idx *possibleTypeIndex) load() map[string]possibleTypeEntry {
	if idx == nil {
		return nil
	}
	if names := idx.names.Load(); names != nil {
		return *names
	}
	return nil
}

// buildPossibleTypeMap returns the possible type names of every abstract type
// in the schema's type map.
func buildPossibleTypeMap(gq *Schema) map[string]possibleTypeEntry {
	possibleTypeMap := map[string]possibleTypeEntry{}
	for _, ttype := range gq.typeMap {
		var abstractType Abstract
		switch ttype := ttype.(type) {
		case *Union:
			abstractType = ttype
		case *Interface:
			abstractType = ttype
		default:
			continue
		}
		names := map[string]bool{}
		for _, possibleType := range gq.PossibleTypes(abstractType) {
			names[possibleType.Name()] = true
		}
		possibleTypeMap[abstractType.Name()] = possibleTypeEntry{abstractType: abstractType, names: names}
	}
	return possibleTypeMap
}

// AddExtensions can be used to add additional extensions to the schema
func (gq *Schema) AddExtensions(e ...Extension) {
	// Always a new array: copies of a schema share the old one, and an
	// append into its spare capacity would replace their extensions.
	gq.extensions = append(gq.extensions[:len(gq.extensions):len(gq.extensions)], e...)
}

// map-reduce
//
// It goes through the fields in order, so that the first error does not depend
// on map iteration. The names it adds to typeMap are also appended to added, when not nil, so
// that the caller can take them out again.
func typeMapReducer(schema *Schema, typeMap TypeMap, objectType Type, added *[]string) (TypeMap, error) {
	var err error
	if objectType == nil || objectType.Name() == "" {
		return typeMap, nil
	}

	// first:
	switch objectType := objectType.(type) {
	case *List:
		if objectType.OfType != nil {
			return typeMapReducer(schema, typeMap, objectType.OfType, added)
		}
	case *NonNull:
		if objectType.OfType != nil {
			return typeMapReducer(schema, typeMap, objectType.OfType, added)
		}
	case *Object:
		if err := objectType.Error(); err != nil {
			return typeMap, err
		}
	}

	if mappedObjectType, ok := typeMap[objectType.Name()]; ok {
		err = invariantf(
			mappedObjectType == objectType,
			`Schema must contain unique named types but contains multiple types named "%v".`, objectType.Name())
		return typeMap, err
	}
	typeMap[objectType.Name()] = objectType
	if added != nil {
		*added = append(*added, objectType.Name())
	}

	// second:
	switch objectType := objectType.(type) {
	case *Union, *Interface:
		types := schema.PossibleTypes(objectType)
		if objectType.Error() != nil {
			return typeMap, objectType.Error()
		}
		for _, innerObjectType := range types {
			if err := innerObjectType.Error(); err != nil {
				return typeMap, err
			}
			if typeMap, err = typeMapReducer(schema, typeMap, innerObjectType, added); err != nil {
				return typeMap, err
			}
		}
	case *Object:
		interfaces := objectType.Interfaces()
		if err := objectType.Error(); err != nil {
			return typeMap, err
		}
		for _, innerObjectType := range interfaces {
			if err := innerObjectType.Error(); err != nil {
				return typeMap, err
			}
			if typeMap, err = typeMapReducer(schema, typeMap, innerObjectType, added); err != nil {
				return typeMap, err
			}
		}
	}
	if iface, ok := objectType.(*Interface); ok {
		interfaces := iface.Interfaces()
		if err := iface.Error(); err != nil {
			return typeMap, err
		}
		for _, inner := range interfaces {
			if err := inner.Error(); err != nil {
				return typeMap, err
			}
			if typeMap, err = typeMapReducer(schema, typeMap, inner, added); err != nil {
				return typeMap, err
			}
		}
	}

	switch objectType := objectType.(type) {
	case *Object:
		fieldMap := objectType.Fields()
		if err := objectType.Error(); err != nil {
			return typeMap, err
		}
		for _, name := range slices.Sorted(maps.Keys(fieldMap)) {
			field := fieldMap[name]
			if err := assertNoNilPointers(objectType.Name(), field); err != nil {
				return typeMap, err
			}
			for _, arg := range field.Args {
				typeMap, err = typeMapReducer(schema, typeMap, arg.Type, added)
				if err != nil {
					return typeMap, err
				}
			}
			typeMap, err = typeMapReducer(schema, typeMap, field.Type, added)
			if err != nil {
				return typeMap, err
			}
		}
	case *Interface:
		fieldMap := objectType.Fields()
		if err := objectType.Error(); err != nil {
			return typeMap, err
		}
		for _, name := range slices.Sorted(maps.Keys(fieldMap)) {
			field := fieldMap[name]
			if err := assertNoNilPointers(objectType.Name(), field); err != nil {
				return typeMap, err
			}
			for _, arg := range field.Args {
				typeMap, err = typeMapReducer(schema, typeMap, arg.Type, added)
				if err != nil {
					return typeMap, err
				}
			}
			typeMap, err = typeMapReducer(schema, typeMap, field.Type, added)
			if err != nil {
				return typeMap, err
			}
		}
	case *InputObject:
		fieldMap := objectType.Fields()
		if err := objectType.Error(); err != nil {
			return typeMap, err
		}
		for _, name := range slices.Sorted(maps.Keys(fieldMap)) {
			field := fieldMap[name]
			if hasNilPointer(field.Type) {
				return typeMap, invariantf(false, `%v.%v field type must be Input Type but got: %v.`, objectType.Name(), field.PrivateName, field.Type)
			}
			typeMap, err = typeMapReducer(schema, typeMap, field.Type, added)
			if err != nil {
				return typeMap, err
			}
		}
	}
	return typeMap, nil
}

// implementingType is an object or interface type, which implements
// interfaces.
type implementingType interface {
	Named
	Fields() FieldDefinitionMap
	Interfaces() []*Interface
}

// assertImplementations checks every object and interface type of schema, in
// name order, against the interfaces it implements: it declares the
// interfaces they implement, it does not implement itself, and its fields
// satisfy theirs.
func assertImplementations(schema *Schema) error {
	for _, name := range slices.Sorted(maps.Keys(schema.typeMap)) {
		ttype, ok := schema.typeMap[name].(implementingType)
		if !ok {
			continue
		}
		interfaces := ttype.Interfaces()
		for i, iface := range interfaces {
			// TODO(#375): reject an object that lists an interface twice.
			if _, isInterface := ttype.(*Interface); isInterface && slices.Contains(interfaces[:i], iface) {
				return invariantf(false, `Type %v can only implement %v once.`, name, iface)
			}
			if iface == ttype {
				return invariantf(false, `Type %v cannot implement itself because it would create a circular reference.`, name)
			}
			for _, transitive := range iface.Interfaces() {
				if slices.Contains(interfaces, transitive) {
					continue
				}
				if transitive == ttype {
					return invariantf(false, `Type %v cannot implement %v because it would create a circular reference.`, name, iface)
				}
				return invariantf(false, `Type %v must implement %v because it is implemented by %v.`, name, transitive, iface)
			}
			if err := assertObjectImplementsInterface(schema, ttype, iface); err != nil {
				return err
			}
		}
	}
	return nil
}

func assertObjectImplementsInterface(schema *Schema, object implementingType, iface *Interface) error {
	objectFieldMap := object.Fields()
	ifaceFieldMap := iface.Fields()

	// Assert each interface field is implemented.
	for fieldName := range ifaceFieldMap {
		objectField := objectFieldMap[fieldName]
		ifaceField := ifaceFieldMap[fieldName]

		// Assert interface field exists on object.
		err := invariantf(
			objectField != nil,
			`"%v" expects field "%v" but "%v" does not `+
				`provide it.`, iface, fieldName, object)

		if err != nil {
			return err
		}

		// Assert interface field type is satisfied by object field type, by being
		// a valid subtype. (covariant)
		err = invariantf(
			isTypeSubTypeOf(schema, objectField.Type, ifaceField.Type),
			`%v.%v expects type "%v" but `+
				`%v.%v provides type "%v".`,
			iface, fieldName, ifaceField.Type,
			object, fieldName, objectField.Type,
		)
		if err != nil {
			return err
		}

		// Assert each interface field arg is implemented.
		for _, ifaceArg := range ifaceField.Args {
			argName := ifaceArg.PrivateName
			var objectArg *Argument
			for _, arg := range objectField.Args {
				if arg.PrivateName == argName {
					objectArg = arg
					break
				}
			}
			// Assert interface field arg exists on object field.
			err = invariantf(
				objectArg != nil,
				`%v.%v expects argument "%v" but `+
					`%v.%v does not provide it.`,
				iface, fieldName, argName,
				object, fieldName,
			)
			if err != nil {
				return err
			}

			// Assert interface field arg type matches object field arg type.
			// (invariant)
			err = invariantf(
				isEqualType(ifaceArg.Type, objectArg.Type),
				`%v.%v(%v:) expects type "%v" `+
					`but %v.%v(%v:) provides `+
					`type "%v".`,
				iface, fieldName, argName, ifaceArg.Type,
				object, fieldName, argName, objectArg.Type,
			)
			if err != nil {
				return err
			}
		}
		// Assert additional arguments must not be required.
		for _, objectArg := range objectField.Args {
			argName := objectArg.PrivateName
			var ifaceArg *Argument
			for _, arg := range ifaceField.Args {
				if arg.PrivateName == argName {
					ifaceArg = arg
					break
				}
			}

			if ifaceArg == nil {
				_, ok := objectArg.Type.(*NonNull)
				err = invariantf(
					!ok,
					`%v.%v(%v:) is of required type `+
						`"%v" but is not also provided by the interface %v.%v.`,
					object, fieldName, argName,
					objectArg.Type, iface, fieldName,
				)
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func isEqualType(typeA Type, typeB Type) bool {
	// Equivalent type is a valid subtype
	if typeA == typeB {
		return true
	}
	// If either type is non-null, the other must also be non-null.
	if typeA, ok := typeA.(*NonNull); ok {
		if typeB, ok := typeB.(*NonNull); ok {
			return isEqualType(typeA.OfType, typeB.OfType)
		}
	}
	// If either type is a list, the other must also be a list.
	if typeA, ok := typeA.(*List); ok {
		if typeB, ok := typeB.(*List); ok {
			return isEqualType(typeA.OfType, typeB.OfType)
		}
	}
	// Otherwise the types are not equal.
	return false
}

// isTypeSubTypeOf Provided a type and a super type, return true if the first type is either
// equal or a subset of the second super type (covariant).
func isTypeSubTypeOf(schema *Schema, maybeSubType Type, superType Type) bool {
	// Equivalent type is a valid subtype
	if maybeSubType == superType {
		return true
	}

	// If superType is non-null, maybeSubType must also be nullable.
	if superType, ok := superType.(*NonNull); ok {
		if maybeSubType, ok := maybeSubType.(*NonNull); ok {
			return isTypeSubTypeOf(schema, maybeSubType.OfType, superType.OfType)
		}
		return false
	}
	if maybeSubType, ok := maybeSubType.(*NonNull); ok {
		// If superType is nullable, maybeSubType may be non-null.
		return isTypeSubTypeOf(schema, maybeSubType.OfType, superType)
	}

	// If superType type is a list, maybeSubType type must also be a list.
	if superType, ok := superType.(*List); ok {
		if maybeSubType, ok := maybeSubType.(*List); ok {
			return isTypeSubTypeOf(schema, maybeSubType.OfType, superType.OfType)
		}
		return false
	} else if _, ok := maybeSubType.(*List); ok {
		// If superType is not a list, maybeSubType must also be not a list.
		return false
	}

	// If superType type is an abstract type, maybeSubType type may be a currently
	// possible object type.
	if superType, ok := superType.(*Interface); ok {
		if maybeSubType, ok := maybeSubType.(*Object); ok && schema.IsPossibleType(superType, maybeSubType) {
			return true
		}
		// Or an interface that implements it.
		if maybeSubType, ok := maybeSubType.(*Interface); ok && slices.Contains(maybeSubType.Interfaces(), superType) {
			return true
		}
	}
	if superType, ok := superType.(*Union); ok {
		if maybeSubType, ok := maybeSubType.(*Object); ok && schema.IsPossibleType(superType, maybeSubType) {
			return true
		}
	}

	// Otherwise, the child type is not a valid subtype of the parent type.
	return false
}
