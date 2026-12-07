package lexer

import (
	"testing"

	"github.com/gql-go/graphql/language/source"
)

var bom = string(rune(0xFEFF))

func lexAll(t *testing.T, body string) []Token {
	t.Helper()
	lex := Lex(&source.Source{Body: []byte(body)})
	var tokens []Token
	for {
		token, err := lex(0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if token.Kind == EOF {
			return tokens
		}
		tokens = append(tokens, token)
		if len(tokens) > 20 {
			t.Fatalf("too many tokens: %+v", tokens)
		}
	}
}

func TestLexer_ResumesAfterNameFollowingBOM(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want []string
	}{
		{"leading", bom + " query { a b }", []string{"query", "{", "a", "b", "}"}},
		{"before a selection", "{ a " + bom + "bc d }", []string{"{", "a", "bc", "d", "}"}},
		{"two marks", bom + bom + "query { a }", []string{"query", "{", "a", "}"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			tokens := lexAll(t, test.body)
			var got []string
			for _, token := range tokens {
				if token.Kind == NAME {
					got = append(got, token.Value)
				} else {
					got = append(got, token.Kind.String())
				}
			}
			if len(got) != len(test.want) {
				t.Fatalf("tokens = %q, want %q", got, test.want)
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Fatalf("tokens = %q, want %q", got, test.want)
				}
			}
		})
	}
}

func TestLexer_NameAfterBOMKeepsItsOffsets(t *testing.T) {
	lex := Lex(&source.Source{Body: []byte(bom + " foo bar")})
	foo, err := lex(0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := (Token{Kind: NAME, Start: 2, End: 5, Value: "foo"}); foo != want {
		t.Fatalf("foo = %+v, want %+v", foo, want)
	}
	// Resuming explicitly from the reported End, as the parser does.
	bar, err := lex(foo.End)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := (Token{Kind: NAME, Start: 8, End: 11, Value: "bar"}); bar != want {
		t.Fatalf("bar = %+v, want %+v", bar, want)
	}
}

func TestLexer_ManyNamesAfterBOMs(t *testing.T) {
	body := bom + "a " + bom + "bb " + bom + "ccc { " + bom + "dd }"
	tokens := lexAll(t, body)
	var got []string
	for _, token := range tokens {
		got = append(got, token.Value)
	}
	want := []string{"a", "bb", "ccc", "", "dd", ""}
	if len(got) != len(want) {
		t.Fatalf("tokens = %q, want %q", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("tokens = %q, want %q", got, want)
		}
	}
}

func TestLexer_OlderEndIsAByteOffset(t *testing.T) {
	lex := Lex(&source.Source{Body: []byte(bom + "ab cd ef")})
	ab, err := lex(0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := lex(0); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	// ab is no longer one of the last two tokens, so its End is read as a
	// byte offset, which falls on the start of the name.
	token, err := lex(ab.End)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token.Value != "ab" {
		t.Fatalf("lex(%d) = %+v, want the name ab", ab.End, token)
	}
}

func TestLexer_ImplicitResumeAfterExplicitReset(t *testing.T) {
	lex := Lex(&source.Source{Body: []byte(bom + "#!!!\nx")})
	var got []string
	for _, reset := range []int{0, 6, 0} {
		token, err := lex(reset)
		if err != nil {
			t.Fatalf("lex(%d): unexpected error: %v", reset, err)
		}
		got = append(got, token.Kind.String()+":"+token.Value)
	}
	want := []string{"Name:x", "!:", "Name:x"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tokens = %q, want %q", got, want)
		}
	}
}

func TestLexer_ExplicitResumePrefersNewestToken(t *testing.T) {
	lex := Lex(&source.Source{Body: []byte(bom + "#!!!\nx")})
	if _, err := lex(0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	bang, err := lex(6)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Both retained tokens end at the same reported position; resuming
	// after the last one returned must read x again.
	token, err := lex(bang.End)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token.Kind != NAME || token.Value != "x" {
		t.Fatalf("lex(%d) = %+v, want the name x", bang.End, token)
	}
}
