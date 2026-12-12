package location_test

import (
	"math/rand"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql/language/lexer"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/source"
)

var lineBreak = regexp.MustCompile("\r\n|[\n\r]")

// regexpLocation locates position as GetLocation did with a regular
// expression, the reference for its results.
func regexpLocation(s *source.Source, position int) location.SourceLocation {
	line, column := 1, position+1
	for _, match := range lineBreak.FindAllIndex(s.Body, -1) {
		if match[0] >= position {
			break
		}
		line++
		column = position + 1 - match[1]
	}
	return location.SourceLocation{Line: line, Column: column}
}

func TestGetLocationAgreesWithRegexp(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 2000; i++ {
		var body strings.Builder
		for j := r.Intn(40); j > 0; j-- {
			body.WriteString([]string{"a", "b", " ", "\n", "\r", "\r\n", "\n\r"}[r.Intn(7)])
		}
		s := source.NewSource(&source.Source{Body: []byte(body.String())})
		for position := -1; position <= len(s.Body)+1; position++ {
			if got, want := location.GetLocation(s, position), regexpLocation(s, position); got != want {
				t.Fatalf("%q at %d: got %v, want %v", s.Body, position, got, want)
			}
		}
	}
}

func TestGetLocationNilSource(t *testing.T) {
	if got, want := location.GetLocation(nil, 4), (location.SourceLocation{Line: 1, Column: 5}); got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// TestGetLocationAfterBodyChange replaces the body of a source after locating
// in it, and expects locations in the new body.
func TestGetLocationAfterBodyChange(t *testing.T) {
	s := source.NewSource(&source.Source{Body: []byte("a\nb\nc")})
	if got, want := location.GetLocation(s, 4), (location.SourceLocation{Line: 3, Column: 1}); got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, body := range []string{"a b c", "ab\r\nc", ""} {
		s.Body = []byte(body)
		if got, want := location.GetLocation(s, 4), regexpLocation(s, 4); got != want {
			t.Fatalf("%q: got %v, want %v", body, got, want)
		}
	}
}

// TestGetLocationAfterReparse reuses a source and its buffer for another
// document of the same length, as a pool would, and expects the errors of
// the second parse to be located in it.
func TestGetLocationAfterReparse(t *testing.T) {
	s := source.NewSource(&source.Source{Body: []byte("{ a\n b }")})
	location.GetLocation(s, 6)
	copy(s.Body, "{ a b\n ]")
	_, err := parser.Parse(parser.ParseParams{Source: s})
	if err == nil {
		t.Fatal("expected a syntax error")
	}
	if got, want := location.GetLocation(s, 7), (location.SourceLocation{Line: 2, Column: 2}); got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	if !strings.Contains(err.Error(), "(2:2)") {
		t.Fatalf("the syntax error is not at 2:2: %v", err)
	}
}

// TestGetLocationAfterLexingAgain reuses a source and its buffer for another
// body of the same length and lexes it, as a caller of the lexer may.
func TestGetLocationAfterLexingAgain(t *testing.T) {
	s := source.NewSource(&source.Source{Body: []byte("a\n\n\n?")})
	lexAll := func() error {
		next := lexer.Lex(s)
		for position := 0; ; {
			token, err := next(position)
			if err != nil {
				return err
			}
			if token.Kind == lexer.EOF {
				return nil
			}
			position = token.End
		}
	}
	if err := lexAll(); err == nil || !strings.Contains(err.Error(), "(4:1)") {
		t.Fatalf("first body: %v", err)
	}
	copy(s.Body, "aaaa?")
	if err := lexAll(); err == nil || !strings.Contains(err.Error(), "(1:5)") {
		t.Fatalf("second body: %v", err)
	}
}

// TestGetLocationConcurrent locates in the same sources from several
// goroutines, for the race detector.
func TestGetLocationConcurrent(t *testing.T) {
	sources := []*source.Source{
		source.NewSource(&source.Source{Body: []byte("a\nb\r\nc\rd")}),
		source.NewSource(&source.Source{Body: []byte("\n\n\n")}),
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				for _, s := range sources {
					for position := 0; position <= len(s.Body); position++ {
						if got, want := location.GetLocation(s, position), regexpLocation(s, position); got != want {
							t.Errorf("%q at %d: got %v, want %v", s.Body, position, got, want)
							return
						}
					}
				}
			}
		}()
	}
	wg.Wait()
}
