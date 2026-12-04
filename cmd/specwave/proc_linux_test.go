//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// statusText builds a /proc/<pid>/status body with the lines the check reads
// among others the kernel writes.
func statusText(state, tgid, pid, uid string) string {
	return "Name:\tspecwave\nUmask:\t0022\nState:\t" + state + "\nTgid:\t" + tgid +
		"\nNgid:\t0\nPid:\t" + pid + "\nPPid:\t1\nTracerPid:\t0\nUid:\t" + uid + "\nGid:\t1000\t1000\t1000\t1000\n"
}

// TestProcessRecordLinuxParse covers parseProcStatus (ADR-071): only a
// complete, unambiguous record of a thread-group leader is read, and Z and X
// are not running.
func TestProcessRecordLinuxParse(t *testing.T) {
	rec, found, err := parseProcStatus([]byte(statusText("S (sleeping)", "42", "42", "1000\t1001\t1000\t1000")))
	if err != nil || !found || rec.pid != 42 || !rec.running || rec.zombie || rec.ruid != 1000 || rec.euid != 1001 {
		t.Errorf("sleeping: %+v, %v, %v", rec, found, err)
	}
	for _, tt := range []struct {
		state           string
		running, zombie bool
	}{
		{"R (running)", true, false},
		{"D (disk sleep)", true, false},
		{"T (stopped)", true, false},
		{"I (idle)", true, false},
		{"Z (zombie)", false, true},
		{"X (dead)", false, false},
	} {
		rec, found, err := parseProcStatus([]byte(statusText(tt.state, "42", "42", "0\t0\t0\t0")))
		if err != nil || !found || rec.running != tt.running || rec.zombie != tt.zombie {
			t.Errorf("%s: %+v, %v, %v; want running %v, zombie %v", tt.state, rec, found, err, tt.running, tt.zombie)
		}
	}
	for _, tt := range []struct{ name, text string }{
		{"thread of another group", statusText("S (sleeping)", "41", "42", "0\t0\t0\t0")},
		{"pid 0", statusText("S (sleeping)", "0", "0", "0\t0\t0\t0")},
		{"three uids", statusText("S (sleeping)", "42", "42", "0\t0\t0")},
		{"uid not a number", statusText("S (sleeping)", "42", "42", "x\t0\t0\t0")},
		{"uid above 32 bits", statusText("S (sleeping)", "42", "42", "4294967296\t0\t0\t0")},
		{"pid not a number", statusText("S (sleeping)", "42", "4x", "0\t0\t0\t0")},
		{"empty state", statusText("", "42", "42", "0\t0\t0\t0")},
		{"no Uid", "State:\tS\nTgid:\t42\nPid:\t42\n"},
		{"Uid twice", statusText("S (sleeping)", "42", "42", "1000\t1000\t1000\t1000") + "Uid:\t0\t0\t0\t0\n"},
		{"Pid twice", statusText("S (sleeping)", "42", "42", "0\t0\t0\t0") + "Pid:\t43\n"},
		{"empty", ""},
	} {
		if rec, found, err := parseProcStatus([]byte(tt.text)); err == nil || found {
			t.Errorf("%s: %+v, found %v; want an error", tt.name, rec, found)
		}
	}
}

// TestProcessRecordLinuxThreadID: /proc/<tid>/status exists for a thread id
// that is not a process id; its Tgid differs, so it is no process of this
// user (ADR-071). A Go test process always has more than one thread.
func TestProcessRecordLinuxThreadID(t *testing.T) {
	entries, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		tid, err := strconv.Atoi(e.Name())
		if err != nil || tid == os.Getpid() {
			continue
		}
		if rec, found, err := readProcRecord(tid); err == nil || found {
			t.Errorf("thread %d: %+v, found %v, err %v; want an error", tid, rec, found, err)
		}
		if ownProcessAlive(tid) {
			t.Errorf("ownProcessAlive(thread %d) = true", tid)
		}
		return
	}
	t.Fatalf("no thread besides the main one in /proc/self/task (%d entries)", len(entries))
}

// TestProcessRecordLinuxOversize: a status body over the limit is refused.
func TestProcessRecordLinuxOversize(t *testing.T) {
	big := strings.Repeat("x", procStatusLimit+1)
	if _, _, err := parseProcStatus([]byte(big)); err == nil {
		t.Error("an unparseable body was accepted")
	}
}
