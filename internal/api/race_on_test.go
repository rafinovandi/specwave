//go:build race

package api

// raceEnabled is true when the test binary is built with -race. Wall-clock
// bounds are only asserted without it (strictTiming): the strict NFR-01
// bound on Publish too; with -race (and on a loaded host) the tests assert
// only that no Publish waited for a stalled client.
const raceEnabled = true
