package testutil

import (
	"fmt"
	"runtime"
	"runtime/metrics"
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

// fuzzHardLimit is how many times its budget an input may run, in time or
// memory, before the watchdog stops the process.
const fuzzHardLimit = 4

// ExpectWithinBudget runs work, done for an input of size bytes, and fails t
// when it takes longer than a second plus 20 microseconds per byte of input,
// or allocates more than 64 MiB plus 16 KiB per byte, so that a fuzz target
// reports a slow or memory-hungry input as it reports a crash. Work that
// runs four times past either budget, and would never return or would run
// out of memory, makes the process panic, which the fuzzer records as a
// crash with its input. Under the race detector, which slows code down and
// allocates for its own bookkeeping, the time budget is ten times larger and
// allocations are not checked.
func ExpectWithinBudget(t testing.TB, size int, work func()) {
	t.Helper()
	timeBudget := fuzzTimeBase + time.Duration(size)*fuzzTimePerByte
	if raceEnabled {
		timeBudget *= 10
	}
	bytesBudget := uint64(fuzzBytesBase + size*fuzzBytesPerByte)
	done := make(chan struct{})
	go fuzzWatchdog(done, size, fuzzHardLimit*timeBudget, fuzzHardLimit*bytesBudget)
	// Closed also when work panics, which the fuzzer recovers to go on with
	// the same process: the watchdog must not outlive the input.
	defer close(done)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	work()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if elapsed > timeBudget {
		t.Fatalf("an input of %d bytes took %v, more than its budget of %v", size, elapsed, timeBudget)
	}
	if bytes := after.TotalAlloc - before.TotalAlloc; !raceEnabled && bytes > bytesBudget {
		t.Fatalf("an input of %d bytes allocated %d bytes, more than its budget of %d", size, bytes, bytesBudget)
	}
}

// fuzzWatchdog panics when the work it watches runs past timeLimit, or
// allocates more than bytesLimit, before done is closed. The fuzzer gives an
// input no time limit and saves nothing for a process the system kills for
// its memory; a panic saves the input as a crash.
func fuzzWatchdog(done <-chan struct{}, size int, timeLimit time.Duration, bytesLimit uint64) {
	sample := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(sample)
	start := sample[0].Value.Uint64()
	deadline := time.NewTimer(timeLimit)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-deadline.C:
			panic(fmt.Sprintf("an input of %d bytes ran past %v", size, timeLimit))
		case <-tick.C:
			metrics.Read(sample)
			if allocated := sample[0].Value.Uint64() - start; !raceEnabled && allocated > bytesLimit {
				panic(fmt.Sprintf("an input of %d bytes allocated more than %d bytes", size, bytesLimit))
			}
		}
	}
}
