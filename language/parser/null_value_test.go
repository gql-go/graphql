package parser

import (
	"strings"
	"testing"
)

func TestParse_NullValueFollowedByLexerError(t *testing.T) {
	_, err := Parse(ParseParams{Source: `{ field(arg: null "unterminated) }`})
	if err == nil || !strings.Contains(err.Error(), "Unterminated string") {
		t.Fatalf("err = %v, want an unterminated string error", err)
	}
}
