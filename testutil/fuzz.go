package testutil

import (
	"runtime"
	"testing"
	"time"
)

// The budget of one fuzz input: far more than a stage that grows linearly
// with its input needs, and far less than an input that makes it slow or
// hungry for memory.
const (
	fuzzTimeBase     = time.Second
	fuzzTimePerByte  = 20 * time.Microsecond
	fuzzBytesBase    = 64 << 20
	fuzzBytesPerByte = 16 << 10
)

// ExpectWithinBudget runs work, done for an input of size bytes, and fails t
// when it takes longer than a second plus 20 microseconds per byte of input,
// or allocates more than 64 MiB plus 16 KiB per byte, so that a fuzz target
// reports a slow or memory-hungry input as it reports a crash. Under the
// race detector, which slows code down and allocates for its own
// bookkeeping, the time budget is ten times larger and allocations are not
// checked.
func ExpectWithinBudget(t testing.TB, size int, work func()) {
	t.Helper()
	timeBudget := fuzzTimeBase + time.Duration(size)*fuzzTimePerByte
	if raceEnabled {
		timeBudget *= 10
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	work()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if elapsed > timeBudget {
		t.Fatalf("an input of %d bytes took %v, more than its budget of %v", size, elapsed, timeBudget)
	}
	if bytes, budget := after.TotalAlloc-before.TotalAlloc, uint64(fuzzBytesBase+size*fuzzBytesPerByte); !raceEnabled && bytes > budget {
		t.Fatalf("an input of %d bytes allocated %d bytes, more than its budget of %d", size, bytes, budget)
	}
}
