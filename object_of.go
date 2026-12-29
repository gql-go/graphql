package graphql

import (
	"database/sql/driver"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
)

// TypeRegistry holds the GraphQL types derived from Go types by ObjectOf,
// InputOf and ArgsOf, so that a Go type used in several places is one GraphQL
// type and recursive types work, and the configurations given to
// ConfigureType for types not derived yet. A registry is meant to be filled
// while the schema is built; it is not safe for concurrent use.
type TypeRegistry struct {
	objects map[reflect.Type]*Object
	// inputs, inputConfigs and argsDerived are keyed by the input role of a
	// Go type in one operation, or in none.
	inputs map[typeKey]*InputObject
	names  map[string]typeKey
	// configs and inputConfigs hold the configurations of the types
	// configured, whether derived yet or not.
	configs      map[reflect.Type]ObjectOfConfig
	inputConfigs map[typeKey]InputOfConfig
	// refused holds the error of a configuration refused for a type, which
	// deriving it, or a type that uses it, returns.
	refused map[typeKey]error
	// expanding holds the list and database null types being mapped into
	// one field's type, to reject one that contains itself.
	expanding map[reflect.Type]bool
	// pages holds the page object types of PageOf, by item type, and
	// connections and edges those of ConnectionOf; pageInfo is the PageInfo
	// type that the connections share.
	pages       map[reflect.Type]*Object
	connections map[reflect.Type]*Object
	edges       map[reflect.Type]*Object
	pageInfo    *Object
	// leaves holds the scalars and enums configured for Go types.
	leaves map[reflect.Type]Type
	// ready holds the roles of Go types configured with a ready object or
	// input object type, which the registry uses as it is.
	ready map[typeKey]bool
	// argsDerived holds the struct types that ArgsOf derived arguments from.
	argsDerived map[typeKey]bool
	// readers holds, for each struct type, the derived types that read it
	// directly, without its own derived type: those its fields were promoted
	// into, and those with a field it maps to a scalar.
	readers map[typeKey][]typeKey
	// depth counts the input object types and arguments being derived;
	// defaults holds the default values of their fields, set when depth
	// returns to zero, and fieldsDerived their fields.
	depth         int
	defaults      []*pendingDefault
	fieldsDerived []derivedFields
	// defaultsSeen counts the defaults derived, to tell whether a
	// derivation had any.
	defaultsSeen int

	// KeyField reports whether a field identifies the records of the struct
	// type t, as the key option of the gql tag does, for the create, update
	// and patch inputs derived from t; field may be promoted from a struct t
	// embeds. It lets a key that the model already declares, as in a tag of
	// the library that stores it, be used without the key option. A nil
	// KeyField leaves keys to the key option. When it reports a field of t,
	// a key option on another field of t is an error.
	KeyField func(t reflect.Type, field reflect.StructField) bool
}

// typeKey is a Go type in one of the roles a registry derives it for: an
// object type, an input object type, or the arguments of a field, which are
// derived as an input object but are not one.
type typeKey struct {
	t     reflect.Type
	input bool
	args  bool
	// leaf is the role of a scalar or enum configured for the Go type.
	leaf bool
	// op is the operation of an input or arguments, or zero for none.
	op Operation
	// wrapper is the role of a type that PageOf or ConnectionOf derive for
	// an item type, or zero for none.
	wrapper wrapperRole
}

// wrapperRole is a type derived around an item type.
type wrapperRole int

const (
	wrapPage wrapperRole = iota + 1
	wrapConnection
	wrapEdge
	wrapPageInfo
)

// inputKey is the input object role of k's Go type, in k's operation.
func (k typeKey) inputKey() typeKey {
	return typeKey{t: k.t, input: true, op: k.op}
}

func (k typeKey) String() string {
	op := ""
	if k.op != 0 {
		op = strings.ToLower(k.op.String()) + " "
	}
	switch {
	case k.wrapper == wrapPage:
		return k.t.String() + " as a page"
	case k.wrapper == wrapConnection:
		return k.t.String() + " as a connection"
	case k.wrapper == wrapEdge:
		return k.t.String() + " as a connection edge"
	case k.wrapper == wrapPageInfo:
		return "the PageInfo of connections"
	case k.leaf:
		return k.t.String() + " as a scalar or enum"
	case k.args:
		return k.t.String() + " as " + op + "arguments"
	case k.input && (op == "" || k.op == Update):
		return k.t.String() + " as an " + op + "input"
	case k.input:
		return k.t.String() + " as a " + op + "input"
	}
	return k.t.String()
}

// kind names the GraphQL type derived for k.
func (k typeKey) kind() string {
	if k.input {
		return "an input object type"
	}
	return "an object type"
}

// configName is the name of the configuration type of the role of k.
func (k typeKey) configName() string {
	if k.input {
		return "InputOfConfig"
	}
	return "ObjectOfConfig"
}

// NewTypeRegistry returns an empty TypeRegistry. The zero TypeRegistry is
// empty too, and ready to use.
func NewTypeRegistry() *TypeRegistry {
	reg := &TypeRegistry{}
	reg.init()
	return reg
}

func (reg *TypeRegistry) init() {
	if reg.objects == nil {
		reg.objects = map[reflect.Type]*Object{}
		reg.inputs = map[typeKey]*InputObject{}
		reg.names = map[string]typeKey{}
		reg.configs = map[reflect.Type]ObjectOfConfig{}
		reg.inputConfigs = map[typeKey]InputOfConfig{}
		reg.refused = map[typeKey]error{}
		reg.expanding = map[reflect.Type]bool{}
		reg.readers = map[typeKey][]typeKey{}
		reg.argsDerived = map[typeKey]bool{}
		reg.leaves = map[reflect.Type]Type{}
		reg.ready = map[typeKey]bool{}
		reg.pages = map[reflect.Type]*Object{}
		reg.connections = map[reflect.Type]*Object{}
		reg.edges = map[reflect.Type]*Object{}
	}
}

// ObjectOfConfig configures an object type derived by ObjectOf. Its fields are
// those of ObjectConfig; Fields adds fields to the derived ones, or replaces
// those with the same name, and Omit lists the GraphQL names of derived
// fields to leave out.
type ObjectOfConfig struct {
	// Name is the name of the type; the default is the name of the Go type.
	Name        string
	Description string
	Interfaces  []*Interface
	IsTypeOf    IsTypeOfFn
	Fields      Fields
	Omit        []string
	Metadata    Metadata
	// CacheHint is the CacheHint of the object's ObjectConfig.
	CacheHint *CacheHint
	// Object is a ready object type for the Go type, used wherever it
	// appears; the other fields stay empty with it. Its resolvers receive the
	// value of a field of the Go type as the field declares it, a pointer or
	// not.
	Object *Object
}

// ConfigureType records the configuration of the GraphQL type that reg
// derives from the struct type T, or from the struct T points to, so that it
// applies whenever T is derived: an ObjectOfConfig to the object type derived
// by ObjectOf or for a field of another object, an InputOfConfig to the input
// object type derived by InputOf, ArgsOf or for a field of another input. A
// type that other types reach is configured before they are derived. A field
// given for an embedded struct does not apply to the fields promoted from it:
// a type that promotes a field with its name must give that field too, or it
// is invalid.
//
// ConfigureType returns an error if T is not a struct type, if it maps to a
// scalar, such as time.Time and sql.NullString, if reg has already derived or
// configured it in that role, or if its name is invalid or taken by another
// type. The refused configuration also makes the type invalid, so that
// NewSchema rejects the types that use it instead of using the type without
// the configuration. The registry keeps a copy of the slices and maps of
// config, so changing them afterwards has no effect.
func ConfigureType[T any, C ObjectOfConfig | InputOfConfig | ScalarOfConfig | EnumOfConfig[T]](reg *TypeRegistry, config C) error {
	reg.init()
	switch config := any(config).(type) {
	case ScalarOfConfig, EnumOfConfig[T]:
		t, _, err := derefPointers(reflect.TypeFor[T]())
		if err != nil {
			return err
		}
		readyScalar := false
		if scalar, ok := config.(ScalarOfConfig); ok {
			readyScalar = scalar.Scalar != nil
		}
		return reg.configureLeaf(t, readyScalar, func() (Type, error) { return leafType[T](t, config) })
	}
	t, err := structType[T]()
	if err != nil {
		return err
	}
	switch config := any(config).(type) {
	case ObjectOfConfig:
		return reg.configureObject(t, config)
	default:
		return reg.configureInput(t, config.(InputOfConfig))
	}
}

// configureLeaf records the scalar or enum that build gives t, or refuses
// it. The type of the fields of t is decided when they are derived, so t is
// configured before any type with such a field. readyScalar tells whether
// build gives a ready scalar, the only leaf a database null type can have.
func (reg *TypeRegistry) configureLeaf(t reflect.Type, readyScalar bool, build func() (Type, error)) error {
	k := typeKey{t: t, leaf: true}
	if err := reg.refused[k]; err != nil {
		return err
	}
	var refusal error
	_, isNull := nullType(t)
	_, configuredObject := reg.configs[t]
	_, derivedObject := reg.objects[t]
	configuredInput, derivedInput := false, false
	for _, k := range inputKeys(t) {
		_, configured := reg.inputConfigs[k]
		_, derived := reg.inputs[k]
		configuredInput = configuredInput || configured
		derivedInput = derivedInput || derived
	}
	switch {
	case reg.leaves[t] != nil:
		refusal = fmt.Errorf("graphql: %v is already configured", k)
	case t.Kind() == reflect.Interface:
		refusal = fmt.Errorf("graphql: %v is an interface type, which has no scalar or enum", t)
	case isNull && !readyScalar || isOptionalType(t):
		refusal = fmt.Errorf("graphql: %v only makes a field optional; configure the type of its value instead, or give a ready Scalar", t)
	case configuredObject || configuredInput || derivedObject || derivedInput:
		refusal = fmt.Errorf("graphql: %v is already configured or derived as an object or input object type", t)
	case len(reg.readers[k]) > 0:
		refusal = fmt.Errorf("graphql: %v is already the type of fields of %v; configure it before deriving the types that use it", t, reg.readers[k][0])
	}
	if refusal != nil {
		return reg.refuseLeaf(t, refusal)
	}
	leaf, err := build()
	if err == nil {
		if other, ok := reg.names[leaf.Name()]; ok {
			err = fmt.Errorf("graphql: %v and %v both derive a type named %s", other, k, leaf.Name())
		}
	}
	if err != nil {
		return reg.refuseLeaf(t, err)
	}
	reg.names[leaf.Name()] = k
	reg.leaves[t] = leaf
	return nil
}

// inputKeys returns the input object roles of t: without an operation, and
// in each one.
func inputKeys(t reflect.Type) []typeKey {
	return []typeKey{{t: t, input: true}, {t: t, input: true, op: Create}, {t: t, input: true, op: Update}, {t: t, input: true, op: Patch}, {t: t, input: true, op: Delete}}
}

// refuseLeaf refuses a scalar or enum for t, and invalidates the types the
// configuration was meant to change: those with fields of t, and an object
// or input object already derived from t.
func (reg *TypeRegistry) refuseLeaf(t reflect.Type, err error) error {
	for _, k := range append([]typeKey{{t: t}}, inputKeys(t)...) {
		if _, derived := reg.derived(k); derived {
			_ = reg.refuse(k, err)
		}
	}
	return reg.refuseWithReaders(typeKey{t: t, leaf: true}, err)
}

// ObjectOf returns the object type derived from the struct type T, or from
// the struct T points to, with a field for each of its exported fields and
// those promoted from its embedded structs. Struct fields of struct types are
// derived through reg, which returns the same type for a Go type it has
// already derived. A field that cannot be derived makes the type invalid:
// Error returns it, and NewSchema rejects the type.
//
// A configuration given to ObjectOf is recorded as ConfigureType records it,
// and makes the type invalid in the same cases, such as a type already
// derived as the field of another one.
//
// The gql tag of a struct field holds options separated by semicolons:
// name:N sets the GraphQL name, description:D and deprecated:R set the
// description and the deprecation reason, ! and ? make the field non-null or
// nullable, as an option of their own or as a suffix of name:N, noinput and
// nooutput leave the field out of input and of object types, and a tag of "-"
// leaves it out of both. default:V gives inputs a default value, as InputOf
// describes. A backslash before a semicolon makes it part of the value, as in
// description:a\;b.
func ObjectOf[T any](reg *TypeRegistry, config ObjectOfConfig) *Object {
	reg.init()
	t, err := structType[T]()
	if err != nil {
		return invalidObject(reflect.TypeFor[T](), err)
	}
	k := typeKey{t: t}
	configured := config.Description != "" || config.Interfaces != nil || config.IsTypeOf != nil ||
		config.Fields != nil || config.Omit != nil || config.Metadata.values != nil || config.CacheHint != nil || config.Object != nil
	if configured || config.Name != "" && config.Name != reg.name(k) {
		// The error is in the type ObjectOf returns.
		_ = reg.configureObject(t, config)
	}
	if object, ok := reg.objects[t]; ok {
		return object
	}
	return reg.object(t)
}

// invalidObject returns an object that fails with err, named after t: the
// schema skips a type with no name before it checks its error.
func invalidObject(t reflect.Type, err error) *Object {
	// Building the fields resets err, so derivedErr keeps it.
	return &Object{PrivateName: t.String(), err: err, derivedErr: err}
}

// structType returns the struct type T is, or points to.
func structType[T any]() (reflect.Type, error) {
	t, _, err := derefPointers(reflect.TypeFor[T]())
	if err != nil {
		return nil, err
	}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("graphql: a derived type needs a struct type, got %v", t)
	}
	return t, nil
}

// derefPointers returns the type t points to through any number of
// pointers, and whether t is a pointer.
func derefPointers(t reflect.Type) (reflect.Type, bool, error) {
	pointer := false
	var seen map[reflect.Type]bool
	for t.Kind() == reflect.Pointer {
		if seen[t] {
			return nil, false, fmt.Errorf("graphql: %v points to itself", t)
		}
		if seen == nil {
			seen = map[reflect.Type]bool{}
		}
		seen[t] = true
		t, pointer = t.Elem(), true
	}
	return t, pointer, nil
}

// assertDerivedName checks that a derived name is a valid GraphQL name that
// introspection has not reserved.
// checkGQLNames returns an error for the first of fields, selected from t,
// whose gql tag gives a name that a derived field cannot have.
func checkGQLNames(t reflect.Type, fields []structField) error {
	for _, f := range fields {
		if f.options.name == "" {
			continue
		}
		if err := assertDerivedName(f.options.name); err != nil {
			return fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, t, err)
		}
	}
	return nil
}

func assertDerivedName(name string) error {
	if strings.HasPrefix(name, "__") {
		return fmt.Errorf(`name %q must not begin with "__", which is reserved by GraphQL introspection`, name)
	}
	return assertValidName(name)
}

// derived returns the name of the type derived for k, if reg has derived it.
func (reg *TypeRegistry) derived(k typeKey) (string, bool) {
	if k.input {
		if input, ok := reg.inputs[k.inputKey()]; ok {
			return input.Name(), true
		}
		return "", false
	}
	if object, ok := reg.objects[k.t]; ok {
		return object.Name(), true
	}
	return "", false
}

// configured reports whether k has a configuration, and its name.
func (reg *TypeRegistry) configured(k typeKey) (string, bool) {
	if k.input {
		config, ok := reg.inputConfigs[k.inputKey()]
		return config.Name, ok
	}
	config, ok := reg.configs[k.t]
	return config.Name, ok
}

// gives reports whether the configuration of k gives a field named name.
func (reg *TypeRegistry) gives(k typeKey, name string) bool {
	if k.input {
		_, ok := reg.inputConfigs[k.inputKey()].Fields[name]
		return ok
	}
	_, ok := reg.configs[k.t].Fields[name]
	return ok
}

// omits reports whether the configuration of k omits a field named name.
func (reg *TypeRegistry) omits(k typeKey, name string) bool {
	if k.input {
		return slices.Contains(reg.inputConfigs[k.inputKey()].Omit, name)
	}
	return slices.Contains(reg.configs[k.t].Omit, name)
}

// name returns the name of the type derived for k: the one it was derived or
// configured with, else the default name.
func (reg *TypeRegistry) name(k typeKey) string {
	if name, ok := reg.derived(k); ok {
		return name
	}
	if name, _ := reg.configured(k); name != "" {
		return name
	}
	return defaultName(k)
}

// defaultName is the name of the type derived for k without a configured
// name: the name of the Go type, with an Input suffix for an input type
// unless it ends with one, after the operation of an operation's input, as
// in CreateOrderInput.
func defaultName(k typeKey) string {
	name := k.t.Name()
	if k.input && name != "" && !strings.HasSuffix(name, "Input") {
		name += "Input"
	}
	if k.input && name != "" && k.op != 0 {
		name = k.op.String() + name
	}
	return name
}

func (reg *TypeRegistry) configureObject(t reflect.Type, config ObjectOfConfig) error {
	if ready := config.Object; ready != nil {
		k := typeKey{t: t}
		config.Object = nil
		if config.Name != "" || config.Description != "" || config.Interfaces != nil || config.IsTypeOf != nil ||
			config.Fields != nil || config.Omit != nil || config.Metadata.values != nil || config.CacheHint != nil {
			// A ready object gives fields, so the types that promoted the
			// derived ones cannot keep them.
			return reg.refuseWithReaders(k, fmt.Errorf("graphql: %v: a ready Object has its own name, description, fields and the rest; leave the other fields of ObjectOfConfig empty", t))
		}
		if err := ready.Error(); err != nil {
			return reg.refuseWithReaders(k, err)
		}
		// A ready object replaces the fields derived from t.
		return reg.configure(k, ready.Name(), true, true, func() {
			reg.configs[t] = config
			reg.objects[t] = ready
			reg.ready[k] = true
		})
	}
	withFields := len(config.Fields) > 0 || len(config.Omit) > 0
	return reg.configure(typeKey{t: t}, config.Name, withFields, withFields, func() {
		config.Fields = maps.Clone(config.Fields)
		config.Interfaces = slices.Clone(config.Interfaces)
		config.Omit = slices.Clone(config.Omit)
		reg.configs[t] = config
	})
}

// configure records the configuration of k, through record, or refuses it.
// withFields tells whether the configuration gives or omits fields, and
// changesArgs whether the arguments derived for k would differ with it.
func (reg *TypeRegistry) configure(k typeKey, name string, withFields, changesArgs bool, record func()) error {
	if err := reg.refused[k]; err != nil {
		if withFields {
			// The types that read k directly cannot get these fields either.
			return reg.refuseWithReaders(k, err)
		}
		return err
	}
	_, scalar := nullType(k.t)
	scalar = scalar || k.t == timeType
	_, configured := reg.configured(k)
	derivedName, derived := reg.derived(k)
	var refusal error
	switch {
	case configured:
		refusal = fmt.Errorf("graphql: %v is already configured", k)
	case reg.leaves[k.t] != nil:
		refusal = fmt.Errorf("graphql: %v is configured as a scalar or enum", k.t)
	case derived:
		refusal = fmt.Errorf("graphql: %v is already derived as %s; configure it before deriving the types that use it", k, derivedName)
	case scalar:
		refusal = fmt.Errorf("graphql: %v maps to a scalar, not to %s; give the fields that use it in %s.Fields", k, k.kind(), k.configName())
	case isOptionalType(k.t):
		// A field of an Optional maps to the type of its value.
		refusal = fmt.Errorf("graphql: %v maps to the type of its value; configure that type instead", k)
	case len(reg.readers[k]) > 0 && withFields:
		refusal = fmt.Errorf("graphql: the fields of %v are already promoted into %v; configure it before deriving the types that embed it", k, reg.readers[k][0])
	case k.input && reg.argsDerived[k.inputKey()] && changesArgs:
		// The arguments ArgsOf returned have the fields without this
		// configuration, and are the caller's: they cannot be invalidated.
		refusal = fmt.Errorf("graphql: %v is already derived as arguments; configure it before ArgsOf", k)
		_ = reg.refuse(typeKey{t: k.t, input: true, args: true, op: k.op}, refusal)
	}
	if refusal != nil {
		// The types that read k directly cannot get fields given for it, nor
		// any configuration of a scalar type.
		if scalar || withFields {
			return reg.refuseWithReaders(k, refusal)
		}
		return reg.refuse(k, refusal)
	}
	name, err := reg.claimName(k, name)
	if err != nil {
		return reg.refuse(k, err)
	}
	reg.names[name] = k
	record()
	return nil
}

// refuse makes the type derived for k invalid with err, whether it is
// derived yet or not, and so the types derived afterwards that use it, and
// returns err.
func (reg *TypeRegistry) refuse(k typeKey, err error) error {
	switch {
	case k.args:
		// Arguments are not a type: ArgsOf reports the refusal from now on.
	case k.input:
		if input, ok := reg.inputs[k.inputKey()]; ok {
			input.setDerivedError(err)
		}
	default:
		if object, ok := reg.objects[k.t]; ok {
			object.setDerivedError(err)
		}
		// A page, a connection and its edge read the object type of their
		// items.
		for _, wrapper := range []*Object{reg.pages[k.t], reg.connections[k.t], reg.edges[k.t]} {
			if wrapper != nil {
				wrapper.setDerivedError(err)
			}
		}
	}
	if _, ok := reg.refused[k]; !ok {
		reg.refused[k] = err
	}
	return err
}

// refuseWithReaders refuses k and the derived types that read it directly,
// which the configuration of k cannot reach.
func (reg *TypeRegistry) refuseWithReaders(k typeKey, err error) error {
	for _, reader := range reg.readers[k] {
		_ = reg.refuse(reader, err)
	}
	return reg.refuse(k, err)
}

// addReader records that the derived type reader reads k directly.
func (reg *TypeRegistry) addReader(k, reader typeKey) {
	if !slices.Contains(reg.readers[k], reader) {
		reg.readers[k] = append(reg.readers[k], reader)
	}
}

// addReaders records what the derived type k reads directly through the
// fields it derived: the embedded structs they are promoted from, and the
// struct types they map to scalars. It runs once the fields are derived, so
// a failed derivation records nothing, and their types have no cycle.
func (reg *TypeRegistry) addReaders(k typeKey, selected []structField) {
	for _, f := range selected {
		for _, embedded := range f.embedded {
			reg.addReader(typeKey{t: embedded, input: k.input, op: k.op}, k)
		}
		for _, traversed := range reg.valueTypes(f.field.Type) {
			if _, ok := nullType(traversed); ok || traversed == timeType {
				reg.addReader(typeKey{t: traversed, input: k.input, op: k.op}, k)
			}
			reg.addReader(typeKey{t: traversed, leaf: true}, k)
		}
	}
}

// valueTypes returns the Go types a field of type t is mapped through: t, and
// those inside its pointers, lists, Optional and database null types, down to
// the type of its values or to a type configured as a scalar or enum. The
// type is mapped already, so it has no other cycle.
func (reg *TypeRegistry) valueTypes(t reflect.Type) []reflect.Type {
	var types []reflect.Type
	for {
		types = append(types, t)
		if reg.leaves[t] != nil {
			return types
		}
		switch {
		case t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array:
			t = t.Elem()
		case isOptionalType(t):
			t = t.Field(0).Type
		default:
			base, ok := nullType(t)
			if !ok {
				return types
			}
			t = base
		}
	}
}

// claimName returns the name of the type derived for k, which another type
// must not have.
func (reg *TypeRegistry) claimName(k typeKey, name string) (string, error) {
	if name == "" {
		name = defaultName(k)
	}
	if name == "" {
		return "", fmt.Errorf("graphql: %v has no name; give it a named type or a Name in %s", k, k.configName())
	}
	if other, ok := reg.names[name]; ok && other != k {
		return "", fmt.Errorf("graphql: %v and %v both derive a type named %s", other, k, name)
	}
	if err := assertDerivedName(name); err != nil {
		return "", fmt.Errorf("graphql: %v: %w", k, err)
	}
	return name, nil
}

// object derives the object type of a struct type that reg has not derived
// yet, with its configuration if it has one. It registers the type before
// deriving its fields, so that a field of the same type refers to it.
func (reg *TypeRegistry) object(t reflect.Type) *Object {
	k := typeKey{t: t}
	if err := reg.refused[k]; err != nil {
		return invalidObject(t, err)
	}
	if reg.leaves[t] != nil {
		return invalidObject(t, fmt.Errorf("graphql: %v is configured as a scalar or enum, not as an object type", t))
	}
	config := reg.configs[t]
	name, err := reg.claimName(k, config.Name)
	if err != nil {
		return invalidObject(t, err)
	}
	fields := Fields{}
	object := NewObject(ObjectConfig{
		Name:        name,
		Description: config.Description,
		Interfaces:  config.Interfaces,
		IsTypeOf:    config.IsTypeOf,
		Fields:      fields,
		Metadata:    config.Metadata,
		CacheHint:   config.CacheHint,
	})
	reg.objects[t] = object
	reg.names[name] = k

	derived, err := reg.deriveFields(t, config.Fields, config.Omit)
	if err == nil {
		for fieldName, field := range derived {
			fields[fieldName] = field
		}
		for fieldName, field := range config.Fields {
			fields[fieldName] = field
		}
		if len(fields) == 0 {
			err = fmt.Errorf("graphql: %v has no field to derive", t)
		}
	}
	if err != nil {
		object.setDerivedError(err)
	}
	return object
}

// structField is an exported field of a struct type or of the structs it
// embeds, with the index path that reaches it.
type structField struct {
	field   reflect.StructField
	index   []int
	options gqlTag
	name    string
	// throughPointer means an embedded pointer is on the path, so the field
	// has no value when that pointer is nil.
	throughPointer bool
	// embedded holds the embedded struct types on the path, outermost first.
	embedded []reflect.Type
	// key means the field identifies the record, in the input of an
	// operation.
	key bool
}

// selectFields returns the fields that k derives from its struct type: those
// promoted for its role, except those named given or in omit.
func (reg *TypeRegistry) selectFields(k typeKey, given func(string) bool, omit []string) ([]structField, error) {
	structFields, err := promotedFields(k.t, k.input, false)
	if err != nil {
		return nil, err
	}
	if k.op != 0 {
		if structFields, err = reg.operationFields(k, structFields); err != nil {
			return nil, err
		}
	}
	// A name given in a gql tag is checked even when the configuration
	// leaves the field out.
	if err := checkGQLNames(k.t, structFields); err != nil {
		return nil, err
	}
	omitted := map[string]bool{}
	for _, name := range omit {
		if given(name) {
			return nil, fmt.Errorf("graphql: %v both gives and omits the field %s", k, name)
		}
		if !slices.ContainsFunc(structFields, func(f structField) bool { return f.name == name }) {
			return nil, fmt.Errorf("graphql: %v has no field %s to omit", k, name)
		}
		omitted[name] = true
	}
	var selected []structField
	goNames := map[string]string{}
	for _, f := range structFields {
		if given(f.name) || omitted[f.name] {
			continue
		}
		if err := reg.checkPromoted(k, f); err != nil {
			return nil, err
		}
		if err := assertDerivedName(f.name); err != nil {
			return nil, fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, k.t, err)
		}
		if other, ok := goNames[f.name]; ok {
			return nil, fmt.Errorf("graphql: fields %s and %s of %v both have the GraphQL name %s", other, f.field.Name, k.t, f.name)
		}
		goNames[f.name] = f.field.Name
		if f.throughPointer && !f.options.nonNull {
			f.options.nullable = true
		}
		selected = append(selected, f)
	}
	return selected, nil
}

// operationFields returns the fields that the input of k's operation takes
// from fields, by their operation tokens and keys, with the nullability the
// operation gives them: the suffix of the token, else the Go type's, in
// create and update inputs; required for a key in update, patch and delete
// inputs; optional for every other field of a patch, and left out of a
// delete.
func (reg *TypeRegistry) operationFields(k typeKey, fields []structField) ([]structField, error) {
	isKey, err := reg.keys(k, fields)
	if err != nil {
		return nil, err
	}
	var selected []structField
	for _, f := range fields {
		f.key = isKey(f)
		var token opToken
		switch k.op {
		case Create:
			token = f.options.create
		case Update:
			token = f.options.update
			if f.key {
				token = opToken{in: true, suffix: "!"}
				// A client always selects the record.
				f.options.defaultValue = ""
			}
		case Patch:
			token = f.options.update
			switch {
			case f.key:
				token = opToken{in: true, suffix: "!"}
			case token.in:
				token.suffix = "?"
			}
		case Delete:
			token = opToken{}
			if f.key {
				token = opToken{in: true, suffix: "!"}
				f.options.defaultValue = ""
			}
		}
		if !token.in {
			continue
		}
		// The token decides; the field's own ! or ? is for object types and
		// inputs without an operation.
		f.options.nonNull, f.options.nullable = token.suffix == "!", token.suffix == "?"
		selected = append(selected, f)
	}
	return selected, nil
}

// keys returns whether a field of k's struct type is a key: by its key
// option, or by reg.KeyField. It reports a key that KeyField finds with an
// option that contradicts it, and a key option on another field when
// KeyField finds keys, so that a model says its keys one way.
func (reg *TypeRegistry) keys(k typeKey, fields []structField) (func(structField) bool, error) {
	hooked := func(f structField) bool {
		return reg.KeyField != nil && reg.KeyField(k.t, f.field)
	}
	isKey := func(f structField) bool { return f.options.key || hooked(f) }
	if reg.KeyField == nil {
		return isKey, nil
	}
	found := false
	for _, f := range fields {
		if !hooked(f) {
			continue
		}
		found = true
		if f.options.update.in {
			return nil, fmt.Errorf("graphql: field %s of %v is a key by KeyField, so it is in update and patch inputs already; leave out input and update", f.field.Name, k.t)
		}
	}
	// A key that noinput leaves out of inputs is not in this role's fields.
	if outputs, err := promotedFields(k.t, false, false); err == nil {
		for _, f := range outputs {
			if f.options.noInput && hooked(f) {
				return nil, fmt.Errorf("graphql: field %s of %v is a key by KeyField, which noinput leaves out of every input; leave out noinput", f.field.Name, k.t)
			}
		}
	}
	if found {
		for _, f := range fields {
			if f.options.key && !hooked(f) {
				return nil, fmt.Errorf("graphql: field %s of %v has the key option, but KeyField reports other keys of %v; give keys one way", f.field.Name, k.t, k.t)
			}
		}
	}
	return isKey, nil
}

// deriveFields derives the fields of the object type of t, except those
// named in given or in omit.
func (reg *TypeRegistry) deriveFields(t reflect.Type, given Fields, omit []string) (Fields, error) {
	selected, err := reg.selectFields(typeKey{t: t}, func(name string) bool {
		_, ok := given[name]
		return ok
	}, omit)
	if err != nil {
		return nil, err
	}
	fields := Fields{}
	for _, f := range selected {
		output, plan, err := reg.outputType(f.field.Type, f.options)
		if err != nil {
			return nil, fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, t, err)
		}
		resolve := fieldReader(t, f.index, plan)
		fields[f.name] = &Field{
			Type:              output,
			Description:       f.options.description,
			DeprecationReason: f.options.deprecated,
			Resolve:           resolve,
			reader:            codePointer(resolve),
		}
	}
	reg.addReaders(typeKey{t: t}, selected)
	return fields, nil
}

// checkPromoted rejects a field promoted from an embedded struct whose
// configuration gives or omits a field with its name: that configuration
// would not apply to the promoted one, which reads the struct directly.
func (reg *TypeRegistry) checkPromoted(k typeKey, f structField) error {
	for _, embedded := range f.embedded {
		ek := typeKey{t: embedded, input: k.input, op: k.op}
		if err := reg.refused[ek]; err != nil {
			return fmt.Errorf("graphql: field %s of %v is promoted from %v: %w", f.field.Name, k, ek, err)
		}
		if reg.ready[ek] {
			return fmt.Errorf("graphql: field %s of %v is promoted from %v, which is configured with a ready type whose fields may differ; give the field %s in the %s.Fields of %v, omit it, or leave the embedded struct out", f.field.Name, k, ek, f.name, k.configName(), k)
		}
		if reg.gives(ek, f.name) {
			return fmt.Errorf("graphql: field %s of %v is promoted from %v, whose configuration gives the field %s; give it in the %s.Fields of %v too, or leave it out", f.field.Name, k, ek, f.name, k.configName(), k)
		}
		if reg.omits(ek, f.name) {
			return fmt.Errorf("graphql: field %s of %v is promoted from %v, whose configuration omits the field %s; omit it in the %s.Omit of %v too, or give it", f.field.Name, k, ek, f.name, k.configName(), k)
		}
	}
	return nil
}

// promotedFields returns the fields of t and those promoted from the structs
// it embeds, for input or object types, selected by Go name as Go selects
// them: a field hides those with its name deeper down, two fields with one
// name at the same depth hide each other, and a field left out by its tags
// still hides the deeper ones, as do the fields of an embedded struct left
// out or with a name of its own. ObjectOf, InputOf, ArgsOf, ArgsAs and the
// embedded fields option of the default resolver all select fields with it.
// A gql tag that is not in the format of this package is an error, unless
// lenient, where it is ignored.
func promotedFields(t reflect.Type, input, lenient bool) ([]structField, error) {
	type level struct {
		t              reflect.Type
		index          []int
		throughPointer bool
		omitted        bool
		embedded       []reflect.Type
	}
	type candidate struct {
		structField
		published bool
	}
	var result []structField
	taken := map[string]bool{}
	seen := map[reflect.Type]bool{}
	current := []level{{t: t}}
	for len(current) > 0 {
		found := map[string][]candidate{}
		var order []string
		var next []level
		paths := map[reflect.Type]int{}
		for _, l := range current {
			if seen[l.t] {
				continue
			}
			for i := 0; i < l.t.NumField(); i++ {
				field := l.t.Field(i)
				index := append(append([]int(nil), l.index...), i)
				options, err := parseGQLTag(field.Tag.Get("gql"))
				switch {
				case err != nil && lenient:
					options = gqlTag{}
				case err != nil:
					return nil, fmt.Errorf("graphql: field %s of %v: %w", field.Name, l.t, err)
				}
				omitted := l.omitted || options.omitted(field, input)
				embedded, isEmbedded := embeddedStruct(field)
				isFlattened := isEmbedded && !hasOwnName(field, options)
				if isFlattened && options.hasOps() && !lenient {
					return nil, fmt.Errorf("graphql: field %s of %v embeds a struct whose fields are promoted; give the operation tokens to those fields", field.Name, l.t)
				}
				// Two paths to a type at one depth are enough to make its
				// fields ambiguous, so further ones are not walked: a
				// diamond of embedded structs would multiply them.
				if isEmbedded && paths[embedded] < 2 {
					paths[embedded]++
					// The fields of an embedded struct that is not flattened
					// are not published, but they hide others as in Go. ArgsAs
					// cannot allocate an unexported embedded pointer, so an
					// input does not publish the fields behind one.
					unreachable := input && !field.IsExported() && field.Type.Kind() == reflect.Pointer
					next = append(next, level{
						t: embedded, index: index, omitted: omitted || !isFlattened || unreachable,
						throughPointer: l.throughPointer || field.Type.Kind() == reflect.Pointer,
						embedded:       append(slices.Clip(l.embedded), embedded),
					})
				}
				if _, ok := found[field.Name]; !ok {
					order = append(order, field.Name)
				}
				found[field.Name] = append(found[field.Name], candidate{
					structField: structField{field: field, index: index, options: options, throughPointer: l.throughPointer, embedded: l.embedded},
					published:   !omitted && !isFlattened && field.IsExported(),
				})
			}
		}
		for _, name := range order {
			if taken[name] {
				continue
			}
			taken[name] = true
			if candidates := found[name]; len(candidates) == 1 && candidates[0].published {
				f := candidates[0].structField
				f.name = derivedName(f.field, f.options)
				result = append(result, f)
			}
		}
		for _, l := range current {
			seen[l.t] = true
		}
		current = next
	}
	return result, nil
}

// embeddedStruct returns the struct type of an embedded struct field, or of
// an embedded pointer to a struct. An embedded Optional is a field.
func embeddedStruct(field reflect.StructField) (reflect.Type, bool) {
	t := field.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t, field.Anonymous && t.Kind() == reflect.Struct && !isOptionalType(t)
}

// hasOwnName reports whether a field has a name in its gql, graphql or json
// tag, which makes an embedded struct a field instead of promoting its
// fields. A tag of "-" is not a name.
func hasOwnName(field reflect.StructField, options gqlTag) bool {
	for _, name := range []string{options.name, tagName(field, "graphql"), tagName(field, "json")} {
		if name != "" && name != "-" {
			return true
		}
	}
	return false
}

// derivedName is the GraphQL name of a struct field: the name in its gql
// tag, else in its graphql or json tag, else its Go name in lower camel case.
// A tag of "-" is not a name.
func derivedName(field reflect.StructField, options gqlTag) string {
	if options.name != "" {
		// Validated as any name: gql:"name:-" is an error, not a way out.
		return options.name
	}
	for _, name := range []string{tagName(field, "graphql"), tagName(field, "json")} {
		if name != "" && name != "-" {
			return name
		}
	}
	return lowerCamel(field.Name)
}

// lowerCamel lowers the leading upper case letters of a Go name, keeping the
// last one of a run that starts a word: ID is id, URLPath is urlPath.
func lowerCamel(name string) string {
	runes := []rune(name)
	for i := 0; i < len(runes) && unicode.IsUpper(runes[i]); i++ {
		if i > 0 && i+1 < len(runes) && unicode.IsLower(runes[i+1]) {
			break
		}
		runes[i] = unicode.ToLower(runes[i])
	}
	return string(runes)
}

// gqlTag is the parsed gql tag of a struct field.
type gqlTag struct {
	skip        bool
	name        string
	description string
	deprecated  string
	nonNull     bool
	nullable    bool
	noInput     bool
	noOutput    bool
	// defaultValue is the GraphQL literal of the default value of the field
	// in inputs, or "" for none.
	defaultValue string
	// create and update put the field in the inputs of those operations,
	// patch included for update; input gives both. key marks a field that
	// identifies the record.
	create, update opToken
	input          bool
	key            bool
}

// opToken is an operation token of the gql tag: whether the field is in the
// operation's inputs, and its suffix, "!", "?" or none.
type opToken struct {
	in     bool
	suffix string
}

// hasOps reports whether the tag has an operation token.
func (options gqlTag) hasOps() bool {
	return options.create.in || options.update.in || options.key
}

// opTokenNames are the operation tokens of the gql tag.
var opTokenNames = []string{"input", "create", "update", "key"}

// parseOpToken parses part as an operation token: its name, its suffix, and
// whether it is one. A token followed by anything but nothing, ! or ? is an
// error when what follows is punctuation, as in create* or input!!.
func parseOpToken(part string) (name, suffix string, ok bool, err error) {
	for _, name := range opTokenNames {
		rest, found := strings.CutPrefix(part, name)
		if !found {
			continue
		}
		switch {
		case rest == "" || rest == "!" || rest == "?":
			return name, rest, true, nil
		case strings.IndexFunc(rest, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }) < 0:
			return "", "", false, fmt.Errorf("gql tag option %q has an unknown suffix; use %s, %s! or %s?", part, name, name, name)
		}
	}
	return "", "", false, nil
}

// omitted reports whether the tags of field leave it out of input or of
// object types: a gql tag of "-" or with the option of that role, or, without
// a name in the gql tag, a graphql tag of "-" or a json tag of "-" without a
// graphql name. A role option of the gql tag wins over a graphql or json tag
// of "-" for the other role.
func (options gqlTag) omitted(field reflect.StructField, input bool) bool {
	// A name in the gql or graphql tag names the field for GraphQL, so
	// json:"-" hides it from JSON only.
	graphqlName := tagName(field, "graphql")
	dash := options.name == "" && (graphqlName == "-" || graphqlName == "" && tagName(field, "json") == "-")
	if input {
		return options.skip || options.noInput || dash && !options.noOutput
	}
	return options.skip || options.noOutput || dash && !options.noInput
}

// splitTag splits a gql tag into its options at each semicolon that no
// backslash escapes, and turns each escaped one into a semicolon.
func splitTag(tag string) []string {
	if !strings.Contains(tag, `\;`) {
		return strings.Split(tag, ";")
	}
	var parts []string
	var part strings.Builder
	for i := 0; i < len(tag); i++ {
		switch {
		case tag[i] == '\\' && i+1 < len(tag) && tag[i+1] == ';':
			part.WriteByte(';')
			i++
		case tag[i] == ';':
			parts = append(parts, part.String())
			part.Reset()
		default:
			part.WriteByte(tag[i])
		}
	}
	return append(parts, part.String())
}

func parseGQLTag(tag string) (gqlTag, error) {
	var options gqlTag
	var nameSuffix string
	var hasName bool
	var suffixes []string
	// ops holds the operation tokens of the tag, in order.
	var ops []string
	if tag == "-" {
		options.skip = true
		return options, nil
	}
	for _, part := range splitTag(tag) {
		part = strings.TrimSpace(part)
		key, value, hasValue := strings.Cut(part, ":")
		key = strings.TrimSpace(key)
		switch {
		case part == "":
		case hasValue && key == "name":
			options.name = strings.TrimSpace(value)
			// The last name: wins with its suffix. GraphQL names have no ! or
			// ?, so a final one is the suffix.
			nameSuffix, hasName = "", true
			if trimmed, ok := strings.CutSuffix(options.name, "!"); ok {
				options.name, nameSuffix = trimmed, "!"
			} else if trimmed, ok := strings.CutSuffix(options.name, "?"); ok {
				options.name, nameSuffix = trimmed, "?"
			}
		case hasValue && key == "description":
			options.description = strings.TrimSpace(value)
		case hasValue && key == "deprecated":
			options.deprecated = strings.TrimSpace(value)
		case hasValue && key == "default":
			options.defaultValue = strings.TrimSpace(value)
			if options.defaultValue == "" {
				return options, fmt.Errorf("gql tag option default has no value; write a GraphQL value, as default:10")
			}
		case part == "!" || part == "?":
			suffixes = append(suffixes, part)
		case !hasValue && key == "noinput":
			options.noInput = true
		case !hasValue && key == "nooutput":
			options.noOutput = true
		default:
			name, suffix, ok, err := parseOpToken(part)
			if err != nil {
				return options, err
			}
			if !ok {
				return options, fmt.Errorf("unknown gql tag option %q", part)
			}
			if slices.Contains(ops, name) {
				return options, fmt.Errorf("gql tag has %s more than once", name)
			}
			ops = append(ops, name)
			switch name {
			case "key":
				if suffix != "" {
					return options, fmt.Errorf("gql tag option key takes no suffix: a key is always required in update and patch inputs")
				}
				options.key = true
			case "input":
				options.input = true
				options.create = opToken{in: true, suffix: suffix}
				options.update = opToken{in: true, suffix: suffix}
			case "create":
				options.create = opToken{in: true, suffix: suffix}
			case "update":
				options.update = opToken{in: true, suffix: suffix}
			}
		}
	}
	if err := checkOpTokens(options, ops); err != nil {
		return options, err
	}
	if hasName && len(suffixes) > 0 {
		return options, fmt.Errorf("gql tag has %s and a name; put it on the name, as name:%s%s", suffixes[0], options.name, suffixes[0])
	}
	if nameSuffix != "" {
		if strings.HasSuffix(options.name, "!") || strings.HasSuffix(options.name, "?") {
			return options, fmt.Errorf("gql tag has more than one ! or ? on the name")
		}
		if !NameRegExp.MatchString(options.name) {
			// A name such as "" or "-" would fall back to the default one, or
			// flatten an embedded struct, instead of failing as invalid.
			return options, fmt.Errorf("gql tag has %s on %q, which is not a GraphQL name", nameSuffix, options.name)
		}
		suffixes = append(suffixes, nameSuffix)
	}
	if len(suffixes) > 1 {
		return options, fmt.Errorf("gql tag has more than one ! or ?")
	}
	if len(suffixes) == 1 {
		options.nonNull = suffixes[0] == "!"
		options.nullable = suffixes[0] == "?"
	}
	if options.noInput && options.noOutput {
		return options, fmt.Errorf(`gql tag has both noinput and nooutput; leave the field out with gql:"-"`)
	}
	return options, nil
}

// checkOpTokens reports operation tokens of one tag that contradict each
// other or noinput.
func checkOpTokens(options gqlTag, ops []string) error {
	switch {
	case options.input && (slices.Contains(ops, "create") || slices.Contains(ops, "update")):
		return fmt.Errorf("gql tag has input with create or update; write different rules per operation with create and update alone, as create!;update?")
	case options.key && (options.input || slices.Contains(ops, "update")):
		return fmt.Errorf("gql tag has key with input or update; a key is already in update and patch inputs, and create puts it in create inputs too")
	case options.noInput && len(ops) > 0:
		return fmt.Errorf("gql tag has noinput with %s; leave out the operation token or noinput", ops[0])
	}
	return nil
}

// gqlName returns the name in the gql tag of a field, for the default
// resolver: "" when it has none, when the tag is not in the format of this
// package, or when the tags leave the field out of object types.
func gqlName(field reflect.StructField) string {
	tag := field.Tag.Get("gql")
	if !strings.Contains(tag, "name") {
		// The default resolver calls it for every field it looks at.
		return ""
	}
	options, err := parseGQLTag(tag)
	if err != nil || options.omitted(field, false) {
		return ""
	}
	return options.name
}

// readPlan says how a derived field turns its Go value into a result.
type readPlan struct {
	// valuer means the value is a driver.Valuer, such as sql.NullString,
	// whose Value is the result.
	valuer bool
	// convert is the predeclared type that a value of a defined type, such
	// as type Enabled bool, becomes: the scalars serialize only those.
	convert reflect.Type
	// items is the plan for the items of a slice, when they need one.
	items *readPlan
	// optional means the value is an Optional, whose value is the result
	// when it is set, read by the plan inner.
	optional bool
	inner    *readPlan
	// nullValue and nullValid, when nullValue is set, are the index paths of
	// the value and of Valid in a database null type read without Value.
	nullValue []int
	nullValid []int
	// asIs means the value is the result as the field declares it, a pointer
	// or not.
	asIs bool
}

var (
	timeType   = reflect.TypeFor[time.Time]()
	valuerType = reflect.TypeFor[driver.Valuer]()

	predeclaredTypes = map[reflect.Kind]reflect.Type{
		reflect.String:  reflect.TypeFor[string](),
		reflect.Bool:    reflect.TypeFor[bool](),
		reflect.Int:     reflect.TypeFor[int](),
		reflect.Int8:    reflect.TypeFor[int8](),
		reflect.Int16:   reflect.TypeFor[int16](),
		reflect.Int32:   reflect.TypeFor[int32](),
		reflect.Int64:   reflect.TypeFor[int64](),
		reflect.Uint:    reflect.TypeFor[uint](),
		reflect.Uint8:   reflect.TypeFor[uint8](),
		reflect.Uint16:  reflect.TypeFor[uint16](),
		reflect.Uint32:  reflect.TypeFor[uint32](),
		reflect.Uint64:  reflect.TypeFor[uint64](),
		reflect.Float32: reflect.TypeFor[float32](),
		reflect.Float64: reflect.TypeFor[float64](),
	}
)

// scalarOf returns the scalar a Go type of a predeclared kind maps to.
func scalarOf(t reflect.Type) (*Scalar, bool) {
	switch t.Kind() {
	case reflect.String:
		return String, true
	case reflect.Bool:
		return Boolean, true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return Int, true
	case reflect.Float32, reflect.Float64:
		return Float, true
	}
	return nil, false
}

// outputType maps a Go type to a GraphQL output type, applying the
// nullability of the Go type and the flags of the tag.
func (reg *TypeRegistry) outputType(t reflect.Type, options gqlTag) (Output, *readPlan, error) {
	base, nullable, plan, err := reg.baseType(t)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case options.nonNull:
		nullable = false
	case options.nullable:
		nullable = true
	}
	if !nullable {
		return NewNonNull(base), plan, nil
	}
	return base, plan, nil
}

// baseType returns the GraphQL type of a Go type without NonNull, and whether
// the Go type can hold no value: a pointer, a slice or a sql.Null type.
func (reg *TypeRegistry) baseType(t reflect.Type) (Output, bool, *readPlan, error) {
	t, nullable, err := derefPointers(t)
	if err != nil {
		return nil, false, nil, err
	}
	if err := reg.refused[typeKey{t: t}]; err != nil {
		return nil, false, nil, err
	}
	if err := reg.refused[typeKey{t: t, leaf: true}]; err != nil {
		return nil, false, nil, err
	}
	if leaf := reg.leaves[t]; leaf != nil {
		var plan *readPlan
		_, isNull := nullType(t)
		if isNull {
			// A ready scalar of a null type takes the value as declared.
			plan = &readPlan{asIs: true}
		}
		return leaf.(Output), nullable || isNull || t.Kind() == reflect.Slice, plan, nil
	}
	if reg.expanding[t] {
		return nil, false, nil, fmt.Errorf("%v contains itself, so it has no GraphQL type", t)
	}
	if base, ok := nullType(t); ok {
		reg.expanding[t] = true
		output, _, inner, err := reg.baseType(base)
		delete(reg.expanding, t)
		plan := &readPlan{valuer: true}
		// A built-in scalar takes what Value gives, as it always has; an
		// object type or a configured scalar or enum needs the Go value, so
		// it is read through the plan the schema was derived from.
		if err == nil && needsGoValue(output) {
			value, valid, readable := nullFields(t)
			if !readable {
				return nil, false, nil, fmt.Errorf("the value of %v cannot be read for %s, configured for its value; configure %v with a ready Scalar", t, output.Name(), t)
			}
			// Value would convert the value for a database; the scalar or
			// enum configured for its type takes it as it is.
			plan = &readPlan{nullValue: value, nullValid: valid, inner: inner}
		}
		return output, true, plan, err
	}
	if isOptionalType(t) {
		reg.expanding[t] = true
		output, _, inner, err := reg.baseType(t.Field(0).Type)
		delete(reg.expanding, t)
		return output, true, &readPlan{optional: true, inner: inner}, err
	}
	if t == timeType {
		return DateTime, nullable, nil, nil
	}
	if scalar, ok := scalarOf(t); ok {
		var plan *readPlan
		if predeclared := predeclaredTypes[t.Kind()]; t != predeclared {
			plan = &readPlan{convert: predeclared}
		}
		return scalar, nullable, plan, nil
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		reg.expanding[t] = true
		item, itemNullable, itemPlan, err := reg.baseType(t.Elem())
		delete(reg.expanding, t)
		if err != nil {
			return nil, false, nil, err
		}
		// A nil slice in a list reads as null only when the list is read item
		// by item.
		var plan *readPlan
		if _, nested := item.(*List); itemPlan != nil || nested {
			plan = &readPlan{items: itemPlan}
		}
		if !itemNullable {
			item = NewNonNull(item)
		}
		return NewList(item), t.Kind() == reflect.Slice || nullable, plan, nil
	case reflect.Struct:
		object := reg.objects[t]
		if object == nil {
			// An object type ends the expansion of a field's type: its own
			// fields start new ones, and the registry handles its recursion.
			outer := reg.expanding
			reg.expanding = map[reflect.Type]bool{}
			object = reg.object(t)
			reg.expanding = outer
		}
		if err := object.Error(); err != nil {
			return nil, false, nil, err
		}
		if reg.ready[typeKey{t: t}] {
			// The resolvers of a ready object take the value as declared.
			return object, nullable, &readPlan{asIs: true}, nil
		}
		return object, nullable, nil, nil
	}
	return nil, false, nil, fmt.Errorf("no GraphQL type for %v; leave it out with gql:\"-\" or give the field in ObjectOfConfig.Fields", t)
}

// nullFields returns the index paths of the value and of Valid in a database
// null type, also inside a wrapper that embeds one, and whether the value can
// be read; Valid is read as a bool, which needs no export.
func nullFields(t reflect.Type) ([]int, []int, bool) {
	if t.NumField() == 1 {
		value, valid, ok := nullFields(t.Field(0).Type)
		return append([]int{0}, value...), append([]int{0}, valid...), ok && t.Field(0).IsExported()
	}
	valid, _ := t.FieldByName("Valid")
	value := 0
	if valid.Index[0] == 0 {
		value = 1
	}
	return []int{value}, valid.Index, t.Field(value).IsExported()
}

// needsGoValue reports whether the values of output must be the Go values
// its type was derived from, rather than what Value gives for a database:
// every type but the built-in scalars; a list, since Value encodes one.
func needsGoValue(output Output) bool {
	if _, list := output.(*List); list {
		return true
	}
	switch GetNamed(output) {
	case String, Int, Float, Boolean, ID, DateTime:
		return false
	}
	return true
}

// tagHidden reports whether the tags of field leave it out of a role, or are
// invalid: a struct with such a field is derived field by field, so that the
// tags apply, instead of as the database null type it may look like.
func tagHidden(field reflect.StructField) bool {
	options, err := parseGQLTag(field.Tag.Get("gql"))
	return err != nil || options.omitted(field, false) || options.omitted(field, true)
}

// nullType returns the type of the value of a database null type, such as
// string for sql.NullString: a struct with a Valid bool and one other field,
// whose pointer has Scan and that has Value.
func nullType(t reflect.Type) (reflect.Type, bool) {
	if t.Kind() != reflect.Struct || !t.Implements(valuerType) || !reflect.PointerTo(t).Implements(scannerType) {
		return nil, false
	}
	if t.NumField() == 1 && t.Field(0).Anonymous {
		// A wrapper that embeds a null type, as null libraries define them.
		if tagHidden(t.Field(0)) {
			return nil, false
		}
		return nullType(t.Field(0).Type)
	}
	if t.NumField() != 2 || tagHidden(t.Field(0)) || tagHidden(t.Field(1)) {
		return nil, false
	}
	valid, ok := t.FieldByName("Valid")
	if !ok || valid.Type.Kind() != reflect.Bool {
		return nil, false
	}
	// A promoted Valid must come from structs that hold nothing else, so the
	// other field is the value, without doubt.
	holder := t
	for _, i := range valid.Index[:len(valid.Index)-1] {
		holder = holder.Field(i).Type
		if holder.Kind() == reflect.Pointer {
			holder = holder.Elem()
		}
		if holder.NumField() != 1 {
			return nil, false
		}
	}
	// An unexported value stays private, as it would in an object type.
	value := t.Field(1 - valid.Index[0])
	if !value.IsExported() {
		return nil, false
	}
	return value.Type, true
}

// fieldReader returns the resolver of a derived field: it reads the field of
// a source of type t, or a pointer to one, by its index path.
func fieldReader(t reflect.Type, index []int, plan *readPlan) FieldResolveFn {
	return func(p ResolveParams) (interface{}, error) {
		source := reflect.ValueOf(p.Source)
		for source.Kind() == reflect.Pointer && !source.IsNil() {
			source = source.Elem()
		}
		if !source.IsValid() || source.Kind() == reflect.Pointer {
			return nil, nil
		}
		if source.Type() != t {
			return nil, fmt.Errorf("graphql: source is %v, want %v", source.Type(), t)
		}
		field, err := source.FieldByIndexErr(index)
		if err != nil {
			// A nil embedded pointer on the way.
			return nil, nil
		}
		return readValue(field, plan)
	}
}

func readValue(v reflect.Value, plan *readPlan) (interface{}, error) {
	if plan != nil && plan.asIs {
		if v.Kind() == reflect.Pointer && v.IsNil() {
			return nil, nil
		}
		return v.Interface(), nil
	}
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil, nil
		}
		v = v.Elem()
	}
	// A typed nil slice would complete as an empty list instead of null.
	if v.Kind() == reflect.Slice && v.IsNil() {
		return nil, nil
	}
	switch {
	case plan == nil:
		return v.Interface(), nil
	case plan.valuer:
		return v.Interface().(driver.Valuer).Value()
	case plan.convert != nil:
		return v.Convert(plan.convert).Interface(), nil
	case plan.nullValue != nil:
		// A nil embedded pointer on the way reads as null.
		valid, err := v.FieldByIndexErr(plan.nullValid)
		if err != nil || !valid.Bool() {
			return nil, nil
		}
		return readValue(v.FieldByIndex(plan.nullValue), plan.inner)
	case plan.optional:
		got := v.MethodByName("Get").Call(nil)
		if !got[1].Bool() {
			return nil, nil
		}
		return readValue(got[0], plan.inner)
	}
	items := make([]interface{}, v.Len())
	for i := range items {
		item, err := readValue(v.Index(i), plan.items)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}
