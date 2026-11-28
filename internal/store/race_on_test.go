//go:build race

package store

// raceEnabled is true when the test binary is built with -race. Wall-clock
// performance bounds (NFR-02, NFR-06) are only asserted without it, since the
// race detector slows the code under test several times over.
const raceEnabled = true
