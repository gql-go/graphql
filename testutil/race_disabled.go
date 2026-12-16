//go:build !race

package testutil

// raceEnabled tells ExpectLinearCost and ExpectWithinBudget that the race
// detector, which makes code several times slower, is on.
const raceEnabled = false
