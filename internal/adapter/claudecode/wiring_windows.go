//go:build windows

package claudecode

// settingsOpenFlag is 0: Windows has no FIFO at a file path to block on,
// and the regular-file check refuses any other kind of entry.
const settingsOpenFlag = 0
