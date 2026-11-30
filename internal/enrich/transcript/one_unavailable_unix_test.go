//go:build unix

package transcript

// TestOneUnavailableAcrossSpawnAndStop covers the spec scenario "Transcript
// outside the transcript directory" (FR-52): the agent gets ONE usage.tokens
// with unavailable: true. Claude Code's SubagentStop carries
// agent_transcript_path, so agent.stop names the same refused path
// agent.spawn did; the tailer must not report the agent again. The version
// guard is checked the same way (QA, add-context-meter loop round 1).

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

func TestOneUnavailableAcrossSpawnAndStop(t *testing.T) {
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "x.jsonl")
	appendFile(t, outsideFile, lineOf(testLine{ID: "a", In: 999}))
	cases := map[string]func(r *rig) string{
		"outside the root": func(r *rig) string { return outsideFile },
		"final symlink": func(r *rig) string {
			p := r.agentPath("a1")
			if err := os.Symlink(outsideFile, p); err != nil {
				t.Skip(err)
			}
			return p
		},
		"fifo": func(r *rig) string {
			p := r.agentPath("a1")
			if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Skip(err)
			}
			return p
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			p := mk(r)
			r.spawn("a1", p)
			r.poll(0)
			r.observe(event.KindAgentStop, "a1", map[string]any{"transcript_path": p})
			r.poll(DefaultPoll)
			r.poll(DefaultLinger)
			evs := r.take()
			checkNoZero(t, evs)
			if len(evs) != 1 {
				t.Fatalf("spawn and stop naming the refused path: %d usage.tokens, want one:%s", len(evs), describe(evs))
			}
		})
	}
	t.Run("version below the minimum", func(t *testing.T) {
		r := newRig(t, func(f *Format) { f.VersionOK = func(v string) bool { return v != "1.0.0" } })
		p := r.agentPath("a1")
		appendFile(t, p, lineOf(testLine{ID: "a", In: 5}))
		for _, k := range []event.Kind{event.KindAgentSpawn, event.KindAgentStop} {
			r.tl.Observe(event.Event{Harness: testHarness, HarnessVersion: "1.0.0", SessionID: testSession,
				Agent: event.Agent{ID: "a1"}, Kind: k, Payload: []byte(`{"transcript_path":"` + p + `"}`)})
			r.poll(DefaultPoll)
		}
		r.poll(DefaultLinger)
		if evs := r.take(); len(evs) != 1 {
			t.Fatalf("version: %d unavailable events, want one:%s", len(evs), describe(evs))
		}
	})
}

// TestUnavailableAgainAfterReading (FR-52): "once" holds until the meter
// works again. An agent refused at spawn (no path), then respawned with a
// readable transcript, reports its peak; a later refusal (a version below
// the minimum) is reported again.
func TestUnavailableAgainAfterReading(t *testing.T) {
	r := newRig(t, func(f *Format) { f.VersionOK = func(v string) bool { return v != "1.0.0" } })
	r.spawn("a1", "")
	r.poll(0)
	r.observe(event.KindAgentStop, "a1", map[string]any{})
	r.poll(DefaultPoll)
	if evs := r.take(); len(evs) != 1 || !decodeUsage(t, evs[0]).Unavailable {
		t.Fatalf("no path: want one unavailable event:%s", describe(evs))
	}
	p := r.agentPath("a1")
	appendFile(t, p, lineOf(testLine{ID: "a", In: 50}))
	r.spawn("a1", p)
	r.poll(DefaultLinger)
	if evs := r.take(); len(evs) != 1 || decodeUsage(t, evs[0]).Unavailable {
		t.Fatalf("readable transcript: want one reading:%s", describe(evs))
	}
	r.tl.Observe(event.Event{Harness: testHarness, HarnessVersion: "1.0.0", SessionID: testSession,
		Agent: event.Agent{ID: "a1"}, Kind: event.KindAgentSpawn, Payload: []byte(`{"transcript_path":"` + p + `"}`)})
	r.poll(DefaultPoll)
	if evs := r.take(); len(evs) != 1 || !decodeUsage(t, evs[0]).Unavailable {
		t.Fatalf("version after a reading: want one unavailable event:%s", describe(evs))
	}
}
