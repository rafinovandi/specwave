//go:build unix

package transcript

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestFIFORefusedWithoutBlocking is the FIFO case of the spec scenario
// "Transcript outside the transcript directory" (FR-52, NFR-05): a FIFO at
// the transcript path is refused, and opening it does not block the tailer
// (O_NONBLOCK).
func TestFIFORefusedWithoutBlocking(t *testing.T) {
	r := newRig(t)
	p := r.agentPath("a1")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("mkfifo:", err)
	}
	r.spawn("a1", p)
	done := make(chan struct{})
	go func() { r.poll(0); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		// Open the write end so the blocked open returns: the failure is
		// then reported instead of the cleanup waiting on the poll lock.
		if w, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			defer w.Close()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		t.Fatal("poll blocked on a FIFO")
	}
	evs := r.take()
	if len(evs) != 1 {
		t.Fatalf("want one unavailable event, got %s", describe(evs))
	}
	if u := decodeUsage(t, evs[0]); !u.Unavailable || *u.Reason != ReasonUnsafe {
		t.Fatalf("payload %s", evs[0].Payload)
	}
}

// TestDeviceNodeRefused covers the device case of the spec scenario
// "Transcript outside the transcript directory" (FR-52). An ordinary user
// cannot create a device node below a test root, and /dev is owned by root,
// so this checks the entry check itself: a device is refused as Lstat sees
// it and through an open descriptor, and so is a device owned by this user
// with one link (only its type is wrong).
func TestDeviceNodeRefused(t *testing.T) {
	fi, err := os.Lstat(os.DevNull)
	if err != nil || fi.Mode()&fs.ModeDevice == 0 {
		t.Skipf("no device at %s: %v", os.DevNull, err)
	}
	if err := checkEntry(os.DevNull, fi, false); !errors.Is(err, errUnsafe) {
		t.Fatalf("Lstat of a device: %v, want errUnsafe", err)
	}
	f, err := os.OpenFile(os.DevNull, os.O_RDONLY|oNoFollow|oNonBlock, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dfi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkEntry(os.DevNull, dfi, false); !errors.Is(err, errUnsafe) {
		t.Fatalf("descriptor of a device: %v, want errUnsafe", err)
	}
	own := deviceInfo{&syscall.Stat_t{Uid: uint32(os.Getuid()), Nlink: 1}}
	if err := checkEntry("dev.jsonl", own, false); !errors.Is(err, errUnsafe) || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("device owned by this user: %v, want refused as not a regular file", err)
	}
}

// deviceInfo is a character device owned by this user with one link.
type deviceInfo struct{ st *syscall.Stat_t }

func (deviceInfo) Name() string       { return "dev.jsonl" }
func (deviceInfo) Size() int64        { return 0 }
func (deviceInfo) Mode() fs.FileMode  { return fs.ModeDevice | fs.ModeCharDevice | 0o600 }
func (deviceInfo) ModTime() time.Time { return time.Time{} }
func (deviceInfo) IsDir() bool        { return false }
func (d deviceInfo) Sys() any         { return d.st }

// TestForeignOwnerRefused covers the ownership rule of the confinement
// (ARCHITECTURE §7.3, FR-52: the meter is hidden, never fed another user's
// file): a transcript or a directory below the root owned by another user
// is refused as unsafe, and the same entry owned by this user passes. An
// ordinary user cannot chown a file to another uid, so the entry check is
// given the stat result with the owner changed, as for the device above.
func TestForeignOwnerRefused(t *testing.T) {
	other := uint32(os.Getuid() + 1)
	for _, tt := range []struct {
		name    string
		mode    fs.FileMode
		wantDir bool
	}{
		{"transcript file", 0o600, false},
		{"directory below the root", fs.ModeDir | 0o700, true},
	} {
		st := &syscall.Stat_t{Uid: other, Nlink: 1}
		fi := ownedInfo{mode: tt.mode, st: st}
		err := checkEntry("x.jsonl", fi, tt.wantDir)
		if !errors.Is(err, errUnsafe) || !strings.Contains(err.Error(), "owned by uid") {
			t.Errorf("%s owned by uid %d: %v, want refused as owned by another user", tt.name, other, err)
		}
		st.Uid = uint32(os.Getuid())
		if err := checkEntry("x.jsonl", fi, tt.wantDir); err != nil {
			t.Errorf("%s owned by this user: %v, want accepted", tt.name, err)
		}
	}
}

// ownedInfo is an entry of the given mode and stat result.
type ownedInfo struct {
	mode fs.FileMode
	st   *syscall.Stat_t
}

func (ownedInfo) Name() string        { return "x.jsonl" }
func (ownedInfo) Size() int64         { return 0 }
func (o ownedInfo) Mode() fs.FileMode { return o.mode }
func (ownedInfo) ModTime() time.Time  { return time.Time{} }
func (o ownedInfo) IsDir() bool       { return o.mode.IsDir() }
func (o ownedInfo) Sys() any          { return o.st }
