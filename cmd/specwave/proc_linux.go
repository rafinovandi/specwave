//go:build linux

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// procStatusLimit bounds the read of /proc/<pid>/status (a few KiB).
const procStatusLimit = 64 << 10

// readProcRecord reads /proc/<pid>/status (ADR-071). found is false when no
// process has the pid (or /proc hides it, as with hidepid=2 for another
// user's process). /proc/<tid>/status also exists for a thread id that
// /proc does not list; parseProcStatus refuses it because its Tgid differs
// from its Pid.
func readProcRecord(pid int) (rec procRecord, found bool, err error) {
	if pid <= 0 || pid > maxPID {
		return procRecord{}, false, fmt.Errorf("pid %d out of range", pid)
	}
	f, err := os.Open("/proc/" + strconv.Itoa(pid) + "/status")
	if errors.Is(err, fs.ErrNotExist) {
		return procRecord{}, false, nil
	}
	if err != nil {
		return procRecord{}, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, procStatusLimit+1))
	if err != nil {
		return procRecord{}, false, err
	}
	if len(data) > procStatusLimit {
		return procRecord{}, false, fmt.Errorf("/proc/%d/status is over %d bytes", pid, procStatusLimit)
	}
	return parseProcStatus(data)
}

// parseProcStatus decodes the State, Tgid, Pid, and Uid lines of a
// /proc/<pid>/status file. Each must appear exactly once; Pid must equal
// Tgid, so a thread id is not taken for its process; Uid must hold four
// numbers (real, effective, saved, filesystem). Anything else is an error.
func parseProcStatus(data []byte) (procRecord, bool, error) {
	var (
		rec       procRecord
		state     string
		tgid, pid int
		seen      = map[string]bool{}
	)
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch key {
		case "State", "Tgid", "Pid", "Uid":
		default:
			continue
		}
		if seen[key] {
			return procRecord{}, false, fmt.Errorf("status has %s twice", key)
		}
		seen[key] = true
		value = strings.TrimSpace(value)
		var err error
		switch key {
		case "State":
			state = value
		case "Tgid":
			tgid, err = strconv.Atoi(value)
		case "Pid":
			pid, err = strconv.Atoi(value)
		case "Uid":
			f := strings.Fields(value)
			if len(f) != 4 {
				return procRecord{}, false, fmt.Errorf("status Uid has %d fields, want 4", len(f))
			}
			var r, e uint64
			if r, err = strconv.ParseUint(f[0], 10, 32); err == nil {
				e, err = strconv.ParseUint(f[1], 10, 32)
			}
			rec.ruid, rec.euid = uint32(r), uint32(e)
		}
		if err != nil {
			return procRecord{}, false, fmt.Errorf("status %s: %w", key, err)
		}
	}
	if len(seen) != 4 {
		return procRecord{}, false, errors.New("status lacks State, Tgid, Pid, or Uid")
	}
	if state == "" {
		return procRecord{}, false, errors.New("status State is empty")
	}
	if pid <= 0 || tgid != pid {
		return procRecord{}, false, fmt.Errorf("status names pid %d of thread group %d", pid, tgid)
	}
	rec.pid = pid
	rec.zombie = state[0] == 'Z'
	rec.running = state[0] != 'Z' && state[0] != 'X'
	return rec, true, nil
}
