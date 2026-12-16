package testutil_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql/testutil"
)

var budgetSink [][]byte

// budgetRecorder records the failure of ExpectWithinBudget instead of
// failing; Fatalf stops the work after it, as testing.T does.
type budgetRecorder struct {
	testing.TB
	failure string
}

func (r *budgetRecorder) Helper() {}

func (r *budgetRecorder) Fatalf(format string, args ...interface{}) {
	r.failure = format
	panic(r)
}

func expectBudget(t *testing.T, size int, work func()) string {
	t.Helper()
	r := &budgetRecorder{TB: t}
	func() {
		defer func() {
			if v := recover(); v != nil && v != r {
				panic(v)
			}
		}()
		testutil.ExpectWithinBudget(r, size, work)
	}()
	return r.failure
}

func TestExpectWithinBudget_AcceptsWorkWithinIt(t *testing.T) {
	if failure := expectBudget(t, 1000, func() { budgetSink = append(budgetSink[:0], make([]byte, 1<<20)) }); failure != "" {
		t.Fatalf("work within the budget failed: %s", failure)
	}
}

func TestExpectWithinBudget_ReportsTime(t *testing.T) {
	if raceEnabled {
		t.Skip("the time budget is ten times larger under the race detector")
	}
	failure := expectBudget(t, 0, func() { time.Sleep(1200 * time.Millisecond) })
	if !strings.Contains(failure, "took") {
		t.Fatalf("work past the time budget was not reported: %q", failure)
	}
}

func TestExpectWithinBudget_ReportsMemory(t *testing.T) {
	if raceEnabled {
		t.Skip("allocations are not checked under the race detector")
	}
	failure := expectBudget(t, 0, func() {
		budgetSink = budgetSink[:0]
		for i := 0; i < 80; i++ {
			budgetSink = append(budgetSink, make([]byte, 1<<20))
		}
	})
	budgetSink = nil
	if !strings.Contains(failure, "allocated") {
		t.Fatalf("work past the memory budget was not reported: %q", failure)
	}
}

// TestExpectWithinBudget_StopsWorkThatDoesNotReturn runs, in a process of
// its own, work that never returns, and requires the watchdog to make that
// process panic.
func TestExpectWithinBudget_StopsWorkThatDoesNotReturn(t *testing.T) {
	if os.Getenv("TESTUTIL_FUZZ_HANG") == "1" {
		testutil.ExpectWithinBudget(t, 0, func() { select {} })
		return
	}
	if raceEnabled {
		t.Skip("the hard limit is forty seconds under the race detector")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExpectWithinBudget_StopsWorkThatDoesNotReturn$")
	cmd.Env = append(os.Environ(), "TESTUTIL_FUZZ_HANG=1")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "ran past") {
		t.Fatalf("work that does not return was not stopped: %v\n%s", err, output)
	}
}

// TestExpectWithinBudget_StopsTheWatchdogWhenWorkPanics runs, in a process
// of its own, work that panics, recovers as the fuzzer does, and waits past
// the hard limit: the watchdog must not crash the process for an input that
// did not hang.
func TestExpectWithinBudget_StopsTheWatchdogWhenWorkPanics(t *testing.T) {
	if os.Getenv("TESTUTIL_FUZZ_PANIC") == "1" {
		func() {
			defer func() { _ = recover() }()
			testutil.ExpectWithinBudget(t, 0, func() { panic("a crash the fuzzer looks for") })
		}()
		time.Sleep(4500 * time.Millisecond)
		return
	}
	if raceEnabled {
		t.Skip("the hard limit is forty seconds under the race detector")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExpectWithinBudget_StopsTheWatchdogWhenWorkPanics$")
	cmd.Env = append(os.Environ(), "TESTUTIL_FUZZ_PANIC=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the watchdog outlived work that panicked: %v: %s", err, output)
	}
}
