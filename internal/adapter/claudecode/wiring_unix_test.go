//go:build unix

package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestWiringFIFODoesNotBlock: a settings path that is a FIFO, or a link to
// one, is a warning at once, never a hang (FR-05, SEC-05; SEC review,
// round 1).
func TestWiringFIFODoesNotBlock(t *testing.T) {
	cfg, proj := t.TempDir(), t.TempDir()
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if err := os.Symlink(fifo, filepath.Join(cfg, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(proj, ".claude", "settings.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan Wiring, 1)
	go func() { done <- WiringOf(cfg, proj) }()
	select {
	case w := <-done:
		if len(w.Warnings) != 2 || !strings.Contains(w.Warnings[0], "not a regular file") {
			t.Errorf("warnings = %q", w.Warnings)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("WiringOf blocked on a FIFO")
	}
}
