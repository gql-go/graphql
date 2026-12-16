package testutil_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql/testutil"
)

// costRecorder records the errors of ExpectLinearCost instead of failing.
type costRecorder struct {
	testing.TB
	errors []string
}

func (r *costRecorder) Helper() {}

func (r *costRecorder) Logf(format string, args ...interface{}) {}

func (r *costRecorder) Errorf(format string, args ...interface{}) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *costRecorder) Fatalf(format string, args ...interface{}) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
	panic(r)
}

var costSink int

func TestExpectLinearCost_AcceptsLinearWork(t *testing.T) {
	r := &costRecorder{TB: t}
	testutil.ExpectLinearCost(r, 200000, func(n int) func() {
		return func() {
			items := make([][]byte, n)
			for i := range items {
				items[i] = make([]byte, 16)
			}
			costSink += len(items)
		}
	})
	if len(r.errors) > 0 {
		t.Fatalf("linear work was reported: %v", r.errors)
	}
}

func TestExpectLinearCost_ReportsQuadraticAllocations(t *testing.T) {
	r := &costRecorder{TB: t}
	testutil.ExpectLinearCost(r, 3000, func(n int) func() {
		return func() {
			s := ""
			for i := 0; i < n; i++ {
				s += "x"
			}
			costSink += len(s)
		}
	})
	if len(r.errors) == 0 || !strings.Contains(strings.Join(r.errors, "\n"), "bytes allocated") {
		t.Fatalf("quadratic allocation was not reported: %v", r.errors)
	}
}

func TestExpectLinearCost_ReportsQuadraticTimeWithoutAllocations(t *testing.T) {
	r := &costRecorder{TB: t}
	testutil.ExpectLinearCost(r, 6000, func(n int) func() {
		return func() {
			sum := 0
			for i := 0; i < n; i++ {
				for j := 0; j < n; j++ {
					sum += i ^ j
				}
			}
			costSink += sum
		}
	})
	if len(r.errors) != 1 || !strings.Contains(r.errors[0], "time") {
		t.Fatalf("quadratic time was not reported alone: %v", r.errors)
	}
}

// TestExpectLinearCost_IgnoresAGrowthThatDoesNotRepeat slows down only the
// first measurement of the larger size, as a busy machine would.
func TestExpectLinearCost_IgnoresAGrowthThatDoesNotRepeat(t *testing.T) {
	r := &costRecorder{TB: t}
	prepared := 0
	testutil.ExpectLinearCost(r, 1000, func(n int) func() {
		prepared++
		// The third size prepared is the largest, 4n.
		slow := prepared == 3
		return func() {
			if slow {
				time.Sleep(60 * time.Millisecond)
			}
			costSink += n
		}
	})
	if prepared != 6 {
		t.Fatalf("the growth was not measured again: prepare was called %d times", prepared)
	}
	if len(r.errors) > 0 {
		t.Fatalf("a growth that did not repeat was reported: %v", r.errors)
	}
}

// TestExpectLinearCost_AcceptsLinearWorkThatSlowsDownWithSize takes more
// time per item past a size, as work does once its data no longer fits in
// the processor's caches: from n to 4n its time grows about ninefold, which
// is still linear work.
func TestExpectLinearCost_AcceptsLinearWorkThatSlowsDownWithSize(t *testing.T) {
	r := &costRecorder{TB: t}
	testutil.ExpectLinearCost(r, 10000, func(n int) func() {
		perItem := time.Microsecond
		if n > 10000 {
			perItem = 2300 * time.Nanosecond
		}
		return func() { time.Sleep(time.Duration(n) * perItem) }
	})
	if len(r.errors) > 0 {
		t.Fatalf("linear work that slows down with size was reported: %v", r.errors)
	}
}

// TestExpectLinearCost_RejectsSizesNotAMultipleOfFour checks that sizes for
// which n/4 and 4n are not sixteen times apart fail the test.
func TestExpectLinearCost_RejectsSizesNotAMultipleOfFour(t *testing.T) {
	for _, n := range []int{0, 1, 2, 6} {
		r := &costRecorder{TB: t}
		func() {
			defer func() {
				if v := recover(); v != nil && v != r {
					panic(v)
				}
			}()
			testutil.ExpectLinearCost(r, n, func(int) func() { return func() {} })
		}()
		if len(r.errors) != 1 || !strings.Contains(r.errors[0], "multiple of 4") {
			t.Errorf("size %d: %v", n, r.errors)
		}
	}
}
