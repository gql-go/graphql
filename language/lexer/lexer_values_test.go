package lexer

import "testing"

// A resolver may keep the value of a literal or a name, which must not change
// with the body of the source.
func TestLexer_ValuesDoNotShareTheBody(t *testing.T) {
	want := []string{"name", "plain", `esc"aped`, "block", "12", "1.5"}
	s := createSource(`name "plain" "esc\"aped" """block""" 12 1.5`)
	lex := Lex(s)
	var tokens []Token
	for range want {
		token, err := lex(0)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
	}
	for i := range s.Body {
		s.Body[i] = '#'
	}
	for i, token := range tokens {
		if token.Value != want[i] {
			t.Errorf("token %d: got %q, want %q", i, token.Value, want[i])
		}
	}
}
