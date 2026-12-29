package graphql

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// Operation is a mutation that the input object types and arguments derived
// from a struct can be for, through InputOfConfig.Operation and ArgsOf. Its
// input has the fields whose gql tag puts them in it: input puts a field in
// the input of every operation, create in Create's, update in Update's and
// Patch's, and key, for a field that identifies the record, in Update's and
// Patch's, and in Create's too with create. A suffix makes the field
// required, as in create!, or optional, as in update?; without one, the Go
// type decides, as for InputOf. A key is required in Update and Patch, and
// every other field of a Patch is optional. The input of Delete has the keys
// only, all required. A value given as a whole, a struct key or an item of a
// list, has in Patch and Delete the input it has in Update. A field with none
// of them is in the input of no operation.
type Operation int

const (
	// Create is the input of a new record.
	Create Operation = iota + 1
	// Update is the input of a whole record, which replaces the fields it
	// has.
	Update
	// Patch is the input of the key of a record and of any subset of its
	// fields.
	Patch
	// Delete is the input of the key of a record.
	Delete
)

// String returns "Create", "Update", "Patch" or "Delete", the prefix of the
// names of the input object types of the operation.
func (op Operation) String() string {
	switch op {
	case Create:
		return "Create"
	case Update:
		return "Update"
	case Patch:
		return "Patch"
	case Delete:
		return "Delete"
	}
	return fmt.Sprintf("Operation(%d)", int(op))
}

// valid reports whether op is an operation, or none.
func (op Operation) valid() bool {
	return op >= 0 && op <= Delete
}

// InputOfConfig configures an input object type derived by InputOf. Its
// fields are those of InputObjectConfig; Fields adds fields to the derived
// ones, or replaces those with the same name, for instance to give a default
// value, and Omit lists the GraphQL names of derived fields to leave out.
type InputOfConfig struct {
	// Name is the name of the type; the default is the name of the Go type
	// with an Input suffix, unless it already ends with one, after the name of
	// the Operation if there is one, as in CreateOrderInput.
	Name        string
	Description string
	Fields      InputObjectConfigFieldMap
	Omit        []string
	// Input is a ready input object type for the Go type, used wherever it
	// appears; the other fields stay empty with it.
	Input *InputObject
	// Operation selects the input of an operation, whose fields are those
	// the gql tag puts in it, as Operation describes. The input object types
	// of its struct fields are those of the same operation, except struct
	// keys in Patch and Delete and the items of a list in Patch, which are
	// those of Update. The input of each operation is configured on its own;
	// zero is the input without an operation.
	Operation Operation
	// DeprecateInputs applies the deprecated option of the gql tag, which
	// otherwise applies to object types only, to the fields and arguments
	// derived for this type, those promoted from its embedded structs
	// included, but not to the types of its fields. A field that is required,
	// non-null without a default value, cannot be deprecated: it makes the
	// type invalid.
	DeprecateInputs bool
}

// InputOf returns the input object type derived from the struct type T, or
// from the struct T points to, with a field for each of its exported fields
// and those promoted from its embedded structs, which ArgsAs decodes back
// into a T. It follows the rules of ObjectOf: struct fields of struct types
// are derived through reg as input object types, the gql tag gives the names
// and the nullability, and a field that cannot be derived makes the type
// invalid. A value is a required field, and a pointer, a slice, a database
// null type and an Optional are optional ones. The deprecated option of the
// gql tag applies to object types only, unless config.DeprecateInputs is set.
//
// The default option of the gql tag gives a field a default value, written as
// a GraphQL value literal, as in default:10 or default:[RED]. An object
// literal gets the defaults of the fields it leaves out. A literal that is
// not a valid value of the field's type, the literal null, or one that would
// contain its own default makes the type invalid. The default does not change
// the field's type; inputs of Patch and Delete, and keys in inputs of
// Update, leave it out.
//
// With a config.Operation, the type is the input of that operation.
//
// A configuration given to InputOf is recorded as ConfigureType records it,
// and makes the type invalid in the same cases.
func InputOf[T any](reg *TypeRegistry, config InputOfConfig) *InputObject {
	reg.init()
	t, err := structType[T]()
	if err == nil && !config.Operation.valid() {
		err = fmt.Errorf("graphql: %v is not an operation", config.Operation)
	}
	if err != nil {
		return invalidInput(reflect.TypeFor[T](), err)
	}
	k := typeKey{t: t, input: true, op: config.Operation}
	configured := config.Description != "" || config.Fields != nil || config.Omit != nil || config.Input != nil || config.DeprecateInputs
	if configured || config.Name != "" && config.Name != reg.name(k) {
		// The error is in the type InputOf returns.
		_ = reg.configureInput(t, config)
	}
	if input, ok := reg.inputs[k]; ok {
		return input
	}
	return reg.input(t, config.Operation)
}

// ArgsOf returns the arguments derived from the struct type T, or from the
// struct T points to, by the rules of InputOf: an argument for each field
// that an input object type derived from T would have, with the Fields, Omit
// and DeprecateInputs of its InputOfConfig, which ArgsAs decodes back into the
// struct, as ArgsAs[S] when T is *S. With an operation, the arguments are those of the
// input of that operation, as Operation describes; more than one operation
// is an error. The result is a new map, which the caller may change. When
// the arguments cannot be derived, the map holds a single argument named
// invalid whose type reports the error, so that NewSchema rejects the field.
func ArgsOf[T any](reg *TypeRegistry, op ...Operation) FieldConfigArgument {
	reg.init()
	t, err := structType[T]()
	var operation Operation
	switch {
	case err != nil:
	case len(op) > 1:
		err = fmt.Errorf("graphql: ArgsOf takes one operation, got %d", len(op))
	case len(op) == 1 && !op[0].valid():
		err = fmt.Errorf("graphql: %v is not an operation", op[0])
	case len(op) == 1:
		operation = op[0]
	}
	if err == nil {
		var args FieldConfigArgument
		derive := reg.args
		if reg.depth > 0 {
			derive = reg.nestedArgs
		}
		if args, err = derive(t, operation); err == nil {
			return args
		}
	}
	return FieldConfigArgument{"invalid": &ArgumentConfig{Type: invalidInput(reflect.TypeFor[T](), err)}}
}

// nestedArgs derives the arguments of t for op as args does, while another
// derivation is in progress, as from KeyField. The types it derives join
// that derivation, whose end sets their defaults, since they may reach its
// unfinished types. The arguments would be returned before then, so defaults
// of the gql tag in either derivation make it an error.
func (reg *TypeRegistry) nestedArgs(t reflect.Type, op Operation) (FieldConfigArgument, error) {
	refuse := fmt.Errorf("graphql: ArgsOf for %v was called while the registry derives another type, as from KeyField, with defaults of the gql tag, which are set when that derivation ends; call ArgsOf after it", t)
	if len(reg.defaults) > 0 {
		return nil, refuse
	}
	seen := reg.defaultsSeen
	args, err := reg.args(t, op)
	// The arguments are returned, or refused, now: their own defaults and
	// fields are not the outer derivation's.
	k := typeKey{t: t, input: true, args: true, op: op}
	reg.defaults = slices.DeleteFunc(reg.defaults, func(p *pendingDefault) bool { return p.owner == k })
	reg.fieldsDerived = slices.DeleteFunc(reg.fieldsDerived, func(d derivedFields) bool { return d.owner == k })
	if err == nil && reg.defaultsSeen != seen {
		return nil, refuse
	}
	return args, err
}

// args derives the arguments of the struct type t for op, with the
// configuration of its input object type for op.
func (reg *TypeRegistry) args(t reflect.Type, op Operation) (FieldConfigArgument, error) {
	k := typeKey{t: t, input: true, args: true, op: op}
	for _, refused := range []typeKey{k.inputKey(), k} {
		if err := reg.refused[refused]; err != nil {
			return nil, err
		}
	}
	if reg.ready[k.inputKey()] {
		return nil, fmt.Errorf("graphql: %v is configured with a ready input object type, so its arguments are not derived from its fields; write them as that type's", k.inputKey())
	}
	config := reg.inputConfigs[k.inputKey()]
	var fields InputObjectConfigFieldMap
	var selected []structField
	var err error
	defaultErr := func() (defaultErr error) {
		reg.depth++
		defer func() { defaultErr = reg.endDerivation() }()
		fields, selected, err = reg.deriveInputFields(k, config.Fields, config.Omit)
		return nil
	}()
	if err == nil {
		err = defaultErr
	}
	if err != nil {
		return nil, err
	}
	maps.Copy(fields, config.Fields)
	args := FieldConfigArgument{}
	for name, field := range fields {
		// A nil field is left out, as NewInputObject leaves it out.
		if field != nil {
			args[name] = &ArgumentConfig{Type: field.Type, DefaultValue: field.DefaultValue, Description: field.Description, DeprecationReason: field.DeprecationReason}
		}
	}
	if op == Delete && len(args) == 0 {
		return nil, fmt.Errorf("graphql: %v has no field; mark the keys of %v with key, or report them with KeyField", k, t)
	}
	if op != 0 && len(args) == 0 {
		// Operation inputs are opt-in, so this is a tag left out.
		return nil, fmt.Errorf("graphql: %v has no field; mark the fields of %v with input, create, update or key", k, t)
	}
	if err := checkDecodable(k, slices.Collect(maps.Keys(args)), selected); err != nil {
		return nil, err
	}
	reg.addReaders(k, selected)
	reg.argsDerived[k.inputKey()] = true
	return args, nil
}

// invalidInput returns an input object that fails with err, named after t:
// the schema skips a type with no name before it checks its error.
func invalidInput(t reflect.Type, err error) *InputObject {
	// Building the fields resets err, so derivedErr keeps it.
	return &InputObject{PrivateName: t.String(), err: err, derivedErr: err}
}

func (reg *TypeRegistry) configureInput(t reflect.Type, config InputOfConfig) error {
	k := typeKey{t: t, input: true, op: config.Operation}
	if !config.Operation.valid() {
		return fmt.Errorf("graphql: %v is not an operation", config.Operation)
	}
	if ready := config.Input; ready != nil {
		config.Input = nil
		if config.Name != "" || config.Description != "" || config.Fields != nil || config.Omit != nil || config.DeprecateInputs {
			// A ready input object gives fields, so the types that promoted
			// the derived ones cannot keep them.
			return reg.refuseWithReaders(k, fmt.Errorf("graphql: %v: a ready InputObject has its own name, description and fields; leave the other fields of InputOfConfig empty", t))
		}
		if err := ready.Error(); err != nil {
			return reg.refuseWithReaders(k, err)
		}
		// A ready input object replaces the fields derived from t.
		return reg.configure(k, ready.Name(), true, true, func() {
			reg.inputConfigs[k] = config
			reg.inputs[k] = ready
			reg.ready[k] = true
		})
	}
	withFields := len(config.Fields) > 0 || len(config.Omit) > 0
	return reg.configure(k, config.Name, withFields, withFields || config.DeprecateInputs, func() {
		config.Fields = maps.Clone(config.Fields)
		config.Omit = slices.Clone(config.Omit)
		reg.inputConfigs[k] = config
	})
}

// input derives the input object type of a struct type for op that reg has
// not derived yet, with its configuration if it has one. It registers the
// type before deriving its fields, so that a field of the same type refers
// to it.
func (reg *TypeRegistry) input(t reflect.Type, op Operation) *InputObject {
	k := typeKey{t: t, input: true, op: op}
	if err := reg.refused[k]; err != nil {
		return invalidInput(t, err)
	}
	if reg.leaves[t] != nil {
		return invalidInput(t, fmt.Errorf("graphql: %v is configured as a scalar or enum, not as an input object type", t))
	}
	config := reg.inputConfigs[k]
	name, err := reg.claimName(k, config.Name)
	if err != nil {
		return invalidInput(t, err)
	}
	fields := InputObjectConfigFieldMap{}
	input := NewInputObject(InputObjectConfig{
		Name:        name,
		Description: config.Description,
		Fields:      fields,
	})
	reg.inputs[k] = input
	reg.names[name] = k

	reg.depth++
	// An invalid default of an input object type is in the type's error.
	defer func() { _ = reg.endDerivation() }()
	derived, selected, err := reg.deriveInputFields(k, config.Fields, config.Omit)
	if err == nil {
		maps.Copy(fields, derived)
		maps.Copy(fields, config.Fields)
		var declared []string
		for name, field := range fields {
			if field != nil {
				declared = append(declared, name)
			}
		}
		switch {
		case len(fields) == 0:
			err = fmt.Errorf("graphql: %v has no field to derive", k)
		default:
			if err = checkDecodable(k, declared, selected); err == nil {
				if cyclic, path := nonNullCycle([]*InputObject{input}, configuredFieldTypes); cyclic != nil {
					err = fmt.Errorf("graphql: cannot reference input object %s within itself through a series of non-null fields: %s", cyclic.Name(), strings.Join(path, "."))
				}
			}
		}
		if err == nil {
			reg.addReaders(k, selected)
		}
	}
	if err != nil {
		input.setDerivedError(err)
	}
	return input
}

// deriveInputFields derives the input fields that k, an input object type or
// arguments, has for the fields of its struct type, except those named in
// given or in omit, and returns the struct fields they come from.
func (reg *TypeRegistry) deriveInputFields(k typeKey, given InputObjectConfigFieldMap, omit []string) (InputObjectConfigFieldMap, []structField, error) {
	selected, err := reg.selectFields(k, func(name string) bool {
		_, ok := given[name]
		return ok
	}, omit)
	if err != nil {
		return nil, nil, err
	}
	fields := InputObjectConfigFieldMap{}
	derived := derivedFields{owner: k, input: reg.inputs[k]}
	for _, f := range selected {
		op := k.op
		if op == Delete || op == Patch && f.key {
			// A struct key takes the input it has in Update, so that every
			// operation takes the same whole key.
			op = Update
		}
		input, err := reg.inputType(f.field.Type, f.options, op)
		if err != nil {
			return nil, nil, fmt.Errorf("graphql: field %s of %v: %w", f.field.Name, k.t, err)
		}
		// A field left out of a patch keeps its value, so a default would
		// overwrite it.
		hasDefault := f.options.defaultValue != "" && k.op != Patch
		field := &InputObjectFieldConfig{Type: input, Description: f.options.description}
		if f.options.deprecated != "" && reg.inputConfigs[k.inputKey()].DeprecateInputs {
			if _, nonNull := input.(*NonNull); nonNull && !hasDefault {
				return nil, nil, fmt.Errorf("graphql: field %s of %v is required, so InputOfConfig.DeprecateInputs cannot deprecate it; make it optional or give it in InputOfConfig.Fields", f.field.Name, k)
			}
			field.DeprecationReason = f.options.deprecated
		}
		fields[f.name] = field
		derived.goNames = append(derived.goNames, f.field.Name)
		derived.fields = append(derived.fields, field)
		if hasDefault {
			reg.defaultsSeen++
			reg.defaults = append(reg.defaults, &pendingDefault{owner: k, input: derived.input, name: f.name, field: field, goName: f.field.Name, literal: f.options.defaultValue})
		}
	}
	reg.fieldsDerived = append(reg.fieldsDerived, derived)
	return fields, selected, nil
}

// derivedFields are the fields derived for an input object type or
// arguments, with the Go names of the struct fields they come from.
type derivedFields struct {
	owner   typeKey
	input   *InputObject
	goNames []string
	fields  []*InputObjectFieldConfig
}

// pendingDefault is a default value of the gql tag that waits for the types
// it reaches to be derived.
type pendingDefault struct {
	// owner is the input object type or the arguments the field is in, and
	// input is that type, or nil for arguments.
	owner   typeKey
	input   *InputObject
	name    string
	field   *InputObjectFieldConfig
	goName  string
	literal string
	// resolving and done mark a default being set and one set or failed,
	// with err.
	resolving, done bool
	err             error
}

// endDerivation ends the derivation of an input object type or arguments.
// When no derivation is left in progress, it sets the default values of the
// fields derived meanwhile, since an input object type that one reaches is
// complete only then. An invalid default makes its type invalid, and so
// every type derived meanwhile that reaches it, as a field of an invalid type
// does. It returns the error of the arguments being derived.
func (reg *TypeRegistry) endDerivation() error {
	reg.depth--
	if reg.depth > 0 {
		return nil
	}
	pending, derived := reg.defaults, reg.fieldsDerived
	reg.defaults, reg.fieldsDerived = nil, nil
	if len(pending) == 0 {
		return nil
	}
	byInput := map[*InputObject]map[string]*pendingDefault{}
	for _, p := range pending {
		if p.input != nil {
			if byInput[p.input] == nil {
				byInput[p.input] = map[string]*pendingDefault{}
			}
			byInput[p.input][p.name] = p
		}
	}
	var argsErr error
	for _, p := range pending {
		resolveDefault(p, byInput)
		switch {
		case p.err == nil:
		case p.input == nil:
			if argsErr == nil {
				argsErr = p.err
			}
		case p.input.Error() == nil:
			p.input.setDerivedError(p.err)
		}
	}
	// A field whose type became invalid makes its type invalid, until no
	// more changes.
	for changed := true; changed; {
		changed = false
		for _, d := range derived {
			if d.input == nil && argsErr != nil || d.input != nil && d.input.Error() != nil {
				continue
			}
			for i, field := range d.fields {
				if err := namedInputError(field.Type); err != nil {
					err = fmt.Errorf("graphql: field %s of %v: %w", d.goNames[i], d.owner.t, err)
					if d.input == nil {
						argsErr = err
					} else {
						d.input.setDerivedError(err)
						changed = true
					}
					break
				}
			}
		}
	}
	return argsErr
}

// namedInputError returns the error of the input object type that t is or
// wraps, if any.
func namedInputError(t Input) error {
	for {
		switch wrapped := t.(type) {
		case *NonNull:
			t, _ = wrapped.OfType.(Input)
		case *List:
			t, _ = wrapped.OfType.(Input)
		case *InputObject:
			return wrapped.Error()
		default:
			return nil
		}
	}
}

// resolveDefault sets the default value of p, after the defaults that its
// literal takes from the fields it leaves out, or records in p.err why it
// cannot. A default that takes one which takes it in turn, or one that is
// invalid, is invalid.
func resolveDefault(p *pendingDefault, byInput map[*InputObject]map[string]*pendingDefault) {
	if p.done {
		return
	}
	p.resolving = true
	value, err := p.value(byInput)
	p.resolving, p.done = false, true
	switch {
	case err != nil:
		p.err = fmt.Errorf("graphql: field %s of %v: default %s %w", p.goName, p.owner.t, p.literal, err)
	case p.input == nil:
		p.field.DefaultValue = value
	default:
		// Validating a default may have defined the fields of the owner
		// without it.
		p.input.fields.change(func() { p.field.DefaultValue = value })
	}
}

// value parses the literal of p and returns the value it gives its field.
func (p *pendingDefault) value(byInput map[*InputObject]map[string]*pendingDefault) (interface{}, error) {
	value, err := parser.ParseValue(parser.ParseParams{Source: p.literal})
	if err != nil {
		return nil, fmt.Errorf("is not a GraphQL value: %w", err)
	}
	if rest := p.literal[value.GetLoc().End:]; !ignoredOnly(rest) {
		return nil, fmt.Errorf("is not a single GraphQL value: %q follows it", rest)
	}
	if err := checkConstant(value); err != nil {
		return nil, err
	}
	if _, isNull := value.(*ast.NullValue); isNull {
		return nil, fmt.Errorf("is the same as no default; leave it out")
	}
	if err := resolveTakenDefaults(value, p.field.Type, byInput); err != nil {
		return nil, err
	}
	if ok, messages := isValidLiteralValue(p.field.Type, value); !ok {
		return nil, fmt.Errorf("is not a valid %v: %s", p.field.Type, strings.Join(messages, " "))
	}
	// A null that the literal gives a field is kept, as in graphql-js.
	defaultValue, _, _ := specValueFromAST(value, p.field.Type, nil)
	return defaultValue, nil
}

// ignoredOnly reports whether s holds only tokens that GraphQL ignores:
// white space, line terminators, commas and comments.
func ignoredOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\n', '\r', ',':
		case '#':
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
		default:
			return false
		}
	}
	return true
}

// resolveTakenDefaults resolves the pending defaults that value, a literal of
// type t, takes from the input object fields it leaves out.
func resolveTakenDefaults(value ast.Value, t Input, byInput map[*InputObject]map[string]*pendingDefault) error {
	switch t := t.(type) {
	case *NonNull:
		ofType, _ := t.OfType.(Input)
		return resolveTakenDefaults(value, ofType, byInput)
	case *List:
		ofType, _ := t.OfType.(Input)
		if list, ok := value.(*ast.ListValue); ok {
			for _, item := range list.Values {
				if err := resolveTakenDefaults(item, ofType, byInput); err != nil {
					return err
				}
			}
			return nil
		}
		return resolveTakenDefaults(value, ofType, byInput)
	case *InputObject:
		object, ok := value.(*ast.ObjectValue)
		if !ok {
			return nil
		}
		given := map[string]bool{}
		for _, field := range object.Fields {
			given[field.Name.Value] = true
			if fieldType, ok := inputFieldType(t, field.Name.Value).(Input); ok {
				if err := resolveTakenDefaults(field.Value, fieldType, byInput); err != nil {
					return err
				}
			}
		}
		pending := byInput[t]
		for _, name := range slices.Sorted(maps.Keys(pending)) {
			q := pending[name]
			if given[name] {
				continue
			}
			if q.resolving {
				return fmt.Errorf("takes the default of field %s of %v, which takes it in turn; give %s a value in the literal", q.goName, q.owner.t, name)
			}
			resolveDefault(q, byInput)
			if q.err != nil {
				return fmt.Errorf("takes the default of field %s of %v, which is invalid", q.goName, q.owner.t)
			}
		}
	}
	return nil
}

// checkConstant reports a variable in value, or an object in it that gives
// a field twice, which the validation of a document would report.
func checkConstant(value ast.Value) error {
	switch value := value.(type) {
	case *ast.Variable:
		return fmt.Errorf("has the variable $%s; a default is a constant", value.Name.Value)
	case *ast.ListValue:
		for _, item := range value.Values {
			if err := checkConstant(item); err != nil {
				return err
			}
		}
	case *ast.ObjectValue:
		given := map[string]bool{}
		for _, field := range value.Fields {
			if given[field.Name.Value] {
				return fmt.Errorf("gives the field %s more than once", field.Name.Value)
			}
			given[field.Name.Value] = true
			if err := checkConstant(field.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkDecodable reports a declaration of input fields or arguments that
// ArgsAs could not decode back into the struct type of k: a struct it rejects,
// such as one with two fields for one name, a struct field that matches more
// than one declared name, or one that would not receive the name derived for
// it. It uses the matching of ArgsAs itself, which decodes every field,
// whatever the configuration omits or gives.
func checkDecodable(k typeKey, declared []string, selected []structField) error {
	info := argStructOf(k.t)
	if info.err != nil {
		return info.err
	}
	derivedFor := map[string][]int{}
	for _, f := range selected {
		derivedFor[f.name] = f.index
	}
	slices.Sort(declared)
	for _, field := range info.fields {
		goName := k.t.FieldByIndex(field.index).Name
		var matches []string
		for _, name := range declared {
			if name == field.name || field.fold && strings.EqualFold(name, field.name) {
				matches = append(matches, name)
			}
		}
		if field.fold && slices.Contains(matches, field.name) {
			// ArgsAs prefers the exact name when the schema declares it.
			matches = []string{field.name}
		}
		if len(matches) > 1 {
			return fmt.Errorf("graphql: field %s of %v matches the names %s, which ArgsAs cannot tell apart; give it a name in a tag", goName, k, strings.Join(matches, ", "))
		}
		for name, index := range derivedFor {
			if slices.Equal(index, field.index) && (len(matches) == 0 || matches[0] != name) {
				return fmt.Errorf("graphql: field %s of %v is declared as %s, which ArgsAs would not decode into it; give it a name in a tag", goName, k, name)
			}
		}
	}
	return nil
}

// nonNullCycle returns an input object that reaches itself through non-null
// input object fields only, which no finite value can fill, and the path of
// field names from it back to it, or nil. It walks the input objects
// reachable from starts, in order, depth first, as graphql-js does, visiting
// each one once. fieldTypes gives the types of the fields of an input object.
func nonNullCycle(starts []*InputObject, fieldTypes func(*InputObject) map[string]Type) (*InputObject, []string) {
	visited := map[*InputObject]bool{}
	// onPath holds the input objects on the current path, with the length of
	// the path of field names when each was entered.
	onPath := map[*InputObject]int{}
	var path []string
	var walk func(input *InputObject) (*InputObject, []string)
	walk = func(input *InputObject) (*InputObject, []string) {
		visited[input] = true
		onPath[input] = len(path)
		types := fieldTypes(input)
		for _, name := range slices.Sorted(maps.Keys(types)) {
			nonNull, ok := types[name].(*NonNull)
			if !ok {
				continue
			}
			next, ok := nonNull.OfType.(*InputObject)
			if !ok {
				continue
			}
			path = append(path, name)
			if at, cyclic := onPath[next]; cyclic {
				return next, slices.Clone(path[at:])
			}
			if !visited[next] {
				if cyclic, cycle := walk(next); cyclic != nil {
					return cyclic, cycle
				}
			}
			path = path[:len(path)-1]
		}
		delete(onPath, input)
		return nil, nil
	}
	for _, start := range starts {
		if !visited[start] {
			if cyclic, cycle := walk(start); cyclic != nil {
				return cyclic, cycle
			}
		}
	}
	return nil, nil
}

// configuredFieldTypes returns the types of the fields of an input object as
// configured with a field map, during derivation, before its fields are
// defined.
func configuredFieldTypes(input *InputObject) map[string]Type {
	fields, _ := input.typeConfig.Fields.(InputObjectConfigFieldMap)
	types := map[string]Type{}
	for name, field := range fields {
		if field != nil {
			types[name] = field.Type
		}
	}
	return types
}

// definedFieldTypes returns the types of the defined fields of an input
// object, as a schema has them.
func definedFieldTypes(input *InputObject) map[string]Type {
	types := map[string]Type{}
	for name, field := range input.Fields() {
		types[name] = field.Type
	}
	return types
}

// assertNoInputCycles reports an input object among names in typeMap, or
// reachable from them, that reaches itself through non-null fields only,
// or that cannot be given a finite value through a OneOf Input Object, with
// the messages of graphql-js. The input objects are walked in the order of
// their names, so the error does not depend on map order.
func assertNoInputCycles(typeMap TypeMap, names []string) error {
	slices.Sort(names)
	var inputs []*InputObject
	for _, name := range names {
		if input, ok := typeMap[name].(*InputObject); ok {
			inputs = append(inputs, input)
		}
	}
	if cyclic, path := nonNullCycle(inputs, definedFieldTypes); cyclic != nil {
		return invariantf(false, "Cannot reference Input Object %q within itself through a series of non-null fields: %q.", cyclic.Name(), strings.Join(path, "."))
	}
	if cyclic, path := infiniteInputCycle(inputs); cyclic != nil {
		return invariantf(false, "Input Object %v cannot be provided a finite value because it references itself through fields: %v.", cyclic, strings.Join(path, ", "))
	}
	return nil
}

// inputType maps a Go type to a GraphQL input type for op, applying the
// nullability of the Go type and the flags of the tag.
func (reg *TypeRegistry) inputType(t reflect.Type, options gqlTag, op Operation) (Input, error) {
	base, nullable, err := reg.inputBase(t, op)
	if err != nil {
		return nil, err
	}
	switch {
	case options.nonNull:
		nullable = false
	case options.nullable:
		nullable = true
	}
	if !nullable {
		return NewNonNull(base), nil
	}
	return base, nil
}

// inputBase returns the GraphQL input type of a Go type for op without
// NonNull, and whether the Go type can hold no value: a pointer, a slice, a
// database null type or an Optional.
func (reg *TypeRegistry) inputBase(t reflect.Type, op Operation) (Input, bool, error) {
	t, nullable, err := derefPointers(t)
	if err != nil {
		return nil, false, err
	}
	if err := reg.refused[typeKey{t: t, input: true, op: op}]; err != nil {
		return nil, false, err
	}
	if err := reg.refused[typeKey{t: t, leaf: true}]; err != nil {
		return nil, false, err
	}
	if leaf := reg.leaves[t]; leaf != nil {
		_, isNull := nullType(t)
		return leaf.(Input), nullable || isNull || t.Kind() == reflect.Slice, nil
	}
	if reg.expanding[t] {
		return nil, false, fmt.Errorf("%v contains itself, so it has no GraphQL type", t)
	}
	if isOptionalType(t) {
		reg.expanding[t] = true
		input, _, err := reg.inputBase(t.Field(0).Type, op)
		delete(reg.expanding, t)
		return input, true, err
	}
	if base, ok := nullType(t); ok {
		reg.expanding[t] = true
		input, _, err := reg.inputBase(base, op)
		delete(reg.expanding, t)
		return input, true, err
	}
	if t == timeType {
		return DateTime, nullable, nil
	}
	if scalar, ok := scalarOf(t); ok {
		return scalar, nullable, nil
	}
	switch t.Kind() {
	case reflect.Array:
		// A GraphQL list has no length, so a value would not fit the array.
		return nil, false, fmt.Errorf("no GraphQL input type for the array %v; use a slice", t)
	case reflect.Slice:
		if op == Patch {
			// A list is given as a whole, and so is each of its items.
			op = Update
		}
		reg.expanding[t] = true
		item, itemNullable, err := reg.inputBase(t.Elem(), op)
		delete(reg.expanding, t)
		if err != nil {
			return nil, false, err
		}
		if !itemNullable {
			item = NewNonNull(item)
		}
		return NewList(item), true, nil
	case reflect.Struct:
		input := reg.inputs[typeKey{t: t, input: true, op: op}]
		if input == nil {
			// An input object type ends the expansion of a field's type: its
			// own fields start new ones.
			outer := reg.expanding
			reg.expanding = map[reflect.Type]bool{}
			input = reg.input(t, op)
			reg.expanding = outer
		}
		if err := input.Error(); err != nil {
			return nil, false, err
		}
		return input, nullable, nil
	}
	return nil, false, fmt.Errorf("no GraphQL type for %v; leave it out with gql:\"-\" or give the field in InputOfConfig.Fields", t)
}
