package openspec

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// dropSink collects events and answers false (a full queue) while drop is
// set. Dropped events are counted apart.
type dropSink struct {
	drop    atomic.Bool
	mu      sync.Mutex
	kept    []event.Event
	dropped []event.Event
}

func (d *dropSink) sink(e event.Event) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.drop.Load() {
		d.dropped = append(d.dropped, e)
		return false
	}
	d.kept = append(d.kept, e)
	return true
}

func (d *dropSink) takeKept() []event.Event {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.kept
	d.kept = nil
	return out
}

func (d *dropSink) takeDropped() []event.Event {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.dropped
	d.dropped = nil
	return out
}

// withoutChange removes one change from the recorded status and list output.
func withoutChange(t *testing.T, r *fakeRunner, name string) {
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
	r.set("status --all --json", reply{out: drop(fixture(t, "2.2.0", "status-all.json"), "changeName")})
	r.set("list --json", reply{out: drop(fixture(t, "2.2.0", "list.json"), "name")})
}

// A change.sync or status the Sink drops (a full pipeline queue) is built
// again on the next cycle, although the CLI view has not changed; once
// delivered it is not repeated.
func TestDroppedSyncIsSentAgain_FR22(t *testing.T) {
	p, _, _, _ := testPoller(t, "2.2.0")
	ds := &dropSink{}
	p.o.Sink = ds.sink

	ds.drop.Store(true)
	p.RunOnce(context.Background())
	lost := ds.takeDropped()
	if len(lost) != 4 { // the session status and three changes
		t.Fatalf("%d events dropped in the first cycle, want 4", len(lost))
	}
	if len(ds.takeKept()) != 0 {
		t.Fatal("events kept while the sink was dropping")
	}

	ds.drop.Store(false)
	p.RunOnce(context.Background())
	again := ds.takeKept()
	if len(again) != 4 {
		t.Fatalf("%d events after the queue drained, want all 4 again (status and 3 changes)", len(again))
	}
	if n := len(statusEvents(again)); n != 1 {
		t.Errorf("%d status events resent, want 1", n)
	}
	for name, evs := range syncEvents(again) {
		if len(evs) != 1 {
			t.Errorf("%s resent %d times", name, len(evs))
		}
	}

	p.RunOnce(context.Background())
	if evs := ds.takeKept(); len(evs) != 0 {
		t.Errorf("delivered events repeated: %d", len(evs))
	}
}

// The archived change.sync is the one event whose view is forgotten right
// after it is built; a drop must not lose the archive for good.
func TestDroppedArchivedSyncIsSentAgain_FR24(t *testing.T) {
	p, r, _, _ := testPoller(t, "2.2.0")
	ds := &dropSink{}
	p.o.Sink = ds.sink
	p.o.ListDirs = func(string) ([]string, error) { return []string{"2026-11-28-add-auth"}, nil }
	p.RunOnce(context.Background())
	ds.takeKept()

	withoutChange(t, r, "add-auth")
	ds.drop.Store(true)
	p.RunOnce(context.Background())
	if lost := ds.takeDropped(); len(lost) != 1 || lost[0].ChangeID != "add-auth" {
		t.Fatalf("dropped %+v, want the archived add-auth event", lost)
	}

	ds.drop.Store(false)
	p.RunOnce(context.Background())
	evs := ds.takeKept()
	if len(evs) != 1 || evs[0].ChangeID != "add-auth" || !body(t, evs[0]).Archived {
		t.Fatalf("after the drop the archive was not sent again: %+v", evs)
	}
	p.RunOnce(context.Background())
	if evs := ds.takeKept(); len(evs) != 0 {
		t.Errorf("archive repeated: %d events", len(evs))
	}
}

// A Sink that panics counts as delivered: a bug is not retried every cycle.
func TestPanickingSinkIsNotRetried(t *testing.T) {
	p, _, _, _ := testPoller(t, "2.2.0")
	var calls int
	p.o.Sink = func(event.Event) bool { calls++; panic("sink bug") }
	p.RunOnce(context.Background())
	first := calls
	p.RunOnce(context.Background())
	if calls != first {
		t.Errorf("sink called %d more times in the second cycle", calls-first)
	}
}

// Change ids from the CLI that the redactor would mask are skipped like
// invalid ones: no change.sync, one note, and the other changes still sync.
func TestSecretChangeNameSkipped_SEC(t *testing.T) {
	p, _, log, _ := testPoller(t, "2.2.0")
	p.o.Sink = log.sink
	p.o.Secret = func(s string) bool { return s == "add-auth" }
	p.RunOnce(context.Background())
	p.RunOnce(context.Background())
	evs := log.all()
	syncs := syncEvents(evs)
	if _, ok := syncs["add-auth"]; ok {
		t.Error("a change named like a secret was synced")
	}
	if len(syncs) != 2 {
		t.Errorf("%d other changes synced, want 2", len(syncs))
	}
	notes := 0
	for _, e := range evs {
		if e.Kind == event.KindNote {
			notes++
			if string(e.Payload) == "" || e.ChangeID != "" {
				t.Errorf("note = %+v", e)
			}
		}
	}
	if notes != 1 {
		t.Errorf("%d notes, want 1 (one per skipped name)", notes)
	}
}

// A check that panics fails closed: every name is skipped, the cycle goes on.
func TestSecretCheckPanicFailsClosed(t *testing.T) {
	p, _, log, _ := testPoller(t, "2.2.0")
	p.o.Sink = log.sink
	p.o.Secret = func(string) bool { panic("redactor bug") }
	p.RunOnce(context.Background())
	if n := len(syncEvents(log.all())); n != 0 {
		t.Errorf("%d changes synced after a panicking secret check", n)
	}
	if p.Status().State != StateAvailable {
		t.Errorf("status = %+v", p.Status())
	}
}

// The archive listing runs without the poller's lock and gives up with the
// context: a hung directory must not block Status or Stop.
func TestArchiveListingOutsideLock_SEC(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	p.o.Sink = log.sink
	release := make(chan struct{})
	var listCalls atomic.Int32
	entered := make(chan struct{}, 4)
	p.o.ListDirs = func(string) ([]string, error) {
		listCalls.Add(1)
		entered <- struct{}{}
		<-release
		return nil, nil
	}
	t.Cleanup(func() { close(release) })
	p.RunOnce(context.Background())
	withoutChange(t, r, "add-auth")

	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { p.RunOnce(ctx); close(ran) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the archive was never listed")
	}

	statusDone := make(chan struct{})
	go func() { _ = p.Status(); close(statusDone) }()
	select {
	case <-statusDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Status blocked while the archive listing ran: the listing holds the poller's lock")
	}

	cancel()
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("the cycle did not end with its context while a listing hung")
	}

	// The hung listing is still running: the next cycle does not start a
	// second one, and does not count the change as missing.
	p.RunOnce(context.Background())
	if n := listCalls.Load(); n != 1 {
		t.Errorf("%d listings started, want 1 while the first is still running", n)
	}
	p.mu.Lock()
	missing := p.missing["add-auth"]
	p.mu.Unlock()
	if missing != 0 {
		t.Errorf("add-auth counted missing %d times without a listing", missing)
	}
}

// Stop returns while an archive listing hangs.
func TestStopDuringHungListing(t *testing.T) {
	p, r, _, _ := testPoller(t, "2.2.0")
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	p.o.ListDirs = func(string) ([]string, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		return nil, nil
	}
	t.Cleanup(func() { close(release) })
	p.RunOnce(context.Background())
	withoutChange(t, r, "add-auth")
	p.Start()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the archive was never listed")
	}
	done := make(chan struct{})
	go func() { p.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop hung on an archive listing")
	}
}

// fakeEntry is a directory entry that reads no disk.
type fakeEntry struct {
	name string
	dir  bool
}

func (e fakeEntry) Name() string               { return e.name }
func (e fakeEntry) IsDir() bool                { return e.dir }
func (e fakeEntry) Type() fs.FileMode          { return 0 }
func (e fakeEntry) Info() (fs.FileInfo, error) { return nil, errors.New("not read") }

// endless is a directory with no end (four caps' worth, then io.EOF) that counts the entries it was asked for.
type endless struct {
	asked, batches int
	size           []int
}

func (d *endless) ReadDir(n int) ([]fs.DirEntry, error) {
	// Not endless after all: a reader that ignores the cap would otherwise
	// hang the test instead of failing it.
	if d.asked >= 4*maxArchiveNames {
		return nil, io.EOF
	}
	d.batches++
	d.size = append(d.size, n)
	out := make([]fs.DirEntry, n)
	for i := range out {
		d.asked++
		out[i] = fakeEntry{name: "d", dir: true}
	}
	return out, nil
}

// A pathological archive is read in batches and stops at the cap: the whole
// directory is never read first.
func TestReadDirNamesStopsAtCap_SEC(t *testing.T) {
	d := &endless{}
	names, err := readDirNames(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != maxArchiveNames {
		t.Errorf("%d names, want the cap %d", len(names), maxArchiveNames)
	}
	if limit := maxArchiveNames + archiveBatch; d.asked > limit {
		t.Errorf("read %d entries, want at most %d (cap plus one batch)", d.asked, limit)
	}
	for _, n := range d.size {
		if n != archiveBatch {
			t.Errorf("batch size %d, want %d", n, archiveBatch)
		}
	}
}

// scripted returns canned batches, then io.EOF.
type scripted struct{ batches [][]fs.DirEntry }

func (s *scripted) ReadDir(int) ([]fs.DirEntry, error) {
	if len(s.batches) == 0 {
		return nil, io.EOF
	}
	b := s.batches[0]
	s.batches = s.batches[1:]
	return b, nil
}

func TestReadDirNamesKeepsDirectoriesOnly(t *testing.T) {
	s := &scripted{batches: [][]fs.DirEntry{
		{fakeEntry{"2026-11-28-a", true}, fakeEntry{"notes.md", false}},
		{fakeEntry{"2026-11-29-b", true}},
	}}
	names, err := readDirNames(s)
	if err != nil || len(names) != 2 || names[0] != "2026-11-28-a" || names[1] != "2026-11-29-b" {
		t.Errorf("names = %v, err = %v", names, err)
	}
}
