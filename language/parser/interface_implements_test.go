package parser

import (
	"strings"
	"testing"
)

// A malformed list of interfaces after an interface's name is a syntax error.
func TestParseInterfaceImplementsError(t *testing.T) {
	_, err := Parse(ParseParams{Source: "interface A implements 1 { id: ID }"})
	if err == nil || !strings.Contains(err.Error(), "Expected Name, found Int") {
		t.Fatalf("got %v", err)
	}
}
