package testutil

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

// costGrowth is the most the cost of a size may grow, from n to 4n: linear
// work grows about fourfold and quadratic work sixteenfold.
const costGrowth = 8

// The floors under which a growth is not reported: so little work measures
// mostly noise, and a quadratic stage passes them at the sizes tests use.
const (
	costFloorBytes  = 256 << 10
	costFloorAllocs = 2000
	costFloorTime   = 50 * time.Millisecond
)

// costRuns is how many times the work is timed; the fastest run counts,
// which leaves out the pauses of a busy machine.
const costRuns = 5

// ExpectLinearCost fails t when the cost of some work grows with the square
// of its input, or faster; growth a little faster than linear, such as
// n log n, passes. prepare builds the input of size n outside the
// measurement and returns the work to measure, which must be repeatable; it
// is called for n and 4n. The bytes and the number of allocations, which are exact, and the
// fastest of several runs, which also catches work that does not allocate,
// may each grow at most eightfold, unless they stay under a floor; a growth
// past that is measured again, and reported only if it repeats. The check is
// skipped under the race detector, which slows code down and allocates for
// its own bookkeeping. The tests of a package must not run in parallel with
// a measurement, since the allocation counters are those of the process.
func ExpectLinearCost(t testing.TB, n int, prepare func(n int) func()) {
	t.Helper()
	if raceEnabled {
		t.Skip("cost is not measured under the race detector")
	}
	measure := func() []string {
		t.Helper()
		small, large := measureCost(prepare(n)), measureCost(prepare(4*n))
		t.Logf("size %d: %v; size %d: %v", n, small, 4*n, large)
		var growths []string
		check := func(what string, small, large, floor float64) {
			if large > costGrowth*small && large > floor {
				growths = append(growths, fmt.Sprintf("%s grew %.1f times from size %d to %d (%v to %v), more than linear",
					what, large/max(small, 1), n, 4*n, small, large))
			}
		}
		check("bytes allocated", float64(small.bytes), float64(large.bytes), costFloorBytes)
		check("allocations", float64(small.allocs), float64(large.allocs), costFloorAllocs)
		check("time", float64(small.time), float64(large.time), float64(costFloorTime))
		return growths
	}
	if measure() == nil {
		return
	}
	// A busy machine can slow down every run of one size; a quadratic stage
	// grows again.
	for _, growth := range measure() {
		t.Errorf("%s", growth)
	}
}

type cost struct {
	bytes, allocs uint64
	time          time.Duration
}

func (c cost) String() string {
	return fmt.Sprintf("%d bytes, %d allocations, %v", c.bytes, c.allocs, c.time)
}

func measureCost(work func()) cost {
	// The first run fills the caches that later runs reuse, such as the
	// fields of a schema built on first use.
	work()
	var c cost
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	work()
	runtime.ReadMemStats(&after)
	c.bytes = after.TotalAlloc - before.TotalAlloc
	c.allocs = after.Mallocs - before.Mallocs
	for i := 0; i < costRuns; i++ {
		runtime.GC()
		start := time.Now()
		work()
		if d := time.Since(start); i == 0 || d < c.time {
			c.time = d
		}
	}
	return c
}
