package openspec

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// storePoller builds a poller whose CLI reports a registered store: the
// recorded 2.3.0 `list --json` and `status --all --json` of a project that
// declares `store: team` (root.source "declared", root.path outside the
// project). ListDirs fails the test when called: a store root is never read as
// a directory (FR-24, ADR-082).
func storePoller(t *testing.T) (*Poller, *fakeRunner, *sinkLog) {
	t.Helper()
	r := &fakeRunner{}
	r.set("--version", reply{out: fixture(t, "2.3.0", "version.txt")})
	r.set("status --all --json", reply{out: fixture(t, "2.3.0", "status-all-store.json")})
	r.set("list --json", reply{out: fixture(t, "2.3.0", "list-store.json")})
	log := newSinkLog()
	p := New(Options{
		SessionID: "sess-1", Harness: "claude-code", Cwd: "/work/demo",
		Sink: log.sink, Runner: r, Clock: newFakeClock(),
		ListDirs: func(dir string) ([]string, error) {
			t.Errorf("ListDirs(%q): a root outside the session directory was read as a directory", dir)
			return nil, nil
		},
	})
	return p, r, log
}

// storeGone makes store-chg leave the CLI's lists, as it does once archived.
func storeGone(r *fakeRunner) {
	empty := []byte(`{"changes":[],"root":{"path":"/work/store-team","source":"declared","store_id":"team"}}`)
	r.set("status --all --json", reply{out: empty})
	r.set("list --json", reply{out: empty})
}

// archivedStoreChg is the recorded `list --archived --json` of the store with
// its entry renamed to the tracked change.
func archivedStoreChg(t *testing.T) []byte {
	t.Helper()
	raw := string(fixture(t, "2.3.0", "list-store-archived.json"))
	if !strings.Contains(raw, "store-old") {
		t.Fatal("fixture does not hold store-old")
	}
	return []byte(strings.ReplaceAll(raw, "store-old", "store-chg"))
}

// FR-24, ADR-082: a change archived in a registered store is marked archived
// from the CLI's archived list, and no directory outside the session
// directory is listed.
func TestStoreRootArchive_FR24(t *testing.T) {
	p, r, log := storePoller(t)
	p.RunOnce(context.Background())
	evs := log.take()
	if got := syncEvents(evs); len(got) != 1 || len(got["store-chg"]) != 1 {
		t.Fatalf("first cycle changes = %v", got)
	}
	storeGone(r)
	r.set("list --archived --json", reply{out: archivedStoreChg(t)})
	p.RunOnce(context.Background())
	evs = log.take()
	if len(evs) != 1 || evs[0].ChangeID != "store-chg" {
		t.Fatalf("events = %+v", evs)
	}
	b := body(t, evs[0])
	if !b.Archived || b.Stages["archive"] != "done" {
		t.Errorf("archived body = %+v", b)
	}
	mustValid(t, evs)
	// One archived-list call, same cwd as every other call, fixed argv.
	if n := r.count("list --archived --json"); n != 1 {
		t.Errorf("archived list ran %d times, want 1", n)
	}
	for _, d := range r.dirs {
		if d != "/work/demo" {
			t.Errorf("ran in %q", d)
		}
	}
	if s := p.Status(); s.State != StateAvailable || s.Reason != "" {
		t.Errorf("status = %+v", s)
	}
	// Reported once only.
	p.RunOnce(context.Background())
	if evs := log.take(); len(evs) != 0 {
		t.Fatalf("repeat events = %+v", evs)
	}
}

// The archived list is asked for only on a cycle where a tracked change left
// the CLI's list: an ordinary cycle never runs it.
func TestArchivedListOnlyWhenAChangeVanished_FR24(t *testing.T) {
	p, r, _ := storePoller(t)
	for i := 0; i < 3; i++ {
		p.RunOnce(context.Background())
	}
	if n := r.count("list --archived --json"); n != 0 {
		t.Errorf("archived list ran %d times with no vanished change", n)
	}
}

// Inside the project the directory read is unchanged and the CLI is not asked
// for the archived list.
func TestProjectRootStillListsDirectory_FR24(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.3.0")
	var dirs []string
	p.o.ListDirs = func(dir string) ([]string, error) {
		dirs = append(dirs, dir)
		return []string{"2026-12-10-add-auth"}, nil
	}
	p.RunOnce(context.Background())
	log.take()
	withoutChangeVersion(t, r, "2.3.0", "add-auth")
	p.RunOnce(context.Background())
	evs := log.take()
	if len(evs) != 1 || !body(t, evs[0]).Archived {
		t.Fatalf("events = %+v", evs)
	}
	if len(dirs) != 1 || dirs[0] != "/work/demo/openspec/changes/archive" {
		t.Errorf("listed %v", dirs)
	}
	if n := r.count("list --archived --json"); n != 0 {
		t.Errorf("archived list ran %d times for a root inside the project", n)
	}
}

// R12: an older CLI that rejects `--archived` leaves a store change
// unreported, changes nothing else, and never replaces the pipeline with a
// reason. 1.11.0 prints `error: unknown option '--archived'` and exits 1.
func TestStoreRootOlderCLINoArchivedFlag_FR24(t *testing.T) {
	p, r, log := storePoller(t)
	p.RunOnce(context.Background())
	log.take()
	storeGone(r)
	r.set("list --archived --json", reply{out: fixture(t, "1.11.0", "list-archived.err.txt"), err: &ExitError{Code: 1}})
	for i := 0; i < vanishGrace+2; i++ {
		p.RunOnce(context.Background())
	}
	if evs := log.take(); len(evs) != 0 {
		t.Fatalf("events = %+v, want none (change left unreported)", evs)
	}
	if s := p.Status(); s.State != StateAvailable || s.Reason != "" {
		t.Errorf("status = %+v, want available with no reason", s)
	}
	p.mu.Lock()
	n := len(p.views) + len(p.missing)
	p.mu.Unlock()
	if n != 0 {
		t.Errorf("tracking %d leftovers after the grace", n)
	}
}

// Bad JSON, an oversized answer, and a failing run each give an empty set:
// nothing is reported archived and the poller stays available. (The cap is
// the runner's: ExecRunner kills the process and returns ErrOutputTooLarge.)
func TestStoreRootArchivedListFailures_FR24(t *testing.T) {
	cases := map[string]reply{
		"bad json":   {out: []byte("not json")},
		"not an obj": {out: []byte("[1,2]")},
		"too large":  {err: ErrOutputTooLarge},
		"exit 2":     {out: []byte(`{"status":[]}`), err: &ExitError{Code: 2}},
		"io":         {err: errors.New("boom")},
		"no names":   {out: []byte(`{"changes":[{"name":"2026-12-10-store-chg"}]}`)}, // not marked archived
	}
	for name, rep := range cases {
		t.Run(name, func(t *testing.T) {
			p, r, log := storePoller(t)
			p.RunOnce(context.Background())
			log.take()
			storeGone(r)
			r.set("list --archived --json", rep)
			p.RunOnce(context.Background())
			if evs := log.take(); len(evs) != 0 {
				t.Fatalf("events = %+v", evs)
			}
			if s := p.Status(); s.State != StateAvailable || s.Reason != "" {
				t.Errorf("status = %+v", s)
			}
		})
	}
}

// NFR-05: a hung archived list is bounded by the CLI timeout; the cycle
// returns, the change is not counted missing (a timeout is not an answer), the
// poller stays available, and the next cycle tries again.
func TestStoreRootArchivedListTimesOut_NFR05(t *testing.T) {
	p, r, log := storePoller(t)
	p.o.Timeout = 40 * time.Millisecond
	p.RunOnce(context.Background())
	log.take()
	storeGone(r)
	var calls atomic.Int32
	r.hook = func(ctx context.Context, args []string) (reply, bool) {
		if len(args) > 1 && args[1] == "--archived" {
			calls.Add(1)
			<-ctx.Done() // honours the deadline the poller set
			return reply{err: ctx.Err()}, true
		}
		return reply{}, false
	}
	start := time.Now()
	p.RunOnce(context.Background())
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("cycle took %v", d)
	}
	if evs := log.take(); len(evs) != 0 {
		t.Fatalf("events = %+v", evs)
	}
	if s := p.Status(); s.State != StateAvailable || s.Reason != "" {
		t.Errorf("status = %+v", s)
	}
	// The listing goroutine ends with its own timeout; wait for it, then the
	// next cycle asks again and the change was never counted missing.
	deadline := time.Now().Add(2 * time.Second)
	for p.listing.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	p.mu.Lock()
	missing := p.missing["store-chg"]
	p.mu.Unlock()
	if missing != 0 {
		t.Errorf("store-chg counted missing %d times after a timeout", missing)
	}
	r.hook = nil
	r.set("list --archived --json", reply{out: archivedStoreChg(t)})
	p.RunOnce(context.Background())
	evs := log.take()
	if len(evs) != 1 || !body(t, evs[0]).Archived {
		t.Fatalf("recovery events = %+v", evs)
	}
}

// Stop cancels an archived list in flight.
func TestStopDuringHungArchivedList_FR24(t *testing.T) {
	p, r, _ := storePoller(t)
	p.RunOnce(context.Background())
	storeGone(r)
	entered := make(chan struct{}, 1)
	r.hook = func(ctx context.Context, args []string) (reply, bool) {
		if len(args) > 1 && args[1] == "--archived" {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return reply{err: ctx.Err()}, true
		}
		return reply{}, false
	}
	p.Start()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the archived list never ran")
	}
	done := make(chan struct{})
	go func() { p.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop hung on an archived list")
	}
}

// Only entries marked archived count, only names in the CLI's own shape
// (YYYY-MM-DD-<id>) become ids, and the list is bounded.
func TestDecodeArchived_FR24(t *testing.T) {
	for _, v := range []string{"1.17.0", "2.3.0"} {
		names, err := DecodeArchived(fixture(t, v, "list-archived.json"))
		if err != nil || len(names) != 1 || names[0] != "2026-12-10-add-legacy" {
			t.Errorf("%s: names = %v, %v", v, names, err)
		}
		if ids := ArchivedIDs(names); !ids["add-legacy"] {
			t.Errorf("%s: ids = %v", v, ids)
		}
	}
	names, err := DecodeArchived([]byte(`{"changes":[
		{"name":"2026-12-10-a","archived":true},
		{"name":"b"},
		{"name":"2026-12-10-c","archived":"yes"},
		{"name":"","archived":true},
		{"archived":true},
		{"name":"2026-12-10-d","archived":true,"extra":[1]}
	],"root":null}`))
	if err != nil || len(names) != 2 || names[0] != "2026-12-10-a" || names[1] != "2026-12-10-d" {
		t.Errorf("names = %v, %v", names, err)
	}
	if _, err := DecodeArchived([]byte(`{"changes":{}}`)); !errors.Is(err, ErrShape) {
		t.Errorf("err = %v, want ErrShape", err)
	}
	if names, err := DecodeArchived([]byte(`{"changes":null}`)); err != nil || len(names) != 0 {
		t.Errorf("null changes = %v, %v", names, err)
	}
	var sb strings.Builder
	sb.WriteString(`{"changes":[`)
	for i := 0; i < maxArchiveNames+50; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(`{"name":"2026-12-10-x","archived":true}`)
	}
	sb.WriteString(`]}`)
	if names, err := DecodeArchived([]byte(sb.String())); err != nil || len(names) != maxArchiveNames {
		t.Errorf("%d names, %v, want the cap %d", len(names), err, maxArchiveNames)
	}
}

// The recorded store output reads as a declared root outside the project in
// every version that was recorded with one.
func TestRecordedStoreRoot_FR24(t *testing.T) {
	for _, v := range []string{"1.11.0", "1.17.0", "2.3.0"} {
		res, err := DecodeList(fixture(t, v, "list-store.json"))
		if err != nil || res.RootPath != "/work/store-team" || len(res.Changes) != 1 || res.Changes[0].Name != "store-chg" {
			t.Errorf("%s: %+v, %v", v, res, err)
		}
		var m struct {
			Root struct{ Source, StoreID string } `json:"root"`
		}
		if err := json.Unmarshal(fixture(t, v, "list-store.json"), &m); err != nil || m.Root.Source != "declared" {
			t.Errorf("%s: root = %+v, %v", v, m.Root, err)
		}
		if root, outside := safeRoot(res.RootPath, "/work/demo"); root != "/work/demo" || !outside {
			t.Errorf("%s: safeRoot = %q, %v", v, root, outside)
		}
	}
	st, err := DecodeStatus(fixture(t, "2.3.0", "status-all-store.json"))
	if err != nil || st.RootPath != "/work/store-team" || len(st.Changes) != 1 || len(st.Changes[0].Artifacts) != 4 {
		t.Errorf("status-all-store: %+v, %v", st, err)
	}
}

// withoutChangeVersion is withoutChange for any recorded version.
func withoutChangeVersion(t *testing.T, r *fakeRunner, version, name string) {
	t.Helper()
	drop := func(raw []byte, nameKey string) []byte {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		var keep []any
		for _, c := range m["changes"].([]any) {
			if c.(map[string]any)[nameKey] != name {
				keep = append(keep, c)
			}
		}
		m["changes"] = keep
		b, _ := json.Marshal(m)
		return b
	}
	r.set("status --all --json", reply{out: drop(fixture(t, version, "status-all.json"), "changeName")})
	r.set("list --json", reply{out: drop(fixture(t, version, "list.json"), "name")})
}
