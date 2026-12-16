package testutil

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

// costGrowth is the most the allocations of a size may grow, from n to 4n:
// linear work grows fourfold and quadratic work sixteenfold.
const costGrowth = 8

// costTimeGrowth is the most the time of a size may grow, from n/4 to 4n:
// linear work grows sixteenfold, and up to two or three times more once its
// data no longer fits in the processor's caches or the machine is busy, and
// quadratic work 256-fold. The sizes are further apart than for the
// allocations, which are exact, so that caches and load cannot pass for
// quadratic growth.
const costTimeGrowth = 100

// The floors under which a growth is not reported: so little work measures
// mostly noise, and a quadratic stage passes them at the sizes tests use.
const (
	costFloorBytes  = 256 << 10
	costFloorAllocs = 2000
	costFloorTime   = 50 * time.Millisecond
)

// costRuns is how many batches of the work are timed; the fastest counts,
// which leaves out the pauses of a busy machine.
const costRuns = 5

// ExpectLinearCost fails t when the cost of some work grows with the square
// of its input, or faster; growth a little faster than linear, such as
// n log n, passes. prepare builds the input of size n outside the
// measurement and returns the work to measure, which must be repeatable; it
// is called for n/4, n and 4n, so n is a multiple of 4. The bytes and the number of allocations,
// which are exact, may grow at most eightfold from n to 4n, and the fastest
// of several runs, which also catches work that does not allocate, at most
// 100-fold from n/4 to 4n, unless they stay under a floor; a growth past that
// is measured again, and reported only if it repeats. The check is
// skipped under the race detector, which slows code down and allocates for
// its own bookkeeping. The tests of a package must not run in parallel with
// a measurement, since the allocation counters are those of the process.
func ExpectLinearCost(t testing.TB, n int, prepare func(n int) func()) {
	t.Helper()
	if raceEnabled {
		t.Skip("cost is not measured under the race detector")
	}
	// The time check relies on n/4 and 4n being sixteen times apart.
	if n < 4 || n%4 != 0 {
		t.Fatalf("ExpectLinearCost needs a positive multiple of 4, got %d", n)
	}
	measure := func() []string {
		t.Helper()
		tiny := n / 4
		first := measureTime(prepare(tiny))
		small, large := measureCost(prepare(n), false), measureCost(prepare(4*n), true)
		t.Logf("size %d: %v; size %d: %v; size %d: %v", tiny, first, n, small, 4*n, large)
		var growths []string
		check := func(what string, from, to int, small, large, growth, floor float64) {
			if large > growth*small && large > floor {
				growths = append(growths, fmt.Sprintf("%s grew %.1f times from size %d to %d (%v to %v), more than linear",
					what, large/max(small, 1), from, to, small, large))
			}
		}
		check("bytes allocated", n, 4*n, float64(small.bytes), float64(large.bytes), costGrowth, costFloorBytes)
		check("allocations", n, 4*n, float64(small.allocs), float64(large.allocs), costGrowth, costFloorAllocs)
		check("time", tiny, 4*n, float64(first), float64(large.time), costTimeGrowth, float64(costFloorTime))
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
	if c.time == 0 {
		return fmt.Sprintf("%d bytes, %d allocations", c.bytes, c.allocs)
	}
	return fmt.Sprintf("%d bytes, %d allocations, %v", c.bytes, c.allocs, c.time)
}

// measureCost measures the allocations of work and, when timed is set, its
// time.
func measureCost(work func(), timed bool) cost {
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
	if timed {
		c.time = fastestRun(work)
	}
	return c
}

// measureTime returns the fastest of several runs of work, after one that
// fills the caches.
func measureTime(work func()) time.Duration {
	work()
	return fastestRun(work)
}

// costBatch is the least time a timed batch of runs takes: the clock of some
// systems ticks every half millisecond or so, and the smallest size of a
// measurement can take less than one tick.
const costBatch = 5 * time.Millisecond

// fastestRun returns the time of one run of work, from the fastest of
// several batches, each of as many runs as costBatch needs.
func fastestRun(work func()) time.Duration {
	runs := 1
	for {
		start := time.Now()
		for i := 0; i < runs; i++ {
			work()
		}
		if time.Since(start) >= costBatch || runs >= 1<<20 {
			break
		}
		runs *= 2
	}
	var fastest time.Duration
	for i := 0; i < costRuns; i++ {
		runtime.GC()
		start := time.Now()
		for j := 0; j < runs; j++ {
			work()
		}
		if d := time.Since(start) / time.Duration(runs); i == 0 || d < fastest {
			fastest = d
		}
	}
	return fastest
}
