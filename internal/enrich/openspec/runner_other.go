//go:build !unix

package openspec

import "os/exec"

// containProcess kills the direct child at the deadline; there are no
// process groups to signal here.
func containProcess(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Kill() }
}
