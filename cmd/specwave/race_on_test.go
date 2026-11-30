//go:build race

package main

// raceEnabled is true when the test binary is built with -race. Wall-clock
// latency bounds are strict only without it (strictTiming in
// hook_stage3_test.go), as in internal/store.
const raceEnabled = true
