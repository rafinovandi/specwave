//go:build race

package hub

// raceEnabled is true when the test binary is built with -race. The strict
// NFR-01 wall-clock bound on Publish is asserted only without it; with it
// (and on a loaded host) the tests assert only that no Publish waited for a
// stalled client.
const raceEnabled = true
