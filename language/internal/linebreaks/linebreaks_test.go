package linebreaks

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/gql-go/graphql/language/source"
)

func TestOf(t *testing.T) {
	s := &source.Source{Body: []byte("a\nb\r\nc\rd\n\re")}
	first := Of(s)
	if want := []int{1, 3, 6, 8, 9}; !slices.Equal(first, want) {
		t.Fatalf("got %v, want %v", first, want)
	}
	if again := Of(s); &again[0] != &first[0] {
		t.Errorf("the line terminators were found again")
	}
	if got := Of(&source.Source{}); len(got) != 0 {
		t.Errorf("empty body: got %v", got)
	}
}

// TestOfAnotherBody replaces the body of a source, and changes it in place,
// keeping its address and length, which Forget covers.
func TestOfAnotherBody(t *testing.T) {
	s := &source.Source{Body: []byte("a\nb")}
	Of(s)
	s.Body = []byte("ab\n")
	if got := Of(s); !slices.Equal(got, []int{2}) {
		t.Fatalf("another body: got %v", got)
	}
	copy(s.Body, "\nab")
	Forget(s)
	if got := Of(s); !slices.Equal(got, []int{0}) {
		t.Fatalf("after Forget: got %v", got)
	}
	Forget(nil)
	Forget(&source.Source{})
}

// TestOfManySources locates in more sources than are kept, and back.
func TestOfManySources(t *testing.T) {
	var sources []*source.Source
	for i := 0; i < 3*kept; i++ {
		sources = append(sources, &source.Source{Body: []byte(fmt.Sprintf("%s\n%d", make([]byte, i), i))})
	}
	for round := 0; round < 2; round++ {
		for i, s := range sources {
			if got := Of(s); !slices.Equal(got, []int{i}) {
				t.Fatalf("source %d: got %v", i, got)
			}
		}
	}
}

// TestOfConcurrent locates in several sources from several goroutines, for
// the race detector.
func TestOfConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for g := 0; g < 2*kept; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := &source.Source{Body: []byte("a\nb\nc")}
			for i := 0; i < 100; i++ {
				if got := Of(s); !slices.Equal(got, []int{1, 3}) {
					t.Errorf("got %v", got)
					return
				}
				if i%10 == 0 {
					Forget(s)
				}
			}
		}()
	}
	wg.Wait()
}
