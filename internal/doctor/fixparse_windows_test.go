//go:build windows

package doctor

import (
	"os/exec"
	"syscall"
)

// On Windows, TestFixShellParse hands cmd.exe its raw command line: Go
// would escape the inner quotes for the C runtime, which cmd.exe does not
// read (design D4). Only Windows has SysProcAttr.CmdLine.
func init() {
	setRawCmdLine = func(c *exec.Cmd, line string) {
		c.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
	}
}
