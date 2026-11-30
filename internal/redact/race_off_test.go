//go:build !race

package redact

// raceEnabled is true when the test binary is built with -race. See
// race_on_test.go.
const raceEnabled = false
