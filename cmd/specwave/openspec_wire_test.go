package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// fakeOpenSpecCLI is a POSIX script named openspec, alone in its directory,
// that answers like the recorded 2.2.0 CLI and logs each call as
// "<physical cwd>|<argv>". list --json reads a copy of the fixture that the
// test may edit, as a user ticking a task in tasks.md would.
type fakeOpenSpecCLI struct {
	bin, calls, list string
}

func newFakeOpenSpecCLI(t *testing.T) fakeOpenSpecCLI {
	t.Helper()
	fx, err := filepath.Abs(filepath.Join("..", "..", "testdata", "openspec", "2.2.0", "cli"))
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	c := fakeOpenSpecCLI{bin: filepath.Join(work, "bin"), calls: filepath.Join(work, "calls.log"), list: filepath.Join(work, "list.json")}
	for _, p := range []string{fx, work} {
		if strings.ContainsAny(p, "'\n") {
			t.Skipf("path %q cannot be quoted in the fake script", p)
		}
	}
	list, err := os.ReadFile(filepath.Join(fx, "list.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.list, list, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(c.bin, 0o700); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s|%%s\n' "$(pwd -P)" "$*" >> '%[1]s'
case "$1" in
--version) /bin/cat '%[2]s/version.txt' ;;
status) /bin/cat '%[2]s/status-all.json' ;;
list) /bin/cat '%[3]s' ;;
*) exit 2 ;;
esac
`, c.calls, fx, c.list)
	if err := os.WriteFile(filepath.Join(c.bin, "openspec"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return c
}

// runs returns the logged calls as cwd and argv pairs.
func (c fakeOpenSpecCLI) runs(t *testing.T) [][2]string {
	t.Helper()
	b, err := os.ReadFile(c.calls)
	if err != nil {
		return nil
	}
	var out [][2]string
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		cwd, args, ok := strings.Cut(line, "|")
		if !ok {
			t.Fatalf("calls.log line %q", line)
		}
		out = append(out, [2]string{cwd, args})
	}
	return out
}

func (c fakeOpenSpecCLI) count(t *testing.T, args string) int {
	t.Helper()
	n := 0
	for _, r := range c.runs(t) {
		if r[1] == args {
			n++
		}
	}
	return n
}

// syncPayloadT is the part of a change.sync payload the test reads.
type syncPayloadT struct {
	CompletedTasks *int `json:"completedTasks"`
	TotalTasks     *int `json:"totalTasks"`
	OpenSpec       *struct {
		State   string `json:"state"`
		Version string `json:"version"`
	} `json:"openspec"`
}

// add-openspec-reconciler task 3.7 on the real binary (FR-22, FR-25, ADR-047,
// NFR-05): serve wires the reconciler. The first hook of a session starts a
// poller that runs the openspec found on PATH (a fake answering with the
// recorded 2.2.0 output) in the served project directory with the fixed
// argv, and logs the session status and one change.sync per change; the hook
// answer stays {}. The timer follows openspec.poll_seconds (1 s here, from
// the environment): cycles keep coming while the session is active, a task
// ticked by hand is reported, and the CLI is not run back to back.
func TestBinaryReconcilerEndToEnd_FR22(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake openspec is a POSIX shell script")
	}
	dir := t.TempDir()
	logs := filepath.Join(t.TempDir(), "logs")
	cli := newFakeOpenSpecCLI(t)
	cleanupRecorded(t, dir)
	port := freePort(t)
	env := append(os.Environ(), ev("STORE_DIR="+logs), ev("OPENSPEC_POLL_SECONDS=1"),
		"PATH="+cli.bin, "HOME="+t.TempDir(), "USERPROFILE="+t.TempDir())
	if r := runBinEnv(t, dir, env, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
		t.Fatalf("serve: exit %d stderr %q", r.code, r.stderr)
	}
	defer runBin(t, dir, "stop")

	var start map[string]any
	if err := json.Unmarshal(loadHookFixtures(t)["session-start.json"], &start); err != nil {
		t.Fatal(err)
	}
	start["session_id"], start["cwd"] = fixtureSession, dir
	b, err := json.Marshal(start)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := postHook(t, port, b); code != 200 || body != "{}" {
		t.Fatalf("session.start hook answered %d %q, want 200 {}", code, body)
	}

	// syncs returns the change.sync events: the session status ones and the
	// last one per change.
	syncs := func() (status []syncPayloadT, changes map[string][]syncPayloadT) {
		changes = map[string][]syncPayloadT{}
		for _, e := range readLogAll(t, logs, fixtureSession) {
			if e.Kind != event.KindChangeSync {
				continue
			}
			var p syncPayloadT
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				t.Fatalf("change.sync payload %s: %v", e.Payload, err)
			}
			if e.ChangeID == "" {
				status = append(status, p)
			} else {
				changes[e.ChangeID] = append(changes[e.ChangeID], p)
			}
		}
		return status, changes
	}
	// The first exec of a new script can be held for seconds on a loaded
	// macOS host, so the first cycle gets a generous bound.
	waitFor(t, 20*time.Second, "the first reconciliation in the log", func() bool {
		st, ch := syncs()
		return len(st) >= 1 && len(ch) >= 3
	})
	first := time.Now()
	st, ch := syncs()
	if s := st[0].OpenSpec; s == nil || s.State != "available" || s.Version != "2.2.0" {
		t.Errorf("session status %+v, want available 2.2.0", s)
	}
	for _, id := range []string{"add-auth", "add-billing", "add-search"} {
		if len(ch[id]) == 0 {
			t.Errorf("no change.sync for %s", id)
		}
	}
	if p := ch["add-auth"][0]; p.CompletedTasks == nil || *p.CompletedTasks != 3 || p.TotalTasks == nil || *p.TotalTasks != 8 {
		t.Errorf("add-auth tasks %v of %v, want 3 of 8 from list --json", p.CompletedTasks, p.TotalTasks)
	}

	// The timer follows openspec.poll_seconds: three more cycles come while
	// the session is active, which the 5 s default could not give in time.
	base := cli.count(t, "status --all --json")
	waitFor(t, 10*time.Second, "three more cycles at a 1 s poll", func() bool {
		return cli.count(t, "status --all --json") >= base+3
	})

	// A task ticked by hand is reported by the next cycle.
	list, err := os.ReadFile(cli.list)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(list), `"completedTasks": 3`, `"completedTasks": 4`, 1)
	if edited == string(list) {
		t.Fatal("list.json fixture has no completedTasks 3")
	}
	tmp := cli.list + ".tmp"
	if err := os.WriteFile(tmp, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, cli.list); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, "the edited task count in the log", func() bool {
		_, ch := syncs()
		auth := ch["add-auth"]
		return len(auth) > 0 && auth[len(auth)-1].CompletedTasks != nil && *auth[len(auth)-1].CompletedTasks == 4
	})

	// Not back to back: at most one cycle per second since the first, plus
	// slack for the cycle in flight.
	time.Sleep(time.Second)
	if n, limit := cli.count(t, "status --all --json")-base, int(time.Since(first)/time.Second)+3; n > limit {
		t.Errorf("%d status runs in %s after the first cycle, want at most %d at a 1 s poll", n, time.Since(first).Round(time.Millisecond), limit)
	}

	// Fixed argv only, in the served project directory, version once.
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range cli.runs(t) {
		if r[0] != want {
			t.Errorf("openspec ran in %q, want the project %q", r[0], want)
		}
		switch r[1] {
		case "--version", "status --all --json", "list --json":
		default:
			t.Errorf("openspec ran with argv %q", r[1])
		}
	}
	if n := cli.count(t, "--version"); n != 1 {
		t.Errorf("--version ran %d times, want once per session (ADR-047)", n)
	}
}
