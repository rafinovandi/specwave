//go:build unix

package claudecode

import "syscall"

// settingsOpenFlag keeps readJSON from blocking on a FIFO or a terminal
// device at a settings path; the regular-file check then refuses it.
const settingsOpenFlag = syscall.O_NONBLOCK
