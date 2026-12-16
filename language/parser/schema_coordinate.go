package parser

import (
	"fmt"
	"unicode/utf8"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/source"
)

// ParseSchemaCoordinate parses a schema coordinate, such as Book,
// Book.title, Query.books(author:), @deprecated or @deprecated(reason:).
// A coordinate has no ignored tokens: no spaces, commas, line breaks or
// comments. p.Source is a string or a *source.Source, and the location
// options of p.Options apply; an invalid coordinate gives a syntax error,
// as Parse does.
func ParseSchemaCoordinate(p ParseParams) (ast.SchemaCoordinate, error) {
	var src *source.Source
	switch s := p.Source.(type) {
	case *source.Source:
		src = s
	default:
		body, _ := p.Source.(string)
		src = source.NewSource(&source.Source{Body: []byte(body)})
	}
	c := &coordinateParser{source: src, options: p.Options}
	if err := c.advance(); err != nil {
		return nil, err
	}
	coordinate, err := c.parseCoordinate()
	if err != nil {
		return nil, err
	}
	if err := c.expect(coordinateEOF); err != nil {
		return nil, err
	}
	return coordinate, nil
}

// The kinds of the tokens of a schema coordinate, named as in the messages
// of Parse.
const (
	coordinateEOF    = "EOF"
	coordinateName   = "Name"
	coordinateDot    = "."
	coordinateParenL = "("
	coordinateParenR = ")"
	coordinateColon  = ":"
	coordinateAt     = "@"
)

type coordinateToken struct {
	kind       string
	start, end int
	value      string
}

// coordinateParser reads a schema coordinate token by token, so that an
// invalid one fails at its first wrong character.
type coordinateParser struct {
	source  *source.Source
	options ParseOptions
	token   coordinateToken
	prevEnd int
}

// parseCoordinate parses SchemaCoordinate, as graphql-js does.
func (c *coordinateParser) parseCoordinate() (ast.SchemaCoordinate, error) {
	start := c.token.start
	ofDirective, err := c.skip(coordinateAt)
	if err != nil {
		return nil, err
	}
	name, err := c.parseName()
	if err != nil {
		return nil, err
	}
	var memberName, argumentName *ast.Name
	if !ofDirective {
		if dot, err := c.skip(coordinateDot); err != nil {
			return nil, err
		} else if dot {
			if memberName, err = c.parseName(); err != nil {
				return nil, err
			}
		}
	}
	if ofDirective || memberName != nil {
		if paren, err := c.skip(coordinateParenL); err != nil {
			return nil, err
		} else if paren {
			if argumentName, err = c.parseName(); err != nil {
				return nil, err
			}
			if err := c.expect(coordinateColon); err != nil {
				return nil, err
			}
			if err := c.expect(coordinateParenR); err != nil {
				return nil, err
			}
		}
	}
	loc := c.loc(start)
	switch {
	case ofDirective && argumentName != nil:
		return ast.NewDirectiveArgumentCoordinate(&ast.DirectiveArgumentCoordinate{Loc: loc, Name: name, ArgumentName: argumentName}), nil
	case ofDirective:
		return ast.NewDirectiveCoordinate(&ast.DirectiveCoordinate{Loc: loc, Name: name}), nil
	case argumentName != nil:
		return ast.NewArgumentCoordinate(&ast.ArgumentCoordinate{Loc: loc, Name: name, FieldName: memberName, ArgumentName: argumentName}), nil
	case memberName != nil:
		return ast.NewMemberCoordinate(&ast.MemberCoordinate{Loc: loc, Name: name, MemberName: memberName}), nil
	}
	return ast.NewTypeCoordinate(&ast.TypeCoordinate{Loc: loc, Name: name}), nil
}

func (c *coordinateParser) parseName() (*ast.Name, error) {
	token := c.token
	if err := c.expect(coordinateName); err != nil {
		return nil, err
	}
	return ast.NewName(&ast.Name{Value: token.value, Loc: c.loc(token.start)}), nil
}

// skip advances past the current token when it is of the given kind.
func (c *coordinateParser) skip(kind string) (bool, error) {
	if c.token.kind != kind {
		return false, nil
	}
	return true, c.advance()
}

// expect advances past the current token, which must be of the given kind.
func (c *coordinateParser) expect(kind string) error {
	if c.token.kind != kind {
		found := c.token.kind
		if c.token.kind == coordinateName {
			found = fmt.Sprintf("%s %q", c.token.kind, c.token.value)
		}
		return gqlerrors.NewSyntaxError(c.source, c.token.start, fmt.Sprintf("Expected %s, found %s", kind, found))
	}
	return c.advance()
}

// advance reads the token after the current one. The characters before it
// are ASCII, so its byte offset is also its rune offset.
func (c *coordinateParser) advance() error {
	c.prevEnd = c.token.end
	body := c.source.Body
	pos := c.token.end
	if pos >= len(body) {
		c.token = coordinateToken{kind: coordinateEOF, start: pos, end: pos}
		return nil
	}
	switch ch := body[pos]; {
	case ch == '.' || ch == '(' || ch == ')' || ch == ':' || ch == '@':
		c.token = coordinateToken{kind: string(ch), start: pos, end: pos + 1}
		return nil
	case isNameStart(ch):
		end := pos + 1
		for end < len(body) && (isNameStart(body[end]) || body[end] >= '0' && body[end] <= '9') {
			end++
		}
		c.token = coordinateToken{kind: coordinateName, start: pos, end: end, value: string(body[pos:end])}
		return nil
	}
	code, _ := utf8.DecodeRune(body[pos:])
	return gqlerrors.NewSyntaxError(c.source, pos, fmt.Sprintf("Invalid character: %s.", printCoordinateChar(code)))
}

func (c *coordinateParser) loc(start int) *ast.Location {
	if c.options.NoLocation {
		return nil
	}
	if c.options.NoSource {
		return ast.NewLocation(&ast.Location{Start: start, End: c.prevEnd})
	}
	return ast.NewLocation(&ast.Location{Start: start, End: c.prevEnd, Source: c.source})
}

func isNameStart(ch byte) bool {
	return ch == '_' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z'
}

// printCoordinateChar prints a character as graphql-js's printCodePointAt
// does: quoted when it is printable ASCII, as U+XXXX otherwise.
func printCoordinateChar(code rune) string {
	switch {
	case code == '"':
		return `'"'`
	case code >= 0x20 && code <= 0x7E:
		return fmt.Sprintf(`"%c"`, code)
	}
	return fmt.Sprintf("U+%04X", code)
}
