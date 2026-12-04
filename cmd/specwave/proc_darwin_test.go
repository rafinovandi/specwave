//go:build darwin

package main

import (
	"encoding/binary"
	"os"
	"testing"
)

// TestProcessRecordDarwinLayout checks the kinfo_proc decoding (ADR-071):
// the named offsets on a synthetic record, every p_stat value, and a
// record of any other length refused. TestProcessRecordOwnPID and
// TestProcessRecordPID1 check the same offsets against live processes.
func TestProcessRecordDarwinLayout(t *testing.T) {
	b := make([]byte, kinfoProcSize)
	binary.NativeEndian.PutUint32(b[kinfoPPID:], 4242)
	binary.NativeEndian.PutUint32(b[kinfoRUID:], 501)
	binary.NativeEndian.PutUint32(b[kinfoEUID:], 502)
	for _, tt := range []struct {
		stat            byte
		running, zombie bool
	}{
		{0, false, false},
		{pStatIdle, false, false},
		{pStatRun, true, false},
		{pStatSleep, true, false},
		{pStatStop, true, false},
		{pStatZomb, false, true},
		{6, false, false},
	} {
		b[kinfoPStat] = tt.stat
		rec, found, err := parseKinfoProc(b)
		if err != nil || !found || rec.pid != 4242 || rec.ruid != 501 || rec.euid != 502 || rec.running != tt.running || rec.zombie != tt.zombie {
			t.Errorf("p_stat %d: %+v, %v, %v; want pid 4242, uids 501/502, running %v, zombie %v", tt.stat, rec, found, err, tt.running, tt.zombie)
		}
	}
	for _, n := range []int{0, kinfoProcSize - 1, kinfoProcSize + 1} {
		if _, found, err := parseKinfoProc(make([]byte, n)); err == nil || found {
			t.Errorf("%d bytes: found %v, err %v; want an error", n, found, err)
		}
	}
}

// TestProcessRecordDarwinRaw reads the raw kinfo_proc of this process and
// checks the bytes at each named offset, so a layout change on a new macOS
// is reported by offset (ADR-071).
func TestProcessRecordDarwinRaw(t *testing.T) {
	rec, found, err := readProcRecord(os.Getpid())
	if err != nil || !found {
		t.Fatalf("own record: %v, %v", found, err)
	}
	if rec.pid != os.Getpid() {
		t.Errorf("p_pid at offset %d = %d, want %d", kinfoPPID, rec.pid, os.Getpid())
	}
	if rec.ruid != uint32(os.Getuid()) {
		t.Errorf("p_ruid at offset %d = %d, want %d", kinfoRUID, rec.ruid, os.Getuid())
	}
	if rec.euid != uint32(os.Geteuid()) {
		t.Errorf("cr_uid at offset %d = %d, want %d", kinfoEUID, rec.euid, os.Geteuid())
	}
	if !rec.running {
		t.Errorf("p_stat at offset %d: not running", kinfoPStat)
	}
}
