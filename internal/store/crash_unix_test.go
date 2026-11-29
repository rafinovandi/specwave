//go:build unix

package store

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Crash-safety tests (FR-11: a crash after the acknowledgement loses no
// event; NFR-06: crash-safe recovery by replay, torn tail truncated). Each
// test re-executes this test binary as a child that runs
// TestCrashHelperProcess, writes to a scratch store, reports progress on
// fd 3, and dies by SIGKILL. The parent then recovers the log the child left.

const (
	crashModeEnv = "STORE_CRASH_HELPER" // helper mode; empty in a normal run
	crashDirEnv  = "STORE_CRASH_DIR"    // store dir for the child
	crashSession = "crash"
)

// Deterministic plan of the "torn" child: tornSynced events then Flush,
// tornUnsynced more without Flush, then a write of half of the next line and
// SIGKILL from inside Append.
const (
	tornSynced   = 300 // > 256, so the count flush also runs once in the child
	tornUnsynced = 100
)

// TestCrashHelperProcess is the child side. It does nothing in a normal run.
func TestCrashHelperProcess(t *testing.T) {
	mode := os.Getenv(crashModeEnv)
	if mode == "" {
		t.Skip("child process for the crash tests")
	}
	ack := os.NewFile(3, "ack")
	dir := os.Getenv(crashDirEnv)
	switch mode {
	case "loop":
		crashChildLoop(t, dir, ack)
	case "torn":
		crashChildTorn(t, dir, ack)
	case "rss":
		crashChildRSS(t, dir, ack)
		return
	default:
		t.Fatalf("unknown helper mode %q", mode)
	}
	fmt.Fprintln(ack, "RETURNED")
	t.Fatal("helper returned; it must die by SIGKILL")
}

func childOpen(t *testing.T, dir string, writeFile func(*os.File, []byte) (int, error)) *Session {
	st, err := Open(Options{Dir: dir, Keep: true, writeFile: writeFile, floor: func(string) error { return nil }})
	if err != nil {
		t.Fatalf("child Open: %v", err)
	}
	sess, _, err := st.OpenSessionFunc(crashSession, nil)
	if err != nil {
		t.Fatalf("child OpenSessionFunc: %v", err)
	}
	return sess
}

// crashChildLoop appends forever, reporting "A <i>" after each Append that
// returned nil and "S <i>" after each Flush that returned nil (events 0..i
// acknowledged and fsynced). The parent SIGKILLs it at an arbitrary point.
func crashChildLoop(t *testing.T, dir string, ack *os.File) {
	sess := childOpen(t, dir, nil)
	g := idGen()
	for i := 0; ; i++ {
		if err := sess.Append(mkEvent(t, g, crashSession, i)); err != nil {
			fmt.Fprintf(ack, "ERR append %d: %v\n", i, err)
			return
		}
		fmt.Fprintf(ack, "A %d\n", i)
		if i%64 == 63 {
			if err := sess.Flush(); err != nil {
				fmt.Fprintf(ack, "ERR flush %d: %v\n", i, err)
				return
			}
			fmt.Fprintf(ack, "S %d\n", i)
		}
	}
}

// crashChildTorn follows the deterministic torn plan: the last Append's
// single write puts half its line in the file and the process SIGKILLs
// itself before the write returns.
func crashChildTorn(t *testing.T, dir string, ack *os.File) {
	var armed bool
	write := func(f *os.File, b []byte) (int, error) {
		if !armed {
			return f.Write(b)
		}
		n, err := f.Write(b[:len(b)/2])
		fmt.Fprintf(ack, "T %d %d %v\n", n, len(b), err)
		_ = syscall.Kill(syscall.Getpid(), syscall.SIGKILL)
		select {} // not reached
	}
	sess := childOpen(t, dir, write)
	g := idGen()
	i := 0
	for ; i < tornSynced; i++ {
		if err := sess.Append(mkEvent(t, g, crashSession, i)); err != nil {
			fmt.Fprintf(ack, "ERR append %d: %v\n", i, err)
			return
		}
	}
	if err := sess.Flush(); err != nil {
		fmt.Fprintf(ack, "ERR flush: %v\n", err)
		return
	}
	fmt.Fprintf(ack, "S %d\n", i-1)
	for ; i < tornSynced+tornUnsynced; i++ {
		if err := sess.Append(mkEvent(t, g, crashSession, i)); err != nil {
			fmt.Fprintf(ack, "ERR append %d: %v\n", i, err)
			return
		}
	}
	fmt.Fprintf(ack, "A %d\n", i-1)
	armed = true
	err := sess.Append(mkEvent(t, g, crashSession, i))
	fmt.Fprintf(ack, "ERR torn append returned %v\n", err)
}

// crashChildRSS recovers the session the way a server start does
// (OpenSessionFunc streaming into a fold that keeps no events) and reports
// its peak RSS in bytes and the number of events recovered (NFR-02).
func crashChildRSS(t *testing.T, dir string, ack *os.File) {
	st, err := Open(Options{Dir: dir, Keep: true, floor: func(string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	fold := newFoldStub()
	_, rec, err := st.OpenSessionFunc(scaleSession, fold.apply)
	if err != nil {
		t.Fatal(err)
	}
	if fold.n != rec.Recovered {
		t.Fatalf("folded %d, recovered %d", fold.n, rec.Recovered)
	}
	rss, err := peakRSS()
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(ack, "RSS %d %d\n", rss, rec.Recovered)
	runtime.KeepAlive(fold)
	_ = st.Close()
}

// peakRSS returns this process's peak resident set size in bytes. On Linux
// ru_maxrss is inherited across exec (the child would report the parent
// test binary's peak, which built the 100k-event log), so it reads VmHWM
// from /proc/self/status, which starts fresh at exec. Elsewhere it uses
// ru_maxrss: bytes on macOS, KiB on the BSDs.
func peakRSS() (int64, error) {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/self/status")
		if err != nil {
			return 0, err
		}
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "VmHWM:"); ok {
				f := strings.Fields(v) // "123456 kB"
				if len(f) != 2 || f[1] != "kB" {
					return 0, fmt.Errorf("unexpected VmHWM line %q", line)
				}
				kb, err := strconv.ParseInt(f[0], 10, 64)
				if err != nil {
					return 0, err
				}
				return kb * 1024, nil
			}
		}
		return 0, errors.New("no VmHWM in /proc/self/status")
	}
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, err
	}
	rss := int64(ru.Maxrss)
	if runtime.GOOS != "darwin" {
		rss *= 1024
	}
	return rss, nil
}

// crashChild runs the helper in mode against dir. onLine is called with each
// line the child reports and may return true to have the parent SIGKILL the
// child at that point. It returns every reported line and the child's exit
// error.
func crashChild(t *testing.T, mode, dir string, onLine func(string) bool) ([]string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashHelperProcess$", "-test.count=1", "-test.timeout=2m")
	cmd.Env = append(os.Environ(), crashModeEnv+"="+mode, crashDirEnv+"="+dir)
	cmd.ExtraFiles = []*os.File{w}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	defer r.Close()
	var lines []string
	sc := bufio.NewScanner(r)
	killed := false
	for sc.Scan() {
		line := sc.Text()
		lines = append(lines, line)
		if strings.HasPrefix(line, "ERR") || line == "RETURNED" {
			t.Errorf("child: %s", line)
		}
		if !killed && onLine != nil && onLine(line) {
			killed = true
			_ = cmd.Process.Kill() // SIGKILL on unix
		}
	}
	err = cmd.Wait()
	if t.Failed() {
		t.Logf("child output:\n%s", out.String())
	}
	return lines, err
}

// recoverStreamed recovers the crash session through the server start path
// (OpenSessionFunc) and returns the streamed events in Recovery.Events.
func recoverStreamed(t *testing.T, dir string) (*Store, *Session, Recovery) {
	t.Helper()
	var got []event.Event
	st, sess, rec, _ := recoverOnce(t, dir, crashSession, func(e event.Event) error {
		got = append(got, e)
		return nil
	})
	if rec.Recovered != len(got) {
		t.Fatalf("Recovery.Recovered %d, streamed %d", rec.Recovered, len(got))
	}
	rec.Events = got
	return st, sess, rec
}

func diedOfSIGKILL(err error) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}

// expectedLines regenerates the child's first n events and their encoded
// lines (the child uses the same deterministic generator and builder).
func expectedLines(t *testing.T, n int) ([]event.Event, [][]byte) {
	t.Helper()
	g := idGen()
	evs := make([]event.Event, n)
	lines := make([][]byte, n)
	for i := range evs {
		evs[i] = mkEvent(t, g, crashSession, i)
		b, err := json.Marshal(evs[i])
		if err != nil {
			t.Fatal(err)
		}
		lines[i] = append(b, '\n')
	}
	return evs, lines
}

func lastIndex(lines []string, prefix string) int {
	last := -1
	for _, l := range lines {
		if rest, ok := strings.CutPrefix(l, prefix+" "); ok {
			if i, err := strconv.Atoi(rest); err == nil && i > last {
				last = i
			}
		}
	}
	return last
}

// TestCrashKillMidAppendLoop_FR11_NFR06: the parent SIGKILLs a child that is
// appending in a tight loop. Recovery returns every event the child
// acknowledged (Append returned nil) and every event it fsynced, in order,
// with nothing invented, and leaves a file of whole lines that later appends
// extend cleanly.
func TestCrashKillMidAppendLoop_FR11_NFR06(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	const killAfterSynced = 2047 // 32 Flushes of 64 events
	lines, err := crashChild(t, "loop", dir, func(l string) bool {
		return l == "S "+strconv.Itoa(killAfterSynced)
	})
	if !diedOfSIGKILL(err) {
		t.Fatalf("child did not die of SIGKILL: %v", err)
	}
	acked, synced := lastIndex(lines, "A"), lastIndex(lines, "S")
	if synced < killAfterSynced {
		t.Fatalf("child reported fsync up to %d, want >= %d", synced, killAfterSynced)
	}
	raw, err := os.ReadFile(filepath.Join(dir, sessionsDir, crashSession, logName))
	if err != nil {
		t.Fatal(err)
	}

	st, sess, rec := recoverStreamed(t, dir)
	defer st.Close()
	got := len(rec.Events)
	t.Logf("FR-11/NFR-06 kill mid-loop: acked %d, fsynced %d, recovered %d, torn %d bytes, raw %d bytes",
		acked+1, synced+1, got, rec.TornBytes, len(raw))
	if got < synced+1 {
		t.Errorf("NFR-06: recovered %d events, lost fsynced events (fsynced through index %d)", got, synced)
	}
	if got < acked+1 {
		t.Errorf("FR-11: recovered %d events, lost acknowledged events (acked through index %d)", got, acked)
	}
	// At most the one Append that returned before its ack line was written.
	if got > acked+2 {
		t.Errorf("recovered %d events, more than acknowledged (%d) plus one in flight", got, acked+1)
	}
	if rec.Skipped.Total() != 0 {
		t.Errorf("skipped %+v, want none", rec.Skipped)
	}
	want, wantLines := expectedLines(t, got+1)
	var wantBytes []byte
	for i := 0; i < got; i++ {
		if rec.Events[i].ID != want[i].ID || string(rec.Events[i].Payload) != string(want[i].Payload) {
			t.Fatalf("event %d recovered as %s %s, want %s %s", i, rec.Events[i].ID, rec.Events[i].Payload, want[i].ID, want[i].Payload)
		}
		wantBytes = append(wantBytes, wantLines[i]...)
	}
	after, err := os.ReadFile(logPath(st, crashSession))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, wantBytes) {
		t.Fatalf("NFR-06: log after recovery is %d bytes, want exactly the %d recovered lines (%d bytes)", len(after), got, len(wantBytes))
	}
	if int64(len(raw))-rec.TornBytes != int64(len(after)) {
		t.Errorf("raw %d - torn %d != recovered file %d", len(raw), rec.TornBytes, len(after))
	}
	// The next start appends after the recovered tail.
	mustAppend(t, sess, want[got])
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	_, re := mustOpenSession(t, st, crashSession)
	if len(re.Events) != got+1 || re.Events[got].ID != want[got].ID || re.TornBytes != 0 {
		t.Errorf("after append and reopen: %d events, torn %d; want %d, 0", len(re.Events), re.TornBytes, got+1)
	}
}

// TestCrashTornWriteSIGKILL_FR11_NFR06: the child SIGKILLs itself from inside
// Append after its single write put half a line in the file. Recovery
// returns exactly the 400 earlier events (300 fsynced, 100 written but not
// yet fsynced, which a process crash does not lose), truncates the torn half
// line, and the file equals those 400 lines byte for byte.
func TestCrashTornWriteSIGKILL_FR11_NFR06(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	lines, err := crashChild(t, "torn", dir, nil)
	if !diedOfSIGKILL(err) {
		t.Fatalf("child did not die of SIGKILL: %v (reported %q)", err, lines)
	}
	const whole = tornSynced + tornUnsynced
	if lastIndex(lines, "S") != tornSynced-1 || lastIndex(lines, "A") != whole-1 {
		t.Fatalf("child did not follow the plan: %q", lines)
	}
	want, wantLines := expectedLines(t, whole+1)
	half := len(wantLines[whole]) / 2
	if l := lines[len(lines)-1]; l != fmt.Sprintf("T %d %d <nil>", half, len(wantLines[whole])) {
		t.Fatalf("torn write report %q, want half of line %d (%d of %d bytes)", l, whole, half, len(wantLines[whole]))
	}
	var wantBytes []byte
	for _, l := range wantLines[:whole] {
		wantBytes = append(wantBytes, l...)
	}
	path := filepath.Join(dir, sessionsDir, crashSession, logName)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The crash really left a torn tail: the 400 lines plus half of the 401st.
	if !bytes.Equal(raw, append(append([]byte(nil), wantBytes...), wantLines[whole][:half]...)) {
		t.Fatalf("raw log %d bytes, want %d whole-line bytes plus %d torn", len(raw), len(wantBytes), half)
	}

	st, sess, rec := recoverStreamed(t, dir)
	defer st.Close()
	t.Logf("FR-11/NFR-06 torn write: recovered %d events, torn %d bytes truncated", len(rec.Events), rec.TornBytes)
	if len(rec.Events) != whole {
		t.Fatalf("recovered %d events, want %d (%d fsynced + %d written)", len(rec.Events), whole, tornSynced, tornUnsynced)
	}
	for i, e := range rec.Events {
		if e.ID != want[i].ID {
			t.Fatalf("event %d recovered as %s, want %s", i, e.ID, want[i].ID)
		}
	}
	if rec.TornBytes != int64(half) || rec.Skipped.Total() != 0 || rec.LastID != want[whole-1].ID {
		t.Errorf("torn %d skipped %+v last %s; want %d, none, %s", rec.TornBytes, rec.Skipped, rec.LastID, half, want[whole-1].ID)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, wantBytes) {
		t.Fatalf("NFR-06: log after recovery is %d bytes, want the %d whole lines (%d bytes)", len(after), whole, len(wantBytes))
	}
	if m := sess.Meta(); m.Events != whole || m.LastID != want[whole-1].ID {
		t.Errorf("meta after recovery: events %d last %s", m.Events, m.LastID)
	}
	// The event lost in the crash can be appended again and survives a reopen.
	mustAppend(t, sess, want[whole])
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	_, re := mustOpenSession(t, st, crashSession)
	if len(re.Events) != whole+1 || re.TornBytes != 0 || re.Events[whole].ID != want[whole].ID {
		t.Errorf("after re-append and reopen: %d events, torn %d", len(re.Events), re.TornBytes)
	}
}

// TestRecover100kRSS_NFR02 recovers a 100,000-event log in a fresh child
// process through the server start path (OpenSessionFunc into a fold; the
// collecting OpenSession is test-only, see
// TestCollectingOpenSessionTestOnly_NFR02), for each scale payload size,
// and checks the child's peak RSS
// against the NFR-02 budget of 150 MB for the whole server (100k events per
// session). Only the store's share is measurable here, so the store alone
// must fit. Skipped under -race, where RSS includes shadow memory.
func TestRecover100kRSS_NFR02(t *testing.T) {
	if testing.Short() {
		t.Skip("100k-event RSS check skipped in -short mode")
	}
	if raceEnabled {
		t.Skip("RSS is not meaningful under -race (shadow memory); run without -race")
	}
	for _, sz := range scaleSizes {
		t.Run(sz.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "store")
			size := writeScaleLog(t, dir, scaleSession, scaleEvents(t, scaleSession, scaleEventCount, sz.payload))
			lines, err := crashChild(t, "rss", dir, nil)
			if err != nil {
				t.Fatalf("rss child: %v (%q)", err, lines)
			}
			var rss int64
			var n int
			if len(lines) != 1 {
				t.Fatalf("rss child reported %q", lines)
			}
			if _, err := fmt.Sscanf(lines[0], "RSS %d %d", &rss, &n); err != nil {
				t.Fatalf("rss child reported %q: %v", lines[0], err)
			}
			const budget = 150_000_000 // NFR-02: RSS < 150 MB
			t.Logf("NFR-02: recovering %d events (%.1f MB log) peaks at %.1f MB RSS",
				n, float64(size)/1e6, float64(rss)/1e6)
			if n != scaleEventCount {
				t.Fatalf("child recovered %d events, want %d", n, scaleEventCount)
			}
			if rss >= budget {
				t.Errorf("NFR-02: recovery peak RSS %.1f MB, want < 150 MB", float64(rss)/1e6)
			}
		})
	}
}
