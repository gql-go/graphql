package graphql

import (
	"errors"
	"fmt"
	"reflect"
)

// OperationParams is what the Handle function of an OperationConfig
// receives: the arguments of the field decoded into an A, next to the
// ResolveParams they come from, for its context and source.
type OperationParams[A any] struct {
	Params ResolveParams
	Input  A
	// Given holds the fields of Input that the operation gave, as
	// ArgsAsGiven reports them, for a Patch field; it is empty otherwise.
	Given Given
}

// OperationConfig configures one root field that a registrar such as
// RegisterQueries adds: A is the struct its arguments are derived from and
// decoded into, R the Go type of its result. A config whose fields are all
// zero adds no field.
//
// A field sets exactly one of Handle and Resolve. Handle is the typed path:
// the arguments are derived from A, which must be a struct type, with
// ArgsOf, and decoded with ArgsAs before Handle runs; a decoding error is a
// field error. Resolve is the raw path: it is the field's resolver, as is,
// and Args sets its arguments; a nil Args uses those derived from A, and an
// empty one declares no arguments.
type OperationConfig[A, R any] struct {
	// Name is the name of the field, required.
	Name string
	// Type replaces the output type the registrar gives the field.
	Type Output
	// Args replaces the arguments derived from A, on the Resolve path only;
	// with Handle it is an error.
	Args FieldConfigArgument
	// Metadata is the Metadata of the field.
	Metadata Metadata
	// CacheHint is the CacheHint of the field.
	CacheHint *CacheHint
	Handle    func(OperationParams[A]) (R, error)
	Resolve   FieldResolveFn
}

func (c *OperationConfig[A, R]) zero() bool {
	return c.Name == "" && c.Type == nil && c.Args == nil && c.Metadata.values == nil && c.CacheHint == nil &&
		c.Handle == nil && c.Resolve == nil
}

func (c *OperationConfig[A, R]) check(role string) error {
	switch {
	case c.Name == "":
		return fmt.Errorf("graphql: the %v field has no name", role)
	case !NameRegExp.MatchString(c.Name):
		return fmt.Errorf("graphql: the %v field name %q is not a valid GraphQL name", role, c.Name)
	case c.Handle == nil && c.Resolve == nil:
		return fmt.Errorf("graphql: field %v sets neither Handle nor Resolve", c.Name)
	case c.Handle != nil && c.Resolve != nil:
		return fmt.Errorf("graphql: field %v sets both Handle and Resolve", c.Name)
	case c.Handle != nil && c.Args != nil:
		return fmt.Errorf("graphql: field %v sets Args with Handle; its arguments are derived from %v", c.Name, reflect.TypeFor[A]())
	case c.Handle != nil && reflect.TypeFor[A]().Kind() != reflect.Struct:
		return fmt.Errorf("graphql: field %v sets Handle, which needs a struct type for its arguments, got %v", c.Name, reflect.TypeFor[A]())
	}
	return nil
}

// field builds the field of c, with output as its type unless c gives one,
// and the arguments of A for op, or for no operation when op is zero.
func (c *OperationConfig[A, R]) field(reg *TypeRegistry, output func() Output, op Operation) *Field {
	field := &Field{
		Name:      c.Name,
		Type:      c.Type,
		Args:      c.Args,
		Metadata:  c.Metadata,
		CacheHint: c.CacheHint,
		Resolve:   c.Resolve,
	}
	if field.Type == nil {
		field.Type = output()
	}
	if field.Args == nil {
		field.Args = ArgsOf[A](reg, op)
	}
	if handle := c.Handle; handle != nil {
		field.Resolve = func(p ResolveParams) (interface{}, error) {
			params := OperationParams[A]{Params: p}
			var err error
			if op == Patch {
				params.Input, params.Given, err = argsAsGiven[A](p, true)
			} else {
				params.Input, err = ArgsAs[A](p)
			}
			if err != nil {
				return nil, err
			}
			result, err := handle(params)
			if err != nil {
				return nil, err
			}
			return nilAsNull(result), nil
		}
	}
	return field
}

// nilAsNull returns a nil slice or pointer as an untyped nil, which the
// executor completes as null.
func nilAsNull(value interface{}) interface{} {
	switch v := reflect.ValueOf(value); v.Kind() {
	case reflect.Slice, reflect.Pointer:
		if v.IsNil() {
			return nil
		}
	}
	return value
}

// operationField is a field a registrar adds, built only once every config
// is checked.
type operationField struct {
	name  string
	build func() *Field
}

// registerOperations checks the destination and the fields, then adds them
// to fields; on error fields is left unchanged.
func registerOperations(fields Fields, reg *TypeRegistry, ops []operationField) error {
	switch {
	case fields == nil:
		return errors.New("graphql: the destination Fields map is nil")
	case reg == nil:
		return errors.New("graphql: the TypeRegistry is nil")
	}
	seen := make(map[string]bool, len(ops))
	for _, op := range ops {
		if seen[op.name] {
			return fmt.Errorf("graphql: more than one field is named %v", op.name)
		}
		seen[op.name] = true
		if _, ok := fields[op.name]; ok {
			return fmt.Errorf("graphql: the destination already has a field named %v", op.name)
		}
	}
	for _, op := range ops {
		fields[op.name] = op.build()
	}
	return nil
}

// QueriesConfig configures the query fields that RegisterQueries adds for
// the model T: Get looks up one record with the arguments G, List returns
// records with the arguments L, Page returns a page of records with the
// same arguments, and Connection a connection, for which L embeds
// ConnectionArgs, so that its fields are promoted into L. A zero config adds no field.
type QueriesConfig[T, G, L any] struct {
	Get        OperationConfig[G, *T]
	List       OperationConfig[L, []T]
	Page       OperationConfig[L, Page[T]]
	Connection OperationConfig[L, Connection[T]]
}

// RegisterQueries adds to fields the query fields of config for the model T,
// a struct type, whose object type is derived with ObjectOf through reg. Get
// returns the object, nullable, so that Handle can return nil for a record
// not found; List returns a nullable list of non-null objects, and a nil
// slice that Handle returns is null; Page returns the page object type of
// PageOf, nullable, so that a failed read nulls only its field, and
// Connection the connection object type of ConnectionOf, nullable too. Type
// overrides each of them. A Resolve function is the field's resolver as it
// is, so its results complete as for any other field.
//
// RegisterQueries returns an error, and leaves fields unchanged, when T is
// not a struct type, when fields or reg is nil, when a config has no valid
// name, sets neither or both of Handle and Resolve, sets Args with Handle or
// sets Handle with arguments that are not a struct type, when the fields of
// ConnectionArgs are not promoted into L of a Connection, or when a name is used twice or
// is already in fields. Errors in the derived types are reported by
// NewSchema, as for ObjectOf and ArgsOf.
func RegisterQueries[T, G, L any](fields Fields, reg *TypeRegistry, config QueriesConfig[T, G, L]) error {
	// The items of a List are values, so that [T!] holds for any slice.
	if model := reflect.TypeFor[T](); model.Kind() != reflect.Struct {
		return fmt.Errorf("graphql: the model of RegisterQueries must be a struct type, got %v", model)
	}
	var ops []operationField
	object := func() Output { return ObjectOf[T](reg, ObjectOfConfig{}) }
	if get := config.Get; !get.zero() {
		if err := get.check("Get"); err != nil {
			return err
		}
		ops = append(ops, operationField{get.Name, func() *Field { return get.field(reg, object, 0) }})
	}
	if list := config.List; !list.zero() {
		if err := list.check("List"); err != nil {
			return err
		}
		ops = append(ops, operationField{list.Name, func() *Field {
			return list.field(reg, func() Output { return NewList(NewNonNull(object())) }, 0)
		}})
	}
	if page := config.Page; !page.zero() {
		if err := page.check("Page"); err != nil {
			return err
		}
		ops = append(ops, operationField{page.Name, func() *Field {
			return page.field(reg, func() Output { return PageOf[T](reg, PageOfConfig{}) }, 0)
		}})
	}
	if connection := config.Connection; !connection.zero() {
		if err := connection.check("Connection"); err != nil {
			return err
		}
		if !embedsConnectionArgs(reflect.TypeFor[L]()) {
			return fmt.Errorf("graphql: the arguments of field %v, %v, do not embed ConnectionArgs", connection.Name, reflect.TypeFor[L]())
		}
		ops = append(ops, operationField{connection.Name, func() *Field {
			return connection.field(reg, func() Output { return ConnectionOf[T](reg, ConnectionOfConfig{}) }, 0)
		}})
	}
	return registerOperations(fields, reg, ops)
}

// MutationsConfig configures the mutation fields that RegisterMutations adds
// for the model T, whose arguments are those of T for each Operation. Delete
// returns the deleted record, or nil when nothing matched the key. A zero
// config adds no field.
type MutationsConfig[T any] struct {
	Create OperationConfig[T, T]
	Update OperationConfig[T, T]
	Patch  OperationConfig[T, T]
	Delete OperationConfig[T, *T]
}

// RegisterMutations adds to fields the mutation fields of config for the
// model T, a struct type, whose object type is derived with ObjectOf through
// reg. The arguments of each field are those ArgsOf derives from T for its
// operation, Create, Update, Patch or Delete, whose arguments are the keys of
// T. Handle receives them decoded by
// ArgsAs, or by ArgsAsGiven for Patch, which fills OperationParams.Given;
// there a null given for a field whose Go type cannot hold one, such as a
// string, is a field error before Handle runs, rather than its zero value.
// Each field returns the object, nullable, so that a failed mutation nulls
// only its field and a Delete that matched nothing is null; Type overrides
// it.
//
// RegisterMutations returns an error, and leaves fields unchanged, in the
// cases RegisterQueries does.
func RegisterMutations[T any](fields Fields, reg *TypeRegistry, config MutationsConfig[T]) error {
	if model := reflect.TypeFor[T](); model.Kind() != reflect.Struct {
		return fmt.Errorf("graphql: the model of RegisterMutations must be a struct type, got %v", model)
	}
	object := func() Output { return ObjectOf[T](reg, ObjectOfConfig{}) }
	var ops []operationField
	for _, m := range []struct {
		role   string
		op     Operation
		config OperationConfig[T, T]
	}{
		{"Create", Create, config.Create},
		{"Update", Update, config.Update},
		{"Patch", Patch, config.Patch},
	} {
		if m.config.zero() {
			continue
		}
		if err := m.config.check(m.role); err != nil {
			return err
		}
		ops = append(ops, operationField{m.config.Name, func() *Field { return m.config.field(reg, object, m.op) }})
	}
	if del := config.Delete; !del.zero() {
		if err := del.check("Delete"); err != nil {
			return err
		}
		ops = append(ops, operationField{del.Name, func() *Field { return del.field(reg, object, Delete) }})
	}
	return registerOperations(fields, reg, ops)
}

// embedsConnectionArgs reports whether the fields of ConnectionArgs are
// promoted into the struct type t, by value or through pointers and other
// embedded structs, so that ArgsOf derives the arguments of the
// specification from them.
func embedsConnectionArgs(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	for _, name := range []string{"First", "After", "Last", "Before"} {
		field, ok := t.FieldByName(name)
		if !ok {
			return false
		}
		owner := t
		for _, i := range field.Index[:len(field.Index)-1] {
			embedded := owner.Field(i)
			options, err := parseGQLTag(embedded.Tag.Get("gql"))
			if err != nil || hasOwnName(embedded, options) || tagHidden(embedded) {
				return false
			}
			owner, _ = embeddedStruct(embedded)
		}
		if owner != reflect.TypeFor[ConnectionArgs]() {
			return false
		}
	}
	return true
}
