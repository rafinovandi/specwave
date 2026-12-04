//go:build darwin

package main

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"unsafe"
)

// The kern.proc.pid.<pid> sysctl: one struct kinfo_proc (<sys/sysctl.h>)
// for a pid, 0 bytes when no process has it. The standard library has no
// call that takes the numeric MIB, so readProcRecord makes the __sysctl
// system call itself (ADR-071; golang.org/x/sys would be a second module).
const (
	ctlKern     = 1  // CTL_KERN
	kernProc    = 14 // KERN_PROC
	kernProcPID = 1  // KERN_PROC_PID
)

// Layout of struct kinfo_proc, identical on darwin/amd64 and darwin/arm64
// (<sys/sysctl.h>, <sys/proc.h>, <sys/ucred.h>): kp_proc is a struct
// extern_proc, kp_eproc a struct eproc. Checked against live processes by
// TestProcessRecordDarwinLayout. The length check and the p_pid cross-check
// make a layout change fail closed: no record, so nothing counts as running.
const (
	kinfoProcSize = 648 // sizeof(struct kinfo_proc)
	kinfoPStat    = 36  // kp_proc.p_stat, char
	kinfoPPID     = 40  // kp_proc.p_pid, pid_t (int32)
	kinfoRUID     = 392 // kp_eproc.e_pcred.p_ruid, uid_t (uint32)
	kinfoEUID     = 420 // kp_eproc.e_ucred.cr_uid, uid_t (uint32), the effective user id
)

// Process states of p_stat (<sys/proc.h>).
const (
	pStatIdle  = 1 // SIDL: being created by fork
	pStatRun   = 2 // SRUN
	pStatSleep = 3 // SSLEEP
	pStatStop  = 4 // SSTOP
	pStatZomb  = 5 // SZOMB: exited, not yet reaped
)

// readProcRecord reads the kinfo_proc of pid. found is false when no process
// has the pid. Any other mismatch is an error.
func readProcRecord(pid int) (rec procRecord, found bool, err error) {
	if pid <= 0 || pid > maxPID {
		return procRecord{}, false, fmt.Errorf("pid %d out of range", pid)
	}
	mib := [4]int32{ctlKern, kernProc, kernProcPID, int32(pid)}
	var buf [kinfoProcSize]byte
	n := uintptr(len(buf))
	_, _, errno := syscall.Syscall6(syscall.SYS___SYSCTL,
		uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)),
		0, 0)
	if errno != 0 {
		return procRecord{}, false, fmt.Errorf("sysctl kern.proc.pid.%d: %w", pid, errno)
	}
	if n == 0 {
		return procRecord{}, false, nil
	}
	return parseKinfoProc(buf[:n])
}

// parseKinfoProc decodes the fields of a kinfo_proc that readProcRecord needs.
func parseKinfoProc(b []byte) (procRecord, bool, error) {
	if len(b) != kinfoProcSize {
		return procRecord{}, false, fmt.Errorf("kinfo_proc is %d bytes, want %d", len(b), kinfoProcSize)
	}
	stat := b[kinfoPStat]
	rec := procRecord{
		pid:     int(int32(binary.NativeEndian.Uint32(b[kinfoPPID:]))),
		running: stat == pStatRun || stat == pStatSleep || stat == pStatStop,
		zombie:  stat == pStatZomb,
		ruid:    binary.NativeEndian.Uint32(b[kinfoRUID:]),
		euid:    binary.NativeEndian.Uint32(b[kinfoEUID:]),
	}
	return rec, true, nil
}
