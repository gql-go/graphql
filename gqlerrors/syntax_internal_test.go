package gqlerrors

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/source"
)

// legacyHighlight is the implementation that was quadratic in the column, kept
// to check that the output does not change.
func legacyHighlight(s *source.Source, l location.SourceLocation) string {
	printLine := func(str string) string {
		strSlice := []string{}
		for _, runeValue := range str {
			strSlice = append(strSlice, printCharCode(runeValue))
		}
		return strings.Join(strSlice, "")
	}
	lpad := func(l int, s string) string {
		var r string
		for i := 1; i < (l - len(s) + 1); i++ {
			r += " "
		}
		return r + s
	}
	line := l.Line
	prevLineNum := fmt.Sprintf("%d", (line - 1))
	lineNum := fmt.Sprintf("%d", line)
	nextLineNum := fmt.Sprintf("%d", (line + 1))
	padLen := len(nextLineNum)
	lines := regexp.MustCompile("\r\n|[\n\r]").Split(string(s.Body), -1)
	var highlight string
	if line >= 2 {
		highlight += fmt.Sprintf("%s: %s\n", lpad(padLen, prevLineNum), printLine(lines[line-2]))
	}
	highlight += fmt.Sprintf("%s: %s\n", lpad(padLen, lineNum), printLine(lines[line-1]))
	for i := 1; i < (2 + padLen + l.Column); i++ {
		highlight += " "
	}
	highlight += "^\n"
	if line < len(lines) {
		highlight += fmt.Sprintf("%s: %s\n", lpad(padLen, nextLineNum), printLine(lines[line]))
	}
	return highlight
}

func TestHighlightSourceAtLocation_Unchanged(t *testing.T) {
	bodies := []string{
		"{ a",
		"{\n  a\n  b\n}",
		"query {\r\n  field(arg: \"x\")\r\n}\r\n",
		"first\rsecond\rthird",
		"tab\there\nbell\x07 and nul\x00\n",
		"unicode: café 世界 \U0001F600\nnext",
		"bad utf8: \xff\xfe\n",
		strings.Repeat("\n", 9) + "line ten\nline eleven\n" + strings.Repeat("x", 99),
		"",
	}
	for _, body := range bodies {
		s := source.NewSource(&source.Source{Body: []byte(body), Name: "GraphQL"})
		for position := 0; position <= len(body); position++ {
			l := location.GetLocation(s, position)
			if got, want := highlightSourceAtLocation(s, l), legacyHighlight(s, l); got != want {
				t.Fatalf("body %q, position %d:\ngot  %q\nwant %q", body, position, got, want)
			}
		}
	}
}

// Formatting used to be quadratic in the column: a few hundred kilobytes on
// one line took tens of seconds.
func TestNewSyntaxError_LongLine(t *testing.T) {
	body := "{ a" + strings.Repeat(" ", 400000) + "!"
	s := source.NewSource(&source.Source{Body: []byte(body), Name: "GraphQL"})
	start := time.Now()
	err := NewSyntaxError(s, len(body)-1, "Unexpected !")
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("formatting took %v", elapsed)
	}
	if !strings.HasSuffix(err.Message, strings.Repeat(" ", 400000+5)+"^\n") {
		t.Errorf("the caret line does not point at the column")
	}
}

func BenchmarkNewSyntaxError_LongLine(b *testing.B) {
	body := "{ a" + strings.Repeat(" ", 40000) + "!"
	s := source.NewSource(&source.Source{Body: []byte(body), Name: "GraphQL"})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		NewSyntaxError(s, len(body)-1, "Unexpected !")
	}
}
