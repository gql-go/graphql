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
// hungry for memory. The bytes are capped so that the hard limit, four
// times the budget, stays well inside the memory of a CI runner.
const (
	fuzzTimeBase     = time.Second
	fuzzTimePerByte  = 20 * time.Microsecond
	fuzzBytesBase    = 64 << 20
	fuzzBytesPerByte = 16 << 10
	fuzzBytesMax     = 256 << 20
)

// fuzzHardLimit is how many times its budget an input may run, in time or
// memory, before the watchdog stops the process.
const fuzzHardLimit = 4

// fuzzLiveHeapMax is the most memory the process may hold after collection
// before the watchdog stops it, so that memory kept a little at a time
// across inputs, which no input's budget sees, is reported before the
// system kills the worker.
const fuzzLiveHeapMax = 1 << 30

// ExpectWithinBudget runs work, done for an input of size bytes, and fails t
// when it takes longer than a second plus 20 microseconds per byte of input,
// or allocates more than 64 MiB plus 16 KiB per byte, up to 256 MiB, so that
// a fuzz target reports a slow or memory-hungry input as it reports a crash.
// Work that runs four times past either budget, and would never return or
// would run out of memory, makes the process panic, which the fuzzer records
// as a crash with its input. Under the race detector, which slows code down
// and allocates for its own bookkeeping, the time budget is ten times larger
// and allocations are not checked.
func ExpectWithinBudget(t testing.TB, size int, work func()) {
	t.Helper()
	timeBudget := fuzzTimeBase + time.Duration(size)*fuzzTimePerByte
	if raceEnabled {
		timeBudget *= 10
	}
	bytesBudget := min(uint64(fuzzBytesBase)+uint64(size)*fuzzBytesPerByte, fuzzBytesMax)
	// The watchdog starts from the allocations before work, and is gone
	// before the next input, also when work panics, which the fuzzer
	// recovers to go on with the same process.
	done, stopped := make(chan struct{}), make(chan struct{})
	go fuzzWatchdog(done, stopped, size, allocatedBytes(), fuzzHardLimit*timeBudget, fuzzHardLimit*bytesBudget)
	defer func() {
		close(done)
		<-stopped
	}()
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
	// Most inputs finish before the watchdog's first tick, so the memory the
	// process keeps across them is checked after each one too.
	if live := readMetric("/gc/heap/live:bytes"); live > fuzzLiveHeapMax {
		t.Fatalf("after an input of %d bytes the process holds %d bytes, more than %d", size, live, fuzzLiveHeapMax)
	}
}

// allocatedBytes returns the bytes the process has allocated so far, without
// stopping the world as runtime.ReadMemStats does.
func allocatedBytes() uint64 {
	return readMetric("/gc/heap/allocs:bytes")
}

func readMetric(name string) uint64 {
	sample := []metrics.Sample{{Name: name}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

// fuzzWatchdog panics when the work it watches runs past timeLimit, or
// allocates more than bytesLimit since start, or the process holds more than
// fuzzLiveHeapMax after collection, before done is closed, and
// closes stopped when it returns. The fuzzer gives an input no time limit
// and saves nothing for a process the system kills for its memory; a panic
// saves the input as a crash.
func fuzzWatchdog(done <-chan struct{}, stopped chan<- struct{}, size int, start uint64, timeLimit time.Duration, bytesLimit uint64) {
	defer close(stopped)
	deadline := time.NewTimer(timeLimit)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	over := func(reason string) {
		// Work that finished as the limit was reached is not stopped.
		select {
		case <-done:
		default:
			panic(fmt.Sprintf("an input of %d bytes %s", size, reason))
		}
	}
	for {
		select {
		case <-done:
			return
		case <-deadline.C:
			over(fmt.Sprintf("ran past %v", timeLimit))
			return
		case <-tick.C:
			if !raceEnabled && allocatedBytes()-start > bytesLimit {
				over(fmt.Sprintf("allocated more than %d bytes", bytesLimit))
				return
			}
			if live := readMetric("/gc/heap/live:bytes"); live > fuzzLiveHeapMax {
				over(fmt.Sprintf("left the process holding %d bytes", live))
				return
			}
		}
	}
}
