//go:build race

package redact

// raceEnabled is true when the test binary is built with -race. The
// linear-time checks then measure more rounds (strictTiming).
const raceEnabled = true
