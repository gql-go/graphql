package parser

import (
	"fmt"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/internal/errlimit"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/lexer"
	"github.com/gql-go/graphql/language/source"
)

type parseFn func(parser *Parser) (interface{}, error)

// parse operation, fragment, typeSystem{schema, type..., extension, directives} definition
type parseDefinitionFn func(parser *Parser) (ast.Node, error)

var tokenDefinitionFn map[string]parseDefinitionFn

func init() {
	tokenDefinitionFn = make(map[string]parseDefinitionFn)
	{
		tokenDefinitionFn[lexer.FRAGMENT] = parseFragmentDefinition
		tokenDefinitionFn[lexer.QUERY] = parseOperationDefinition
		tokenDefinitionFn[lexer.MUTATION] = parseOperationDefinition
		tokenDefinitionFn[lexer.SUBSCRIPTION] = parseOperationDefinition
		tokenDefinitionFn[lexer.SCHEMA] = parseSchemaDefinition
		tokenDefinitionFn[lexer.SCALAR] = parseScalarTypeDefinition
		tokenDefinitionFn[lexer.TYPE] = parseObjectTypeDefinition
		tokenDefinitionFn[lexer.INTERFACE] = parseInterfaceTypeDefinition
		tokenDefinitionFn[lexer.UNION] = parseUnionTypeDefinition
		tokenDefinitionFn[lexer.ENUM] = parseEnumTypeDefinition
		tokenDefinitionFn[lexer.INPUT] = parseInputObjectTypeDefinition
		tokenDefinitionFn[lexer.EXTEND] = parseTypeExtensionDefinition
		tokenDefinitionFn[lexer.DIRECTIVE] = parseDirectiveDefinition
	}
}

// ParseOptions configure Parse and ParseValue. The syntax error of each
// limit matches its sentinel, ErrMaxTokens or ErrMaxDepth, and
// gqlerrors.ErrLimit with errors.Is.
type ParseOptions struct {
	NoLocation bool
	NoSource   bool

	// MaxTokens, when positive, is the largest number of tokens a document
	// may have; comments and the end of the document are not counted. A
	// document with more is a syntax error, reported without parsing the
	// rest of it, that errors.Is matches with ErrMaxTokens.
	MaxTokens int

	// MaxDepth is the deepest nesting of selection sets, list and object
	// values and list types a document may have, counted together. Zero
	// means DefaultMaxDepth and a negative value means no limit. A document
	// nested deeper is a syntax error, reported before the parser recurses
	// further, that errors.Is matches with ErrMaxDepth.
	MaxDepth int
}

// ErrMaxTokens is the sentinel that errors.Is matches, as well as
// gqlerrors.ErrLimit, on the syntax error for a document with more tokens
// than ParseOptions.MaxTokens and on the gqlerrors.FormattedError made from
// it.
var ErrMaxTokens = fmt.Errorf("%w: more tokens than ParseOptions.MaxTokens", gqlerrors.ErrLimit)

// ErrMaxDepth is the sentinel that errors.Is matches, as well as
// gqlerrors.ErrLimit, on the syntax error for a document nested deeper than
// ParseOptions.MaxDepth allows and on the gqlerrors.FormattedError made from
// it.
var ErrMaxDepth = fmt.Errorf("%w: deeper than ParseOptions.MaxDepth", gqlerrors.ErrLimit)

// DefaultMaxDepth is the nesting depth ParseOptions.MaxDepth allows when it
// is zero. It is far beyond what real documents use, and keeps the parser
// and later stages from exhausting the stack on deeply nested input.
const DefaultMaxDepth = 1000

type ParseParams struct {
	Source  interface{}
	Options ParseOptions
}

type Parser struct {
	LexToken lexer.Lexer
	Source   *source.Source
	Options  ParseOptions
	PrevEnd  int
	Token    lexer.Token

	tokens int
	depth  int
	sdl    bool

	// items holds the items of the lists being parsed, the innermost last.
	items []interface{}
}

func Parse(p ParseParams) (*ast.Document, error) {
	return parseWithGrammar(p, false)
}

// ParseSDL parses a document using the type system grammar, including
// extensions, omitted member blocks and leading pipes. Use SDL validation
// to check the definitions and references in the resulting document.
func ParseSDL(p ParseParams) (*ast.Document, error) {
	return parseWithGrammar(p, true)
}

func parseWithGrammar(p ParseParams, sdl bool) (*ast.Document, error) {
	var sourceObj *source.Source
	switch src := p.Source.(type) {
	case *source.Source:
		sourceObj = src
	default:
		body, _ := p.Source.(string)
		sourceObj = source.NewSource(&source.Source{Body: []byte(body)})
	}
	parser, err := makeParser(sourceObj, p.Options)
	if err != nil {
		return nil, err
	}
	parser.sdl = sdl
	doc, err := parseDocument(parser)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// ParseValue parses params and returns ast value
func ParseValue(p ParseParams) (ast.Value, error) {
	var value ast.Value
	var sourceObj *source.Source
	switch src := p.Source.(type) {
	case *source.Source:
		sourceObj = src
	default:
		body, _ := p.Source.(string)
		sourceObj = source.NewSource(&source.Source{Body: []byte(body)})
	}
	parser, err := makeParser(sourceObj, p.Options)
	if err != nil {
		return value, err
	}
	value, err = parseValueLiteral(parser, false)
	if err != nil {
		return value, err
	}
	return value, nil
}

// Converts a name lex token into a name parse node.
func parseName(parser *Parser) (*ast.Name, error) {
	token, err := expect(parser, lexer.NAME)
	if err != nil {
		return nil, err
	}
	if parser.Options.NoLocation {
		return ast.NewName(&ast.Name{Value: token.Value}), nil
	}
	// One allocation for the name and its location.
	own := &struct {
		name ast.Name
		loc  ast.Location
	}{}
	own.name.Value = token.Value
	own.name.Loc = locate(parser, &own.loc, token.Start)
	return ast.NewName(&own.name), nil
}

// parseOwnName parses the name of a node, and returns with it the location for
// the node, still to be set with locate, or nil when locations are left out.
// The name and both locations are one allocation, apart from the node, so that
// none of them keeps the children of the node in memory.
func parseOwnName(parser *Parser) (*ast.Name, *ast.Location, error) {
	token, err := expect(parser, lexer.NAME)
	if err != nil {
		return nil, nil, err
	}
	if parser.Options.NoLocation {
		return ast.NewName(&ast.Name{Value: token.Value}), nil, nil
	}
	own := &struct {
		name    ast.Name
		nameLoc ast.Location
		nodeLoc ast.Location
	}{}
	own.name.Value = token.Value
	own.name.Loc = locate(parser, &own.nameLoc, token.Start)
	return ast.NewName(&own.name), &own.nodeLoc, nil
}

func makeParser(s *source.Source, opts ParseOptions) (*Parser, error) {
	lexToken := lexer.Lex(s)
	token, err := lexToken(0)
	if err != nil {
		return &Parser{}, err
	}
	parser := &Parser{
		LexToken: lexToken,
		Source:   s,
		Options:  opts,
		PrevEnd:  0,
	}
	if err := setToken(parser, token); err != nil {
		return &Parser{}, err
	}
	return parser, nil
}

/* Implements the parsing rules in the Document section. */

func parseDocument(parser *Parser) (*ast.Document, error) {
	var (
		nodes []ast.Node
		node  ast.Node
		item  parseDefinitionFn
		err   error
	)
	start := parser.Token.Start
	for {
		if skp, err := skip(parser, lexer.EOF); err != nil {
			return nil, err
		} else if skp {
			break
		}
		switch kind := parser.Token.Kind; kind {
		case lexer.BRACE_L:
			item = parseOperationDefinition
		case lexer.NAME, lexer.STRING, lexer.BLOCK_STRING:
			item = parseTypeSystemDefinition
		default:
			return nil, unexpected(parser, lexer.Token{})
		}
		if node, err = item(parser); err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return ast.NewDocument(&ast.Document{
		Loc:         loc(parser, start),
		Definitions: nodes,
	}), nil
}

/* Implements the parsing rules in the Operations section. */

/**
 * OperationDefinition :
 *  - SelectionSet
 *  - OperationType Name? VariableDefinitions? Directives? SelectionSet
 */
func parseOperationDefinition(parser *Parser) (ast.Node, error) {
	var (
		operation           string
		variableDefinitions []*ast.VariableDefinition
		name                *ast.Name
		directives          []*ast.Directive
		selectionSet        *ast.SelectionSet
		err                 error
	)
	start := parser.Token.Start
	if peek(parser, lexer.BRACE_L) {
		selectionSet, err := parseSelectionSet(parser)
		if err != nil {
			return nil, err
		}
		return ast.NewOperationDefinition(&ast.OperationDefinition{
			Operation:    ast.OperationTypeQuery,
			Directives:   []*ast.Directive{},
			SelectionSet: selectionSet,
			Loc:          loc(parser, start),
		}), nil
	}
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	if operation, err = parseOperationType(parser); err != nil {
		return nil, err
	}

	if peek(parser, lexer.NAME) {
		if name, err = parseName(parser); err != nil {
			return nil, err
		}
	}
	if variableDefinitions, err = parseVariableDefinitions(parser); err != nil {
		return nil, err
	}
	if directives, err = parseDirectives(parser); err != nil {
		return nil, err
	}
	if selectionSet, err = parseSelectionSet(parser); err != nil {
		return nil, err
	}
	return ast.NewOperationDefinition(&ast.OperationDefinition{
		Operation:           operation,
		Name:                name,
		VariableDefinitions: variableDefinitions,
		Directives:          directives,
		SelectionSet:        selectionSet,
		Description:         description,
		Loc:                 loc(parser, start),
	}), nil
}

/**
 * OperationType : one of query mutation subscription
 */
func parseOperationType(parser *Parser) (string, error) {
	operationToken, err := expect(parser, lexer.NAME)
	if err != nil {
		return "", err
	}
	switch operationToken.Value {
	case ast.OperationTypeQuery:
		return operationToken.Value, nil
	case ast.OperationTypeMutation:
		return operationToken.Value, nil
	case ast.OperationTypeSubscription:
		return operationToken.Value, nil
	default:
		return "", unexpected(parser, operationToken)
	}
}

/**
 * VariableDefinitions : ( VariableDefinition+ )
 */
func parseVariableDefinitions(parser *Parser) ([]*ast.VariableDefinition, error) {
	variableDefinitions := []*ast.VariableDefinition{}
	if !peek(parser, lexer.PAREN_L) {
		return variableDefinitions, nil
	}
	return reverse[*ast.VariableDefinition](parser,
		lexer.PAREN_L, parseVariableDefinition, lexer.PAREN_R,
		true,
	)
}

/**
 * VariableDefinition : Variable : Type DefaultValue?
 */
func parseVariableDefinition(parser *Parser) (interface{}, error) {
	var (
		variable *ast.Variable
		ttype    ast.Type
		err      error
	)
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	if variable, err = parseVariable(parser); err != nil {
		return nil, err
	}
	if _, err = expect(parser, lexer.COLON); err != nil {
		return nil, err
	}
	if ttype, err = parseType(parser); err != nil {
		return nil, err
	}
	var defaultValue ast.Value
	if skp, err := skip(parser, lexer.EQUALS); err != nil {
		return nil, err
	} else if skp {
		if defaultValue, err = parseValueLiteral(parser, true); err != nil {
			return nil, err
		}
	}
	directives, err := parseConstDirectives(parser)
	if err != nil {
		return nil, err
	}
	var directivesp *[]*ast.Directive
	if len(directives) > 0 {
		directivesp = &directives
	}
	return ast.NewVariableDefinition(&ast.VariableDefinition{
		Variable:     variable,
		Type:         ttype,
		DefaultValue: defaultValue,
		Directives:   directivesp,
		Description:  description,
		Loc:          loc(parser, start),
	}), nil
}

/**
 * Variable : $ Name
 */
func parseVariable(parser *Parser) (*ast.Variable, error) {
	var (
		err     error
		name    *ast.Name
		nodeLoc *ast.Location
	)
	start := parser.Token.Start
	if _, err = expect(parser, lexer.DOLLAR); err != nil {
		return nil, err
	}
	if name, nodeLoc, err = parseOwnName(parser); err != nil {
		return nil, err
	}
	return ast.NewVariable(&ast.Variable{
		Name: name,
		Loc:  locate(parser, nodeLoc, start),
	}), nil
}

/**
 * SelectionSet : { Selection+ }
 */
func parseSelectionSet(parser *Parser) (*ast.SelectionSet, error) {
	if err := nest(parser); err != nil {
		return nil, err
	}
	defer func() { parser.depth-- }()
	start := parser.Token.Start
	selections, err := reverse[ast.Selection](parser,
		lexer.BRACE_L, parseSelection, lexer.BRACE_R,
		true,
	)
	if err != nil {
		return nil, err
	}
	return ast.NewSelectionSet(&ast.SelectionSet{
		Selections: selections,
		Loc:        loc(parser, start),
	}), nil
}

/**
 * Selection :
 *   - Field
 *   - FragmentSpread
 *   - InlineFragment
 */
func parseSelection(parser *Parser) (interface{}, error) {
	if peek(parser, lexer.SPREAD) {
		return parseFragment(parser)
	}
	return parseField(parser)
}

/**
 * Field : Alias? Name Arguments? Directives? SelectionSet?
 *
 * Alias : Name :
 */
func parseField(parser *Parser) (*ast.Field, error) {
	var (
		name       *ast.Name
		nodeLoc    *ast.Location
		alias      *ast.Name
		arguments  []*ast.Argument
		directives []*ast.Directive
		err        error
	)
	start := parser.Token.Start
	if name, nodeLoc, err = parseOwnName(parser); err != nil {
		return nil, err
	}
	if skp, err := skip(parser, lexer.COLON); err != nil {
		return nil, err
	} else if skp {
		alias = name
		if name, err = parseName(parser); err != nil {
			return nil, err
		}
	}
	if arguments, err = parseArguments(parser); err != nil {
		return nil, err
	}
	if directives, err = parseDirectives(parser); err != nil {
		return nil, err
	}
	var selectionSet *ast.SelectionSet
	if peek(parser, lexer.BRACE_L) {
		if selectionSet, err = parseSelectionSet(parser); err != nil {
			return nil, err
		}
	}
	return ast.NewField(&ast.Field{
		Alias:        alias,
		Name:         name,
		Arguments:    arguments,
		Directives:   directives,
		SelectionSet: selectionSet,
		Loc:          locate(parser, nodeLoc, start),
	}), nil
}

/**
 * Arguments : ( Argument+ )
 */
func parseArguments(parser *Parser) ([]*ast.Argument, error) {
	return parseArgumentList(parser, false)
}

// parseArgumentList parses Arguments, with constant values only when
// isConst is set.
func parseArgumentList(parser *Parser, isConst bool) ([]*ast.Argument, error) {
	if !peek(parser, lexer.PAREN_L) {
		return []*ast.Argument{}, nil
	}
	item := parseArgument
	if isConst {
		item = parseConstArgument
	}
	return reverse[*ast.Argument](parser, lexer.PAREN_L, item, lexer.PAREN_R, true)
}

/**
 * Argument : Name : Value
 */
func parseArgument(parser *Parser) (interface{}, error) {
	return parseArgumentWith(parser, false)
}

func parseConstArgument(parser *Parser) (interface{}, error) {
	return parseArgumentWith(parser, true)
}

func parseArgumentWith(parser *Parser, isConst bool) (interface{}, error) {
	var (
		err     error
		name    *ast.Name
		nodeLoc *ast.Location
		value   ast.Value
	)
	start := parser.Token.Start
	if name, nodeLoc, err = parseOwnName(parser); err != nil {
		return nil, err
	}
	if _, err = expect(parser, lexer.COLON); err != nil {
		return nil, err
	}
	if value, err = parseValueLiteral(parser, isConst); err != nil {
		return nil, err
	}
	return ast.NewArgument(&ast.Argument{
		Name:  name,
		Value: value,
		Loc:   locate(parser, nodeLoc, start),
	}), nil
}

/* Implements the parsing rules in the Fragments section. */

/**
 * Corresponds to both FragmentSpread and InlineFragment in the spec.
 *
 * FragmentSpread : ... FragmentName Directives?
 *
 * InlineFragment : ... TypeCondition? Directives? SelectionSet
 */
func parseFragment(parser *Parser) (interface{}, error) {
	var (
		err error
	)
	start := parser.Token.Start
	if _, err = expect(parser, lexer.SPREAD); err != nil {
		return nil, err
	}
	if peek(parser, lexer.NAME) && parser.Token.Value != "on" {
		name, err := parseFragmentName(parser)
		if err != nil {
			return nil, err
		}
		directives, err := parseDirectives(parser)
		if err != nil {
			return nil, err
		}
		return ast.NewFragmentSpread(&ast.FragmentSpread{
			Name:       name,
			Directives: directives,
			Loc:        loc(parser, start),
		}), nil
	}
	var typeCondition *ast.Named
	if parser.Token.Value == "on" {
		if err := advance(parser); err != nil {
			return nil, err
		}
		name, err := parseNamed(parser)
		if err != nil {
			return nil, err
		}
		typeCondition = name

	}
	directives, err := parseDirectives(parser)
	if err != nil {
		return nil, err
	}
	selectionSet, err := parseSelectionSet(parser)
	if err != nil {
		return nil, err
	}
	return ast.NewInlineFragment(&ast.InlineFragment{
		TypeCondition: typeCondition,
		Directives:    directives,
		SelectionSet:  selectionSet,
		Loc:           loc(parser, start),
	}), nil
}

/**
 * FragmentDefinition :
 *   - fragment FragmentName on TypeCondition Directives? SelectionSet
 *
 * TypeCondition : NamedType
 */
func parseFragmentDefinition(parser *Parser) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, lexer.FRAGMENT)
	if err != nil {
		return nil, err
	}
	name, err := parseFragmentName(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, "on")
	if err != nil {
		return nil, err
	}
	typeCondition, err := parseNamed(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectives(parser)
	if err != nil {
		return nil, err
	}
	selectionSet, err := parseSelectionSet(parser)
	if err != nil {
		return nil, err
	}
	return ast.NewFragmentDefinition(&ast.FragmentDefinition{
		Name:          name,
		TypeCondition: typeCondition,
		Directives:    directives,
		SelectionSet:  selectionSet,
		Description:   description,
		Loc:           loc(parser, start),
	}), nil
}

/**
 * FragmentName : Name but not `on`
 */
func parseFragmentName(parser *Parser) (*ast.Name, error) {
	if parser.Token.Value == "on" {
		return nil, unexpected(parser, lexer.Token{})
	}
	return parseName(parser)
}

/* Implements the parsing rules in the Values section. */

/**
 * Value[Const] :
 *   - [~Const] Variable
 *   - IntValue
 *   - FloatValue
 *   - StringValue
 *   - BooleanValue
 *   - EnumValue
 *   - ListValue[?Const]
 *   - ObjectValue[?Const]
 *
 * BooleanValue : one of `true` `false`
 *
 * EnumValue : Name but not `true`, `false` or `null`
 */
func parseValueLiteral(parser *Parser, isConst bool) (ast.Value, error) {
	token := parser.Token
	switch token.Kind {
	case lexer.BRACKET_L:
		return parseList(parser, isConst)
	case lexer.BRACE_L:
		return parseObject(parser, isConst)
	case lexer.INT:
		if err := advance(parser); err != nil {
			return nil, err
		}
		return ast.NewIntValue(&ast.IntValue{
			Value: token.Value,
			Loc:   loc(parser, token.Start),
		}), nil
	case lexer.FLOAT:
		if err := advance(parser); err != nil {
			return nil, err
		}
		return ast.NewFloatValue(&ast.FloatValue{
			Value: token.Value,
			Loc:   loc(parser, token.Start),
		}), nil
	case lexer.BLOCK_STRING, lexer.STRING:
		return parseStringLiteral(parser)
	case lexer.NAME:
		if token.Value == "true" || token.Value == "false" {
			if err := advance(parser); err != nil {
				return nil, err
			}
			value := true
			if token.Value == "false" {
				value = false
			}
			return ast.NewBooleanValue(&ast.BooleanValue{
				Value: value,
				Loc:   loc(parser, token.Start),
			}), nil
		} else if token.Value == "null" {
			if err := advance(parser); err != nil {
				return nil, err
			}
			return ast.NewNullValue(&ast.NullValue{
				Loc: loc(parser, token.Start),
			}), nil
		} else {
			if err := advance(parser); err != nil {
				return nil, err
			}
			return ast.NewEnumValue(&ast.EnumValue{
				Value: token.Value,
				Loc:   loc(parser, token.Start),
			}), nil
		}
	case lexer.DOLLAR:
		if !isConst {
			return parseVariable(parser)
		}
	}

	return nil, unexpected(parser, lexer.Token{})
}

func parseConstValue(parser *Parser) (interface{}, error) {
	value, err := parseValueLiteral(parser, true)
	if err != nil {
		return value, err
	}
	return value, nil
}

func parseValueValue(parser *Parser) (interface{}, error) {
	return parseValueLiteral(parser, false)
}

/**
 * ListValue[Const] :
 *   - [ ]
 *   - [ Value[?Const]+ ]
 */
func parseList(parser *Parser, isConst bool) (*ast.ListValue, error) {
	if err := nest(parser); err != nil {
		return nil, err
	}
	defer func() { parser.depth-- }()
	start := parser.Token.Start
	var item parseFn = parseValueValue
	if isConst {
		item = parseConstValue
	}
	values, err := reverse[ast.Value](parser,
		lexer.BRACKET_L, item, lexer.BRACKET_R,
		false,
	)
	if err != nil {
		return nil, err
	}
	return ast.NewListValue(&ast.ListValue{
		Values: values,
		Loc:    loc(parser, start),
	}), nil
}

/**
 * ObjectValue[Const] :
 *   - { }
 *   - { ObjectField[?Const]+ }
 */
func parseObject(parser *Parser, isConst bool) (*ast.ObjectValue, error) {
	if err := nest(parser); err != nil {
		return nil, err
	}
	defer func() { parser.depth-- }()
	start := parser.Token.Start
	if _, err := expect(parser, lexer.BRACE_L); err != nil {
		return nil, err
	}
	fields := []*ast.ObjectField{}
	for {
		if skp, err := skip(parser, lexer.BRACE_R); err != nil {
			return nil, err
		} else if skp {
			break
		}
		if field, err := parseObjectField(parser, isConst); err != nil {
			return nil, err
		} else {
			fields = append(fields, field)
		}
	}
	return ast.NewObjectValue(&ast.ObjectValue{
		Fields: fields,
		Loc:    loc(parser, start),
	}), nil
}

/**
 * ObjectField[Const] : Name : Value[?Const]
 */
func parseObjectField(parser *Parser, isConst bool) (*ast.ObjectField, error) {
	var (
		name    *ast.Name
		nodeLoc *ast.Location
		value   ast.Value
		err     error
	)
	start := parser.Token.Start
	if name, nodeLoc, err = parseOwnName(parser); err != nil {
		return nil, err
	}
	if _, err = expect(parser, lexer.COLON); err != nil {
		return nil, err
	}
	if value, err = parseValueLiteral(parser, isConst); err != nil {
		return nil, err
	}
	return ast.NewObjectField(&ast.ObjectField{
		Name:  name,
		Value: value,
		Loc:   locate(parser, nodeLoc, start),
	}), nil
}

/* Implements the parsing rules in the Directives section. */

/**
 * Directives : Directive+
 */
func parseDirectives(parser *Parser) ([]*ast.Directive, error) {
	return parseDirectiveList(parser, false)
}

// parseConstDirectives parses Directives[Const], whose arguments take no
// variables, as on a variable definition.
func parseConstDirectives(parser *Parser) ([]*ast.Directive, error) {
	return parseDirectiveList(parser, true)
}

func parseDirectiveList(parser *Parser, isConst bool) ([]*ast.Directive, error) {
	directives := []*ast.Directive{}
	for peek(parser, lexer.AT) {
		if directive, err := parseDirectiveWith(parser, isConst); err != nil {
			return directives, err
		} else {
			directives = append(directives, directive)
		}
	}
	return directives, nil
}

/**
 * Directive : @ Name Arguments?
 */
func parseDirective(parser *Parser) (*ast.Directive, error) {
	return parseDirectiveWith(parser, false)
}

func parseDirectiveWith(parser *Parser, isConst bool) (*ast.Directive, error) {
	var (
		err     error
		name    *ast.Name
		nodeLoc *ast.Location
		args    []*ast.Argument
	)
	start := parser.Token.Start
	if _, err = expect(parser, lexer.AT); err != nil {
		return nil, err
	}
	if name, nodeLoc, err = parseOwnName(parser); err != nil {
		return nil, err
	}
	if args, err = parseArgumentList(parser, isConst); err != nil {
		return nil, err
	}
	return ast.NewDirective(&ast.Directive{
		Name:      name,
		Arguments: args,
		Loc:       locate(parser, nodeLoc, start),
	}), nil
}

/* Implements the parsing rules in the Types section. */

/**
 * Type :
 *   - NamedType
 *   - ListType
 *   - NonNullType
 */
func parseType(parser *Parser) (ttype ast.Type, err error) {
	token := parser.Token
	// [ String! ]!
	// As in graphql-js, a type is a list type or a named type: anything else
	// is a syntax error, so that no type node is left without a type.
	if token.Kind == lexer.BRACKET_L {
		if err = nest(parser); err != nil {
			return nil, err
		}
		defer func() { parser.depth-- }()
		if err = advance(parser); err != nil {
			return nil, err
		}
		if ttype, err = parseType(parser); err != nil {
			return nil, err
		}
		if _, err = expect(parser, lexer.BRACKET_R); err != nil {
			return nil, err
		}
		ttype = ast.NewList(&ast.List{
			Type: ttype,
			Loc:  loc(parser, token.Start),
		})
	} else if ttype, err = parseNamed(parser); err != nil {
		return nil, err
	}

	// BANG must be executed
	if skp, err := skip(parser, lexer.BANG); err != nil {
		return nil, err
	} else if skp {
		ttype = ast.NewNonNull(&ast.NonNull{
			Type: ttype,
			Loc:  loc(parser, token.Start),
		})
	}
	return ttype, nil
}

/**
 * NamedType : Name
 */
func parseNamed(parser *Parser) (*ast.Named, error) {
	start := parser.Token.Start
	name, nodeLoc, err := parseOwnName(parser)
	if err != nil {
		return nil, err
	}
	return ast.NewNamed(&ast.Named{
		Name: name,
		Loc:  locate(parser, nodeLoc, start),
	}), nil
}

/* Implements the parsing rules in the Type Definition section. */

/**
 * TypeSystemDefinition :
 *   - SchemaDefinition
 *   - TypeDefinition
 *   - TypeExtension
 *   - DirectiveDefinition
 *
 * TypeDefinition :
 *   - ScalarTypeDefinition
 *   - ObjectTypeDefinition
 *   - InterfaceTypeDefinition
 *   - UnionTypeDefinition
 *   - EnumTypeDefinition
 *   - InputObjectTypeDefinition
 */
func parseTypeSystemDefinition(parser *Parser) (ast.Node, error) {
	var (
		item parseDefinitionFn
		err  error
	)
	// Many definitions begin with a description and require a lookahead.
	keywordToken := parser.Token
	if peekDescription(parser) {
		if keywordToken, err = lookahead(parser); err != nil {
			return nil, err
		}
		if keywordToken.Kind == lexer.BRACE_L {
			return nil, gqlerrors.NewSyntaxError(parser.Source, parser.Token.Start,
				"Unexpected description, descriptions are not supported on shorthand queries.")
		}
	}

	if keywordToken.Kind != lexer.NAME {
		return nil, unexpected(parser, keywordToken)
	}
	var ok bool
	if item, ok = tokenDefinitionFn[keywordToken.Value]; !ok {
		return nil, unexpected(parser, keywordToken)
	}
	return item(parser)
}

/**
 * SchemaDefinition : Description? schema Directives? { OperationTypeDefinition+ }
 *
 * OperationTypeDefinition : OperationType : NamedType
 */
func parseSchemaDefinition(parser *Parser) (ast.Node, error) {
	return parseSchemaDefinitionOrExtension(parser, false)
}

func parseSchemaDefinitionOrExtension(parser *Parser, extension bool) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, "schema")
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	operationTypes, err := parseSDLBlock[*ast.OperationTypeDefinition](parser, parseOperationTypeDefinition, extension && len(directives) > 0, true)
	if err != nil {
		return nil, err
	}
	if operationTypes == nil {
		// A schema has no form with empty braces to tell apart.
		operationTypes = []*ast.OperationTypeDefinition{}
	}
	return ast.NewSchemaDefinition(&ast.SchemaDefinition{
		OperationTypes: operationTypes,
		Directives:     directives,
		Description:    description,
		Loc:            loc(parser, start),
	}), nil
}

func parseOperationTypeDefinition(parser *Parser) (interface{}, error) {
	start := parser.Token.Start
	operation, err := parseOperationType(parser)
	if err != nil {
		return nil, err
	}
	_, err = expect(parser, lexer.COLON)
	if err != nil {
		return nil, err
	}
	ttype, err := parseNamed(parser)
	if err != nil {
		return nil, err
	}
	return ast.NewOperationTypeDefinition(&ast.OperationTypeDefinition{
		Operation: operation,
		Type:      ttype,
		Loc:       loc(parser, start),
	}), nil
}

/**
 * ScalarTypeDefinition : Description? scalar Name Directives?
 */
func parseScalarTypeDefinition(parser *Parser) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, lexer.SCALAR)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	def := ast.NewScalarDefinition(&ast.ScalarDefinition{
		Name:        name,
		Description: description,
		Directives:  directives,
		Loc:         loc(parser, start),
	})
	return def, nil
}

/**
 * ObjectTypeDefinition :
 *   Description?
 *   type Name ImplementsInterfaces? Directives? { FieldDefinition+ }
 */
func parseObjectTypeDefinition(parser *Parser) (ast.Node, error) {
	return parseObjectTypeDefinitionOrExtension(parser, false)
}

func parseObjectTypeDefinitionOrExtension(parser *Parser, extension bool) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, lexer.TYPE)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	interfaces, err := parseImplementsInterfaces(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	fields, err := parseSDLBlock[*ast.FieldDefinition](parser, parseFieldDefinition, !extension || len(interfaces) > 0 || len(directives) > 0, parser.sdl)
	if err != nil {
		return nil, err
	}
	return ast.NewObjectDefinition(&ast.ObjectDefinition{
		Name:        name,
		Description: description,
		Loc:         loc(parser, start),
		Interfaces:  interfaces,
		Directives:  directives,
		Fields:      fields,
	}), nil
}

/**
 * ImplementsInterfaces :
 *   - implements `&`? NamedType
 *   - ImplementsInterfaces & NamedType
 */
func parseImplementsInterfaces(parser *Parser) ([]*ast.Named, error) {
	types := []*ast.Named{}
	if parser.Token.Value == "implements" {
		if err := advance(parser); err != nil {
			return nil, err
		}
		// optional leading ampersand
		skip(parser, lexer.AMP)
		for {
			ttype, err := parseNamed(parser)
			if err != nil {
				return types, err
			}
			types = append(types, ttype)
			if skipped, err := skip(parser, lexer.AMP); !skipped {
				break
			} else if err != nil {
				return types, err
			}
		}
	}
	return types, nil
}

/**
 * FieldDefinition : Description? Name ArgumentsDefinition? : Type Directives?
 */
func parseFieldDefinition(parser *Parser) (interface{}, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	args, err := parseArgumentDefs(parser)
	if err != nil {
		return nil, err
	}
	_, err = expect(parser, lexer.COLON)
	if err != nil {
		return nil, err
	}
	ttype, err := parseType(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	return ast.NewFieldDefinition(&ast.FieldDefinition{
		Name:        name,
		Description: description,
		Arguments:   args,
		Type:        ttype,
		Directives:  directives,
		Loc:         loc(parser, start),
	}), nil
}

/**
 * ArgumentsDefinition : ( InputValueDefinition+ )
 */
func parseArgumentDefs(parser *Parser) ([]*ast.InputValueDefinition, error) {
	inputValueDefinitions := []*ast.InputValueDefinition{}

	if !peek(parser, lexer.PAREN_L) {
		return inputValueDefinitions, nil
	}
	return reverse[*ast.InputValueDefinition](parser,
		lexer.PAREN_L, parseInputValueDef, lexer.PAREN_R,
		true,
	)
}

/**
 * InputValueDefinition : Description? Name : Type DefaultValue? Directives?
 */
func parseInputValueDef(parser *Parser) (interface{}, error) {
	var (
		description *ast.StringValue
		name        *ast.Name
		ttype       ast.Type
		directives  []*ast.Directive
		err         error
	)
	start := parser.Token.Start
	if description, err = parseDescription(parser); err != nil {
		return nil, err
	}
	if name, err = parseName(parser); err != nil {
		return nil, err
	}
	if _, err = expect(parser, lexer.COLON); err != nil {
		return nil, err
	}
	if ttype, err = parseType(parser); err != nil {
		return nil, err
	}
	var defaultValue ast.Value
	if skp, err := skip(parser, lexer.EQUALS); err != nil {
		return nil, err
	} else if skp {
		val, err := parseConstValue(parser)
		if err != nil {
			return nil, err
		}
		if val, ok := val.(ast.Value); ok {
			defaultValue = val
		}
	}
	if directives, err = parseDirectiveList(parser, parser.sdl); err != nil {
		return nil, err
	}
	return ast.NewInputValueDefinition(&ast.InputValueDefinition{
		Name:         name,
		Description:  description,
		Type:         ttype,
		DefaultValue: defaultValue,
		Directives:   directives,
		Loc:          loc(parser, start),
	}), nil
}

/**
 * InterfaceTypeDefinition :
 *   Description?
 *   interface Name Directives? { FieldDefinition+ }
 */
func parseInterfaceTypeDefinition(parser *Parser) (ast.Node, error) {
	return parseInterfaceTypeDefinitionOrExtension(parser, false)
}

func parseInterfaceTypeDefinitionOrExtension(parser *Parser, extension bool) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, lexer.INTERFACE)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	interfaces, err := parseImplementsInterfaces(parser)
	if err != nil {
		return nil, err
	}
	if len(interfaces) == 0 {
		// Nil, as in a tree built without the field.
		interfaces = nil
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	fields, err := parseSDLBlock[*ast.FieldDefinition](parser, parseFieldDefinition, !extension || len(interfaces) > 0 || len(directives) > 0, parser.sdl)
	if err != nil {
		return nil, err
	}
	return ast.NewInterfaceDefinition(&ast.InterfaceDefinition{
		Name:        name,
		Description: description,
		Directives:  directives,
		Loc:         loc(parser, start),
		Fields:      fields,
		Interfaces:  interfaces,
	}), nil
}

/**
 * UnionTypeDefinition : Description? union Name Directives? UnionMembers?
 */
func parseUnionTypeDefinition(parser *Parser) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, lexer.UNION)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	types := []*ast.Named{}
	if hasEquals, err := skip(parser, lexer.EQUALS); err != nil {
		return nil, err
	} else if hasEquals {
		types, err = parseUnionMembers(parser)
		if err != nil {
			return nil, err
		}
	}
	return ast.NewUnionDefinition(&ast.UnionDefinition{
		Name:        name,
		Description: description,
		Directives:  directives,
		Loc:         loc(parser, start),
		Types:       types,
	}), nil
}

/**
 * UnionMembers :
 *   - NamedType
 *   - UnionMembers | NamedType
 */
func parseUnionMembers(parser *Parser) ([]*ast.Named, error) {
	members := []*ast.Named{}
	if parser.sdl {
		if _, err := skip(parser, lexer.PIPE); err != nil {
			return nil, err
		}
	}
	for {
		member, err := parseNamed(parser)
		if err != nil {
			return members, err
		}
		members = append(members, member)
		if skp, err := skip(parser, lexer.PIPE); err != nil {
			return nil, err
		} else if !skp {
			break
		}
	}
	return members, nil
}

/**
 * EnumTypeDefinition : Description? enum Name Directives? { EnumValueDefinition+ }
 */
func parseEnumTypeDefinition(parser *Parser) (ast.Node, error) {
	return parseEnumTypeDefinitionOrExtension(parser, false)
}

func parseEnumTypeDefinitionOrExtension(parser *Parser, extension bool) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, lexer.ENUM)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	values, err := parseSDLBlock[*ast.EnumValueDefinition](parser, parseEnumValueDefinition, !extension || len(directives) > 0, parser.sdl)
	if err != nil {
		return nil, err
	}
	return ast.NewEnumDefinition(&ast.EnumDefinition{
		Name:        name,
		Description: description,
		Directives:  directives,
		Loc:         loc(parser, start),
		Values:      values,
	}), nil
}

/**
 * EnumValueDefinition : Description? EnumValue Directives?
 *
 * EnumValue : Name
 */
func parseEnumValueDefinition(parser *Parser) (interface{}, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	return ast.NewEnumValueDefinition(&ast.EnumValueDefinition{
		Name:        name,
		Description: description,
		Directives:  directives,
		Loc:         loc(parser, start),
	}), nil
}

/**
 * InputObjectTypeDefinition :
 *   - Description? input Name Directives? { InputValueDefinition+ }
 */
func parseInputObjectTypeDefinition(parser *Parser) (ast.Node, error) {
	return parseInputObjectTypeDefinitionOrExtension(parser, false)
}

func parseInputObjectTypeDefinitionOrExtension(parser *Parser, extension bool) (ast.Node, error) {
	start := parser.Token.Start
	description, err := parseDescription(parser)
	if err != nil {
		return nil, err
	}
	_, err = expectKeyWord(parser, lexer.INPUT)
	if err != nil {
		return nil, err
	}
	name, err := parseName(parser)
	if err != nil {
		return nil, err
	}
	directives, err := parseDirectiveList(parser, parser.sdl)
	if err != nil {
		return nil, err
	}
	fields, err := parseSDLBlock[*ast.InputValueDefinition](parser, parseInputValueDef, !extension || len(directives) > 0, parser.sdl)
	if err != nil {
		return nil, err
	}
	return ast.NewInputObjectDefinition(&ast.InputObjectDefinition{
		Name:        name,
		Description: description,
		Directives:  directives,
		Loc:         loc(parser, start),
		Fields:      fields,
	}), nil
}

// parseSDLBlock parses the block in braces of a definition. The result is nil
// only when the block is omitted, so that the tree tells it from {}.
func parseSDLBlock[T ast.Node](parser *Parser, parseItem parseFn, optional, requireItems bool) ([]T, error) {
	if optional && !peek(parser, lexer.BRACE_L) {
		return nil, nil
	}
	return reverse[T](parser, lexer.BRACE_L, parseItem, lexer.BRACE_R, requireItems)
}

func parseTypeExtensionDefinition(parser *Parser) (ast.Node, error) {
	start := parser.Token.Start
	_, err := expectKeyWord(parser, lexer.EXTEND)
	if err != nil {
		return nil, err
	}
	if !parser.sdl || (peek(parser, lexer.NAME) && parser.Token.Value == lexer.TYPE) {
		definition, err := parseObjectTypeDefinitionOrExtension(parser, true)
		if err != nil {
			return nil, err
		}
		object := definition.(*ast.ObjectDefinition)
		if parser.sdl && len(object.Fields) == 0 {
			return ast.NewTypeSystemExtension(object, loc(parser, start)), nil
		}
		return ast.NewTypeExtensionDefinition(&ast.TypeExtensionDefinition{
			Loc: loc(parser, start), Definition: object,
		}), nil
	}
	if !peek(parser, lexer.NAME) {
		return nil, unexpected(parser, lexer.Token{})
	}
	var definition ast.Node
	switch parser.Token.Value {
	case lexer.SCHEMA:
		definition, err = parseSchemaDefinitionOrExtension(parser, true)
	case lexer.SCALAR:
		definition, err = parseScalarTypeDefinition(parser)
	case lexer.INTERFACE:
		definition, err = parseInterfaceTypeDefinitionOrExtension(parser, true)
	case lexer.UNION:
		definition, err = parseUnionTypeDefinition(parser)
	case lexer.ENUM:
		definition, err = parseEnumTypeDefinitionOrExtension(parser, true)
	case lexer.INPUT:
		definition, err = parseInputObjectTypeDefinitionOrExtension(parser, true)
	default:
		return nil, unexpected(parser, lexer.Token{})
	}
	if err != nil {
		return nil, err
	}
	switch definition := definition.(type) {
	case *ast.ScalarDefinition:
		if len(definition.Directives) == 0 {
			return nil, unexpected(parser, lexer.Token{})
		}
	case *ast.UnionDefinition:
		if len(definition.Directives) == 0 && len(definition.Types) == 0 {
			return nil, unexpected(parser, lexer.Token{})
		}
	}
	return ast.NewTypeSystemExtension(definition.(ast.TypeSystemDefinition), loc(parser, start)), nil
}

/**
 * DirectiveDefinition :
 *   - directive @ Name ArgumentsDefinition? on DirectiveLocations
 */
func parseDirectiveDefinition(parser *Parser) (ast.Node, error) {
	var (
		err         error
		description *ast.StringValue
		name        *ast.Name
		args        []*ast.InputValueDefinition
		locations   []*ast.Name
	)
	start := parser.Token.Start
	if description, err = parseDescription(parser); err != nil {
		return nil, err
	}
	if _, err = expectKeyWord(parser, lexer.DIRECTIVE); err != nil {
		return nil, err
	}
	if _, err = expect(parser, lexer.AT); err != nil {
		return nil, err
	}
	if name, err = parseName(parser); err != nil {
		return nil, err
	}
	if args, err = parseArgumentDefs(parser); err != nil {
		return nil, err
	}
	repeatable := parser.Token.Kind == lexer.NAME && parser.Token.Value == "repeatable"
	if repeatable {
		if err = advance(parser); err != nil {
			return nil, err
		}
	}
	if _, err = expectKeyWord(parser, "on"); err != nil {
		return nil, err
	}
	if locations, err = parseDirectiveLocations(parser); err != nil {
		return nil, err
	}

	return ast.NewDirectiveDefinition(&ast.DirectiveDefinition{
		Loc:         loc(parser, start),
		Name:        name,
		Description: description,
		Arguments:   args,
		Locations:   locations,
		Repeatable:  repeatable,
	}), nil
}

/**
 * DirectiveLocations :
 *   - Name
 *   - DirectiveLocations | Name
 */
func parseDirectiveLocations(parser *Parser) ([]*ast.Name, error) {
	locations := []*ast.Name{}
	if parser.sdl {
		if _, err := skip(parser, lexer.PIPE); err != nil {
			return nil, err
		}
	}
	for {
		if name, err := parseName(parser); err != nil {
			return locations, err
		} else {
			locations = append(locations, name)
		}

		if hasPipe, err := skip(parser, lexer.PIPE); err != nil {
			return locations, err
		} else if !hasPipe {
			break
		}
	}
	return locations, nil
}

func parseStringLiteral(parser *Parser) (*ast.StringValue, error) {
	token := parser.Token
	if err := advance(parser); err != nil {
		return nil, err
	}
	return ast.NewStringValue(&ast.StringValue{
		Value: token.Value,
		Loc:   loc(parser, token.Start),
	}), nil
}

/**
 * Description : StringValue
 */
func parseDescription(parser *Parser) (*ast.StringValue, error) {
	if peekDescription(parser) {
		return parseStringLiteral(parser)
	}
	return nil, nil
}

/* Core parsing utility functions */

// Returns a location object, used to identify the place in
// the source that created a given parsed object.
func loc(parser *Parser, start int) *ast.Location {
	if parser.Options.NoLocation {
		return nil
	}
	return locate(parser, &ast.Location{}, start)
}

// locate sets l, unless it is nil, to the place from start to the end of the
// last token, and returns it.
func locate(parser *Parser, l *ast.Location, start int) *ast.Location {
	if l == nil {
		return nil
	}
	l.Start, l.End = start, parser.PrevEnd
	if !parser.Options.NoSource {
		l.Source = parser.Source
	}
	return l
}

// Moves the internal parser object to the next lexed token.
func advance(parser *Parser) error {
	parser.PrevEnd = parser.Token.End
	token, err := parser.LexToken(parser.PrevEnd)
	if err != nil {
		return err
	}
	return setToken(parser, token)
}

// setToken makes token the current one, enforcing MaxTokens.
func setToken(parser *Parser, token lexer.Token) error {
	parser.Token = token
	if token.Kind == lexer.EOF {
		return nil
	}
	parser.tokens++
	if max := parser.Options.MaxTokens; max > 0 && parser.tokens > max {
		err := gqlerrors.NewSyntaxError(parser.Source, token.Start,
			fmt.Sprintf("Document contains more than %d tokens. Parsing aborted.", max))
		errlimit.Tag(err, ErrMaxTokens)
		return err
	}
	return nil
}

// nest enters one more level of nesting at the current token, enforcing
// MaxDepth. It is called where the parser recurses, so that the limit bounds
// the recursion whatever the tokens are; the caller decrements parser.depth
// when it returns.
func nest(parser *Parser) error {
	parser.depth++
	max := parser.Options.MaxDepth
	if max == 0 {
		max = DefaultMaxDepth
	}
	if max > 0 && parser.depth > max {
		err := gqlerrors.NewSyntaxError(parser.Source, parser.Token.Start,
			fmt.Sprintf("Document contains more than %d levels of nesting. Parsing aborted.", max))
		errlimit.Tag(err, ErrMaxDepth)
		return err
	}
	return nil
}

// lookahead retrieves the next token
func lookahead(parser *Parser) (lexer.Token, error) {
	return parser.LexToken(parser.Token.End)
}

// Determines if the next token is of a given kind
func peek(parser *Parser, Kind lexer.TokenKind) bool {
	return parser.Token.Kind == Kind
}

// peekDescription determines if the next token is a string value
func peekDescription(parser *Parser) bool {
	return peek(parser, lexer.STRING) || peek(parser, lexer.BLOCK_STRING)
}

// If the next token is of the given kind, return true after advancing
// the parser. Otherwise, do not change the parser state and return false.
func skip(parser *Parser, Kind lexer.TokenKind) (bool, error) {
	if parser.Token.Kind == Kind {
		return true, advance(parser)
	}
	return false, nil
}

// If the next token is of the given kind, return that token after advancing
// the parser. Otherwise, do not change the parser state and return error.
func expect(parser *Parser, kind lexer.TokenKind) (lexer.Token, error) {
	token := parser.Token
	if token.Kind == kind {
		return token, advance(parser)
	}
	descp := fmt.Sprintf("Expected %s, found %s", kind, lexer.GetTokenDesc(token))
	return token, gqlerrors.NewSyntaxError(parser.Source, token.Start, descp)
}

// If the next token is a keyword with the given value, return that token after
// advancing the parser. Otherwise, do not change the parser state and return false.
func expectKeyWord(parser *Parser, value string) (lexer.Token, error) {
	token := parser.Token
	if token.Kind == lexer.NAME && token.Value == value {
		return token, advance(parser)
	}
	descp := fmt.Sprintf("Expected \"%s\", found %s", value, lexer.GetTokenDesc(token))
	return token, gqlerrors.NewSyntaxError(parser.Source, token.Start, descp)
}

// Helper function for creating an error when an unexpected lexed token
// is encountered.
func unexpected(parser *Parser, atToken lexer.Token) error {
	var token = atToken
	if (atToken == lexer.Token{}) {
		token = parser.Token
	}
	description := fmt.Sprintf("Unexpected %v", lexer.GetTokenDesc(token))
	return gqlerrors.NewSyntaxError(parser.Source, token.Start, description)
}

func unexpectedEmpty(parser *Parser, beginLoc int, openKind, closeKind lexer.TokenKind) error {
	description := fmt.Sprintf("Unexpected empty IN %s%s", openKind, closeKind)
	return gqlerrors.NewSyntaxError(parser.Source, beginLoc, description)
}

// reverse parses the items between a token of openKind and one of closeKind,
// and advances past the latter. An empty list is an error when zinteger is
// true, and an empty slice, not nil, otherwise.
func reverse[T any](parser *Parser, openKind lexer.TokenKind, parseFn parseFn, closeKind lexer.TokenKind, zinteger bool) ([]T, error) {
	token, err := expect(parser, openKind)
	if err != nil {
		return nil, err
	}
	first := len(parser.items)
	for {
		if skp, err := skip(parser, closeKind); err != nil {
			return nil, err
		} else if skp {
			break
		}
		node, err := parseFn(parser)
		if err != nil {
			return nil, err
		}
		parser.items = append(parser.items, node)
	}
	parsed := parser.items[first:]
	if zinteger && len(parsed) == 0 {
		return nil, unexpectedEmpty(parser, token.Start, openKind, closeKind)
	}
	nodes := make([]T, len(parsed))
	for i, node := range parsed {
		nodes[i] = node.(T)
	}
	clear(parsed)
	parser.items = parser.items[:first]
	return nodes, nil
}
