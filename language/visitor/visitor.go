package visitor

import (
	"fmt"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/typeInfo"
	"reflect"
	"slices"
)

const (
	ActionNoChange = ""
	ActionBreak    = "BREAK"
	ActionSkip     = "SKIP"
	ActionUpdate   = "UPDATE"
)

type KeyMap map[string][]string

// note that the keys are in Capital letters, equivalent to the ast.Node field Names
var QueryDocumentKeys = KeyMap{
	"Name":     []string{},
	"Document": []string{"Definitions"},

	"TypeCoordinate":              []string{"Name"},
	"MemberCoordinate":            []string{"Name", "MemberName"},
	"ArgumentCoordinate":          []string{"Name", "FieldName", "ArgumentName"},
	"DirectiveCoordinate":         []string{"Name"},
	"DirectiveArgumentCoordinate": []string{"Name", "ArgumentName"},

	"OperationDefinition": []string{
		"Name",
		"VariableDefinitions",
		"Directives",
		"SelectionSet",
	},
	"VariableDefinition": []string{
		"Variable",
		"Type",
		"DefaultValue",
		"Directives",
	},
	"Variable":     []string{"Name"},
	"SelectionSet": []string{"Selections"},
	"Field": []string{
		"Alias",
		"Name",
		"Arguments",
		"Directives",
		"SelectionSet",
	},
	"Argument": []string{
		"Name",
		"Value",
	},

	"FragmentSpread": []string{
		"Name",
		"Directives",
	},
	"InlineFragment": []string{
		"TypeCondition",
		"Directives",
		"SelectionSet",
	},
	"FragmentDefinition": []string{
		"Name",
		"TypeCondition",
		"Directives",
		"SelectionSet",
	},

	"IntValue":     []string{},
	"FloatValue":   []string{},
	"StringValue":  []string{},
	"BooleanValue": []string{},
	"NullValue":    []string{},
	"EnumValue":    []string{},
	"ListValue":    []string{"Values"},
	"ObjectValue":  []string{"Fields"},
	"ObjectField": []string{
		"Name",
		"Value",
	},

	"Directive": []string{
		"Name",
		"Arguments",
	},

	"Named":   []string{"Name"},
	"List":    []string{"Type"},
	"NonNull": []string{"Type"},

	"SchemaDefinition": []string{
		"Directives",
		"OperationTypes",
	},
	"OperationTypeDefinition": []string{"Type"},

	"ScalarDefinition": []string{
		"Name",
		"Directives",
	},
	"ObjectDefinition": []string{
		"Name",
		"Interfaces",
		"Directives",
		"Fields",
	},
	"FieldDefinition": []string{
		"Name",
		"Arguments",
		"Type",
		"Directives",
	},
	"InputValueDefinition": []string{
		"Name",
		"Type",
		"DefaultValue",
		"Directives",
	},
	"InterfaceDefinition": []string{
		"Name",
		"Interfaces",
		"Directives",
		"Fields",
	},
	"UnionDefinition": []string{
		"Name",
		"Directives",
		"Types",
	},
	"EnumDefinition": []string{
		"Name",
		"Directives",
		"Values",
	},
	"EnumValueDefinition": []string{
		"Name",
		"Directives",
	},
	"InputObjectDefinition": []string{
		"Name",
		"Directives",
		"Fields",
	},

	"TypeExtensionDefinition": []string{"Definition"},
	"TypeSystemExtension":     []string{"TypeSystemDefinition"},

	"DirectiveDefinition": []string{"Name", "Arguments", "Locations"},
}

type stack struct {
	Index   int
	Keys    []interface{}
	Edits   []*edit
	inSlice bool
}
type edit struct {
	Key   interface{}
	Value interface{}
}

type VisitFuncParams struct {
	Node      interface{}
	Key       interface{}
	Parent    ast.Node
	Path      []interface{}
	Ancestors []ast.Node
}

type VisitFunc func(p VisitFuncParams) (string, interface{})

type NamedVisitFuncs struct {
	Kind  VisitFunc // 1) Named visitors triggered when entering a node a specific kind.
	Leave VisitFunc // 2) Named visitors that trigger upon entering and leaving a node of
	Enter VisitFunc // 2) Named visitors that trigger upon entering and leaving a node of
}

type VisitorOptions struct {
	KindFuncMap map[string]NamedVisitFuncs
	Enter       VisitFunc // 3) Generic visitors that trigger upon entering and leaving any node.
	Leave       VisitFunc // 3) Generic visitors that trigger upon entering and leaving any node.

	EnterKindMap map[string]VisitFunc // 4) Parallel visitors for entering and leaving nodes of a specific kind
	LeaveKindMap map[string]VisitFunc // 4) Parallel visitors for entering and leaving nodes of a specific kind

	// ShareAncestors makes VisitFuncParams.Ancestors a view of the visitor's
	// stack instead of a copy for each call, which keeps visiting linear in
	// the depth of the document. The view is valid only during the call: a
	// visit function must not keep it or write to it. By default each call
	// gets its own copy.
	ShareAncestors bool

	// CopyOnEdit leaves the AST given to Visit unchanged: an edit applies to
	// copies of the nodes from the edited one up to the root, and Visit
	// returns the new root, or root itself when no visit function returned
	// ActionUpdate or when one returned ActionBreak, which drops the pending
	// edits. By default edits are applied to the given nodes, and Visit
	// returns nil when there are none.
	CopyOnEdit bool

	// FixedVisitFuncs states that the visit functions of these options, and
	// the maps that hold them, do not change once the options are given to
	// VisitInParallel, which then looks them up once for each kind of node
	// instead of at every node. By default they are looked up at every node,
	// so that a visit function may change them during a visit.
	FixedVisitFuncs bool
}

// parallelCall is a visitor that VisitInParallel calls for a kind of node:
// its index, and its visit function, or nil when the function is looked up
// at each call.
type parallelCall struct {
	index int
	fn    VisitFunc
}

func Visit(root ast.Node, visitorOpts *VisitorOptions, keyMap KeyMap) interface{} {
	visitorKeys := keyMap
	if visitorKeys == nil {
		visitorKeys = QueryDocumentKeys
	}
	copyOnEdit := visitorOpts != nil && visitorOpts.CopyOnEdit
	broke := false

	var (
		result         interface{}
		newRoot        ast.Node = root
		sstack         []stack
		parent         interface{}
		parentSlice    []interface{}
		inSlice        = false
		prevInSlice    = false
		keys           = []interface{}{root}
		index          = -1
		edits          = []*edit{} // key-value
		path           = []interface{}{}
		ancestors      = []interface{}{}
		ancestorsSlice = [][]interface{}{}
		// ancestorsConcrete mirrors ancestors as ast.Node values, kept in step
		// with it, so that a visit function gets them without copying the
		// whole stack at every node.
		ancestorsConcrete = []ast.Node{}
		// boxedKeys holds the keys of each kind as the interface values the
		// loop reads, built again only when a visit function changed the
		// key map.
		boxedKeys = map[string][]interface{}{}
	)
	// these algorithm must be simple!!!
	// abstract algorithm
Loop:
	for {
		index++

		isLeaving := (len(keys) == index)
		var (
			key       interface{} // string for structs or int for slices
			node      interface{} // ast.Node or can be anything
			nodeSlice []interface{}
		)
		isEdited := (isLeaving && len(edits) != 0)

		if isLeaving {
			key, path = pop(path)

			node = parent
			parent, ancestors = pop(ancestors)
			if len(ancestorsConcrete) > 0 {
				ancestorsConcrete = ancestorsConcrete[:len(ancestorsConcrete)-1]
			}
			nodeSlice = parentSlice
			parentSlice, ancestorsSlice = popNodeSlice(ancestorsSlice)

			if isEdited {
				prevInSlice = inSlice
				if copyOnEdit && !inSlice {
					node = shallowCopy(node)
				}
				editOffset := 0
				for _, edit := range edits {
					if inSlice {
						if isNilNode(edit.Value) {
							nodeSlice = removeNodeByIndex(nodeSlice, edit.Key.(int)-editOffset)
							editOffset++
						} else {
							nodeSlice[edit.Key.(int)-editOffset] = edit.Value
						}
					} else if isRemoval(edit.Value) {
						node = clearNodeField(node, edit.Key.(string))
					} else {
						var isConvertMap bool
						// check if edit.Value implements ast.Node or []ast.Node.
						if !isSlice(edit.Value) {
							if !isStructNode(edit.Value) {
								isConvertMap = true
							}
						} else {
							// check if edit.value slice is ast.nodes
							ev := reflect.ValueOf(edit.Value)
							for i := 0; i < ev.Len(); i++ {
								if !isStructNode(ev.Index(i).Interface()) {
									isConvertMap = true
									break
								}
							}
						}
						if !isConvertMap {
							node = updateNodeField(node, edit.Key.(string), edit.Value)
						} else {
							// non-node needs convert to map
							if todoNode, err := convertMap(node); err != nil {
								panic(err)
							} else {
								todoNode[edit.Key.(string)] = edit.Value
								node = todoNode
							}
						}
					}
				}
			}
			frame := sstack[len(sstack)-1]
			sstack = sstack[:len(sstack)-1]
			index, keys, edits, inSlice = frame.Index, frame.Keys, frame.Edits, frame.inSlice
		} else {
			// get key & value
			parentIsNil := isNilNode(parent)
			if inSlice {
				key = index
			} else if !parentIsNil {
				key = keys[index]
			}
			// get node
			var tmp interface{}
			if !parentIsNil {
				tmp = parent
			} else if len(parentSlice) != 0 {
				tmp = parentSlice
			} else {
				node, nodeSlice = newRoot, []interface{}{}
			}
			if tmp != nil {
				if child, list, ok := children(tmp, key); ok {
					if child != nil {
						node = child
					}
					nodeSlice = list
				} else {
					fieldValue := getFieldValue(tmp, key)
					switch {
					case isNode(fieldValue):
						node = fieldValue.(ast.Node)
					case isSlice(fieldValue):
						nodeSlice = toSliceInterfaces(fieldValue)
					}
				}
			}

			if isNilNode(node) && len(nodeSlice) == 0 {
				continue
			}

			if !inSlice {
				if !isNilNode(parent) {
					path = append(path, key)
				}
			} else {
				if len(parentSlice) != 0 {
					path = append(path, key)
				}
			}
		}

		// get result from visitFn for a node if set
		var result interface{}
		resultIsUndefined := true
		if !isNilNode(node) {
			// Note that since user can potentially return a non-ast.Node from visit functions.
			// if not exist map type for node, nodes implement ast.Node
			parentConcrete, _ := parent.(ast.Node)

			var kind string
			switch tmp := node.(type) {
			case map[string]interface{}:
				kind = tmp["Kind"].(string)
			case ast.Node:
				kind = tmp.GetKind()
			}

			visitFn := GetVisitFn(visitorOpts, kind, isLeaving)
			if visitFn != nil {
				var ancestorsView []ast.Node
				if visitorOpts.ShareAncestors {
					// The capacity is capped so that an append in the visit
					// function cannot overwrite the stack.
					ancestorsView = ancestorsConcrete[:len(ancestorsConcrete):len(ancestorsConcrete)]
				} else {
					ancestorsView = append([]ast.Node{}, ancestorsConcrete...)
				}
				p := VisitFuncParams{
					Node:      node,
					Key:       key,
					Parent:    parentConcrete,
					Path:      path,
					Ancestors: ancestorsView,
				}
				var action string
				switch action, result = visitFn(p); action {
				case ActionBreak:
					broke = true
					break Loop
				case ActionSkip:
					if !isLeaving {
						_, path = pop(path)
						continue
					}
				case ActionUpdate:
					resultIsUndefined = false
					edits = append(edits, &edit{
						Key:   key,
						Value: result,
					})
					if !isLeaving {
						if isNode(result) {
							node = result
						} else {
							_, path = pop(path)
							continue
						}
					}
				}
			}
		}

		// collect back edits on the way out
		if resultIsUndefined && isEdited {
			if !prevInSlice {
				edits = append(edits, &edit{
					Key:   key,
					Value: node,
				})
			} else {
				edits = append(edits, &edit{
					Key:   key,
					Value: nodeSlice,
				})
			}
		}
		if !isLeaving {
			// add to stack
			sstack = append(sstack, stack{
				inSlice: inSlice,
				Index:   index,
				Keys:    keys,
				Edits:   edits,
			})

			// replace keys
			keys, index, edits = []interface{}{}, -1, []*edit{}
			if len(nodeSlice) > 0 {
				inSlice = true
				// The keys of a list are only counted, so the list itself
				// stands for them.
				keys = nodeSlice
			} else {
				inSlice = false
				if !isNilNode(node) {
					kind := node.(ast.Node).GetKind()
					kindKeys := boxedKeys[kind]
					if !sameKeys(kindKeys, visitorKeys[kind]) {
						kindKeys = make([]interface{}, len(visitorKeys[kind]))
						for i, m := range visitorKeys[kind] {
							kindKeys[i] = m
						}
						boxedKeys[kind] = kindKeys
					}
					keys = kindKeys
				}
			}
			ancestors = append(ancestors, parent)
			// A map left by an edit is not an ast.Node; it is passed as nil.
			ancestorConcrete, _ := parent.(ast.Node)
			ancestorsConcrete = append(ancestorsConcrete, ancestorConcrete)
			parent = node
			ancestorsSlice = append(ancestorsSlice, parentSlice)
			parentSlice = nodeSlice
		}

		// loop guard
		if len(sstack) == 0 {
			break Loop
		}
	}
	if copyOnEdit && (broke || len(edits) == 0) {
		// The edits pending at a break never reach the root, so the given
		// tree, which they did not change, is the result.
		return root
	}
	if len(edits) != 0 {
		result = edits[len(edits)-1].Value
	}
	return result
}

// sameKeys reports whether boxed holds exactly keys.
func sameKeys(boxed []interface{}, keys []string) bool {
	if len(boxed) != len(keys) {
		return false
	}
	for i, key := range keys {
		if boxed[i] != key {
			return false
		}
	}
	return true
}

// shallowCopy returns a copy of a node about to be edited, so that the edit
// does not reach the node the caller holds. Slices are already copied while
// visiting, and a map is built by the visit itself.
func shallowCopy(node interface{}) interface{} {
	v := reflect.ValueOf(node)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return node
	}
	c := reflect.New(v.Elem().Type())
	c.Elem().Set(v.Elem())
	return c.Interface()
}

func pop(a []interface{}) (interface{}, []interface{}) {
	if len(a) == 0 {
		return nil, nil
	}
	return a[len(a)-1], a[:len(a)-1]
}

func popNodeSlice(a [][]interface{}) ([]interface{}, [][]interface{}) {
	if len(a) == 0 {
		return nil, nil
	}
	return a[len(a)-1], a[:len(a)-1]
}

func removeNodeByIndex(a []interface{}, pos int) []interface{} {
	if pos < 0 || pos >= len(a) {
		return a
	}
	return append(a[:pos], a[pos+1:]...)
}

func convertMap(src interface{}) (dest map[string]interface{}, err error) {
	if src == nil {
		return
	}

	// return if src is already a map
	dest, ok := src.(map[string]interface{})
	if ok {
		return
	}

	outputMap := make(map[string]interface{})
	val := reflect.ValueOf(src)

	// Dereference pointer if necessary
	if val.Kind() == reflect.Ptr {
		if val.IsNil() {
			return nil, fmt.Errorf("input is a nil pointer")
		}
		val = val.Elem()
	}

	if val.Kind() != reflect.Struct {
		return nil, fmt.Errorf("input is not a struct or pointer to struct")
	}

	typ := val.Type()
	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		fieldName := typ.Field(i).Name

		switch field.Kind() {
		case reflect.Ptr:
			if field.IsNil() {
				outputMap[fieldName] = nil
			} else if field.Elem().Kind() == reflect.Slice {
				// A pointer to a slice, as VariableDefinition.Directives,
				// is the slice in the map.
				outputMap[fieldName] = field.Elem().Interface()
			} else {
				nestedMap, err := convertMap(field.Interface())
				if err != nil {
					return nil, err
				}
				outputMap[fieldName] = nestedMap
			}
		case reflect.Struct:
			nestedMap, err := convertMap(field.Interface())
			if err != nil {
				return nil, err
			}
			outputMap[fieldName] = nestedMap
		case reflect.Interface:
			if field.IsNil() {
				outputMap[fieldName] = nil
			} else {
				concreteValue := field.Elem()
				outputMap[fieldName], _ = convertMap(concreteValue.Interface())
			}
		default:
			outputMap[fieldName] = field.Interface()
		}
	}

	return outputMap, nil
}

// get value by key from struct | slice | map | wrap(prev)
// when obj type is struct, the key's type must be string
// ... slice, ... int
// ... map, ... any type. But the type satisfies map's key definition(feature: compare...)
func getFieldValue(obj interface{}, key interface{}) interface{} {
	var value reflect.Value
	val := reflect.ValueOf(obj)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}
	switch val.Kind() {
	case reflect.Struct:
		value = val.FieldByName(key.(string))
	case reflect.Map:
		value = val.MapIndex(reflect.ValueOf(key))
	case reflect.Slice:
		if index, ok := key.(int); !ok {
			return nil
		} else if index >= 0 || val.Len() > index {
			value = val.Index(index)
		}
	}
	if !value.IsValid() {
		return nil
	}
	// A pointer to a slice, as VariableDefinition.Directives, is visited as
	// the slice.
	if value.Kind() == reflect.Pointer && value.Type().Elem().Kind() == reflect.Slice {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	return value.Interface()
}

// children returns what Visit descends into for key in parent: a node, a
// list of nodes, or neither when there is nothing there. It knows the nodes
// of executable documents and the lists Visit builds from them; ok is false
// for anything else, which the caller reads through getFieldValue.
func children(parent interface{}, key interface{}) (child ast.Node, list []interface{}, ok bool) {
	if elements, isList := parent.([]interface{}); isList {
		index, isIndex := key.(int)
		if !isIndex || index < 0 || index >= len(elements) {
			return nil, nil, false
		}
		child, ok = elements[index].(ast.Node)
		return child, nil, ok
	}
	name, isName := key.(string)
	if !isName {
		return nil, nil, false
	}
	switch n := parent.(type) {
	case *ast.Document:
		if name == "Definitions" {
			return nil, nodeList(n.Definitions), true
		}
	case *ast.OperationDefinition:
		switch name {
		case "Name":
			return nameNode(n.Name), nil, true
		case "VariableDefinitions":
			return nil, nodeList(n.VariableDefinitions), true
		case "Directives":
			return nil, nodeList(n.Directives), true
		case "SelectionSet":
			return selectionSetNode(n.SelectionSet), nil, true
		}
	case *ast.VariableDefinition:
		switch name {
		case "Variable":
			if n.Variable != nil {
				return n.Variable, nil, true
			}
			return nil, nil, true
		case "Type":
			return n.Type, nil, true
		case "DefaultValue":
			return n.DefaultValue, nil, true
		}
	case *ast.Variable:
		if name == "Name" {
			return nameNode(n.Name), nil, true
		}
	case *ast.SelectionSet:
		if name == "Selections" {
			return nil, nodeList(n.Selections), true
		}
	case *ast.Field:
		switch name {
		case "Alias":
			return nameNode(n.Alias), nil, true
		case "Name":
			return nameNode(n.Name), nil, true
		case "Arguments":
			return nil, nodeList(n.Arguments), true
		case "Directives":
			return nil, nodeList(n.Directives), true
		case "SelectionSet":
			return selectionSetNode(n.SelectionSet), nil, true
		}
	case *ast.Argument:
		switch name {
		case "Name":
			return nameNode(n.Name), nil, true
		case "Value":
			return n.Value, nil, true
		}
	case *ast.FragmentSpread:
		switch name {
		case "Name":
			return nameNode(n.Name), nil, true
		case "Directives":
			return nil, nodeList(n.Directives), true
		}
	case *ast.InlineFragment:
		switch name {
		case "TypeCondition":
			return namedNode(n.TypeCondition), nil, true
		case "Directives":
			return nil, nodeList(n.Directives), true
		case "SelectionSet":
			return selectionSetNode(n.SelectionSet), nil, true
		}
	case *ast.FragmentDefinition:
		switch name {
		case "Name":
			return nameNode(n.Name), nil, true
		case "TypeCondition":
			return namedNode(n.TypeCondition), nil, true
		case "Directives":
			return nil, nodeList(n.Directives), true
		case "SelectionSet":
			return selectionSetNode(n.SelectionSet), nil, true
		}
	case *ast.Directive:
		switch name {
		case "Name":
			return nameNode(n.Name), nil, true
		case "Arguments":
			return nil, nodeList(n.Arguments), true
		}
	case *ast.Named:
		if name == "Name" {
			return nameNode(n.Name), nil, true
		}
	case *ast.List:
		if name == "Type" {
			return n.Type, nil, true
		}
	case *ast.NonNull:
		if name == "Type" {
			return n.Type, nil, true
		}
	case *ast.ListValue:
		if name == "Values" {
			return nil, nodeList(n.Values), true
		}
	case *ast.ObjectValue:
		if name == "Fields" {
			return nil, nodeList(n.Fields), true
		}
	case *ast.ObjectField:
		switch name {
		case "Name":
			return nameNode(n.Name), nil, true
		case "Value":
			return n.Value, nil, true
		}
	}
	return nil, nil, false
}

// nodeList returns the nodes of a field as the list Visit walks, which is a
// copy, so that an edit does not reach the slice of the node it came from.
func nodeList[T any](nodes []T) []interface{} {
	if len(nodes) == 0 {
		return nil
	}
	list := make([]interface{}, len(nodes))
	for i, node := range nodes {
		list[i] = node
	}
	return list
}

// nameNode, namedNode and selectionSetNode return a nil ast.Node, instead of
// one that holds a nil pointer, for a field that is not set.
func nameNode(n *ast.Name) ast.Node {
	if n == nil {
		return nil
	}
	return n
}

func namedNode(n *ast.Named) ast.Node {
	if n == nil {
		return nil
	}
	return n
}

func selectionSetNode(n *ast.SelectionSet) ast.Node {
	if n == nil {
		return nil
	}
	return n
}

// currently only supports update struct field value
func updateNodeField(src interface{}, targetName string, target interface{}) interface{} {
	var isPtr bool
	srcVal := reflect.ValueOf(src)
	// verify condition
	if srcVal.Kind() == reflect.Ptr {
		isPtr = true
		srcVal = srcVal.Elem()
	}
	targetVal := reflect.ValueOf(target)
	if srcVal.Kind() != reflect.Struct {
		return src
	}
	srcFieldValue := srcVal.FieldByName(targetName)
	if srcFieldValue.IsValid() && targetVal.Kind() == reflect.Slice &&
		srcFieldValue.Kind() == reflect.Pointer && srcFieldValue.Type().Elem().Kind() == reflect.Slice {
		// A pointer to a slice, as VariableDefinition.Directives, is set to
		// point to a new slice with the edited items.
		// No items leave it nil, as for a node without them.
		items := reflect.Zero(srcFieldValue.Type())
		if targetVal.Len() > 0 {
			items = reflect.New(srcFieldValue.Type().Elem())
			items.Elem().Set(reflect.MakeSlice(srcFieldValue.Type().Elem(), targetVal.Len(), targetVal.Len()))
			for index := 0; index < targetVal.Len(); index++ {
				items.Elem().Index(index).Set(reflect.ValueOf(targetVal.Index(index).Interface()))
			}
		}
		targetVal = items
	}
	if srcFieldValue.IsValid() && srcFieldValue.Kind() == reflect.Interface && targetVal.IsValid() {
		// A field of an interface type, as Argument.Value, holds any node
		// that implements it.
		// A field is settable only when src is a pointer, so the node
		// returned is always one.
		if !targetVal.Type().AssignableTo(srcFieldValue.Type()) || !srcFieldValue.CanSet() {
			return src
		}
		srcFieldValue.Set(targetVal)
		return srcVal.Addr().Interface()
	}
	if !srcFieldValue.IsValid() || srcFieldValue.Kind() != targetVal.Kind() {
		return src
	}

	if srcFieldValue.CanSet() {
		if srcFieldValue.Kind() == reflect.Slice {
			items := reflect.MakeSlice(srcFieldValue.Type(), targetVal.Len(), targetVal.Len())
			for index := 0; index < items.Len(); index++ {
				tmp := targetVal.Index(index).Interface()
				items.Index(index).Set(reflect.ValueOf(tmp))
			}
			srcFieldValue.Set(items)
		} else {
			srcFieldValue.Set(targetVal)
		}
	}
	if isPtr {
		return srcVal.Addr().Interface()
	}
	return srcVal.Interface()
}

func toSliceInterfaces(src interface{}) []interface{} {
	var list []interface{}
	value := reflect.ValueOf(src)
	if value.Kind() == reflect.Ptr {
		value = value.Elem()
	}
	if value.Kind() != reflect.Slice {
		return nil
	}
	for index := 0; index < value.Len(); index++ {
		list = append(list, value.Index(index).Interface())
	}
	return list
}

func isSlice(value interface{}) bool {
	if value == nil {
		return false
	}
	typ := reflect.TypeOf(value)
	if typ.Kind() == reflect.Slice {
		return true
	}
	return false
}

// isRemoval reports whether value, returned with ActionUpdate, removes the
// node: nil, or a nil pointer to a node such as (*ast.StringValue)(nil). A
// nil pointer of another type is a value, as any other value that is not a
// node.
func isRemoval(value interface{}) bool {
	if value == nil {
		return true
	}
	if _, ok := value.(ast.Node); !ok {
		return false
	}
	v := reflect.ValueOf(value)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// clearNodeField sets the field name of node, a pointer to a struct, to the
// zero value when the field holds a pointer, interface, slice or map, and
// returns node. A node that is a map, as an earlier edit makes, gets nil
// under name; any other node, such as a struct value that implements
// ast.Node outside this module, is turned into such a map, as for other
// values that are not nodes.
func clearNodeField(node interface{}, name string) interface{} {
	if m, ok := node.(map[string]interface{}); ok {
		m[name] = nil
		return m
	}
	v := reflect.ValueOf(node)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		// convertMap fails only for a nil pointer or a value that is not a
		// struct, and neither has fields that an edit could reach.
		m, _ := convertMap(node)
		m[name] = nil
		return m
	}
	// A name that is no field gives an invalid value, whose kind matches no
	// case.
	switch field := v.Elem().FieldByName(name); field.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		if field.CanSet() {
			field.Set(reflect.Zero(field.Type()))
		}
	}
	return node
}

func isStructNode(node interface{}) bool {
	if node == nil {
		return false
	}
	value := reflect.ValueOf(node)
	if value.Kind() == reflect.Ptr {
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		_, ok := node.(ast.Node)
		return ok
	}
	return false
}

// notice: type: Named, List or NonNull maybe map type
// and it can't be asserted to ast.Node
func isNode(node interface{}) bool {
	if node == nil {
		return false
	}
	val := reflect.ValueOf(node)
	if !val.IsValid() {
		return false
	}
	switch val.Kind() {
	case reflect.Map:
		return true
	case reflect.Ptr:
		val = val.Elem()
	}
	_, ok := node.(ast.Node)
	return ok
}

func isNilNode(node interface{}) bool {
	if node == nil {
		return true
	}
	val := reflect.ValueOf(node)
	if !val.IsValid() {
		return true
	}
	switch val.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Slice:
		return val.IsNil()
	case reflect.Bool:
		return node.(bool)
	}
	return false
}

// VisitInParallel Creates a new visitor instance which delegates to many visitors to run in
// parallel. Each visitor will be visited for each node before moving on.
//
// If a prior visitor edits a node, no following visitors will see that node.
func VisitInParallel(visitorOptsSlice ...*VisitorOptions) *VisitorOptions {
	// state holds, for each visitor, visiting, stopped after it returned
	// ActionBreak, or, after it skipped a node, how many nodes entered since
	// then are still to be left before that node is. Counting the frames
	// instead of comparing nodes keeps it right when the node left is not the
	// one entered, as when an edit replaces it or CopyOnEdit copies it.
	const (
		visiting = -1
		stopped  = -2
	)
	state := make([]int, len(visitorOptsSlice))
	for i := range state {
		state[i] = visiting
	}
	// away counts the visitors that are not visiting; while it is zero, as
	// for most nodes, there are no frames to count.
	away := 0

	// With visitors that set FixedVisitFuncs, calls returns for a kind the
	// visitors to call, those of them with no function for it left out,
	// found once. Without any, it returns every visitor, each looked up at
	// each call.
	anyFixed := false
	for _, visitorOpts := range visitorOptsSlice {
		anyFixed = anyFixed || (visitorOpts != nil && visitorOpts.FixedVisitFuncs)
	}
	var every, found []parallelCall
	if !anyFixed {
		for i, visitorOpts := range visitorOptsSlice {
			if visitorOpts != nil {
				every = append(every, parallelCall{index: i})
			}
		}
	}
	fixed := map[string][2][]parallelCall{}
	calls := func(kind string, isLeaving bool) []parallelCall {
		if !anyFixed {
			return every
		}
		lists, ok := fixed[kind]
		if !ok {
			for direction, leaving := range [2]bool{false, true} {
				found = found[:0]
				for i, visitorOpts := range visitorOptsSlice {
					if visitorOpts == nil {
						continue
					}
					call := parallelCall{index: i}
					if visitorOpts.FixedVisitFuncs {
						if call.fn = GetVisitFn(visitorOpts, kind, leaving); call.fn == nil {
							continue
						}
					}
					found = append(found, call)
				}
				lists[direction] = slices.Clone(found)
			}
			fixed[kind] = lists
		}
		if isLeaving {
			return lists[1]
		}
		return lists[0]
	}

	return &VisitorOptions{
		Enter: func(p VisitFuncParams) (string, interface{}) {
			action, result := ActionNoChange, interface{}(nil)
			var skipped []int
			if node, ok := p.Node.(ast.Node); ok {
				kind := node.GetKind()
				for _, call := range calls(kind, false) {
					i := call.index
					if state[i] != visiting {
						continue
					}
					fn := call.fn
					if fn == nil {
						if fn = GetVisitFn(visitorOptsSlice[i], kind, false); fn == nil {
							continue
						}
					}
					switch a, r := fn(p); a {
					case ActionSkip:
						skipped = append(skipped, i)
					case ActionBreak:
						state[i] = stopped
						away++
					case ActionUpdate:
						action, result = ActionUpdate, r
					}
					if action == ActionUpdate {
						break
					}
				}
			}
			// A node removed, also by a typed nil, or replaced by a non-node
			// on enter is never left, so it does not count.
			if action == ActionUpdate && (!isNode(result) || isNilNode(result)) {
				return action, result
			}
			if away != 0 {
				for i, n := range state {
					if n >= 0 {
						state[i] = n + 1
					}
				}
			}
			for _, i := range skipped {
				state[i] = 0
				away++
			}
			return action, result
		},
		Leave: func(p VisitFuncParams) (string, interface{}) {
			var resumed []int
			if away != 0 {
				for i, n := range state {
					if n == 0 {
						// The skipped node itself; its visitor gets no
						// Leave for it.
						state[i] = visiting
						away--
						resumed = append(resumed, i)
					} else if n > 0 {
						state[i] = n - 1
					}
				}
			}
			node, ok := p.Node.(ast.Node)
			if !ok {
				return ActionNoChange, nil
			}
			kind := node.GetKind()
			for _, call := range calls(kind, true) {
				i := call.index
				if state[i] != visiting || slices.Contains(resumed, i) {
					continue
				}
				fn := call.fn
				if fn == nil {
					if fn = GetVisitFn(visitorOptsSlice[i], kind, true); fn == nil {
						continue
					}
				}
				switch action, result := fn(p); action {
				case ActionBreak:
					state[i] = stopped
					away++
				case ActionUpdate:
					return ActionUpdate, result
				}
			}
			return ActionNoChange, nil
		},
	}
}

// VisitWithTypeInfo Creates a new visitor instance which maintains a provided TypeInfo instance
// along with visiting visitor.
func VisitWithTypeInfo(ttypeInfo typeInfo.TypeInfoI, visitorOpts *VisitorOptions) *VisitorOptions {
	return &VisitorOptions{
		Enter: func(p VisitFuncParams) (string, interface{}) {
			if node, ok := p.Node.(ast.Node); ok {
				ttypeInfo.Enter(node)
				fn := GetVisitFn(visitorOpts, node.GetKind(), false)
				if fn != nil {
					action, result := fn(p)
					if action == ActionUpdate {
						ttypeInfo.Leave(node)
						if isNode(result) {
							if result, ok := result.(ast.Node); ok {
								ttypeInfo.Enter(result)
							}
						}
					}
					return action, result
				}
			}
			return ActionNoChange, nil
		},
		Leave: func(p VisitFuncParams) (string, interface{}) {
			action := ActionNoChange
			var result interface{}
			if node, ok := p.Node.(ast.Node); ok {
				fn := GetVisitFn(visitorOpts, node.GetKind(), true)
				if fn != nil {
					action, result = fn(p)
				}
				ttypeInfo.Leave(node)
			}
			return action, result
		},
	}
}

// GetVisitFn Given a visitor instance, if it is leaving or not, and a node kind, return
// the function the visitor runtime should call.
// priority [high->low] in VisitorOptions:
// KindFuncMap{Kind> {Leave, Enter}} > {Leave, Enter} > {EnterKindMap, LeaveKindMap}
func GetVisitFn(visitorOpts *VisitorOptions, kind string, isLeaving bool) VisitFunc {
	if visitorOpts == nil {
		return nil
	}
	if kindVisitor, ok := visitorOpts.KindFuncMap[kind]; ok {
		if !isLeaving && kindVisitor.Kind != nil {
			// { Kind() {} }
			return kindVisitor.Kind
		} else if isLeaving {
			// { Kind: { leave() {} } }
			return kindVisitor.Leave
		} else {
			// { Kind: { enter() {} } }
			return kindVisitor.Enter
		}
	}
	if isLeaving {
		// { leave() {} }
		if genericVisitor := visitorOpts.Leave; genericVisitor != nil {
			return genericVisitor
		}
		if specificKindVisitor, ok := visitorOpts.LeaveKindMap[kind]; ok {
			// { leave: { Kind() {} } }
			return specificKindVisitor
		}

	} else {
		// { enter() {} }
		if genericVisitor := visitorOpts.Enter; genericVisitor != nil {
			return genericVisitor
		}
		if specificKindVisitor, ok := visitorOpts.EnterKindMap[kind]; ok {
			// { enter: { Kind() {} } }
			return specificKindVisitor
		}
	}
	return nil
}
