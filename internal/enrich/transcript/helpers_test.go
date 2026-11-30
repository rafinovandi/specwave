package transcript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// The tests use a neutral line format of their own, so this package's tests
// import nothing from internal/adapter (ARCHITECTURE §4; the Claude Code
// record layout is tested in internal/adapter/claudecode and end to end in
// internal/api):
//
//	{"id":"m1","model":"claude-opus-4-5","in":2,"read":3,"create":5,"side":false}
type testLine struct {
	ID     string `json:"id"`
	Model  string `json:"model,omitempty"`
	In     int64  `json:"in"`
	Read   int64  `json:"read,omitempty"`
	Create int64  `json:"create,omitempty"`
	Side   bool   `json:"side,omitempty"`
}

func parseTest(b []byte) (Record, bool) {
	var l testLine
	if json.Unmarshal(b, &l) != nil || l.In < 0 {
		return Record{}, false
	}
	return Record{MessageID: l.ID, Model: l.Model, InputTokens: l.In, CacheRead: l.Read, CacheCreation: l.Create, Sidechain: l.Side}, true
}

func lineOf(l testLine) string {
	b, err := json.Marshal(l)
	if err != nil {
		panic(err)
	}
	return string(b) + "\n"
}

const (
	testHarness = "test-harness"
	testSession = "s1"
)

var t0 = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// rig is a Tailer under test: a temp transcript root, a fake clock, and
// the emitted events.
type rig struct {
	t      *testing.T
	root   string
	now    time.Time
	tl     *Tailer
	events []event.Event
}

func newRig(t *testing.T, mutate ...func(*Format)) *rig {
	t.Helper()
	r := &rig{t: t, root: filepath.Join(t.TempDir(), "projects"), now: t0}
	if err := os.MkdirAll(filepath.Join(r.root, "proj", testSession, "subagents"), 0o700); err != nil {
		t.Fatal(err)
	}
	f := Format{Root: r.root, Parse: parseTest}
	for _, m := range mutate {
		m(&f)
	}
	gen := event.NewGenerator(func() time.Time { return r.now }, zeroReader{})
	r.tl = New(Options{
		Formats: map[string]Format{testHarness: f},
		Emit:    func(e event.Event) { r.events = append(r.events, e) },
		Now:     func() time.Time { return r.now },
		NewID:   gen.New,
	})
	t.Cleanup(r.tl.closeAll)
	return r
}

// mainPath and agentPath are transcript paths under the rig's root.
func (r *rig) mainPath() string { return filepath.Join(r.root, "proj", testSession+".jsonl") }
func (r *rig) agentPath(id string) string {
	return filepath.Join(r.root, "proj", testSession, "subagents", "agent-"+id+".jsonl")
}

// observe hands the tailer one lifecycle event for agent.
func (r *rig) observe(kind event.Kind, agent string, payload map[string]any) {
	r.t.Helper()
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			r.t.Fatal(err)
		}
		raw = b
	}
	r.tl.Observe(event.Event{
		ID: event.NewID(), TS: r.now, Harness: testHarness, SessionID: testSession,
		Agent: event.Agent{ID: agent}, Kind: kind, Payload: raw,
	})
}

func (r *rig) spawn(agent, path string) {
	r.observe(event.KindAgentSpawn, agent, map[string]any{"transcript_path": path})
}

// poll advances the clock by d and polls once.
func (r *rig) poll(d time.Duration) {
	r.now = r.now.Add(d)
	r.tl.poll()
}

// take returns and forgets the events emitted so far.
func (r *rig) take() []event.Event {
	out := r.events
	r.events = nil
	return out
}

func appendFile(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// usage is a decoded usage.tokens payload.
type usage struct {
	Context     *int64  `json:"context_tokens"`
	Peak        *int64  `json:"peak_context_tokens"`
	Window      *int64  `json:"window"`
	Unavailable bool    `json:"unavailable"`
	Reason      *string `json:"reason"`
}

func decodeUsage(t *testing.T, e event.Event) usage {
	t.Helper()
	if e.Kind != event.KindUsageTokens {
		t.Fatalf("kind %s, want usage.tokens", e.Kind)
	}
	if err := e.Validate(); err != nil {
		t.Fatalf("emitted event fails Validate: %v", err)
	}
	var u usage
	if err := json.Unmarshal(e.Payload, &u); err != nil {
		t.Fatal(err)
	}
	return u
}

// checkNoZero fails when any emitted event reports a zero (or missing)
// number instead of marking the meter unavailable (FR-52).
func checkNoZero(t *testing.T, evs []event.Event) {
	t.Helper()
	for _, e := range evs {
		u := decodeUsage(t, e)
		if u.Unavailable {
			if u.Context != nil || u.Peak != nil || u.Window != nil {
				t.Errorf("unavailable event carries numbers: %s", e.Payload)
			}
			continue
		}
		if u.Peak == nil || *u.Peak <= 0 || u.Context == nil || *u.Context <= 0 {
			t.Errorf("usage.tokens with zero or missing numbers: %s", e.Payload)
		}
	}
}

func peakOf(t *testing.T, e event.Event) int64 {
	t.Helper()
	u := decodeUsage(t, e)
	if u.Peak == nil {
		t.Fatalf("no peak in %s", e.Payload)
	}
	return *u.Peak
}

func describe(evs []event.Event) string {
	s := ""
	for _, e := range evs {
		s += fmt.Sprintf("\n  %s %s %s", e.Agent.ID, e.TS.Format("15:04:05.000"), e.Payload)
	}
	return s
}
