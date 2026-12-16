package lexer

import (
	"strings"
	"testing"
)

// Strings take characters outside the Basic Multilingual Plane as they are,
// as \u{...} escapes and as escaped surrogate pairs, as in the lexer tests
// of graphql-js.
func TestLexer_LexesUnicodeStrings(t *testing.T) {
	for body, want := range map[string]string{
		"\"unescaped unicode outside BMP \U0001F600\"":              "unescaped unicode outside BMP \U0001F600",
		"\"unescaped maximal unicode outside BMP \U0010FFFF\"":      "unescaped maximal unicode outside BMP \U0010FFFF",
		`"unicode \u{1234}\u{5678}\u{90AB}\u{CDEF}"`:                "unicode ሴ噸邫췯",
		`"string with unicode escape outside BMP \u{1F600}"`:        "string with unicode escape outside BMP \U0001F600",
		`"string with minimal unicode escape \u{0}"`:                "string with minimal unicode escape \u0000",
		`"string with maximal unicode escape \u{10FFFF}"`:           "string with maximal unicode escape \U0010FFFF",
		`"string with maximal minimal unicode escape \u{00000000}"`: "string with maximal minimal unicode escape \u0000",
		`"string with unicode surrogate pair escape \uD83D\uDE00"`:  "string with unicode surrogate pair escape \U0001F600",
		`"string with minimal surrogate pair escape \uD800\uDC00"`:  "string with minimal surrogate pair escape \U00010000",
		`"string with maximal surrogate pair escape \uDBFF\uDFFF"`:  "string with maximal surrogate pair escape \U0010FFFF",
		`"escapes after a pair \uD83D\uDE00\u{41}B \n"`:             "escapes after a pair \U0001F600AB \n",
		"\"\"\"unescaped unicode outside BMP \U0001F600\"\"\"":      "unescaped unicode outside BMP \U0001F600",
	} {
		token, err := Lex(createSource(body))(0)
		if err != nil {
			t.Errorf("%s: %v", body, err)
			continue
		}
		if token.Value != want || token.Start != 0 || token.End != len(body) {
			t.Errorf("%s: got %+v, want value %q", body, token, want)
		}
	}
}

// Invalid \u{...} escapes and unpaired surrogates are errors at the u of the
// escape, with the text graphql-js reports, in this lexer's message.
func TestLexer_ReportsUsefulUnicodeEscapeErrors(t *testing.T) {
	for body, want := range map[string]string{
		`"bad \u{} esc"`:                                          `(1:7) Invalid character escape sequence: \u{}` + "\n",
		`"bad \u{FXXX} esc"`:                                      `(1:7) Invalid character escape sequence: \u{FX` + "\n",
		`"bad \u{FFFF esc"`:                                       `(1:7) Invalid character escape sequence: \u{FFFF ` + "\n",
		`"bad \u{FFFF"`:                                           `(1:7) Invalid character escape sequence: \u{FFFF"` + "\n",
		`"bad \u{FFFF`:                                            `(1:7) Invalid character escape sequence: \u{FFFF` + "\n",
		`"too high \u{110000} esc"`:                               `(1:12) Invalid character escape sequence: \u{110000}` + "\n",
		`"way too high \u{12345678} esc"`:                         `(1:16) Invalid character escape sequence: \u{12345678}` + "\n",
		`"way too high \u{FFFFFFFF} esc"`:                         `(1:16) Invalid character escape sequence: \u{FFFFFFFF` + "\n",
		`"too long \u{000000000} esc"`:                            `(1:12) Invalid character escape sequence: \u{000000000` + "\n",
		`"bad surrogate \uDEAD esc"`:                              `(1:17) Invalid character escape sequence: \uDEAD` + "\n",
		`"bad surrogate \u{DEAD} esc"`:                            `(1:17) Invalid character escape sequence: \u{DEAD}` + "\n",
		`"cannot use braces for surrogate pair \u{D83D}\u{DE00}"`: `(1:40) Invalid character escape sequence: \u{D83D}` + "\n",
		`"bad high surrogate pair \uDEAD\uDEAD esc"`:              `(1:27) Invalid character escape sequence: \uDEAD` + "\n",
		`"bad low surrogate pair \uD800\uD800 esc"`:               `(1:26) Invalid character escape sequence: \uD800` + "\n",
		`"bad \uD83D\not an escape"`:                              `(1:7) Invalid character escape sequence: \uD83D` + "\n",
		`"bad \uD83D\uXXXX"`:                                      `(1:7) Invalid character escape sequence: \uD83D` + "\n",
		`"short \uD83D\uDE0"`:                                     `(1:9) Invalid character escape sequence: \uD83D` + "\n",
	} {
		_, err := Lex(createSource(body))(0)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", body, err, want)
		}
	}
}

// A comment takes characters outside the Basic Multilingual Plane, and one
// outside a string or comment is an unexpected character.
func TestLexer_UnicodeOutsideStrings(t *testing.T) {
	lex := Lex(createSource("# Comment \U0001F600\nfoo"))
	if token, err := lex(0); err != nil || token.Kind != NAME || token.Value != "foo" {
		t.Errorf("comment: got %+v, %v", token, err)
	}
	if _, err := Lex(createSource("\U0001F600"))(0); err == nil || !strings.Contains(err.Error(), "(1:1) Unexpected character") {
		t.Errorf("outside a string: got %v", err)
	}
}
