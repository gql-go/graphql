//go:build race

package graphql_test

// raceEnabled tells timing tests that the race detector, which makes code
// several times slower, is on.
const raceEnabled = true
