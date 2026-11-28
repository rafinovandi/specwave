//go:build unix

package main

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeInfo is an fs.FileInfo with a chosen owner and link count.
type fakeInfo struct {
	mode fs.FileMode
	st   syscall.Stat_t
}

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return &f.st }

func TestCheckEntryOwner(t *testing.T) {
	me := os.Getuid()
	tests := []struct {
		name    string
		fi      fakeInfo
		dir     bool
		wantErr string
	}{
		{"own dir", fakeInfo{mode: fs.ModeDir | 0o700}, true, ""},
		{"foreign dir", fakeInfo{mode: fs.ModeDir | 0o700}, true, "owned by uid"},
		{"own file", fakeInfo{mode: 0o600}, false, ""},
		{"foreign file", fakeInfo{mode: 0o600}, false, "owned by uid"},
		{"two links", fakeInfo{mode: 0o600}, false, "hard link"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.fi.st.Uid = uint32(me)
			tt.fi.st.Nlink = 1
			if strings.HasPrefix(tt.name, "foreign") {
				tt.fi.st.Uid = uint32(me + 1)
			}
			if tt.name == "two links" {
				tt.fi.st.Nlink = 2
			}
			err := checkEntry("/p", tt.fi, tt.dir)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, errUnsafePath) || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

// A real directory owned by root, when the tests do not run as root.
func TestCheckPathForeignOwnerReal(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root: every path is ours")
	}
	err := checkPath("/", true)
	if !errors.Is(err, errUnsafePath) || !strings.Contains(err.Error(), "owned by uid 0") {
		t.Errorf("checkPath(/) = %v", err)
	}
}
