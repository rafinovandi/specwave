package transcript

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestUnavailable is task 3.3 and the spec requirement "Hidden meter on read
// failure": every way the meter cannot work gives one usage.tokens with
// unavailable: true and a reason, never a zero reading, and releases the
// agent (FR-52).
func TestUnavailable(t *testing.T) {
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "x.jsonl")
	appendFile(t, outsideFile, lineOf(testLine{ID: "a", In: 999}))

	tests := []struct {
		name  string
		setup func(r *rig) // spawns a1, and may stop it
		polls []time.Duration
		mut   func(*Format)
		want  string
	}{
		{
			name:  "no transcript path",
			setup: func(r *rig) { r.observe(event.KindAgentSpawn, "a1", nil) },
			want:  ReasonNoPath,
		},
		{
			name: "path rejected by the adapter",
			setup: func(r *rig) {
				r.observe(event.KindAgentSpawn, "a1", map[string]any{"transcript_rejected": true})
			},
			want: ReasonUnsafe,
		},
		{
			name:  "outside the root",
			setup: func(r *rig) { r.spawn("a1", outsideFile) },
			want:  ReasonUnsafe,
		},
		{
			name:  "relative path",
			setup: func(r *rig) { r.spawn("a1", "proj/s1.jsonl") },
			want:  ReasonUnsafe,
		},
		{
			name:  "unclean path climbing out",
			setup: func(r *rig) { r.spawn("a1", r.root+"/proj/../../x.jsonl") },
			want:  ReasonUnsafe,
		},
		{
			name:  "not a .jsonl file",
			setup: func(r *rig) { r.spawn("a1", filepath.Join(r.root, "proj", "s1.txt")) },
			want:  ReasonUnsafe,
		},
		{
			name:  "directly in the root",
			setup: func(r *rig) { r.spawn("a1", filepath.Join(r.root, "s1.jsonl")) },
			want:  ReasonUnsafe,
		},
		{
			name: "too deep",
			setup: func(r *rig) {
				r.spawn("a1", filepath.Join(r.root, "a", "b", "c", "d", "e", "f", "g.jsonl"))
			},
			want: ReasonUnsafe,
		},
		{
			name: "final component is a symlink",
			setup: func(r *rig) {
				p := r.agentPath("a1")
				if err := os.Symlink(outsideFile, p); err != nil {
					r.t.Skip("symlinks unavailable:", err)
				}
				r.spawn("a1", p)
			},
			want: ReasonUnsafe,
		},
		{
			name: "directory component is a symlink out of the root",
			setup: func(r *rig) {
				link := filepath.Join(r.root, "proj", "s9")
				if err := os.Symlink(outside, link); err != nil {
					r.t.Skip("symlinks unavailable:", err)
				}
				r.spawn("a1", filepath.Join(link, "x.jsonl"))
			},
			want: ReasonUnsafe,
		},
		{
			name: "a directory, not a file",
			setup: func(r *rig) {
				p := r.agentPath("a1")
				if err := os.Mkdir(p, 0o700); err != nil {
					r.t.Fatal(err)
				}
				r.spawn("a1", p)
			},
			want: ReasonUnsafe,
		},
		{
			name: "hard link",
			setup: func(r *rig) {
				if runtime.GOOS == "windows" {
					r.t.Skip("link counts are not checked on Windows")
				}
				p := r.agentPath("a1")
				appendFile(r.t, p, lineOf(testLine{ID: "a", In: 5}))
				if err := os.Link(p, filepath.Join(r.root, "proj", "copy.jsonl")); err != nil {
					r.t.Skip("hard links unavailable:", err)
				}
				r.spawn("a1", p)
			},
			want: ReasonUnsafe,
		},
		{
			name: "spec scenario Missing transcript",
			setup: func(r *rig) {
				r.spawn("a1", r.agentPath("a1"))
				r.observe(event.KindAgentStop, "a1", nil)
			},
			polls: []time.Duration{0, 500 * time.Millisecond, DefaultLinger},
			want:  ReasonMissing,
		},
		{
			name: "harness version below the minimum",
			mut:  func(f *Format) { f.VersionOK = func(v string) bool { return v != "1.0.0" } },
			setup: func(r *rig) {
				r.tl.Observe(event.Event{Harness: testHarness, HarnessVersion: "1.0.0", SessionID: testSession,
					Agent: event.Agent{ID: "a1"}, Kind: event.KindAgentSpawn,
					Payload: []byte(`{"transcript_path":"` + r.agentPath("a1") + `"}`)})
			},
			want: ReasonVersion,
		},
		{
			name: "version learned after tailing started",
			mut:  func(f *Format) { f.VersionOK = func(v string) bool { return v != "1.0.0" } },
			setup: func(r *rig) {
				r.spawn("a1", r.agentPath("a1"))
				r.tl.poll()
				r.tl.Observe(event.Event{Harness: testHarness, HarnessVersion: "1.0.0", SessionID: testSession,
					Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindSessionStart})
			},
			want: ReasonVersion,
		},
		{
			name: "root missing",
			mut:  func(f *Format) { f.Root = filepath.Join(f.Root, "absent") },
			setup: func(r *rig) {
				r.spawn("a1", filepath.Join(r.root, "absent", "proj", "s1.jsonl"))
				r.observe(event.KindAgentStop, "a1", nil)
			},
			polls: []time.Duration{0, DefaultLinger},
			want:  ReasonMissing,
		},
		{
			name: "root is not clean",
			mut:  func(f *Format) { f.Root = f.Root + "/" },
			setup: func(r *rig) {
				r.spawn("a1", r.agentPath("a1"))
			},
			want: ReasonUnsafe,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var muts []func(*Format)
			if tt.mut != nil {
				muts = append(muts, tt.mut)
			}
			r := newRig(t, muts...)
			tt.setup(r)
			polls := tt.polls
			if polls == nil {
				polls = []time.Duration{0}
			}
			for _, d := range polls {
				r.poll(d)
			}
			all := r.take()
			checkNoZero(t, all)
			var evs []event.Event // the orchestrator may be refused too (version)
			for _, e := range all {
				if e.Agent.ID == "a1" {
					evs = append(evs, e)
				}
			}
			if len(evs) != 1 {
				t.Fatalf("want one unavailable event, got %s", describe(evs))
			}
			u := decodeUsage(t, evs[0])
			if !u.Unavailable || u.Reason == nil || *u.Reason != tt.want {
				t.Fatalf("payload %s, want unavailable with reason %q", evs[0].Payload, tt.want)
			}
			if st := r.tl.Stats(); st.Tails != 0 {
				t.Fatalf("agent still tailed after unavailable: %+v", st)
			}
		})
	}
}

// TestMissingWhileRunningEmitsNothing (FR-52, spec scenario "Missing
// transcript"): a transcript that does not exist yet is waited for; until
// the agent stops the meter just stays hidden, and no zero is ever emitted.
func TestMissingWhileRunningEmitsNothing(t *testing.T) {
	r := newRig(t)
	p := r.agentPath("a1")
	r.spawn("a1", p)
	for range 8 {
		r.poll(DefaultPoll)
	}
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("missing file while running: %s", describe(evs))
	}
	appendFile(t, p, lineOf(testLine{ID: "a", In: 3}))
	r.poll(DefaultPoll)
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 3 {
		t.Fatalf("file appeared: %s", describe(evs))
	}
}

// TestZeroUsageNeverReported (FR-52): a transcript of only zero-size turns
// (placeholder usage) never yields a usage.tokens with numbers.
func TestZeroUsageNeverReported(t *testing.T) {
	r := newRig(t)
	p := r.agentPath("a1")
	r.spawn("a1", p)
	appendFile(t, p, lineOf(testLine{ID: "a"})+lineOf(testLine{ID: "b", Model: "claude-opus-4-5"}))
	r.observe(event.KindAgentStop, "a1", nil)
	r.poll(0)
	r.poll(DefaultLinger)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("zero usage: %s", describe(evs))
	}
	if st := r.tl.Stats(); st.Tails != 0 {
		t.Fatalf("not released: %+v", st)
	}
}

func TestTailLimit(t *testing.T) {
	r := newRig(t)
	for i := range MaxTails {
		r.spawn(agentID(i), r.agentPath(agentID(i)))
	}
	r.spawn("over", r.agentPath("over"))
	r.poll(0)
	evs := r.take()
	if len(evs) != 1 || evs[0].Agent.ID != "over" {
		t.Fatalf("want one limit event for the extra agent, got %d events", len(evs))
	}
	if u := decodeUsage(t, evs[0]); *u.Reason != ReasonLimit {
		t.Fatalf("payload %s", evs[0].Payload)
	}
	if st := r.tl.Stats(); st.Tails != MaxTails {
		t.Fatalf("tails %d, want %d", st.Tails, MaxTails)
	}
}

func agentID(i int) string {
	return "a" + string(rune('a'+i/26/26%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i%26))
}

// TestRootThroughSymlink: the root itself may be reached through a symlink
// (a dotfiles-managed ~/.claude); paths written either way are read, and
// confinement applies to what lies below the resolved root.
func TestRootThroughSymlink(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real-projects")
	if err := os.MkdirAll(filepath.Join(real, "proj"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "projects")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	real, err := filepath.EvalSymlinks(real) // t.TempDir may itself sit below a symlink (/var on macOS)
	if err != nil {
		t.Fatal(err)
	}
	appendFile(t, filepath.Join(real, "proj", "s1.jsonl"), lineOf(testLine{ID: "a", In: 8}))
	appendFile(t, filepath.Join(real, "proj", "s2.jsonl"), lineOf(testLine{ID: "a", In: 9}))
	r := resolveRoot(link)
	for _, path := range []string{
		filepath.Join(link, "proj", "s1.jsonl"), // as configured
		filepath.Join(real, "proj", "s2.jsonl"), // as resolved
	} {
		f, err := r.open(path)
		if err != nil {
			t.Fatalf("open %s: %v", path, err)
		}
		_ = f.Close()
	}
}
