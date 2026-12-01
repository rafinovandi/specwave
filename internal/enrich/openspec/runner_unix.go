//go:build unix

package openspec

import (
	"os/exec"
	"syscall"
)

// containProcess puts the CLI in its own process group and makes the
// deadline kill the whole group, so a shim that does not exec into the CLI
// (Volta, or an asdf or mise shell shim) leaves nothing running after the
// timeout.
func containProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
