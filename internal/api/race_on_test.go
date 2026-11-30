//go:build race

package api

// raceEnabled is true when the test binary is built with -race. Wall-clock
// bounds are only asserted without it (strictTiming).
const raceEnabled = true
