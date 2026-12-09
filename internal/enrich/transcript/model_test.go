package transcript

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// The model ids below are the ones the recorded Claude Code 2.1.332
// transcripts hold (testdata/transcripts/claude-code/2.1.332); the same
// files are read through the real parser in internal/api
// (TestMeterModelFromFixtures).
const (
	opus   = "claude-opus-4-5-20251101"
	sonnet = "claude-sonnet-4-5-20250929"
	haiku  = "claude-haiku-4-5-20251001"
)

// TestReadingCarriesModel is show-agent-models task 3.1 and the spec
// requirement "Agent model reported with each reading" (FR-30, FR-50,
// FR-52): every usage.tokens with numbers carries the latest counted turn's
// model as agent.model, a zero-context record never sets it, the
// orchestrator ignores sidechain records, and an unavailable reading
// carries none.
func TestReadingCarriesModel(t *testing.T) {
	long := strings.Repeat("m", event.MaxIdentLen+40)
	wide := strings.Repeat("é", event.MaxIdentLen+3)
	tests := []struct {
		name  string
		agent string
		lines []testLine
		want  string
	}{
		{"sub-agent model from its transcript", "a1",
			[]testLine{{ID: "m1", Model: sonnet, In: 2, Read: 900}, {ID: "m2", Model: sonnet, In: 1000}}, sonnet},
		{"orchestrator model", event.MainAgentID,
			[]testLine{{ID: "m1", Model: opus, In: 500}}, opus},
		{"synthetic record ignored", "a1",
			[]testLine{{ID: "m1", Model: opus, In: 700}, {ID: "syn", Model: "<synthetic>", In: 0}}, opus},
		{"orchestrator ignores sub-agent records", event.MainAgentID,
			[]testLine{{ID: "m1", Model: opus, In: 100}, {ID: "side", Model: haiku, In: 50, Side: true}}, opus},
		{"record without a model keeps the last one", "a1",
			[]testLine{{ID: "m1", Model: sonnet, In: 100}, {ID: "m2", In: 300}}, sonnet},
		{"no counted turn named a model", "a1",
			[]testLine{{ID: "m1", In: 100}}, ""},
		{"long id cut to MaxIdentLen", "a1",
			[]testLine{{ID: "m1", Model: long, In: 100}}, long[:event.MaxIdentLen]},
		{"cut counts code points", "a1",
			[]testLine{{ID: "m1", Model: wide, In: 100}}, strings.Repeat("é", event.MaxIdentLen)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			path := r.agentPath(tt.agent)
			if tt.agent == event.MainAgentID {
				path = r.mainPath()
				r.observe(event.KindSessionStart, tt.agent, map[string]any{"transcript_path": path})
			} else {
				r.spawn(tt.agent, path)
			}
			s := ""
			for _, l := range tt.lines {
				s += lineOf(l)
			}
			appendFile(t, path, s)
			r.poll(0)
			evs := r.take()
			checkNoZero(t, evs)
			if len(evs) != 1 {
				t.Fatalf("want one reading:%s", describe(evs))
			}
			if got := evs[0].Agent.Model; got != tt.want {
				t.Errorf("agent.model %q, want %q", got, tt.want)
			}
			if !utf8.ValidString(evs[0].Agent.Model) {
				t.Errorf("agent.model is not valid UTF-8: %q", evs[0].Agent.Model)
			}
		})
	}

	t.Run("unavailable reading carries no model", func(t *testing.T) {
		r := newRig(t)
		path := r.agentPath("a1")
		appendFile(t, path, lineOf(testLine{ID: "m1", Model: sonnet, In: 100}))
		r.spawn("a1", path)
		r.poll(0)
		if evs := r.take(); len(evs) != 1 || evs[0].Agent.Model != sonnet {
			t.Fatalf("first reading:%s", describe(evs))
		}
		r.spawn("a2", filepath.Join(t.TempDir(), "outside.jsonl"))
		r.observe(event.KindSessionStart, event.MainAgentID, nil)
		r.poll(time.Second)
		evs := r.take()
		if len(evs) != 2 {
			t.Fatalf("want two unavailable readings:%s", describe(evs))
		}
		for _, e := range evs {
			if u := decodeUsage(t, e); !u.Unavailable || e.Agent.Model != "" {
				t.Errorf("unavailable reading %s carries agent.model %q", e.Payload, e.Agent.Model)
			}
		}
	})
}

// TestModelSwitchEmitsOnce is task 3.2 and the spec scenarios "Model switch
// without a new peak" and "Nothing new" (FR-50, FR-30): a turn from another
// model below the peak gives one reading after MinInterval with the
// unchanged peak and the new model; a same-model turn below the peak gives
// none.
func TestModelSwitchEmitsOnce(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "m1", Model: opus, In: 5000}))
	r.poll(0)
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 5000 || evs[0].Agent.Model != opus {
		t.Fatalf("first reading:%s", describe(evs))
	}

	// Same model, below the peak: nothing new.
	appendFile(t, path, lineOf(testLine{ID: "m2", Model: opus, In: 1000}))
	r.poll(2 * time.Second)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("same model below the peak:%s", describe(evs))
	}

	// /model: a smaller turn from another model, within the interval of a
	// reading. Nothing until MinInterval has passed, then one reading.
	appendFile(t, path, lineOf(testLine{ID: "m3", Model: opus, In: 6000}))
	r.poll(2 * time.Second)
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 6000 {
		t.Fatalf("new peak:%s", describe(evs))
	}
	appendFile(t, path, lineOf(testLine{ID: "m4", Model: sonnet, In: 900}))
	r.poll(DefaultPoll)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("model switch inside MinInterval:%s", describe(evs))
	}
	r.poll(DefaultMinInterval)
	evs := r.take()
	checkNoZero(t, evs)
	if len(evs) != 1 || peakOf(t, evs[0]) != 6000 || evs[0].Agent.Model != sonnet {
		t.Fatalf("want one reading, peak 6000, model %s:%s", sonnet, describe(evs))
	}
	if u := decodeUsage(t, evs[0]); *u.Context != 900 {
		t.Errorf("context %d, want the switched turn's 900", *u.Context)
	}

	// More turns of the new model below the peak: nothing new.
	appendFile(t, path, lineOf(testLine{ID: "m5", Model: sonnet, In: 950}))
	r.poll(2 * time.Second)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("same new model below the peak:%s", describe(evs))
	}

	// A switch the agent stops with is still reported before release.
	appendFile(t, path, lineOf(testLine{ID: "m6", Model: haiku, In: 100}))
	r.observe(event.KindAgentStop, "a1", nil)
	r.poll(DefaultPoll)
	r.poll(DefaultLinger)
	evs = r.take()
	if len(evs) != 1 || evs[0].Agent.Model != haiku || peakOf(t, evs[0]) != 6000 {
		t.Fatalf("final reading with the switch:%s", describe(evs))
	}
	if st := r.tl.Stats(); st.Tails != 0 {
		t.Fatalf("not released: %+v", st)
	}
}

// note hands the tailer a note for agent whose payload names path, as the
// Claude Code adapter's user_prompt and turn_end notes do.
func (r *rig) note(agent, typ, path string) {
	r.observe(event.KindNote, agent, map[string]any{"type": typ, "transcript_path": path})
}

// TestAdoptTail is task 3.3 and the spec requirement "Tailing lifecycle"
// (FR-50, FR-52; design D3): an event other than the lifecycle ones that
// names a transcript_path starts a tail for an agent that has none, under
// the same confinement, never replaces an open or parked tail, and never
// retries an agent refused for its path or version.
func TestAdoptTail(t *testing.T) {
	t.Run("orchestrator start missed", func(t *testing.T) {
		r := newRig(t)
		path := r.mainPath()
		appendFile(t, path, lineOf(testLine{ID: "m1", Model: opus, In: 2, Read: 60000})+
			lineOf(testLine{ID: "side", Model: sonnet, In: 99_999, Side: true}))
		r.note(event.MainAgentID, "user_prompt", path)
		r.poll(0)
		evs := r.take()
		checkNoZero(t, evs)
		if len(evs) != 1 || evs[0].Agent.ID != event.MainAgentID || peakOf(t, evs[0]) != 60002 || evs[0].Agent.Model != opus {
			t.Fatalf("want main's peak 60002 and model %s, read from the start:%s", opus, describe(evs))
		}
	})

	t.Run("any kind but the lifecycle ones adopts", func(t *testing.T) {
		for _, k := range []event.Kind{event.KindToolPre, event.KindMsgReport, "future.kind"} {
			r := newRig(t)
			path := r.agentPath("a1")
			appendFile(t, path, lineOf(testLine{ID: "m1", Model: sonnet, In: 10}))
			r.observe(k, "a1", map[string]any{"transcript_path": path})
			r.poll(0)
			if evs := r.take(); len(evs) != 1 || evs[0].Agent.Model != sonnet {
				t.Errorf("%s: want one reading:%s", k, describe(evs))
			}
		}
	})

	t.Run("open tail kept", func(t *testing.T) {
		r := newRig(t)
		path := r.mainPath()
		other := filepath.Join(r.root, "proj", "other-session.jsonl")
		appendFile(t, other, lineOf(testLine{ID: "x", Model: haiku, In: 99_999}))
		r.observe(event.KindSessionStart, event.MainAgentID, map[string]any{"transcript_path": path})
		appendFile(t, path, lineOf(testLine{ID: "m1", Model: opus, In: 100}))
		r.poll(0)
		r.take()
		r.note(event.MainAgentID, "turn_end", other)
		appendFile(t, path, lineOf(testLine{ID: "m2", Model: opus, In: 200}))
		r.poll(time.Second)
		evs := r.take()
		if len(evs) != 1 || peakOf(t, evs[0]) != 200 || evs[0].Agent.Model != opus {
			t.Fatalf("want the open tail's peak 200, not the other file's:%s", describe(evs))
		}
		if tl := r.tl.tails[key{testSession, event.MainAgentID}]; tl == nil || tl.path != path {
			t.Fatalf("tail path switched")
		}
		if st := r.tl.Stats(); st.Tails != 1 {
			t.Fatalf("a second tail started: %+v", st)
		}
	})

	t.Run("path outside the transcript directory", func(t *testing.T) {
		r := newRig(t)
		outside := filepath.Join(t.TempDir(), "x.jsonl")
		appendFile(t, outside, lineOf(testLine{ID: "x", Model: opus, In: 999}))
		r.note(event.MainAgentID, "user_prompt", outside)
		r.poll(0)
		evs := r.take()
		checkNoZero(t, evs)
		if len(evs) != 1 || !decodeUsage(t, evs[0]).Unavailable || *decodeUsage(t, evs[0]).Reason != ReasonUnsafe ||
			evs[0].Agent.Model != "" {
			t.Fatalf("want one unavailable unsafe_path reading with no model:%s", describe(evs))
		}
		// The next turn names a good path: an agent refused for its path is
		// not tried again, and nothing more is reported.
		good := r.mainPath()
		appendFile(t, good, lineOf(testLine{ID: "m1", In: 100}))
		r.note(event.MainAgentID, "turn_end", outside)
		r.note(event.MainAgentID, "user_prompt", good)
		r.poll(time.Second)
		if evs := r.take(); len(evs) != 0 {
			t.Fatalf("refused agent tried again:%s", describe(evs))
		}
		if st := r.tl.Stats(); st.Tails != 0 {
			t.Fatalf("tail started for a refused agent: %+v", st)
		}
	})

	t.Run("retry rule", func(t *testing.T) {
		tests := []struct {
			name   string
			refuse func(r *rig)
			retry  bool
		}{
			{"after no_path", func(r *rig) { r.spawn("a1", "") }, true},
			{"after missing", func(r *rig) {
				r.spawn("a1", r.agentPath("gone"))
				r.observe(event.KindAgentStop, "a1", nil)
				r.poll(DefaultPoll)
				r.poll(DefaultLinger)
			}, false},
			{"after a version refusal", func(r *rig) {
				r.tl.Observe(event.Event{Harness: testHarness, HarnessVersion: "0.1", SessionID: testSession,
					Agent: event.Agent{ID: "a1"}, Kind: event.KindAgentSpawn,
					Payload: []byte(`{"transcript_path":"` + r.agentPath("a1") + `"}`)})
			}, false},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				r := newRig(t, func(f *Format) { f.VersionOK = func(v string) bool { return v != "0.1" } })
				tt.refuse(r)
				r.poll(time.Second)
				evs := r.take()
				if len(evs) != 1 || !decodeUsage(t, evs[0]).Unavailable {
					t.Fatalf("setup: want one unavailable reading:%s", describe(evs))
				}
				path := r.agentPath("a1")
				appendFile(t, path, lineOf(testLine{ID: "m1", Model: sonnet, In: 40}))
				r.note("a1", "turn_end", path)
				r.poll(time.Second)
				evs = r.take()
				checkNoZero(t, evs)
				if tt.retry {
					if len(evs) != 1 || peakOf(t, evs[0]) != 40 || evs[0].Agent.Model != sonnet {
						t.Fatalf("want the adopted reading:%s", describe(evs))
					}
				} else if len(evs) != 0 || r.tl.Stats().Tails != 0 {
					t.Fatalf("refused agent adopted:%s %+v", describe(evs), r.tl.Stats())
				}
			})
		}
	})

	t.Run("parked tail re-armed, not replaced", func(t *testing.T) {
		r := newRig(t)
		path := r.agentPath("a1")
		other := filepath.Join(r.root, "proj", testSession, "subagents", "agent-a1-other.jsonl")
		appendFile(t, other, lineOf(testLine{ID: "x", Model: haiku, In: 99_999}))
		r.spawn("a1", path)
		appendFile(t, path, lineOf(testLine{ID: "m1", Model: opus, In: 10}))
		r.poll(0)
		r.take()
		r.poll(DefaultIdle)
		if st := r.tl.Stats(); st.Parked != 1 {
			t.Fatalf("setup: not parked: %+v", st)
		}
		appendFile(t, path, lineOf(testLine{ID: "m2", Model: sonnet, In: 5}))
		r.note("a1", "turn_end", other)
		r.poll(DefaultPoll)
		evs := r.take()
		if len(evs) != 1 || peakOf(t, evs[0]) != 10 || evs[0].Agent.Model != sonnet {
			t.Fatalf("want the re-armed tail's model switch (peak 10):%s", describe(evs))
		}
		if tl := r.tl.tails[key{testSession, "a1"}]; tl == nil || tl.path != path || tl.parked {
			t.Fatalf("tail replaced or still parked: %+v", tl)
		}
	})

	t.Run("stopping tail not restarted", func(t *testing.T) {
		r := newRig(t)
		path := r.agentPath("a1")
		appendFile(t, path, lineOf(testLine{ID: "m1", Model: opus, In: 10}))
		r.spawn("a1", path)
		r.poll(0)
		r.take()
		r.observe(event.KindAgentStop, "a1", nil)
		r.poll(DefaultPoll)
		r.note("a1", "turn_end", path)
		r.poll(DefaultLinger)
		if st := r.tl.Stats(); st.Tails != 0 {
			t.Fatalf("an adopting event kept a stopped agent's tail: %+v", st)
		}
	})

	t.Run("full op queue drops and counts", func(t *testing.T) {
		r := newRig(t)
		path := r.mainPath()
		for range maxPendingOps + 2 {
			r.note(event.MainAgentID, "user_prompt", path)
		}
		if st := r.tl.Stats(); st.DroppedOps != 2 {
			t.Fatalf("dropped %d, want 2", st.DroppedOps)
		}
		appendFile(t, path, lineOf(testLine{ID: "m1", Model: opus, In: 10}))
		r.poll(0)
		if evs := r.take(); len(evs) != 1 || evs[0].Agent.Model != opus {
			t.Fatalf("one tail, one reading:%s", describe(evs))
		}
	})
}
