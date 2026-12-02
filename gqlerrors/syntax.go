package gqlerrors

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/source"
)

func NewSyntaxError(s *source.Source, position int, description string) *Error {
	l := location.GetLocation(s, position)
	return NewError(
		fmt.Sprintf("Syntax Error %s (%d:%d) %s\n\n%s", s.Name, l.Line, l.Column, description, highlightSourceAtLocation(s, l)),
		[]ast.Node{},
		"",
		s,
		[]int{position},
		nil,
	)
}

// printCharCode here is slightly different from lexer.printCharCode()
func printCharCode(code rune) string {
	// print as ASCII for printable range
	if code >= 0x0020 {
		return fmt.Sprintf(`%c`, code)
	}
	// Otherwise print the escaped form. e.g. `"\\u0007"`
	return fmt.Sprintf(`\u%04X`, code)
}

// lineBreak matches a line terminator.
var lineBreak = regexp.MustCompile("\r\n|[\n\r]")

// writeLine writes str with control characters escaped. It builds the output
// in one buffer, since a line can be as long as the whole document.
func writeLine(b *strings.Builder, str string) {
	for _, runeValue := range str {
		if runeValue >= 0x0020 {
			b.WriteRune(runeValue)
		} else {
			b.WriteString(printCharCode(runeValue))
		}
	}
}

// highlightSourceAtLocation builds the excerpt in one strings.Builder:
// appending one space per column to a string made formatting quadratic in
// the column of the error.
func highlightSourceAtLocation(s *source.Source, l location.SourceLocation) string {
	line := l.Line
	prevLineNum := fmt.Sprintf("%d", (line - 1))
	lineNum := fmt.Sprintf("%d", line)
	nextLineNum := fmt.Sprintf("%d", (line + 1))
	padLen := len(nextLineNum)
	lines := lineBreak.Split(string(s.Body), -1)
	var b strings.Builder
	writeNumbered := func(num, text string) {
		b.WriteString(lpad(padLen, num))
		b.WriteString(": ")
		writeLine(&b, text)
		b.WriteString("\n")
	}
	if line >= 2 {
		writeNumbered(prevLineNum, lines[line-2])
	}
	writeNumbered(lineNum, lines[line-1])
	if spaces := 1 + padLen + l.Column; spaces > 0 {
		b.WriteString(strings.Repeat(" ", spaces))
	}
	b.WriteString("^\n")
	if line < len(lines) {
		writeNumbered(nextLineNum, lines[line])
	}
	return b.String()
}

func lpad(l int, s string) string {
	if n := l - len(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}
