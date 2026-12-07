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

// TypeRegistry holds the GraphQL types derived from Go types by ObjectOf, so
// that a Go type used in several places is one GraphQL type and recursive
// types work, and the configurations given to ConfigureType for types not
// derived yet. A registry is meant to be filled while the schema is built; it
// is not safe for concurrent use.
type TypeRegistry struct {
	objects map[reflect.Type]*Object
	names   map[string]reflect.Type
	// configs holds the configurations of the types configured, whether
	// derived yet or not.
	configs map[reflect.Type]ObjectOfConfig
	// refused holds the error of a configuration refused for a type not
	// derived yet, which deriving it returns.
	refused map[reflect.Type]error
	// expanding holds the list and database null types being mapped into
	// one field's type, to reject one that contains itself.
	expanding map[reflect.Type]bool
	// readers holds, for each struct type, the derived types that read it
	// directly, without its object type: those its fields were promoted
	// into, and those with a field it maps to a scalar.
	readers map[reflect.Type][]reflect.Type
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
		reg.names = map[string]reflect.Type{}
		reg.configs = map[reflect.Type]ObjectOfConfig{}
		reg.refused = map[reflect.Type]error{}
		reg.expanding = map[reflect.Type]bool{}
		reg.readers = map[reflect.Type][]reflect.Type{}
	}
}

// ObjectOfConfig configures an object type derived by ObjectOf. Its fields are
// those of ObjectConfig; Fields adds fields to the derived ones, or replaces
// those with the same name.
type ObjectOfConfig struct {
	// Name is the name of the type; the default is the name of the Go type.
	Name        string
	Description string
	Interfaces  []*Interface
	IsTypeOf    IsTypeOfFn
	Fields      Fields
	Metadata    Metadata
}

// ConfigureType records the configuration of the GraphQL type that reg
// derives from the struct type T, or from the struct T points to, so that it
// applies whenever T is derived: by ObjectOf, or as the field of another
// type. A type that other types reach is configured before they are derived.
// A field given for an embedded struct does not apply to the fields promoted
// from it: a type that promotes a field with its name must give that field
// too, or it is invalid.
//
// ConfigureType returns an error if T is not a struct type, if it maps to a
// scalar, such as time.Time and sql.NullString, if reg has already derived or
// configured it, or if its name is invalid or taken by another Go type. The
// refused configuration also makes the type invalid, so that NewSchema
// rejects the types that use it instead of using the type without the
// configuration. The registry keeps a copy of config.Fields and
// config.Interfaces, so changing them afterwards has no effect.
func ConfigureType[T any, C ObjectOfConfig](reg *TypeRegistry, config C) error {
	reg.init()
	t, err := structType[T]()
	if err != nil {
		return err
	}
	return reg.configure(t, ObjectOfConfig(config))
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
// description and the deprecation reason, nonnull and nullable override the
// nullability, and a tag of "-" leaves the field out.
func ObjectOf[T any](reg *TypeRegistry, config ObjectOfConfig) *Object {
	reg.init()
	t, err := structType[T]()
	if err != nil {
		return invalidObject(reflect.TypeFor[T](), err)
	}
	configured := config.Description != "" || config.Interfaces != nil || config.IsTypeOf != nil ||
		config.Fields != nil || config.Metadata.values != nil
	if configured || config.Name != "" && config.Name != reg.name(t) {
		// The error is in the type ObjectOf returns.
		_ = reg.configure(t, config)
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
func assertDerivedName(name string) error {
	if strings.HasPrefix(name, "__") {
		return fmt.Errorf(`name %q must not begin with "__", which is reserved by GraphQL introspection`, name)
	}
	return assertValidName(name)
}

// name returns the name of the type derived from t: the one it was derived
// or configured with, else the name of t.
func (reg *TypeRegistry) name(t reflect.Type) string {
	if object, ok := reg.objects[t]; ok {
		return object.Name()
	}
	if config := reg.configs[t]; config.Name != "" {
		return config.Name
	}
	return t.Name()
}

// configure records the configuration of t, or refuses it.
func (reg *TypeRegistry) configure(t reflect.Type, config ObjectOfConfig) error {
	if err := reg.refused[t]; err != nil {
		return err
	}
	_, scalar := nullType(t)
	scalar = scalar || t == timeType
	_, configured := reg.configs[t]
	object, derived := reg.objects[t]
	var refusal error
	switch {
	case configured:
		refusal = fmt.Errorf("graphql: %v is already configured", t)
	case derived:
		refusal = fmt.Errorf("graphql: %v is already derived as %s; configure it before deriving the types that use it", t, object.Name())
	case scalar:
		refusal = fmt.Errorf("graphql: %v maps to a scalar, not to an object type; give the fields that use it in ObjectOfConfig.Fields", t)
	case len(reg.readers[t]) > 0 && len(config.Fields) > 0:
		refusal = fmt.Errorf("graphql: the fields of %v are already promoted into %v; configure it before deriving the types that embed it", t, reg.readers[t][0])
	}
	if refusal != nil {
		// The types that read t directly cannot get fields given for it, nor
		// any configuration of a scalar type.
		if scalar || len(config.Fields) > 0 {
			return reg.refuseWithReaders(t, refusal)
		}
		return reg.refuse(t, refusal)
	}
	name, err := reg.claimName(t, config.Name)
	if err != nil {
		return reg.refuse(t, err)
	}
	reg.names[name] = t
	config.Fields = maps.Clone(config.Fields)
	config.Interfaces = slices.Clone(config.Interfaces)
	reg.configs[t] = config
	return nil
}

// refuse makes the type derived from t invalid with err, whether it is
// derived yet or not, and so the types derived afterwards that use it, and
// returns err.
func (reg *TypeRegistry) refuse(t reflect.Type, err error) error {
	if object, ok := reg.objects[t]; ok {
		object.err, object.derivedErr = err, err
	}
	if _, ok := reg.refused[t]; !ok {
		reg.refused[t] = err
	}
	return err
}

// refuseWithReaders refuses t and the derived types that read it directly,
// which the configuration of t cannot reach.
func (reg *TypeRegistry) refuseWithReaders(t reflect.Type, err error) error {
	for _, reader := range reg.readers[t] {
		_ = reg.refuse(reader, err)
	}
	return reg.refuse(t, err)
}

// addReader records that the derived type reader reads the struct type t
// directly.
func (reg *TypeRegistry) addReader(t, reader reflect.Type) {
	if !slices.Contains(reg.readers[t], reader) {
		reg.readers[t] = append(reg.readers[t], reader)
	}
}

// scalarStructs returns the struct types that a field of type t maps to a
// scalar: time.Time and database null types, also in lists and in the value
// of a null type.
func scalarStructs(t reflect.Type) []reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = t.Elem()
	}
	if base, ok := nullType(t); ok {
		return append([]reflect.Type{t}, scalarStructs(base)...)
	}
	if t == timeType {
		return []reflect.Type{t}
	}
	return nil
}

// claimName returns the name of the type derived from t, which another Go
// type must not have.
func (reg *TypeRegistry) claimName(t reflect.Type, name string) (string, error) {
	if name == "" {
		name = t.Name()
	}
	if name == "" {
		return "", fmt.Errorf("graphql: %v has no name; give it a named type or a Name in ObjectOfConfig", t)
	}
	if other, ok := reg.names[name]; ok && other != t {
		return "", fmt.Errorf("graphql: %v and %v both derive a type named %s", other, t, name)
	}
	if err := assertDerivedName(name); err != nil {
		return "", fmt.Errorf("graphql: %v: %w", t, err)
	}
	return name, nil
}

// object derives the object type of a struct type that reg has not derived
// yet, with its configuration if it has one. It registers the type before
// deriving its fields, so that a field of the same type refers to it.
func (reg *TypeRegistry) object(t reflect.Type) *Object {
	if err := reg.refused[t]; err != nil {
		return invalidObject(t, err)
	}
	config := reg.configs[t]
	name, err := reg.claimName(t, config.Name)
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
	})
	reg.objects[t] = object
	reg.names[name] = t

	derived, err := reg.deriveFields(t, config.Fields)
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
		object.err, object.derivedErr = err, err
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
}

// deriveFields derives the fields of t, except those named in given.
func (reg *TypeRegistry) deriveFields(t reflect.Type, given Fields) (Fields, error) {
	structFields, err := promotedFields(t)
	if err != nil {
		return nil, err
	}
	fields := Fields{}
	goNames := map[string]string{}
	for _, f := range structFields {
		if _, ok := given[f.name]; ok {
			continue
		}
		for _, embedded := range f.embedded {
			reg.addReader(embedded, t)
		}
		if err := reg.checkPromoted(t, f); err != nil {
			return nil, err
		}
		if err := assertDerivedName(f.name); err != nil {
			return nil, fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, t, err)
		}
		if other, ok := goNames[f.name]; ok {
			return nil, fmt.Errorf("graphql: fields %s and %s of %v both have the GraphQL name %s", other, f.field.Name, t, f.name)
		}
		goNames[f.name] = f.field.Name
		options := f.options
		if f.throughPointer && !options.nonNull {
			options.nullable = true
		}
		output, plan, err := reg.outputType(f.field.Type, options)
		if err != nil {
			return nil, fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, t, err)
		}
		for _, scalar := range scalarStructs(f.field.Type) {
			reg.addReader(scalar, t)
		}
		fields[f.name] = &Field{
			Type:              output,
			Description:       f.options.description,
			DeprecationReason: f.options.deprecated,
			Resolve:           fieldReader(t, f.index, plan),
		}
	}
	return fields, nil
}

// checkPromoted rejects a field promoted from an embedded struct whose
// configuration gives a field with its name: that field would not apply to
// the promoted one, which reads the struct directly.
func (reg *TypeRegistry) checkPromoted(t reflect.Type, f structField) error {
	for _, embedded := range f.embedded {
		if err := reg.refused[embedded]; err != nil {
			return fmt.Errorf("graphql: field %s of %v is promoted from %v: %w", f.field.Name, t, embedded, err)
		}
		if _, ok := reg.configs[embedded].Fields[f.name]; ok {
			return fmt.Errorf("graphql: field %s of %v is promoted from %v, whose configuration gives the field %s; give it in the ObjectOfConfig.Fields of %v too, or leave it out", f.field.Name, t, embedded, f.name, t)
		}
	}
	return nil
}

// promotedFields returns the fields of t and those promoted from the structs
// it embeds, selected by Go name as Go selects them: a field hides those with
// its name deeper down, two fields with one name at the same depth hide each
// other, and a field left out by its tags still hides the deeper ones, as do
// the fields of an embedded struct left out.
func promotedFields(t reflect.Type) ([]structField, error) {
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
		for _, l := range current {
			if seen[l.t] {
				continue
			}
			for i := 0; i < l.t.NumField(); i++ {
				field := l.t.Field(i)
				index := append(append([]int(nil), l.index...), i)
				options, err := parseGQLTag(field.Tag.Get("gql"))
				if err != nil {
					return nil, fmt.Errorf("graphql: field %s of %v: %w", field.Name, l.t, err)
				}
				omitted := l.omitted || options.skip || tagName(field, "graphql") == "-" || tagName(field, "json") == "-"
				embedded, isEmbedded := embeddedStruct(field)
				isFlattened := isEmbedded && !hasOwnName(field, options)
				if isEmbedded {
					// The fields of an embedded struct that is not flattened
					// are not published, but they hide others as in Go.
					next = append(next, level{
						t: embedded, index: index, omitted: omitted || !isFlattened,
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
// an embedded pointer to a struct.
func embeddedStruct(field reflect.StructField) (reflect.Type, bool) {
	t := field.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t, field.Anonymous && t.Kind() == reflect.Struct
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
func derivedName(field reflect.StructField, options gqlTag) string {
	for _, name := range []string{options.name, tagName(field, "graphql"), tagName(field, "json")} {
		if name != "" {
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
}

func parseGQLTag(tag string) (gqlTag, error) {
	var options gqlTag
	if tag == "-" {
		options.skip = true
		return options, nil
	}
	for _, part := range strings.Split(tag, ";") {
		part = strings.TrimSpace(part)
		key, value, hasValue := strings.Cut(part, ":")
		key = strings.TrimSpace(key)
		switch {
		case part == "":
		case hasValue && key == "name":
			options.name = strings.TrimSpace(value)
		case hasValue && key == "description":
			options.description = strings.TrimSpace(value)
		case hasValue && key == "deprecated":
			options.deprecated = strings.TrimSpace(value)
		case !hasValue && key == "nonnull":
			options.nonNull = true
		case !hasValue && key == "nullable":
			options.nullable = true
		default:
			return options, fmt.Errorf("unknown gql tag option %q", part)
		}
	}
	if options.nonNull && options.nullable {
		return options, fmt.Errorf("gql tag has both nonnull and nullable")
	}
	return options, nil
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
	if err := reg.refused[t]; err != nil {
		return nil, false, nil, err
	}
	if reg.expanding[t] {
		return nil, false, nil, fmt.Errorf("%v contains itself, so it has no GraphQL type", t)
	}
	if base, ok := nullType(t); ok {
		reg.expanding[t] = true
		output, _, _, err := reg.baseType(base)
		delete(reg.expanding, t)
		return output, true, &readPlan{valuer: true}, err
	}
	if t == timeType {
		return DateTime, nullable, nil, nil
	}
	var plan *readPlan
	if predeclared, ok := predeclaredTypes[t.Kind()]; ok && t != predeclared {
		plan = &readPlan{convert: predeclared}
	}
	switch t.Kind() {
	case reflect.String:
		return String, nullable, plan, nil
	case reflect.Bool:
		return Boolean, nullable, plan, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return Int, nullable, plan, nil
	case reflect.Float32, reflect.Float64:
		return Float, nullable, plan, nil
	case reflect.Slice, reflect.Array:
		reg.expanding[t] = true
		item, itemNullable, itemPlan, err := reg.baseType(t.Elem())
		delete(reg.expanding, t)
		if err != nil {
			return nil, false, nil, err
		}
		// A nil slice in a list reads as null only when the list is read item
		// by item.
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
		if object.err != nil {
			return nil, false, nil, object.err
		}
		return object, nullable, nil, nil
	}
	return nil, false, nil, fmt.Errorf("no GraphQL type for %v; leave it out with gql:\"-\" or give the field in ObjectOfConfig.Fields", t)
}

// nullType returns the type of the value of a database null type, such as
// string for sql.NullString: a struct with a Valid bool and one other field,
// whose pointer has Scan and that has Value.
func nullType(t reflect.Type) (reflect.Type, bool) {
	if t.Kind() != reflect.Struct || t.NumField() != 2 || !t.Implements(valuerType) || !reflect.PointerTo(t).Implements(scannerType) {
		return nil, false
	}
	valid, ok := t.FieldByName("Valid")
	if !ok || valid.Type.Kind() != reflect.Bool {
		return nil, false
	}
	other := t.Field(0)
	if other.Name == "Valid" {
		other = t.Field(1)
	}
	return other.Type, true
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
