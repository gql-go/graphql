package graphql

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/gql-go/graphql/language/ast"
)

// Type interface for all of the possible kinds of GraphQL types
type Type interface {
	Name() string
	Description() string
	String() string
	Error() error
}

var _ Type = (*Scalar)(nil)
var _ Type = (*Object)(nil)
var _ Type = (*Interface)(nil)
var _ Type = (*Union)(nil)
var _ Type = (*Enum)(nil)
var _ Type = (*InputObject)(nil)
var _ Type = (*List)(nil)
var _ Type = (*NonNull)(nil)
var _ Type = (*Argument)(nil)

// Input interface for types that may be used as input types for arguments and directives.
type Input interface {
	Name() string
	Description() string
	String() string
	Error() error
}

var _ Input = (*Scalar)(nil)
var _ Input = (*Enum)(nil)
var _ Input = (*InputObject)(nil)
var _ Input = (*List)(nil)
var _ Input = (*NonNull)(nil)

// IsInputType determines if given type is a GraphQLInputType
func IsInputType(ttype Type) bool {
	switch GetNamed(ttype).(type) {
	case *Scalar, *Enum, *InputObject:
		return true
	default:
		return false
	}
}

// IsOutputType determines if given type is a GraphQLOutputType
func IsOutputType(ttype Type) bool {
	switch GetNamed(ttype).(type) {
	case *Scalar, *Object, *Interface, *Union, *Enum:
		return true
	default:
		return false
	}
}

// Leaf interface for types that may be leaf values
type Leaf interface {
	Name() string
	Description() string
	String() string
	Error() error
	Serialize(value interface{}) interface{}
}

var _ Leaf = (*Scalar)(nil)
var _ Leaf = (*Enum)(nil)

// IsLeafType determines if given type is a leaf value
func IsLeafType(ttype Type) bool {
	switch GetNamed(ttype).(type) {
	case *Scalar, *Enum:
		return true
	default:
		return false
	}
}

// Output interface for types that may be used as output types as the result of fields.
type Output interface {
	Name() string
	Description() string
	String() string
	Error() error
}

var _ Output = (*Scalar)(nil)
var _ Output = (*Object)(nil)
var _ Output = (*Interface)(nil)
var _ Output = (*Union)(nil)
var _ Output = (*Enum)(nil)
var _ Output = (*List)(nil)
var _ Output = (*NonNull)(nil)

// Composite interface for types that may describe the parent context of a selection set.
type Composite interface {
	Name() string
	Description() string
	String() string
	Error() error
}

var _ Composite = (*Object)(nil)
var _ Composite = (*Interface)(nil)
var _ Composite = (*Union)(nil)

// IsCompositeType determines if given type is a GraphQLComposite type
func IsCompositeType(ttype interface{}) bool {
	switch ttype.(type) {
	case *Object, *Interface, *Union:
		return true
	default:
		return false
	}
}

// Abstract interface for types that may describe the parent context of a selection set.
type Abstract interface {
	Name() string
}

var _ Abstract = (*Interface)(nil)
var _ Abstract = (*Union)(nil)

func IsAbstractType(ttype interface{}) bool {
	switch ttype.(type) {
	case *Interface, *Union:
		return true
	default:
		return false
	}
}

// Nullable interface for types that can accept null as a value.
type Nullable interface {
}

var _ Nullable = (*Scalar)(nil)
var _ Nullable = (*Object)(nil)
var _ Nullable = (*Interface)(nil)
var _ Nullable = (*Union)(nil)
var _ Nullable = (*Enum)(nil)
var _ Nullable = (*InputObject)(nil)
var _ Nullable = (*List)(nil)

// GetNullable returns the Nullable type of the given GraphQL type
func GetNullable(ttype Type) Nullable {
	if ttype, ok := ttype.(*NonNull); ok {
		return ttype.OfType
	}
	return ttype
}

// Named interface for types that do not include modifiers like List or NonNull.
type Named interface {
	String() string
}

var _ Named = (*Scalar)(nil)
var _ Named = (*Object)(nil)
var _ Named = (*Interface)(nil)
var _ Named = (*Union)(nil)
var _ Named = (*Enum)(nil)
var _ Named = (*InputObject)(nil)

// GetNamed returns the Named type of the given GraphQL type
func GetNamed(ttype Type) Named {
	unmodifiedType := ttype
	for {
		switch typ := unmodifiedType.(type) {
		case *List:
			if typ == nil {
				return nil
			}
			unmodifiedType = typ.OfType
		case *NonNull:
			if typ == nil {
				return nil
			}
			unmodifiedType = typ.OfType
		default:
			return unmodifiedType
		}
	}
}

// Scalar Type Definition
//
// The leaf values of any request and input values to arguments are
// Scalars (or Enums) and are defined with a name and a series of functions
// used to parse input from ast or variables and to ensure validity.
//
// Example:
//
//	var OddType = new Scalar({
//	  name: 'Odd',
//	  serialize(value) {
//	    return value % 2 === 1 ? value : null;
//	  }
//	});
type Scalar struct {
	PrivateName        string `json:"name"`
	PrivateDescription string `json:"description"`

	scalarConfig ScalarConfig
	err          error

	// plain is set for the scalars of the library whose values can be
	// complete before they are serialized.
	plain plainKind
}

// SerializeFn is a function type for serializing a GraphQLScalar type value
type SerializeFn func(value interface{}) interface{}

// ParseValueFn is a function type for parsing the value of a GraphQLScalar type
type ParseValueFn func(value interface{}) interface{}

// ParseLiteralFn is a function type for parsing the literal value of a GraphQLScalar type
type ParseLiteralFn func(valueAST ast.Value) interface{}

// ScalarConfig options for creating a new GraphQLScalar
type ScalarConfig struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Serialize    SerializeFn
	ParseValue   ParseValueFn
	ParseLiteral ParseLiteralFn

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// SpecifiedByURL is the URL of a specification of the scalar's data
	// format, behaviour and serialization, which introspection reports in
	// __Type.specifiedByURL; empty means none.
	SpecifiedByURL string `json:"specifiedByURL"`
}

// NewScalar creates a new GraphQLScalar
func NewScalar(config ScalarConfig) *Scalar {
	st := &Scalar{}
	err := invariant(config.Name != "", "Type must be named.")
	if err != nil {
		st.err = err
		return st
	}

	err = assertValidName(config.Name)
	if err != nil {
		st.err = err
		return st
	}

	st.PrivateName = config.Name
	st.PrivateDescription = config.Description

	err = invariantf(
		config.Serialize != nil,
		`%v must provide "serialize" function. If this custom Scalar is `+
			`also used as an input type, ensure "parseValue" and "parseLiteral" `+
			`functions are also provided.`, st,
	)
	if err != nil {
		st.err = err
		return st
	}
	if config.ParseValue != nil || config.ParseLiteral != nil {
		err = invariantf(
			config.ParseValue != nil && config.ParseLiteral != nil,
			`%v must provide both "parseValue" and "parseLiteral" functions.`, st,
		)
		if err != nil {
			st.err = err
			return st
		}
	}

	st.scalarConfig = config
	return st
}
func (st *Scalar) Serialize(value interface{}) interface{} {
	if st.scalarConfig.Serialize == nil {
		return value
	}
	return st.scalarConfig.Serialize(value)
}
func (st *Scalar) ParseValue(value interface{}) interface{} {
	if st.scalarConfig.ParseValue == nil {
		return value
	}
	return st.scalarConfig.ParseValue(value)
}
func (st *Scalar) ParseLiteral(valueAST ast.Value) interface{} {
	if st.scalarConfig.ParseLiteral == nil {
		return nil
	}
	return st.scalarConfig.ParseLiteral(valueAST)
}
func (st *Scalar) Name() string {
	return st.PrivateName
}
func (st *Scalar) Description() string {
	return st.PrivateDescription

}

// Metadata returns the metadata given in the Scalar's config.
func (st *Scalar) Metadata() Metadata {
	return st.scalarConfig.Metadata
}

// SpecifiedByURL returns ScalarConfig.SpecifiedByURL, or "" when the scalar
// has none.
func (st *Scalar) SpecifiedByURL() string {
	return st.scalarConfig.SpecifiedByURL
}
func (st *Scalar) String() string {
	return st.PrivateName
}
func (st *Scalar) Error() error {
	return st.err
}

// Object is a named GraphQL type with fields. A [FieldsThunk] lets a field
// refer back to the same object or to a mutually recursive object.
type Object struct {
	PrivateName        string `json:"name"`
	PrivateDescription string `json:"description"`
	IsTypeOf           IsTypeOfFn

	typeConfig ObjectConfig
	fields     fieldsCache[FieldDefinitionMap]
	// additions holds the fields added to a FieldsThunk, guarded by the
	// lock of fields. It is a pointer so that the type stays comparable.
	additions *thunkAdditions[Fields, *Field]
	// interfaces holds the defined interfaces, published as the fields are,
	// since several schemas may define them at once.
	interfaces atomic.Pointer[[]*Interface]
	// Interim alternative to throwing an error during schema definition at run-time
	err error
	// derivedErr is an error of ObjectOf or of the interfaces, which
	// building the fields and interfaces must not clear.
	derivedErr error
}

// IsTypeOfParams Params for IsTypeOfFn()
type IsTypeOfParams struct {
	// Value that needs to be resolve.
	// Use this to decide which GraphQLObject this value maps to.
	Value interface{}

	// Info is a collection of information about the current execution state.
	Info ResolveInfo

	// Context argument is a context value that is provided to every resolve function within an execution.
	// It is commonly
	// used to represent an authenticated user, or request-specific caches.
	Context context.Context
}

type IsTypeOfFn func(p IsTypeOfParams) bool

type InterfacesThunk func() []*Interface

type ObjectConfig struct {
	Name        string      `json:"name"`
	Interfaces  interface{} `json:"interfaces"`
	Fields      interface{} `json:"fields"`
	IsTypeOf    IsTypeOfFn  `json:"isTypeOf"`
	Description string      `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// CacheHint is the cache hint of the fields of the object that have
	// none of their own, for a ResponseCache. Nil gives them no hint.
	CacheHint *CacheHint `json:"-"`

	// AllowThunkFieldAdditions makes AddFieldConfig add fields to an object
	// whose Fields is a FieldsThunk, instead of ignoring them. The thunk
	// still runs when the fields are first read, and not again for later
	// additions; the map it returns is not changed.
	AllowThunkFieldAdditions bool `json:"-"`
}

type FieldsThunk func() Fields

func NewObject(config ObjectConfig) *Object {
	objectType := &Object{}

	err := invariant(config.Name != "", "Type must be named.")
	if err != nil {
		objectType.err = err
		return objectType
	}
	err = assertValidName(config.Name)
	if err != nil {
		objectType.err = err
		return objectType
	}

	objectType.PrivateName = config.Name
	objectType.PrivateDescription = config.Description
	objectType.IsTypeOf = config.IsTypeOf
	objectType.typeConfig = config

	return objectType
}

// ensureCache ensures that both fields and interfaces have been initialized properly,
// to prevent races.
func (gt *Object) ensureCache() {
	gt.Fields()
	gt.Interfaces()
}
func (gt *Object) AddFieldConfig(fieldName string, fieldConfig *Field) {
	if fieldName == "" || fieldConfig == nil {
		return
	}
	switch fields := gt.typeConfig.Fields.(type) {
	case Fields:
		if gt.fields.rejectAddition(&gt.err, &gt.derivedErr, fieldName, fieldPositionError(gt.PrivateName, fieldName, fieldConfig)) {
			return
		}
		gt.fields.change(func() { fields[fieldName] = fieldConfig })
	case FieldsThunk:
		if gt.typeConfig.AllowThunkFieldAdditions {
			if gt.fields.rejectAddition(&gt.err, &gt.derivedErr, fieldName, fieldPositionError(gt.PrivateName, fieldName, fieldConfig)) {
				return
			}
			gt.fields.change(func() { addThunkField(&gt.additions, fieldName, fieldConfig) })
		}
	}
}
func (gt *Object) Name() string {
	return gt.PrivateName
}
func (gt *Object) Description() string {
	return gt.PrivateDescription
}

// Metadata returns the metadata given in the Object's config.
func (gt *Object) Metadata() Metadata {
	return gt.typeConfig.Metadata
}

// CacheHint returns the cache hint given in the Object's config.
func (gt *Object) CacheHint() *CacheHint {
	return gt.typeConfig.CacheHint
}
func (gt *Object) String() string {
	return gt.PrivateName
}
func (gt *Object) Fields() FieldDefinitionMap {
	return gt.fields.getSettled(gt.typeConfig.Fields, &gt.err, &gt.derivedErr, func(config interface{}) (FieldDefinitionMap, bool, func(definitionOutcome), error) {
		if thunk, ok := config.(FieldsThunk); ok && gt.typeConfig.AllowThunkFieldAdditions {
			config, settle := withThunkAdditions(&gt.fields, &gt.additions, thunk)
			fields, err := defineFieldMap(gt, config)
			return fields, true, settle, err
		}
		fields, err := defineFieldMap(gt, configuredFields(config))
		return fields, true, nil, err
	})
}

// thunkAdditions holds the fields that AddFieldConfig adds to a type whose
// fields are a thunk, and the thunk's result once a definition from it is
// kept, so that later additions do not run the thunk again.
type thunkAdditions[M ~map[string]V, V any] struct {
	added  M
	result M
	ran    bool
}

// addThunkField records the field name with config in *ap, which it
// allocates when it is nil.
func addThunkField[M ~map[string]V, V any](ap **thunkAdditions[M, V], name string, config V) {
	if *ap == nil {
		*ap = &thunkAdditions[M, V]{}
	}
	if (*ap).added == nil {
		(*ap).added = make(M)
	}
	(*ap).added[name] = config
}

// withThunkAdditions returns the fields of thunk with the additions of *ap,
// which the lock of c guards, in a new map, and the settle function of the
// definition made from them. The thunk runs without the lock held, since it
// may read or add to the fields of the same type. Its result is recorded for
// later definitions when the definition is published, so that they match the
// fields callers read, or when the config changed meanwhile and no result is
// recorded yet, so that the next definition does not run the thunk again.
func withThunkAdditions[M ~map[string]V, V any, R any](c *fieldsCache[R], ap **thunkAdditions[M, V], thunk func() M) (M, func(definitionOutcome)) {
	c.configMu.Lock()
	if *ap == nil {
		*ap = &thunkAdditions[M, V]{}
	}
	a := *ap
	result, ran, added := a.result, a.ran, maps.Clone(a.added)
	c.configMu.Unlock()
	var settle func(definitionOutcome)
	if !ran {
		result = thunk()
		settle = func(outcome definitionOutcome) {
			if outcome == definitionPublished || (outcome == definitionStale && !a.ran) {
				a.result, a.ran = result, true
			}
		}
	}
	if len(added) == 0 {
		return result, settle
	}
	merged := make(M, len(result)+len(added))
	maps.Copy(merged, result)
	maps.Copy(merged, added)
	return merged, settle
}

// setDerivedError records an error of ObjectOf, which defining the fields
// and interfaces does not clear.
func (gt *Object) setDerivedError(err error) {
	gt.fields.setDerivedError(&gt.err, &gt.derivedErr, err)
}

// fieldsCache holds the fields of a type, defined from its config the first
// time they are read and again after AddFieldConfig changes the config.
// Requests read the defined fields without locking. Defining runs the
// application's code, such as thunks, which may call AddFieldConfig or read
// the fields of the same type; so it runs on a copy of the config, without
// holding a lock, and its result is kept only if the config did not change
// meanwhile. Callers that find no fields define them each, and the last
// result kept is the one later calls read, as when a thunk reads its own
// type's fields and the outer definition completes after the nested one.
// The type's error is read and written under the same lock, which is never
// held while the application's code runs, so that Error can take it.
type fieldsCache[M any] struct {
	// configMu guards the config map, version, defined fields and the
	// type's errors.
	configMu sync.Mutex
	version  uint64
	defined  atomic.Pointer[M]
	// kept records that a definition has been kept: from then on every
	// definition is, as a type that has been defined keeps its fields.
	kept bool
	// rejected holds the errors of the fields that AddFieldConfig left out,
	// by field name. It is a pointer so that the types stay comparable.
	rejected *fieldRejections
	// lastErr is the error that defining the fields last
	// recorded, so that clearing a rejection can restore it.
	lastErr error
}

// fieldRejections holds the errors of the fields that AddFieldConfig left
// out, by field name, and the names in the order they were rejected.
type fieldRejections struct {
	names []string
	errs  map[string]error
}

// persistentError returns the error of the type that defining the fields
// does not clear: *derivedp, else the error of the first field that is still
// rejected, else nil. The caller holds configMu.
func (c *fieldsCache[M]) persistentError(derivedp *error) error {
	if derivedp != nil && *derivedp != nil {
		return *derivedp
	}
	if c.rejected != nil && len(c.rejected.names) > 0 {
		return c.rejected.errs[c.rejected.names[0]]
	}
	return nil
}

// get returns the defined fields, first defining them with define from a
// copy of config when they are not. define returns the error of the type
// that the fields make, recorded in *errp with them, unless *derivedp, read
// then, holds an error that defining does not clear; and whether to keep its
// fields for later calls. A definition from a config that changed meanwhile
// records neither.
func (c *fieldsCache[M]) get(config interface{}, errp, derivedp *error, define func(config interface{}) (M, error, bool)) M {
	return c.getSettled(config, errp, derivedp, func(config interface{}) (M, bool, func(definitionOutcome), error) {
		fields, err, keep := define(config)
		return fields, keep, nil, err
	})
}

// definitionOutcome tells the settle function of a definition what became
// of it.
type definitionOutcome int

const (
	// definitionPublished means the definition is kept for later calls.
	definitionPublished definitionOutcome = iota + 1
	// definitionStale means the config changed while the definition ran.
	definitionStale
	// definitionDiscarded means the definition failed and is not kept.
	definitionDiscarded
)

// getSettled is get with a define that also returns a settle function,
// which, when not nil, is called with the lock held once get knows what
// becomes of the definition.
func (c *fieldsCache[M]) getSettled(config interface{}, errp, derivedp *error, define func(config interface{}) (M, bool, func(definitionOutcome), error)) M {
	if fields := c.defined.Load(); fields != nil {
		return *fields
	}
	c.configMu.Lock()
	config = copyFieldsConfig(config)
	version := c.version
	c.configMu.Unlock()
	fields, keep, settle, err := define(config)
	c.configMu.Lock()
	defer c.configMu.Unlock()
	outcome := definitionStale
	if version == c.version {
		c.lastErr = err
		if persistent := c.persistentError(derivedp); persistent != nil {
			err = persistent
		}
		*errp = err
		outcome = definitionDiscarded
		if keep || c.kept {
			c.defined.Store(&fields)
			c.kept = true
			outcome = definitionPublished
		}
	}
	if settle != nil {
		settle(outcome)
	}
	return fields
}

// setDerivedError sets *errp and *derivedp, the errors of a derived type, to
// err at once.
func (c *fieldsCache[M]) setDerivedError(errp, derivedp *error, err error) {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	*errp, *derivedp = err, err
}

// publishInterfaces stores interfaces in *published and records err, when
// not nil, in *errp and *derivedp, as an error that defining the fields does
// not clear, unless *derivedp already holds one, such as an error of
// ObjectOf. It returns the interfaces stored. Concurrent callers may each
// define the interfaces; the first to publish wins, so that the list and its
// error always come from the same definition.
func (c *fieldsCache[M]) publishInterfaces(published *atomic.Pointer[[]*Interface], errp, derivedp *error, interfaces []*Interface, err error) []*Interface {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	if stored := published.Load(); stored != nil {
		return *stored
	}
	if err != nil && *derivedp == nil {
		*errp, *derivedp = err, err
	}
	published.Store(&interfaces)
	return interfaces
}

// rejectAddition reports whether err, the error of the field name that
// AddFieldConfig is adding, is not nil. It then records err for name, so
// that Error, NewSchema and AppendType report it, until a valid field with
// the same name replaces it; a nil err clears the error recorded for name.
func (c *fieldsCache[M]) rejectAddition(errp, derivedp *error, name string, err error) bool {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	if err == nil {
		if c.rejected == nil {
			return false
		}
		if _, ok := c.rejected.errs[name]; !ok {
			return false
		}
		delete(c.rejected.errs, name)
		c.rejected.names = slices.DeleteFunc(c.rejected.names, func(n string) bool { return n == name })
		// The error of the type falls back to the one that defining the
		// fields last recorded.
		*errp = c.persistentError(derivedp)
		if *errp == nil {
			*errp = c.lastErr
		}
		return false
	}
	if c.rejected == nil {
		c.rejected = &fieldRejections{errs: map[string]error{}}
	}
	if _, ok := c.rejected.errs[name]; !ok {
		c.rejected.names = append(c.rejected.names, name)
	}
	c.rejected.errs[name] = err
	*errp = c.persistentError(derivedp)
	return true
}

// readError returns *errp, an error of the type.
func (c *fieldsCache[M]) readError(errp *error) error {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	return *errp
}

// setError sets *errp, an error of the type, to err.
func (c *fieldsCache[M]) setError(errp *error, err error) {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	*errp = err
}

// fieldChanges counts the changes of the fields of every type, so that a plan
// made before one is known to be old. It counts those of other schemas too,
// which only costs planning again.
var fieldChanges atomic.Uint64

// change runs update, which changes the config, and drops the defined
// fields, so that the next read defines them again.
func (c *fieldsCache[M]) change(update func()) {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	update()
	c.version++
	c.defined.Store(nil)
	fieldChanges.Add(1)
}

// copyFieldsConfig returns a copy of a fields config that is a map, which
// AddFieldConfig changes, and the config itself otherwise.
func copyFieldsConfig(config interface{}) interface{} {
	switch fields := config.(type) {
	case Fields:
		return maps.Clone(fields)
	case InputObjectConfigFieldMap:
		return maps.Clone(fields)
	}
	return config
}

// configuredFields returns the fields of an Object or Interface config.
func configuredFields(config interface{}) Fields {
	switch fields := config.(type) {
	case Fields:
		return fields
	case FieldsThunk:
		return fields()
	}
	return nil
}

func (gt *Object) Interfaces() []*Interface {
	if interfaces := gt.interfaces.Load(); interfaces != nil {
		return *interfaces
	}

	var configInterfaces []*Interface
	switch iface := gt.typeConfig.Interfaces.(type) {
	case InterfacesThunk:
		configInterfaces = iface()
	case []*Interface:
		configInterfaces = iface
	case nil:
	default:
		//nolint:staticcheck // ST1005: the message is inherited and callers may match it.
		gt.fields.publishInterfaces(&gt.interfaces, &gt.err, &gt.derivedErr, nil, fmt.Errorf("Unknown Object.Interfaces type: %T", gt.typeConfig.Interfaces))
		return nil
	}

	interfaces, err := defineInterfaces(gt, configInterfaces)
	return gt.fields.publishInterfaces(&gt.interfaces, &gt.err, &gt.derivedErr, interfaces, err)
}

func (gt *Object) Error() error {
	return gt.fields.readError(&gt.err)
}

func defineInterfaces(ttype *Object, interfaces []*Interface) ([]*Interface, error) {
	ifaces := []*Interface{}

	if len(interfaces) == 0 {
		return ifaces, nil
	}
	for _, iface := range interfaces {
		err := invariantf(
			iface != nil,
			`%v may only implement Interface types, it cannot implement: %v.`, ttype, iface,
		)
		if err != nil {
			return ifaces, err
		}
		if iface.ResolveType != nil {
			err = invariantf(
				iface.ResolveType != nil,
				`Interface Type %v does not provide a "resolveType" function `+
					`and implementing Type %v does not provide a "isTypeOf" `+
					`function. There is no way to resolve this implementing type `+
					`during execution.`, iface, ttype,
			)
		}
		ifaces = append(ifaces, iface)
	}

	return ifaces, nil
}

func defineFieldMap(ttype Named, fieldMap Fields) (FieldDefinitionMap, error) {
	resultFieldMap := FieldDefinitionMap{}

	err := invariantf(
		len(fieldMap) > 0,
		`%v fields must be an object with field names as keys or a function which return such an object.`, ttype,
	)
	if err != nil {
		return resultFieldMap, err
	}

	// Sorted, so that the first invalid field reported does not depend on map
	// iteration.
	for _, fieldName := range slices.Sorted(maps.Keys(fieldMap)) {
		field := fieldMap[fieldName]
		if field == nil {
			continue
		}
		err = invariantf(
			!isNilValue(field.Type),
			`%v.%v field type must be Output Type but got: %v.`, ttype, fieldName, field.Type,
		)
		if err != nil {
			return resultFieldMap, err
		}
		if field.Type.Error() != nil {
			return resultFieldMap, field.Type.Error()
		}
		if err = assertValidName(fieldName); err != nil {
			return resultFieldMap, err
		}
		if field.Resolve != nil && field.BatchResolve != nil {
			return resultFieldMap, fmt.Errorf("%v.%v has both Resolve and BatchResolve; a field has one or the other", ttype, fieldName)
		}
		fieldDef := &FieldDefinition{
			Name:              fieldName,
			Description:       field.Description,
			Metadata:          field.Metadata,
			CacheHint:         field.CacheHint,
			Concurrency:       field.Concurrency,
			BatchResolve:      field.BatchResolve,
			MaxBatch:          field.MaxBatch,
			Type:              field.Type,
			Resolve:           field.Resolve,
			Subscribe:         field.Subscribe,
			DeprecationReason: field.DeprecationReason,
			sdlDeprecation:    field.sdlDeprecation,
			cacheTransparent:  field.cacheTransparent,
			reader:            field.reader,
		}

		fieldDef.Args = []*Argument{}
		// Sorted, so that the arguments and the first invalid one reported
		// do not depend on map iteration.
		for _, argName := range slices.Sorted(maps.Keys(field.Args)) {
			arg := field.Args[argName]
			if err = assertValidName(argName); err != nil {
				return resultFieldMap, err
			}
			if err = invariantf(
				arg != nil,
				`%v.%v args must be an object with argument names as keys.`, ttype, fieldName,
			); err != nil {
				return resultFieldMap, err
			}
			if err = invariantf(
				arg.Type != nil,
				`%v.%v(%v:) argument type must be Input Type but got: %v.`, ttype, fieldName, argName, arg.Type,
			); err != nil {
				return resultFieldMap, err
			}
			fieldArg := &Argument{
				PrivateName:        argName,
				PrivateDescription: arg.Description,
				Metadata:           arg.Metadata,
				Type:               arg.Type,
				DefaultValue:       arg.DefaultValue,
				hasNullDefault:     arg.hasNullDefault,
				DeprecationReason:  arg.DeprecationReason,
				sdlDeprecation:     arg.sdlDeprecation,
			}
			fieldDef.Args = append(fieldDef.Args, fieldArg)
		}
		if field.check != nil {
			if err = field.check(ttype, fieldName, fieldDef.Args); err != nil {
				return resultFieldMap, err
			}
		}
		resultFieldMap[fieldName] = fieldDef
	}
	return resultFieldMap, nil
}

// ResolveParams Params for FieldResolveFn()
type ResolveParams struct {
	// Source is the source value
	Source interface{}

	// Args is a map of arguments for current GraphQL request
	Args map[string]interface{}

	// Info is a collection of information about the current execution state.
	Info ResolveInfo

	// Context argument is a context value that is provided to every resolve function within an execution.
	// It is commonly
	// used to represent an authenticated user, or request-specific caches.
	Context context.Context

	// exec lets ArgumentState read the variables as sent; it is nil on a
	// ResolveParams built outside execution.
	exec *executionContext

	// field is the plan of the field, which Selections reads.
	field *fieldPlan

	// path is Info.Path as the executor made it, for SetChildContext and
	// batching.unaccepted.
	path *ResponsePath

	// received replaces path in batching.unaccepted for the calls of a batch
	// resolver, which share it.
	received *ResponsePath

	// batch is set for a call of a field with a BatchResolve: where the
	// call joins its batch.
	batch *batchTicket
}

type FieldResolveFn func(p ResolveParams) (interface{}, error)

type ResolveInfo struct {
	FieldName      string
	FieldASTs      []*ast.Field
	Path           *ResponsePath
	ReturnType     Output
	ParentType     Composite
	Schema         Schema
	Fragments      map[string]ast.Definition
	RootValue      interface{}
	Operation      ast.Definition
	VariableValues map[string]interface{}

	// RequestExtensions is that of Params or ExecuteParams. The whole request
	// shares the map: do not change it.
	RequestExtensions map[string]interface{}
}

// FieldDefinition returns the definition of the field being resolved, looked
// up by FieldName on ParentType, so it also works on a ResolveInfo built
// outside execution. It returns nil when ParentType is nil, is not an object
// or interface, or has no such field, as for the introspection fields.
func (info ResolveInfo) FieldDefinition() *FieldDefinition {
	switch parent := info.ParentType.(type) {
	case *Object:
		if parent != nil {
			return parent.Fields()[info.FieldName]
		}
	case *Interface:
		if parent != nil {
			return parent.Fields()[info.FieldName]
		}
	}
	return nil
}

// FieldMetadata returns the metadata of the field being resolved, or empty
// Metadata when FieldDefinition returns nil.
func (info ResolveInfo) FieldMetadata() Metadata {
	if field := info.FieldDefinition(); field != nil {
		return field.Metadata
	}
	return Metadata{}
}

// ReturnTypeMetadata returns the metadata of the named type the field
// returns, unwrapping List and NonNull, or empty Metadata when ReturnType is
// nil.
func (info ResolveInfo) ReturnTypeMetadata() Metadata {
	// GetNamed would dereference a nil *List or *NonNull, which a ResolveInfo
	// built outside execution may hold.
	var named Type = info.ReturnType
	for {
		if list, ok := named.(*List); ok {
			if list == nil {
				return Metadata{}
			}
			named = list.OfType
			continue
		}
		if nonNull, ok := named.(*NonNull); ok {
			if nonNull == nil {
				return Metadata{}
			}
			named = nonNull.OfType
			continue
		}
		break
	}
	switch named := named.(type) {
	case *Object:
		if named != nil {
			return named.Metadata()
		}
	case *Interface:
		if named != nil {
			return named.Metadata()
		}
	case *Union:
		if named != nil {
			return named.Metadata()
		}
	case *Enum:
		if named != nil {
			return named.Metadata()
		}
	case *Scalar:
		if named != nil {
			return named.Metadata()
		}
	}
	return Metadata{}
}

type Fields map[string]*Field

type Field struct {
	Name              string              `json:"name"` // used by graphlql-relay
	Type              Output              `json:"type"`
	Args              FieldConfigArgument `json:"args"`
	Resolve           FieldResolveFn      `json:"-"`
	Subscribe         FieldResolveFn      `json:"-"`
	DeprecationReason string              `json:"deprecationReason"`
	sdlDeprecation    sdlDeprecationKind
	Description       string `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// CacheHint tells a ResponseCache how long the value of the field may
	// be served and who may share it. Nil takes the hint of the object type
	// that declares the field.
	CacheHint *CacheHint `json:"-"`

	// Concurrency tells whether the resolver runs in a goroutine of its
	// own. The zero value follows SchemaConfig.Concurrency.
	Concurrency FieldConcurrency `json:"-"`

	// BatchResolve resolves the field in place of Resolve, for every call
	// of the field at one level of the result at once. A field has one or
	// the other.
	BatchResolve BatchResolveFn `json:"-"`

	// MaxBatch is the most calls BatchResolve receives at a time; with
	// more, it is called again for the rest. Zero and negative values mean
	// no limit.
	MaxBatch int `json:"-"`

	// check, set by TypedField, validates the Go types of the field against
	// its arguments when the field is defined.
	check func(parent Named, name string, args []*Argument) error

	// cacheTransparent marks a field of a type the library derives around
	// the value of another field, such as a page: it does not restrict the
	// cache policy, which the field that returns the type decides.
	cacheTransparent bool

	// reader is the code pointer of the resolver that the library derived
	// from a struct field, or gave to a field of introspection, or zero.
	reader uintptr
}

type FieldConfigArgument map[string]*ArgumentConfig

type ArgumentConfig struct {
	Type           Input       `json:"type"`
	DefaultValue   interface{} `json:"defaultValue"`
	Description    string      `json:"description"`
	hasNullDefault bool
	sdlDeprecation sdlDeprecationKind

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// DeprecationReason marks the argument as deprecated, as @deprecated does
	// in SDL; empty means it is not. A required argument, non-null without a
	// default value, cannot be deprecated: NewSchema returns an error.
	DeprecationReason string `json:"deprecationReason"`
}

type FieldDefinitionMap map[string]*FieldDefinition
type FieldDefinition struct {
	Name              string         `json:"name"`
	Description       string         `json:"description"`
	Type              Output         `json:"type"`
	Args              []*Argument    `json:"args"`
	Resolve           FieldResolveFn `json:"-"`
	Subscribe         FieldResolveFn `json:"-"`
	DeprecationReason string         `json:"deprecationReason"`
	sdlDeprecation    sdlDeprecationKind

	// Metadata is the metadata of the field's Field config.
	Metadata Metadata `json:"-"`

	// CacheHint is the CacheHint of the field's Field config.
	CacheHint *CacheHint `json:"-"`

	// Concurrency is the Concurrency of the field's Field config.
	Concurrency FieldConcurrency `json:"-"`

	// BatchResolve and MaxBatch are those of the field's Field config.
	BatchResolve BatchResolveFn `json:"-"`
	MaxBatch     int            `json:"-"`

	// cacheTransparent is that of the field's Field config.
	cacheTransparent bool

	// reader is that of the field's Field config.
	reader uintptr
}

// HasResolver reports whether the application gave the field a Resolve or a
// BatchResolve function. The functions that the library gives to the fields it
// derives from structs, with ObjectOf or BindFields, and to those of
// introspection do not count, nor does a FieldMiddleware around the field. It
// is false for a nil field.
func (field *FieldDefinition) HasResolver() bool {
	return field != nil && field.resolvedBy(field.Resolve)
}

// resolvedBy reports whether resolve, the function called for the field, is
// one of the application, as opposed to the default resolver and to one of the
// library.
func (field *FieldDefinition) resolvedBy(resolve FieldResolveFn) bool {
	// A BatchResolve is the application's, and takes the place of a Resolve.
	return field.BatchResolve != nil ||
		field.Resolve != nil && (field.reader == 0 || codePointer(resolve) != field.reader)
}

type FieldArgument struct {
	Name         string      `json:"name"`
	Type         Type        `json:"type"`
	DefaultValue interface{} `json:"defaultValue"`
	Description  string      `json:"description"`
}

type Argument struct {
	PrivateName        string      `json:"name"`
	Type               Input       `json:"type"`
	DefaultValue       interface{} `json:"defaultValue"`
	hasNullDefault     bool
	sdlDeprecation     sdlDeprecationKind
	PrivateDescription string `json:"description"`

	// Metadata is the metadata of the argument's ArgumentConfig.
	Metadata Metadata `json:"-"`

	// DeprecationReason is the argument's ArgumentConfig.DeprecationReason.
	DeprecationReason string `json:"deprecationReason"`
}

func (st *Argument) Name() string {
	return st.PrivateName
}
func (st *Argument) Description() string {
	return st.PrivateDescription

}
func (st *Argument) String() string {
	return st.PrivateName
}
func (st *Argument) Error() error {
	return nil
}

// Interface Type Definition
//
// When a field can return one of a heterogeneous set of types, a Interface type
// is used to describe what types are possible, what fields are in common across
// all types, as well as a function to determine which type is actually used
// when the field is resolved.
//
// Example:
//
//	var EntityType = new Interface({
//	  name: 'Entity',
//	  fields: {
//	    name: { type: String }
//	  }
//	});
type Interface struct {
	PrivateName        string `json:"name"`
	PrivateDescription string `json:"description"`
	ResolveType        ResolveTypeFn

	typeConfig InterfaceConfig
	fields     fieldsCache[FieldDefinitionMap]
	// interfaces holds the defined interfaces, published as an Object's are.
	interfaces atomic.Pointer[[]*Interface]
	err        error
	// interfacesErr is an error of the interfaces, which defining the fields
	// must not clear.
	interfacesErr error
}
type InterfaceConfig struct {
	Name        string      `json:"name"`
	Fields      interface{} `json:"fields"`
	ResolveType ResolveTypeFn
	Description string `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// Interfaces are the interfaces this interface implements, as
	// []*Interface or an InterfacesThunk, like ObjectConfig.Interfaces. Its
	// fields must satisfy theirs, and it must also implement the interfaces
	// they implement.
	Interfaces interface{} `json:"interfaces"`
}

// ResolveTypeParams Params for ResolveTypeFn()
type ResolveTypeParams struct {
	// Value that needs to be resolve.
	// Use this to decide which GraphQLObject this value maps to.
	Value interface{}

	// Info is a collection of information about the current execution state.
	Info ResolveInfo

	// Context argument is a context value that is provided to every resolve function within an execution.
	// It is commonly
	// used to represent an authenticated user, or request-specific caches.
	Context context.Context
}

type ResolveTypeFn func(p ResolveTypeParams) *Object

func NewInterface(config InterfaceConfig) *Interface {
	it := &Interface{}

	if it.err = invariant(config.Name != "", "Type must be named."); it.err != nil {
		return it
	}
	if it.err = assertValidName(config.Name); it.err != nil {
		return it
	}
	it.PrivateName = config.Name
	it.PrivateDescription = config.Description
	it.ResolveType = config.ResolveType
	it.typeConfig = config

	return it
}

func (it *Interface) AddFieldConfig(fieldName string, fieldConfig *Field) {
	if fieldName == "" || fieldConfig == nil {
		return
	}
	if fields, ok := it.typeConfig.Fields.(Fields); ok {
		if it.fields.rejectAddition(&it.err, &it.interfacesErr, fieldName, fieldPositionError(it.PrivateName, fieldName, fieldConfig)) {
			return
		}
		it.fields.change(func() { fields[fieldName] = fieldConfig })
	}
}

func (it *Interface) Name() string {
	return it.PrivateName
}

func (it *Interface) Description() string {
	return it.PrivateDescription
}

// Metadata returns the metadata given in the Interface's config.
func (it *Interface) Metadata() Metadata {
	return it.typeConfig.Metadata
}

func (it *Interface) Fields() (fields FieldDefinitionMap) {
	return it.fields.get(it.typeConfig.Fields, &it.err, &it.interfacesErr, func(config interface{}) (FieldDefinitionMap, error, bool) {
		fields, err := defineFieldMap(it, configuredFields(config))
		return fields, err, true
	})
}

// Interfaces returns the interfaces given in InterfaceConfig.Interfaces, or
// none. A value of another type, or a nil interface, makes Error report it.
func (it *Interface) Interfaces() []*Interface {
	if interfaces := it.interfaces.Load(); interfaces != nil {
		return *interfaces
	}
	var configInterfaces []*Interface
	switch iface := it.typeConfig.Interfaces.(type) {
	case InterfacesThunk:
		configInterfaces = iface()
	case []*Interface:
		configInterfaces = iface
	case nil:
	default:
		it.fields.publishInterfaces(&it.interfaces, &it.err, &it.interfacesErr, nil, fmt.Errorf("unknown Interface.Interfaces type: %T", it.typeConfig.Interfaces))
		return nil
	}
	var err error
	interfaces := []*Interface{}
	for _, iface := range configInterfaces {
		if iface == nil {
			err = invariantf(false, `%v may only implement Interface types, it cannot implement: %v.`, it, iface)
			break
		}
		interfaces = append(interfaces, iface)
	}
	return it.fields.publishInterfaces(&it.interfaces, &it.err, &it.interfacesErr, interfaces, err)
}

func (it *Interface) String() string {
	return it.PrivateName
}

func (it *Interface) Error() error {
	return it.fields.readError(&it.err)
}

// Union is a named GraphQL type whose members are object types. A
// [UnionConfig.ResolveType] callback can select the concrete type for a value.
type Union struct {
	PrivateName        string `json:"name"`
	PrivateDescription string `json:"description"`
	ResolveType        ResolveTypeFn

	typeConfig      UnionConfig
	initalizedTypes bool
	types           []*Object
	possibleTypes   map[string]bool

	err error
}

type UnionTypesThunk func() []*Object

type UnionConfig struct {
	Name        string      `json:"name"`
	Types       interface{} `json:"types"`
	ResolveType ResolveTypeFn
	Description string `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`
}

func NewUnion(config UnionConfig) *Union {
	objectType := &Union{}

	if objectType.err = invariant(config.Name != "", "Type must be named."); objectType.err != nil {
		return objectType
	}
	if objectType.err = assertValidName(config.Name); objectType.err != nil {
		return objectType
	}
	objectType.PrivateName = config.Name
	objectType.PrivateDescription = config.Description
	objectType.ResolveType = config.ResolveType

	objectType.typeConfig = config

	return objectType
}

func (ut *Union) Types() []*Object {
	if ut.initalizedTypes {
		return ut.types
	}

	var unionTypes []*Object
	switch utype := ut.typeConfig.Types.(type) {
	case UnionTypesThunk:
		unionTypes = utype()
	case []*Object:
		unionTypes = utype
	case nil:
	default:
		ut.err = fmt.Errorf("Unknown Union.Types type: %T", ut.typeConfig.Types)
		ut.initalizedTypes = true
		return nil
	}

	ut.types, ut.err = defineUnionTypes(ut, unionTypes)
	ut.initalizedTypes = true
	return ut.types
}

func defineUnionTypes(objectType *Union, unionTypes []*Object) ([]*Object, error) {
	definedUnionTypes := []*Object{}

	if err := invariantf(
		len(unionTypes) > 0,
		`Must provide Array of types for Union %v.`, objectType.Name(),
	); err != nil {
		return definedUnionTypes, err
	}

	for _, ttype := range unionTypes {
		if err := invariantf(
			ttype != nil,
			`%v may only contain Object types, it cannot contain: %v.`, objectType, ttype,
		); err != nil {
			return definedUnionTypes, err
		}
		if objectType.ResolveType == nil {
			if err := invariantf(
				ttype.IsTypeOf != nil,
				`Union Type %v does not provide a "resolveType" function `+
					`and possible Type %v does not provide a "isTypeOf" `+
					`function. There is no way to resolve this possible type `+
					`during execution.`, objectType, ttype,
			); err != nil {
				return definedUnionTypes, err
			}
		}
		definedUnionTypes = append(definedUnionTypes, ttype)
	}

	return definedUnionTypes, nil
}

func (ut *Union) String() string {
	return ut.PrivateName
}

func (ut *Union) Name() string {
	return ut.PrivateName
}

func (ut *Union) Description() string {
	return ut.PrivateDescription
}

// Metadata returns the metadata given in the Union's config.
func (ut *Union) Metadata() Metadata {
	return ut.typeConfig.Metadata
}

func (ut *Union) Error() error {
	return ut.err
}

// Enum Type Definition
//
// Some leaf values of requests and input values are Enums. GraphQL serializes
// Enum values as strings, however internally Enums can be represented by any
// kind of type, often integers.
//
// Example:
//
//     var RGBType = new Enum({
//       name: 'RGB',
//       values: {
//         RED: { value: 0 },
//         GREEN: { value: 1 },
//         BLUE: { value: 2 }
//       }
//     });
//
// Note: If a value is not provided in a definition, the name of the enum value
// will be used as its internal value.

type Enum struct {
	PrivateName        string `json:"name"`
	PrivateDescription string `json:"description"`

	enumConfig EnumConfig
	values     []*EnumValueDefinition
	lookups    *enumLookups
	// goType is the Go type of every value, set by TypedEnum; nil for an enum
	// whose values may have different types.
	goType reflect.Type

	err error
}
type EnumValueConfigMap map[string]*EnumValueConfig
type EnumValueConfig struct {
	Value             interface{} `json:"value"`
	DeprecationReason string      `json:"deprecationReason"`
	sdlDeprecation    sdlDeprecationKind
	Description       string `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`
}
type EnumConfig struct {
	Name        string             `json:"name"`
	Values      EnumValueConfigMap `json:"values"`
	Description string             `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`
}
type EnumValueDefinition struct {
	Name              string      `json:"name"`
	Value             interface{} `json:"value"`
	DeprecationReason string      `json:"deprecationReason"`
	sdlDeprecation    sdlDeprecationKind
	Description       string `json:"description"`

	// Metadata is the metadata of the value's EnumValueConfig.
	Metadata Metadata `json:"-"`
}

func NewEnum(config EnumConfig) *Enum {
	gt := &Enum{lookups: &enumLookups{}}
	gt.enumConfig = config

	if gt.err = assertValidName(config.Name); gt.err != nil {
		return gt
	}

	gt.PrivateName = config.Name
	gt.PrivateDescription = config.Description
	if gt.values, gt.err = gt.defineEnumValues(config.Values); gt.err != nil {
		return gt
	}

	return gt
}
func (gt *Enum) defineEnumValues(valueMap EnumValueConfigMap) ([]*EnumValueDefinition, error) {
	var err error
	values := []*EnumValueDefinition{}

	if err = invariantf(
		len(valueMap) > 0,
		`%v values must be an object with value names as keys.`, gt,
	); err != nil {
		return values, err
	}

	// Sorted, so that Values and the first invalid value reported do not
	// depend on map iteration.
	for _, valueName := range slices.Sorted(maps.Keys(valueMap)) {
		valueConfig := valueMap[valueName]
		if err = invariantf(
			valueConfig != nil,
			`%v.%v must refer to an object with a "value" key `+
				`representing an internal value but got: %v.`, gt, valueName, valueConfig,
		); err != nil {
			return values, err
		}
		if err = assertValidName(valueName); err != nil {
			return values, err
		}
		value := &EnumValueDefinition{
			Name:              valueName,
			Value:             valueConfig.Value,
			DeprecationReason: valueConfig.DeprecationReason,
			sdlDeprecation:    valueConfig.sdlDeprecation,
			Description:       valueConfig.Description,
			Metadata:          valueConfig.Metadata,
		}
		if value.Value == nil {
			value.Value = valueName
		}
		values = append(values, value)
	}
	return values, nil
}
func (gt *Enum) Values() []*EnumValueDefinition {
	return gt.values
}
func (gt *Enum) Serialize(value interface{}) interface{} {
	v := value
	rv := reflect.ValueOf(v)
	if kind := rv.Kind(); kind == reflect.Ptr && rv.IsNil() {
		return nil
	} else if kind == reflect.Ptr {
		v = reflect.Indirect(reflect.ValueOf(v)).Interface()
	}
	if enumValue, ok := gt.getValueLookup()[v]; ok {
		return enumValue.Name
	}
	return nil
}
func (gt *Enum) ParseValue(value interface{}) interface{} {
	var v string

	switch value := value.(type) {
	case string:
		v = value
	case *string:
		v = *value
	default:
		return nil
	}
	if enumValue, ok := gt.getNameLookup()[v]; ok {
		return enumValue.Value
	}
	return nil
}
func (gt *Enum) ParseLiteral(valueAST ast.Value) interface{} {
	if valueAST, ok := valueAST.(*ast.EnumValue); ok {
		if enumValue, ok := gt.getNameLookup()[valueAST.Value]; ok {
			return enumValue.Value
		}
	}
	return nil
}
func (gt *Enum) Name() string {
	return gt.PrivateName
}
func (gt *Enum) Description() string {
	return gt.PrivateDescription
}

// Metadata returns the metadata given in the Enum's config.
func (gt *Enum) Metadata() Metadata {
	return gt.enumConfig.Metadata
}
func (gt *Enum) String() string {
	return gt.PrivateName
}
func (gt *Enum) Error() error {
	return gt.err
}

// enumLookups caches an enum's lookup maps, built on first use. Concurrent
// first uses may each build a map; one of them is kept. A build that panics,
// on a value that cannot be a map key, stores nothing, so the next use panics
// again instead of finding an empty map. It is reached through a pointer so
// that copying an Enum does not copy the atomic values.
type enumLookups struct {
	values atomic.Pointer[map[interface{}]*EnumValueDefinition]
	names  atomic.Pointer[map[string]*EnumValueDefinition]
}

func (gt *Enum) getValueLookup() map[interface{}]*EnumValueDefinition {
	if gt.lookups != nil {
		if cached := gt.lookups.values.Load(); cached != nil {
			return *cached
		}
	}
	valuesLookup := map[interface{}]*EnumValueDefinition{}
	for _, value := range gt.Values() {
		valuesLookup[value.Value] = value
	}
	if gt.lookups != nil {
		gt.lookups.values.Store(&valuesLookup)
	}
	return valuesLookup
}

func (gt *Enum) getNameLookup() map[string]*EnumValueDefinition {
	if gt.lookups != nil {
		if cached := gt.lookups.names.Load(); cached != nil {
			return *cached
		}
	}
	nameLookup := map[string]*EnumValueDefinition{}
	for _, value := range gt.Values() {
		nameLookup[value.Name] = value
	}
	if gt.lookups != nil {
		gt.lookups.names.Store(&nameLookup)
	}
	return nameLookup
}

// InputObject Type Definition
//
// An input object defines a structured collection of fields which may be
// supplied to a field argument.
//
// # Using `NonNull` will ensure that a value must be provided by the query
//
// Example:
//
//	var GeoPoint = new InputObject({
//	  name: 'GeoPoint',
//	  fields: {
//	    lat: { type: new NonNull(Float) },
//	    lon: { type: new NonNull(Float) },
//	    alt: { type: Float, defaultValue: 0 },
//	  }
//	});
type InputObject struct {
	PrivateName        string `json:"name"`
	PrivateDescription string `json:"description"`

	typeConfig InputObjectConfig
	fields     fieldsCache[InputObjectFieldMap]
	// additions holds the fields added to an InputObjectConfigFieldMapThunk,
	// guarded by the lock of fields. It is a pointer so that InputObject
	// stays comparable.
	additions *thunkAdditions[InputObjectConfigFieldMap, *InputObjectFieldConfig]
	err       error
	// derivedErr is an error of InputOf, which building the fields must not
	// clear.
	derivedErr error
}
type InputObjectFieldConfig struct {
	Type           Input       `json:"type"`
	DefaultValue   interface{} `json:"defaultValue"`
	hasNullDefault bool
	sdlDeprecation sdlDeprecationKind
	Description    string `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// DeprecationReason marks the field as deprecated, as @deprecated does in
	// SDL; empty means it is not. A required field, non-null without a
	// default value, cannot be deprecated: NewSchema returns an error.
	DeprecationReason string `json:"deprecationReason"`
}
type InputObjectField struct {
	PrivateName        string      `json:"name"`
	Type               Input       `json:"type"`
	DefaultValue       interface{} `json:"defaultValue"`
	hasNullDefault     bool
	sdlDeprecation     sdlDeprecationKind
	PrivateDescription string `json:"description"`

	// Metadata is the metadata of the field's InputObjectFieldConfig.
	Metadata Metadata `json:"-"`

	// DeprecationReason is the field's InputObjectFieldConfig.DeprecationReason.
	DeprecationReason string `json:"deprecationReason"`
}

func (st *InputObjectField) Name() string {
	return st.PrivateName
}
func (st *InputObjectField) Description() string {
	return st.PrivateDescription
}
func (st *InputObjectField) String() string {
	return st.PrivateName
}
func (st *InputObjectField) Error() error {
	return nil
}

type InputObjectConfigFieldMap map[string]*InputObjectFieldConfig
type InputObjectFieldMap map[string]*InputObjectField
type InputObjectConfigFieldMapThunk func() InputObjectConfigFieldMap
type InputObjectConfig struct {
	Name        string      `json:"name"`
	Fields      interface{} `json:"fields"`
	Description string      `json:"description"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// IsOneOf makes the type a OneOf Input Object, as @oneOf does in SDL: a
	// value gives exactly one of its fields, not null. Its fields must be
	// nullable and have no default value, or NewSchema returns an error.
	IsOneOf bool `json:"isOneOf"`

	// AllowThunkFieldAdditions makes AddFieldConfig add fields to an input
	// object whose Fields is an InputObjectConfigFieldMapThunk, instead of
	// recording the error "Cannot add field to a thunk". The thunk still
	// runs when the fields are first read, and not again for later additions
	// once its fields are defined; the map it returns is not changed. An
	// invalid added field is reported by Error once the fields are read.
	AllowThunkFieldAdditions bool `json:"-"`
}

func NewInputObject(config InputObjectConfig) *InputObject {
	gt := &InputObject{}
	if gt.err = invariant(config.Name != "", "Type must be named."); gt.err != nil {
		return gt
	}

	gt.PrivateName = config.Name
	gt.PrivateDescription = config.Description
	gt.typeConfig = config
	return gt
}

// defineFieldMap returns the fields that config defines, the error of the
// type they make, and whether they are defined, which an invalid field name
// does not prevent.
func (gt *InputObject) defineFieldMap(config interface{}) (InputObjectFieldMap, error, bool) {
	var (
		fieldMap InputObjectConfigFieldMap
		err      error
	)
	switch fields := config.(type) {
	case InputObjectConfigFieldMap:
		fieldMap = fields
	case InputObjectConfigFieldMapThunk:
		fieldMap = fields()
	}
	resultFieldMap := InputObjectFieldMap{}

	if checkErr := invariantf(
		len(fieldMap) > 0,
		`%v fields must be an object with field names as keys or a function which return such an object.`, gt,
	); checkErr != nil {
		return resultFieldMap, checkErr, false
	}

	// A field with an invalid name is left out of the map, as it always was,
	// and makes the type invalid, so that NewSchema rejects it.
	var invalidName string
	invalid := false
	for fieldName, fieldConfig := range fieldMap {
		if fieldConfig == nil {
			continue
		}
		if err = assertValidName(fieldName); err != nil {
			if !invalid || fieldName < invalidName {
				invalidName, invalid = fieldName, true
			}
			continue
		}
		if checkErr := invariantf(
			fieldConfig.Type != nil,
			`%v.%v field type must be Input Type but got: %v.`, gt, fieldName, fieldConfig.Type,
		); checkErr != nil {
			return resultFieldMap, checkErr, false
		}
		field := &InputObjectField{}
		field.PrivateName = fieldName
		field.Type = fieldConfig.Type
		field.PrivateDescription = fieldConfig.Description
		field.DefaultValue = fieldConfig.DefaultValue
		field.hasNullDefault = fieldConfig.hasNullDefault
		field.DeprecationReason = fieldConfig.DeprecationReason
		field.sdlDeprecation = fieldConfig.sdlDeprecation
		field.Metadata = fieldConfig.Metadata
		resultFieldMap[fieldName] = field
	}
	if invalid {
		return resultFieldMap, assertValidName(invalidName), true
	}
	return resultFieldMap, nil, true
}

func (gt *InputObject) AddFieldConfig(fieldName string, fieldConfig *InputObjectFieldConfig) {
	if fieldName == "" || fieldConfig == nil {
		return
	}
	if _, ok := gt.typeConfig.Fields.(InputObjectConfigFieldMapThunk); ok && gt.typeConfig.AllowThunkFieldAdditions {
		if gt.fields.rejectAddition(&gt.err, &gt.derivedErr, fieldName, inputFieldPositionError(gt.PrivateName, fieldName, fieldConfig)) {
			return
		}
		// The fields stay undefined until they are read, so that the thunk
		// runs lazily.
		gt.fields.change(func() { addThunkField(&gt.additions, fieldName, fieldConfig) })
		return
	}
	fieldMap, ok := gt.typeConfig.Fields.(InputObjectConfigFieldMap)
	if !ok {
		gt.fields.setError(&gt.err, invariant(ok, "Cannot add field to a thunk"))
		return
	}
	if gt.fields.rejectAddition(&gt.err, &gt.derivedErr, fieldName, inputFieldPositionError(gt.PrivateName, fieldName, fieldConfig)) {
		return
	}
	gt.fields.change(func() { fieldMap[fieldName] = fieldConfig })
	// The fields are defined right away, so that Error reports a bad one.
	gt.Fields()
}

// Fields returns the input object's fields. Until they are defined without
// error, each call defines them again.
func (gt *InputObject) Fields() InputObjectFieldMap {
	return gt.fields.getSettled(gt.typeConfig.Fields, &gt.err, &gt.derivedErr, func(config interface{}) (InputObjectFieldMap, bool, func(definitionOutcome), error) {
		if thunk, ok := config.(InputObjectConfigFieldMapThunk); ok && gt.typeConfig.AllowThunkFieldAdditions {
			fieldMap, settle := withThunkAdditions(&gt.fields, &gt.additions, thunk)
			fields, err, keep := gt.defineFieldMap(fieldMap)
			if !keep {
				// A failed definition records nothing, so that the next one
				// runs the thunk again.
				settle = nil
			}
			return fields, keep, settle, err
		}
		fields, err, keep := gt.defineFieldMap(config)
		return fields, keep, nil, err
	})
}

// setDerivedError records an error of InputOf, which defining the fields
// does not clear.
func (gt *InputObject) setDerivedError(err error) {
	gt.fields.setDerivedError(&gt.err, &gt.derivedErr, err)
}
func (gt *InputObject) Name() string {
	return gt.PrivateName
}
func (gt *InputObject) Description() string {
	return gt.PrivateDescription
}

// Metadata returns the metadata given in the InputObject's config.
func (gt *InputObject) Metadata() Metadata {
	return gt.typeConfig.Metadata
}

// IsOneOf reports whether the type is a OneOf Input Object, as set by
// InputObjectConfig.IsOneOf.
func (gt *InputObject) IsOneOf() bool {
	return gt.typeConfig.IsOneOf
}
func (gt *InputObject) String() string {
	return gt.PrivateName
}
func (gt *InputObject) Error() error {
	return gt.fields.readError(&gt.err)
}

// List Modifier
//
// A list is a kind of type marker, a wrapping type which points to another
// type. Lists are often created within the context of defining the fields of
// an object type.
//
// Example:
//
//	var PersonType = new Object({
//	  name: 'Person',
//	  fields: () => ({
//	    parents: { type: new List(Person) },
//	    children: { type: new List(Person) },
//	  })
//	})
type List struct {
	OfType Type `json:"ofType"`

	err error
}

func NewList(ofType Type) *List {
	gl := &List{}

	gl.err = invariantf(ofType != nil, `Can only create List of a Type but got: %v.`, ofType)
	if gl.err != nil {
		return gl
	}

	gl.OfType = ofType
	return gl
}
func (gl *List) Name() string {
	return fmt.Sprintf("[%v]", gl.OfType)
}
func (gl *List) Description() string {
	return ""
}
func (gl *List) String() string {
	if gl.OfType != nil {
		return gl.Name()
	}
	return ""
}
func (gl *List) Error() error {
	return gl.err
}

// NonNull Modifier
//
// A non-null is a kind of type marker, a wrapping type which points to another
// type. Non-null types enforce that their values are never null and can ensure
// an error is raised if this ever occurs during a request. It is useful for
// fields which you can make a strong guarantee on non-nullability, for example
// usually the id field of a database row will never be null.
//
// Example:
//
//	var RowType = new Object({
//	  name: 'Row',
//	  fields: () => ({
//	    id: { type: new NonNull(String) },
//	  })
//	})
//
// Note: the enforcement of non-nullability occurs within the executor.
type NonNull struct {
	OfType Type `json:"ofType"`

	err error
}

func NewNonNull(ofType Type) *NonNull {
	gl := &NonNull{}

	_, isOfTypeNonNull := ofType.(*NonNull)
	gl.err = invariantf(ofType != nil && !isOfTypeNonNull, `Can only create NonNull of a Nullable Type but got: %v.`, ofType)
	if gl.err != nil {
		return gl
	}
	gl.OfType = ofType
	return gl
}
func (gl *NonNull) Name() string {
	return fmt.Sprintf("%v!", gl.OfType)
}
func (gl *NonNull) Description() string {
	return ""
}
func (gl *NonNull) String() string {
	if gl.OfType != nil {
		return gl.Name()
	}
	return ""
}
func (gl *NonNull) Error() error {
	return gl.err
}

var NameRegExp = regexp.MustCompile("^[_a-zA-Z][_a-zA-Z0-9]*$")

func assertValidName(name string) error {
	return invariantf(
		NameRegExp.MatchString(name),
		`Names must match /^[_a-zA-Z][_a-zA-Z0-9]*$/ but "%v" does not.`, name)

}

type ResponsePath struct {
	Prev *ResponsePath
	Key  interface{}
}

// WithKey returns a new responsePath containing the new key.
func (p *ResponsePath) WithKey(key interface{}) *ResponsePath {
	return &ResponsePath{
		Prev: p,
		Key:  key,
	}
}

// AsArray returns an array of path keys.
func (p *ResponsePath) AsArray() []interface{} {
	if p == nil {
		return nil
	}
	return append(p.Prev.AsArray(), p.Key)
}
