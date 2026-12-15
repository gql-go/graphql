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
		slow := prepared == 2
		return func() {
			if slow {
				time.Sleep(60 * time.Millisecond)
			}
			costSink += n
		}
	})
	if prepared != 4 {
		t.Fatalf("the growth was not measured again: prepare was called %d times", prepared)
	}
	if len(r.errors) > 0 {
		t.Fatalf("a growth that did not repeat was reported: %v", r.errors)
	}
}
