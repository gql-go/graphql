package testutil_test

import (
	"fmt"
	"strings"
	"testing"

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
	if raceEnabled {
		t.Skip("allocations are not checked under the race detector")
	}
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
	if raceEnabled {
		// The sizes, divided by four, leave the work under the time floor.
		t.Skip("needs the sizes of a run without the race detector")
	}
	r := &costRecorder{TB: t}
	testutil.ExpectLinearCost(r, 4000, func(n int) func() {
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
