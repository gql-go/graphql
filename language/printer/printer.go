package printer

import (
	"fmt"
	"strconv"
	"strings"

	"reflect"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

func getMapValue(m map[string]interface{}, key string) interface{} {
	tokens := strings.Split(key, ".")
	valMap := m
	for _, token := range tokens {
		v, ok := valMap[token]
		if !ok {
			return nil
		}
		switch v := v.(type) {
		case []interface{}:
			return v
		case map[string]interface{}:
			valMap = v
			continue
		default:
			return v
		}
	}
	return valMap
}
func getMapSliceValue(m map[string]interface{}, key string) []interface{} {
	tokens := strings.Split(key, ".")
	valMap := m
	for _, token := range tokens {
		v, ok := valMap[token]
		if !ok {
			return []interface{}{}
		}
		switch v := v.(type) {
		case []interface{}:
			return v
		}
		break
	}
	return []interface{}{}
}
func getMapValueString(m map[string]interface{}, key string) string {
	tokens := strings.Split(key, ".")
	valMap := m
	for _, token := range tokens {
		v, ok := valMap[token]
		if !ok {
			return ""
		}
		if v == nil {
			return ""
		}
		switch v := v.(type) {
		case map[string]interface{}:
			valMap = v
			continue
		case string:
			return v
		default:
			return fmt.Sprintf("%v", v)
		}
	}
	return ""
}

// describedBy gives getDescription the description of a node that is not an
// ast.DescribableNode.
type describedBy struct{ description *ast.StringValue }

func (d describedBy) GetDescription() *ast.StringValue { return d.description }

// variableDefinitions prints the variable definitions of an operation, one
// per line when one of them, with its description, takes several, as
// graphql-js prints them.
func variableDefinitions(defs []string) string {
	for _, def := range defs {
		if strings.Contains(def, "\n") {
			return wrap("(\n", join(defs, "\n"), "\n)")
		}
	}
	return wrap("(", join(defs, ", "), ")")
}

func getDescription(raw interface{}) string {
	var desc string
	present := false

	switch node := raw.(type) {
	case ast.DescribableNode:
		if sval := node.GetDescription(); sval != nil {
			desc, present = sval.Value, true
		}
	case map[string]interface{}:
		if description, ok := getMapValue(node, "Description").(map[string]interface{}); ok {
			desc, present = getMapValueString(description, "Value"), true
		}
	}
	if present && desc == "" {
		// An empty description is still one, as graphql-js prints it.
		return `""`
	}
	if desc != "" {
		// A block string value is normalized when parsed; a description that
		// would change is printed as a string, as graphql-js does.
		if !isPrintableAsBlockString(desc) {
			return printString(desc)
		}
		const delimiter = `"""`
		desc = strings.ReplaceAll(desc, delimiter, `\`+delimiter)
		if strings.ContainsRune(desc, '\n') {
			return delimiter + "\n" + desc + "\n" + delimiter
		}
		// Keep a trailing quote or backslash separate from the closing delimiter.
		if strings.HasSuffix(desc, `"`) || strings.HasSuffix(desc, `\`) {
			return delimiter + desc + "\n" + delimiter
		}
		return delimiter + desc + delimiter
	}
	return desc
}

// isPrintableAsBlockString reports whether a block string holding value
// parses back to value: it has no control characters but tab and newline,
// no carriage return, no leading or trailing blank line, and no indentation
// common to every line after the first. It follows graphql-js.
func isPrintableAsBlockString(value string) bool {
	isEmptyLine, hasIndent, hasCommonIndent, seenNonEmptyLine := true, false, true, false
	for _, r := range value {
		switch {
		case r == '\r':
			return false
		case r < 0x20 && r != '\t' && r != '\n':
			return false
		case r == '\n':
			if isEmptyLine && !seenNonEmptyLine {
				return false
			}
			seenNonEmptyLine, isEmptyLine, hasIndent = true, true, false
		case r == '\t' || r == ' ':
			hasIndent = hasIndent || isEmptyLine
		default:
			hasCommonIndent = hasCommonIndent && hasIndent
			isEmptyLine = false
		}
	}
	if isEmptyLine {
		return false
	}
	return !hasCommonIndent || !seenNonEmptyLine
}

// printString prints value as a GraphQL string, escaping quotes,
// backslashes and control characters, as graphql-js does.
func printString(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r >= 0x7f && r <= 0x9f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func toSliceString(slice interface{}) []string {
	if slice == nil {
		return []string{}
	}
	res := []string{}
	switch reflect.TypeOf(slice).Kind() {
	case reflect.Slice:
		s := reflect.ValueOf(slice)
		for i := 0; i < s.Len(); i++ {
			elem := s.Index(i)
			elemInterface := elem.Interface()
			if elem, ok := elemInterface.(string); ok {
				res = append(res, elem)
			}
		}
		return res
	default:
		return res
	}
}

func join(str []string, sep string) string {
	ss := []string{}
	// filter out empty strings
	for _, s := range str {
		if s == "" {
			continue
		}
		ss = append(ss, s)
	}
	return strings.Join(ss, sep)
}

func wrap(start, maybeString, end string) string {
	if maybeString == "" {
		return maybeString
	}
	return start + maybeString + end
}

// Given array, print each item on its own line, wrapped in an indented "{ }" block.
func block(maybeArray interface{}) string {
	s := toSliceString(maybeArray)
	if len(s) == 0 {
		return "{}"
	}
	return indent("{\n"+join(s, "\n")) + "\n}"
}

// definitionBlock is block for the fields or values of a definition, which
// has no block when they are nil.
func definitionBlock(items interface{}) string {
	if v := reflect.ValueOf(items); !v.IsValid() || v.Kind() == reflect.Slice && v.IsNil() {
		return ""
	}
	return block(items)
}

func indent(maybeString interface{}) string {
	if maybeString == nil {
		return ""
	}
	switch str := maybeString.(type) {
	case string:
		return strings.Replace(str, "\n", "\n  ", -1)
	}
	return ""
}

var printDocASTReducer = map[string]visitor.VisitFunc{
	"Name": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.Name:
			return visitor.ActionUpdate, node.Value
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValue(node, "Value")
		}
		return visitor.ActionNoChange, nil
	},
	"Variable": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.Variable:
			return visitor.ActionUpdate, fmt.Sprintf("$%v", node.Name)
		case map[string]interface{}:
			return visitor.ActionUpdate, "$" + getMapValueString(node, "Name")
		}
		return visitor.ActionNoChange, nil
	},

	// Document
	"Document": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.Document:
			definitions := toSliceString(node.Definitions)
			return visitor.ActionUpdate, join(definitions, "\n\n") + "\n"
		case map[string]interface{}:
			definitions := toSliceString(getMapValue(node, "Definitions"))
			return visitor.ActionUpdate, join(definitions, "\n\n") + "\n"
		}
		return visitor.ActionNoChange, nil
	},
	"OperationDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.OperationDefinition:
			op := string(node.Operation)
			var name string
			if node.Name != nil {
				name = node.Name.Value
			}

			varDefs := variableDefinitions(toSliceString(node.VariableDefinitions))
			directives := join(toSliceString(node.Directives), " ")
			selectionSet := fmt.Sprintf("%v", node.SelectionSet)
			desc := getDescription(describedBy{node.Description})
			// Anonymous queries with no description, directives or variable
			// definitions can use the query short form.
			str := ""
			if desc == "" && name == "" && directives == "" && varDefs == "" && op == ast.OperationTypeQuery {
				str = selectionSet
			} else {
				str = wrap("", desc, "\n") + join([]string{
					op,
					join([]string{name, varDefs}, ""),
					directives,
					selectionSet,
				}, " ")
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:

			op := getMapValueString(node, "Operation")
			name := getMapValueString(node, "Name")

			varDefs := variableDefinitions(toSliceString(getMapValue(node, "VariableDefinitions")))
			directives := join(toSliceString(getMapValue(node, "Directives")), " ")
			selectionSet := getMapValueString(node, "SelectionSet")
			desc := getDescription(node)
			str := ""
			if desc == "" && name == "" && directives == "" && varDefs == "" && op == ast.OperationTypeQuery {
				str = selectionSet
			} else {
				str = wrap("", desc, "\n") + join([]string{
					op,
					join([]string{name, varDefs}, ""),
					directives,
					selectionSet,
				}, " ")
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"VariableDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.VariableDefinition:
			variable := fmt.Sprintf("%v", node.Variable)
			ttype := fmt.Sprintf("%v", node.Type)
			defaultValue := fmt.Sprintf("%v", node.DefaultValue)
			desc := getDescription(describedBy{node.Description})

			return visitor.ActionUpdate, wrap("", desc, "\n") + variable + ": " + ttype + wrap(" = ", defaultValue, "")
		case map[string]interface{}:

			variable := getMapValueString(node, "Variable")
			ttype := getMapValueString(node, "Type")
			defaultValue := getMapValueString(node, "DefaultValue")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}

			return visitor.ActionUpdate, wrap("", getDescription(node), "\n") + variable + ": " + ttype + wrap(" = ", defaultValue, "") + wrap(" ", join(directives, " "), "")

		}
		return visitor.ActionNoChange, nil
	},
	"SelectionSet": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.SelectionSet:
			str := block(node.Selections)
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			selections := getMapValue(node, "Selections")
			str := block(selections)
			return visitor.ActionUpdate, str

		}
		return visitor.ActionNoChange, nil
	},
	"Field": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.Argument:
			name := fmt.Sprintf("%v", node.Name)
			value := fmt.Sprintf("%v", node.Value)
			return visitor.ActionUpdate, name + ": " + value
		case map[string]interface{}:

			alias := getMapValueString(node, "Alias")
			name := getMapValueString(node, "Name")
			args := toSliceString(getMapValue(node, "Arguments"))
			directives := toSliceString(getMapValue(node, "Directives"))
			selectionSet := getMapValueString(node, "SelectionSet")

			str := join(
				[]string{
					wrap("", alias, ": ") + name + wrap("(", join(args, ", "), ")"),
					join(directives, " "),
					selectionSet,
				},
				" ",
			)
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"Argument": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.FragmentSpread:
			name := fmt.Sprintf("%v", node.Name)
			directives := toSliceString(node.Directives)
			return visitor.ActionUpdate, "..." + name + wrap(" ", join(directives, " "), "")
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			value := getMapValueString(node, "Value")
			return visitor.ActionUpdate, name + ": " + value
		}
		return visitor.ActionNoChange, nil
	},

	// Fragments
	"FragmentSpread": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.InlineFragment:
			typeCondition := fmt.Sprintf("%v", node.TypeCondition)
			directives := toSliceString(node.Directives)
			selectionSet := fmt.Sprintf("%v", node.SelectionSet)
			return visitor.ActionUpdate, "... on " + typeCondition + " " + wrap("", join(directives, " "), " ") + selectionSet
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			directives := toSliceString(getMapValue(node, "Directives"))
			return visitor.ActionUpdate, "..." + name + wrap(" ", join(directives, " "), "")
		}
		return visitor.ActionNoChange, nil
	},
	"InlineFragment": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case map[string]interface{}:
			typeCondition := getMapValueString(node, "TypeCondition")
			directives := toSliceString(getMapValue(node, "Directives"))
			selectionSet := getMapValueString(node, "SelectionSet")
			return visitor.ActionUpdate,
				join([]string{
					"...",
					wrap("on ", typeCondition, ""),
					join(directives, " "),
					selectionSet,
				}, " ")
		}
		return visitor.ActionNoChange, nil
	},
	"FragmentDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.FragmentDefinition:
			name := fmt.Sprintf("%v", node.Name)
			typeCondition := fmt.Sprintf("%v", node.TypeCondition)
			directives := toSliceString(node.Directives)
			selectionSet := fmt.Sprintf("%v", node.SelectionSet)
			desc := getDescription(describedBy{node.Description})
			return visitor.ActionUpdate, wrap("", desc, "\n") + "fragment " + name + " on " + typeCondition + " " + wrap("", join(directives, " "), " ") + selectionSet
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			typeCondition := getMapValueString(node, "TypeCondition")
			directives := toSliceString(getMapValue(node, "Directives"))
			selectionSet := getMapValueString(node, "SelectionSet")
			return visitor.ActionUpdate, wrap("", getDescription(node), "\n") + "fragment " + name + " on " + typeCondition + " " + wrap("", join(directives, " "), " ") + selectionSet
		}
		return visitor.ActionNoChange, nil
	},

	// Value
	"IntValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.IntValue:
			return visitor.ActionUpdate, fmt.Sprintf("%v", node.Value)
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Value")
		}
		return visitor.ActionNoChange, nil
	},
	"FloatValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.FloatValue:
			return visitor.ActionUpdate, fmt.Sprintf("%v", node.Value)
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Value")
		}
		return visitor.ActionNoChange, nil
	},
	"StringValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.StringValue:
			return visitor.ActionUpdate, printString(node.Value)
		case map[string]interface{}:
			return visitor.ActionUpdate, `"` + getMapValueString(node, "Value") + `"`
		}
		return visitor.ActionNoChange, nil
	},
	"BooleanValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.BooleanValue:
			return visitor.ActionUpdate, fmt.Sprintf("%v", node.Value)
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Value")
		}
		return visitor.ActionNoChange, nil
	},
	"NullValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		return visitor.ActionUpdate, "null"
	},
	"EnumValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.EnumValue:
			return visitor.ActionUpdate, fmt.Sprintf("%v", node.Value)
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Value")
		}
		return visitor.ActionNoChange, nil
	},
	"ListValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.ListValue:
			return visitor.ActionUpdate, "[" + join(toSliceString(node.Values), ", ") + "]"
		case map[string]interface{}:
			return visitor.ActionUpdate, "[" + join(toSliceString(getMapValue(node, "Values")), ", ") + "]"
		}
		return visitor.ActionNoChange, nil
	},
	"ObjectValue": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.ObjectValue:
			return visitor.ActionUpdate, "{" + join(toSliceString(node.Fields), ", ") + "}"
		case map[string]interface{}:
			return visitor.ActionUpdate, "{" + join(toSliceString(getMapValue(node, "Fields")), ", ") + "}"
		}
		return visitor.ActionNoChange, nil
	},
	"ObjectField": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.ObjectField:
			name := fmt.Sprintf("%v", node.Name)
			value := fmt.Sprintf("%v", node.Value)
			return visitor.ActionUpdate, name + ": " + value
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			value := getMapValueString(node, "Value")
			return visitor.ActionUpdate, name + ": " + value
		}
		return visitor.ActionNoChange, nil
	},

	// Directive
	"Directive": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.Directive:
			name := fmt.Sprintf("%v", node.Name)
			args := toSliceString(node.Arguments)
			return visitor.ActionUpdate, "@" + name + wrap("(", join(args, ", "), ")")
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			args := toSliceString(getMapValue(node, "Arguments"))
			return visitor.ActionUpdate, "@" + name + wrap("(", join(args, ", "), ")")
		}
		return visitor.ActionNoChange, nil
	},

	// Schema Coordinates
	"TypeCoordinate": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Name")
		}
		return visitor.ActionNoChange, nil
	},
	"MemberCoordinate": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Name") + "." + getMapValueString(node, "MemberName")
		}
		return visitor.ActionNoChange, nil
	},
	"ArgumentCoordinate": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Name") + "." + getMapValueString(node, "FieldName") + "(" + getMapValueString(node, "ArgumentName") + ":)"
		}
		return visitor.ActionNoChange, nil
	},
	"DirectiveCoordinate": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case map[string]interface{}:
			return visitor.ActionUpdate, "@" + getMapValueString(node, "Name")
		}
		return visitor.ActionNoChange, nil
	},
	"DirectiveArgumentCoordinate": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case map[string]interface{}:
			return visitor.ActionUpdate, "@" + getMapValueString(node, "Name") + "(" + getMapValueString(node, "ArgumentName") + ":)"
		}
		return visitor.ActionNoChange, nil
	},

	// Type
	"Named": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.Named:
			return visitor.ActionUpdate, fmt.Sprintf("%v", node.Name)
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Name")
		}
		return visitor.ActionNoChange, nil
	},
	"List": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.List:
			return visitor.ActionUpdate, "[" + fmt.Sprintf("%v", node.Type) + "]"
		case map[string]interface{}:
			return visitor.ActionUpdate, "[" + getMapValueString(node, "Type") + "]"
		}
		return visitor.ActionNoChange, nil
	},
	"NonNull": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.NonNull:
			return visitor.ActionUpdate, fmt.Sprintf("%v", node.Type) + "!"
		case map[string]interface{}:
			return visitor.ActionUpdate, getMapValueString(node, "Type") + "!"
		}
		return visitor.ActionNoChange, nil
	},

	// Type System Definitions
	"SchemaDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.SchemaDefinition:
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				"schema",
				join(directives, " "),
				block(node.OperationTypes),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			operationTypes := toSliceString(getMapValue(node, "OperationTypes"))
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				"schema",
				join(directives, " "),
				block(operationTypes),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"OperationTypeDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.OperationTypeDefinition:
			str := fmt.Sprintf("%v: %v", node.Operation, node.Type)
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			operation := getMapValueString(node, "Operation")
			ttype := getMapValueString(node, "Type")
			str := fmt.Sprintf("%v: %v", operation, ttype)
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"ScalarDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.ScalarDefinition:
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				"scalar",
				fmt.Sprintf("%v", node.Name),
				join(directives, " "),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				"scalar",
				name,
				join(directives, " "),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"ObjectDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.ObjectDefinition:
			name := fmt.Sprintf("%v", node.Name)
			interfaces := toSliceString(node.Interfaces)
			fields := node.Fields
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				"type",
				name,
				wrap("implements ", join(interfaces, " & "), ""),
				join(directives, " "),
				definitionBlock(fields),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			interfaces := toSliceString(getMapValue(node, "Interfaces"))
			fields := getMapValue(node, "Fields")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				"type",
				name,
				wrap("implements ", join(interfaces, " & "), ""),
				join(directives, " "),
				definitionBlock(fields),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"FieldDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.FieldDefinition:
			name := fmt.Sprintf("%v", node.Name)
			ttype := fmt.Sprintf("%v", node.Type)
			args := toSliceString(node.Arguments)
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			hasArgDesc := false
			for _, arg := range node.Arguments {
				if arg.Description != nil {
					hasArgDesc = true
					break
				}
			}
			var argsStr string
			if hasArgDesc {
				argsStr = wrap("(", indent("\n"+join(args, "\n")), "\n)")
			} else {
				argsStr = wrap("(", join(args, ", "), ")")
			}
			str := name + argsStr + ": " + ttype + wrap(" ", join(directives, " "), "")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("\n%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			ttype := getMapValueString(node, "Type")
			args := toSliceString(getMapValue(node, "Arguments"))
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			hasArgDesc := false
			for _, arg := range args {
				// A description, printed as a block string or a string.
				if strings.HasPrefix(strings.TrimSpace(arg), `"`) {
					hasArgDesc = true
					break
				}
			}
			var argsStr string
			if hasArgDesc {
				argsStr = wrap("(", indent("\n"+join(args, "\n")), "\n)")
			} else {
				argsStr = wrap("(", join(args, ", "), ")")
			}
			str := name + argsStr + ": " + ttype + wrap(" ", join(directives, " "), "")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("\n%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"InputValueDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.InputValueDefinition:
			name := fmt.Sprintf("%v", node.Name)
			ttype := fmt.Sprintf("%v", node.Type)
			defaultValue := fmt.Sprintf("%v", node.DefaultValue)
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				name + ": " + ttype,
				wrap("= ", defaultValue, ""),
				join(directives, " "),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("\n%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			ttype := getMapValueString(node, "Type")
			defaultValue := getMapValueString(node, "DefaultValue")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				name + ": " + ttype,
				wrap("= ", defaultValue, ""),
				join(directives, " "),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("\n%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"InterfaceDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.InterfaceDefinition:
			name := fmt.Sprintf("%v", node.Name)
			interfaces := toSliceString(node.Interfaces)
			fields := node.Fields
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				"interface",
				name,
				wrap("implements ", join(interfaces, " & "), ""),
				join(directives, " "),
				definitionBlock(fields),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			interfaces := toSliceString(getMapValue(node, "Interfaces"))
			fields := getMapValue(node, "Fields")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				"interface",
				name,
				wrap("implements ", join(interfaces, " & "), ""),
				join(directives, " "),
				definitionBlock(fields),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"UnionDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.UnionDefinition:
			name := fmt.Sprintf("%v", node.Name)
			types := toSliceString(node.Types)
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				"union",
				name,
				join(directives, " "),
			}, " ")
			if len(types) > 0 {
				str += " = " + join(types, " | ")
			}
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			types := toSliceString(getMapValue(node, "Types"))
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				"union",
				name,
				join(directives, " "),
			}, " ")
			if len(types) > 0 {
				str += " = " + join(types, " | ")
			}
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"EnumDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.EnumDefinition:
			name := fmt.Sprintf("%v", node.Name)
			values := node.Values
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				"enum",
				name,
				join(directives, " "),
				definitionBlock(values),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			values := getMapValue(node, "Values")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				"enum",
				name,
				join(directives, " "),
				definitionBlock(values),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"EnumValueDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.EnumValueDefinition:
			name := fmt.Sprintf("%v", node.Name)
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				name,
				join(directives, " "),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("\n%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				name,
				join(directives, " "),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("\n%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"InputObjectDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.InputObjectDefinition:
			name := fmt.Sprintf("%v", node.Name)
			fields := node.Fields
			directives := []string{}
			for _, directive := range node.Directives {
				directives = append(directives, fmt.Sprintf("%v", directive.Name))
			}
			str := join([]string{
				"input",
				name,
				join(directives, " "),
				definitionBlock(fields),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			fields := getMapValue(node, "Fields")
			directives := []string{}
			for _, directive := range getMapSliceValue(node, "Directives") {
				directives = append(directives, fmt.Sprintf("%v", directive))
			}
			str := join([]string{
				"input",
				name,
				join(directives, " "),
				definitionBlock(fields),
			}, " ")
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"TypeExtensionDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.TypeExtensionDefinition:
			definition := fmt.Sprintf("%v", node.Definition)
			str := "extend " + definition
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			definition := getMapValueString(node, "Definition")
			str := "extend " + definition
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
	"TypeSystemExtension": func(p visitor.VisitFuncParams) (string, interface{}) {
		if node, ok := p.Node.(map[string]interface{}); ok {
			definition := getMapValueString(node, "TypeSystemDefinition")
			if strings.HasPrefix(definition, "schema") {
				// Only a schema extension may omit the block of a schema.
				definition = strings.TrimSuffix(definition, " {}")
			}
			return visitor.ActionUpdate, "extend " + definition
		}
		return visitor.ActionNoChange, nil
	},
	"DirectiveDefinition": func(p visitor.VisitFuncParams) (string, interface{}) {
		switch node := p.Node.(type) {
		case *ast.DirectiveDefinition:
			args := toSliceString(node.Arguments)
			hasArgDesc := false
			for _, arg := range node.Arguments {
				if arg.Description != nil {
					hasArgDesc = true
					break
				}
			}
			var argsStr string
			if hasArgDesc {
				argsStr = wrap("(", indent("\n"+join(args, "\n")), "\n)")
			} else {
				argsStr = wrap("(", join(args, ", "), ")")
			}
			repeatable := ""
			if node.Repeatable {
				repeatable = " repeatable"
			}
			str := fmt.Sprintf("directive @%v%v%v on %v", node.Name, argsStr, repeatable, join(toSliceString(node.Locations), " | "))
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		case map[string]interface{}:
			name := getMapValueString(node, "Name")
			locations := toSliceString(getMapValue(node, "Locations"))
			args := toSliceString(getMapValue(node, "Arguments"))
			hasArgDesc := false
			for _, arg := range args {
				// A description, printed as a block string or a string.
				if strings.HasPrefix(strings.TrimSpace(arg), `"`) {
					hasArgDesc = true
					break
				}
			}
			var argsStr string
			if hasArgDesc {
				argsStr = wrap("(", indent("\n"+join(args, "\n")), "\n)")
			} else {
				argsStr = wrap("(", join(args, ", "), ")")
			}
			repeatable := ""
			if getMapValue(node, "Repeatable") == true {
				repeatable = " repeatable"
			}
			str := fmt.Sprintf("directive @%v%v%v on %v", name, argsStr, repeatable, join(locations, " | "))
			if desc := getDescription(node); desc != "" {
				str = fmt.Sprintf("%s\n%s", desc, str)
			}
			return visitor.ActionUpdate, str
		}
		return visitor.ActionNoChange, nil
	},
}

// Print returns the GraphQL text of astNode as a string held in an
// interface{}. It returns nil when the node cannot be printed, such as a nil
// node or a field without a name, so check the result with a two-value type
// assertion when the tree was not produced by the parser.
func Print(astNode ast.Node) (printed interface{}) {
	defer func() {
		// A node the reducers cannot handle panics while printing.
		if recover() != nil {
			printed = nil
		}
	}()
	if value, ok := astNode.(ast.Value); ok {
		if printedValue, ok := printValue(value); ok {
			return printedValue
		}
	}
	printed = visitor.Visit(astNode, &visitor.VisitorOptions{
		LeaveKindMap: printDocASTReducer,
		// The reducer does not read the ancestors.
		ShareAncestors: true,
	}, nil)
	return printed
}

// printValue prints a value into one buffer, with the same output as the
// reducer. The reducer builds each list or object from its children's
// strings, which is quadratic in the depth of nested values; validation
// prints values in its error messages. It returns false for a value it does
// not handle, such as one with a nil name or without the Kind the reducer
// dispatches on, so the reducer prints it.
func printValue(value ast.Value) (string, bool) {
	if !valueKeysUnchanged() {
		return "", false
	}
	var b strings.Builder
	if !writeValue(&b, value) {
		return "", false
	}
	return b.String(), true
}

func writeValue(b *strings.Builder, value ast.Value) bool {
	// kindOf is empty for value types this function does not handle, so the
	// switch below covers every type that passes.
	expected := kindOf(value)
	if expected == "" {
		return false
	}
	if rv := reflect.ValueOf(value); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return false
	}
	if value.GetKind() != expected {
		return false
	}
	switch v := value.(type) {
	case *ast.Variable:
		if v.Name == nil || v.Name.Kind != kinds.Name {
			return false
		}
		b.WriteString("$")
		b.WriteString(v.Name.Value)
	case *ast.IntValue:
		b.WriteString(v.Value)
	case *ast.FloatValue:
		b.WriteString(v.Value)
	case *ast.StringValue:
		b.WriteString(printString(v.Value))
	case *ast.BooleanValue:
		b.WriteString(strconv.FormatBool(v.Value))
	case *ast.NullValue:
		b.WriteString("null")
	case *ast.EnumValue:
		b.WriteString(v.Value)
	case *ast.ListValue:
		b.WriteString("[")
		first := true
		for _, item := range v.Values {
			// The reducer leaves out items that print as an empty string.
			if printsEmpty(item) {
				continue
			}
			if !first {
				b.WriteString(", ")
			}
			first = false
			if !writeValue(b, item) {
				return false
			}
		}
		b.WriteString("]")
	case *ast.ObjectValue:
		b.WriteString("{")
		for i, field := range v.Fields {
			if field == nil || field.Kind != kinds.ObjectField || field.Name == nil ||
				field.Name.Kind != kinds.Name || field.Value == nil {
				return false
			}
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(field.Name.Value)
			b.WriteString(": ")
			if !writeValue(b, field.Value) {
				return false
			}
		}
		b.WriteString("}")
	}
	return true
}

// valueKeys are the children visitor.QueryDocumentKeys lists for the kinds
// the value path prints, as the visitor package defines them. The reducer
// only sees the children those keys list, so the value path applies only
// while the map still holds these. They are fixed here rather than read when
// the printer initializes, since another package may change the map first.
var valueKeys = map[string][]string{
	kinds.Name:         {},
	kinds.Variable:     {"Name"},
	kinds.IntValue:     {},
	kinds.FloatValue:   {},
	kinds.StringValue:  {},
	kinds.BooleanValue: {},
	kinds.NullValue:    {},
	kinds.EnumValue:    {},
	kinds.ListValue:    {"Values"},
	kinds.ObjectValue:  {"Fields"},
	kinds.ObjectField:  {"Name", "Value"},
}

func valueKeysUnchanged() bool {
	for kind, expected := range valueKeys {
		current, ok := visitor.QueryDocumentKeys[kind]
		if !ok || len(current) != len(expected) {
			return false
		}
		for i := range current {
			if current[i] != expected[i] {
				return false
			}
		}
	}
	return true
}

// kindOf returns the Kind the reducer expects for a value node.
func kindOf(value ast.Value) string {
	switch value.(type) {
	case *ast.Variable:
		return kinds.Variable
	case *ast.IntValue:
		return kinds.IntValue
	case *ast.FloatValue:
		return kinds.FloatValue
	case *ast.StringValue:
		return kinds.StringValue
	case *ast.BooleanValue:
		return kinds.BooleanValue
	case *ast.NullValue:
		return kinds.NullValue
	case *ast.EnumValue:
		return kinds.EnumValue
	case *ast.ListValue:
		return kinds.ListValue
	case *ast.ObjectValue:
		return kinds.ObjectValue
	}
	return ""
}

// printsEmpty reports whether the reducer prints item as an empty string.
func printsEmpty(item ast.Value) bool {
	switch v := item.(type) {
	case *ast.IntValue:
		return v != nil && v.Kind == kinds.IntValue && v.Value == ""
	case *ast.FloatValue:
		return v != nil && v.Kind == kinds.FloatValue && v.Value == ""
	case *ast.EnumValue:
		return v != nil && v.Kind == kinds.EnumValue && v.Value == ""
	}
	return false
}
