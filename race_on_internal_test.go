//go:build race

package graphql

// raceEnabled tells that the race detector is on, which makes the tests
// that measure costs or try many documents run on smaller inputs.
const raceEnabled = true
