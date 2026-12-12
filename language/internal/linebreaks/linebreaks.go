// Package linebreaks finds the line terminators of a source for the location
// of its errors, and keeps those of the last few sources, so that locating
// many errors in a document costs one pass over it.
package linebreaks

import (
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/gql-go/graphql/language/source"
)

// kept is the number of sources whose line terminators are kept. Validation
// or execution locates the errors of a document from one goroutine at a
// time, so a few entries are enough even with many concurrent requests: an
// entry another request took costs one more pass over the document.
const kept = 8

// entry holds the line terminators of the body of a source. It keeps the
// source and the body, the last few documents with errors, so that no other
// source or body can take their addresses while the entry is used.
type entry struct {
	source *source.Source
	body   []byte
	starts []int
}

var (
	mu      sync.Mutex
	entries [kept]entry
	next    int
	// sources mirrors the source of each entry, so that Forget, which every
	// lexing calls, reads it without taking mu.
	sources [kept]atomic.Pointer[source.Source]
)

func (e *entry) of(s *source.Source) bool {
	return e.source == s && len(e.body) == len(s.Body) && unsafe.SliceData(e.body) == unsafe.SliceData(s.Body)
}

// Of returns the offsets of the line terminators of the body of s, "\r\n",
// "\n" or "\r", in order. s must not be nil, and the result must not be
// changed.
func Of(s *source.Source) []int {
	mu.Lock()
	for i := range entries {
		if e := &entries[i]; e.of(s) {
			starts := e.starts
			mu.Unlock()
			return starts
		}
	}
	mu.Unlock()

	body := s.Body
	starts := find(body)
	mu.Lock()
	entries[next] = entry{source: s, body: body, starts: starts}
	sources[next].Store(s)
	next = (next + 1) % kept
	mu.Unlock()
	return starts
}

// Forget drops what Of keeps for s, whose body may have changed in place, as
// when a caller reuses a source and its buffer for another document.
func Forget(s *source.Source) {
	if s == nil {
		return
	}
	for i := range sources {
		if sources[i].Load() != s {
			continue
		}
		mu.Lock()
		if entries[i].source == s {
			entries[i] = entry{}
			sources[i].Store(nil)
		}
		mu.Unlock()
	}
}

func find(body []byte) []int {
	var starts []int
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\r':
			starts = append(starts, i)
			if i+1 < len(body) && body[i+1] == '\n' {
				i++
			}
		case '\n':
			starts = append(starts, i)
		}
	}
	return starts
}
