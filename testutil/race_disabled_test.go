//go:build !race

package testutil_test

// raceEnabled tells the tests of the budget that the race detector, which
// changes the budget, is on.
const raceEnabled = false
