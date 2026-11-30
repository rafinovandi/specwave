package api

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/enrich/transcript"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

const transcriptFixtures = "../../testdata/transcripts/claude-code/2.1.332"

func TestTranscriptFormats(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if f := TranscriptFormats("", nil); f != nil {
		t.Errorf("empty home: %v", f)
	}
	if f := TranscriptFormats("relative/home", env(map[string]string{claudecode.ConfigDirEnv: "rel"})); f != nil {
		t.Errorf("relative home and config dir: %v", f)
	}
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"default", nil, filepath.Join("/home/u", ".claude", "projects")},
		{"CLAUDE_CONFIG_DIR", map[string]string{"CLAUDE_CONFIG_DIR": "/srv/cc"}, filepath.Join("/srv/cc", "projects")},
		{"relative CLAUDE_CONFIG_DIR ignored", map[string]string{"CLAUDE_CONFIG_DIR": "cc"}, filepath.Join("/home/u", ".claude", "projects")},
	}
	for _, tt := range tests {
		f := TranscriptFormats("/home/u", env(tt.env))
		cc, ok := f[claudecode.Harness]
		if !ok || cc.Root != tt.want || cc.Parse == nil || cc.VersionOK == nil {
			t.Fatalf("%s: formats %+v, want root %s", tt.name, f, tt.want)
		}
		if cc.VersionOK("2.1.306") || !cc.VersionOK("2.1.307") {
			t.Errorf("%s: VersionOK does not follow claudecode.MinVersion", tt.name)
		}
		if _, ok := cc.Parse([]byte(`{"type":"user"}`)); ok {
			t.Errorf("%s: user record parsed as usage", tt.name)
		}
	}
}

// TestContextMeterFixtureAccuracy is task 3.4 and the spec scenario
// "Fixture accuracy" (FR-50): the recorded fixtures, read through the
// Claude Code parser and the tailer exactly as serve wires them, give a
// peak within 2% of the manual sums in testdata/transcripts/README.md
// (here: equal), with the model's window.
func TestContextMeterFixtureAccuracy(t *testing.T) {
	t.Run("home", func(t *testing.T) {
		home := t.TempDir()
		fixtureAccuracy(t, home, nil, claudecode.TranscriptRoot(home, ""))
	})
	t.Run("CLAUDE_CONFIG_DIR", func(t *testing.T) {
		cfg := t.TempDir()
		getenv := func(k string) string {
			if k == claudecode.ConfigDirEnv {
				return cfg
			}
			return ""
		}
		fixtureAccuracy(t, t.TempDir(), getenv, filepath.Join(cfg, "projects"))
	})
}

func fixtureAccuracy(t *testing.T, home string, getenv func(string) string, root string) {
	const session = "00000000-0000-4000-8000-000000000001"
	proj := filepath.Join(root, "-workspace-project")
	mainPath := filepath.Join(proj, session+".jsonl")
	subPath := filepath.Join(proj, session, "subagents", "agent-a66ac15846127ede3.jsonl")
	partPath := filepath.Join(proj, session, "subagents", "agent-a0e627dedb25ceb01.jsonl")
	copyFixture(t, "main.jsonl", mainPath)
	copyFixture(t, "subagent.jsonl", subPath)
	copyFixture(t, "streaming-partials.jsonl", partPath)

	want := map[string]int64{"main": 63000, "a66ac15846127ede3": 75289, "a0e627dedb25ceb01": 1704}

	var mu sync.Mutex
	peaks := map[string]int64{}
	windows := map[string]int64{}
	done := make(chan struct{})
	tl := transcript.New(transcript.Options{
		Formats:     TranscriptFormats(home, getenv),
		Poll:        5 * time.Millisecond,
		MinInterval: 5 * time.Millisecond,
		Emit: func(e event.Event) {
			var p struct {
				Peak        int64 `json:"peak_context_tokens"`
				Window      int64 `json:"window"`
				Unavailable bool  `json:"unavailable"`
			}
			if err := json.Unmarshal(e.Payload, &p); err != nil || p.Unavailable {
				t.Errorf("unexpected event %s", e.Payload)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			peaks[e.Agent.ID], windows[e.Agent.ID] = p.Peak, p.Window
			for id, w := range want {
				if peaks[id] != w {
					return
				}
			}
			select {
			case <-done:
			default:
				close(done)
			}
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); tl.Run(ctx) }()
	defer func() { cancel(); wg.Wait() }()

	ev := func(kind event.Kind, agent, path string) event.Event {
		raw, _ := json.Marshal(map[string]string{"transcript_path": path})
		return event.Event{ID: event.NewID(), TS: time.Now(), Harness: claudecode.Harness, HarnessVersion: "2.1.332",
			SessionID: session, Agent: event.Agent{ID: agent}, Kind: kind, Payload: raw}
	}
	tl.Observe(ev(event.KindSessionStart, event.MainAgentID, mainPath))
	tl.Observe(ev(event.KindAgentSpawn, "a66ac15846127ede3", subPath))
	tl.Observe(ev(event.KindAgentSpawn, "a0e627dedb25ceb01", partPath))

	select {
	case <-done:
	case <-time.After(20 * time.Second):
	}
	mu.Lock()
	defer mu.Unlock()
	for id, w := range want {
		got := peaks[id]
		if math.Abs(float64(got-w)) > 0.02*float64(w) {
			t.Errorf("%s: peak %d, manual sum %d (FR-50: within 2%%)", id, got, w)
		}
		if windows[id] != 200_000 {
			t.Errorf("%s: window %d, want 200000", id, windows[id])
		}
	}
}

func copyFixture(t *testing.T, name, dst string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(transcriptFixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestContextMeterReachesProjection checks the producer and the consumer of
// usage.tokens together (FR-50, FR-51, FR-52): the tailer's own events, read
// from the recorded fixtures through the Claude Code parser and folded by
// project.Apply, give each agent its peak and window, and a sub-agent whose
// transcript never appears ends with its projected meter hidden (0 and 0),
// never a zero reading (spec scenario "Missing transcript"). The lifecycle
// events stand in for the pipeline; TestIngestRunsContextMeter covers the
// same flow through the hook handler and the pipeline.
func TestContextMeterReachesProjection(t *testing.T) {
	home := t.TempDir()
	root := claudecode.TranscriptRoot(home, "")
	const session = "00000000-0000-4000-8000-000000000001"
	proj := filepath.Join(root, "-workspace-project")
	mainPath := filepath.Join(proj, session+".jsonl")
	subPath := filepath.Join(proj, session, "subagents", "agent-a66ac15846127ede3.jsonl")
	missingPath := filepath.Join(proj, session, "subagents", "agent-a1111111111111111.jsonl")
	copyFixture(t, "main.jsonl", mainPath)
	copyFixture(t, "subagent.jsonl", subPath)

	var mu sync.Mutex
	var log []event.Event
	seen := map[string]bool{}
	done := make(chan struct{})
	tl := transcript.New(transcript.Options{
		Formats:     TranscriptFormats(home, nil),
		Poll:        5 * time.Millisecond,
		MinInterval: 5 * time.Millisecond,
		Linger:      20 * time.Millisecond,
		Emit: func(e event.Event) {
			mu.Lock()
			defer mu.Unlock()
			log = append(log, e)
			var p struct {
				Peak        int64 `json:"peak_context_tokens"`
				Unavailable bool  `json:"unavailable"`
			}
			_ = json.Unmarshal(e.Payload, &p)
			switch {
			case e.Agent.ID == event.MainAgentID && p.Peak == 63000,
				e.Agent.ID == "a66ac15846127ede3" && p.Peak == 75289,
				e.Agent.ID == "a1111111111111111" && p.Unavailable:
				seen[e.Agent.ID] = true
			}
			if len(seen) == 3 {
				select {
				case <-done:
				default:
					close(done)
				}
			}
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); tl.Run(ctx) }()

	var lifecycle []event.Event
	observe := func(kind event.Kind, agent, path string) {
		raw, _ := json.Marshal(map[string]string{"transcript_path": path})
		e := event.Event{ID: event.NewID(), TS: time.Now().UTC().Truncate(time.Millisecond), Harness: claudecode.Harness,
			HarnessVersion: "2.1.332", SessionID: session, Agent: event.Agent{ID: agent}, Kind: kind, Payload: raw}
		lifecycle = append(lifecycle, e)
		tl.Observe(e)
	}
	observe(event.KindSessionStart, event.MainAgentID, mainPath)
	observe(event.KindAgentSpawn, "a66ac15846127ede3", subPath)
	observe(event.KindAgentSpawn, "a1111111111111111", missingPath)
	observe(event.KindAgentStop, "a66ac15846127ede3", subPath)
	observe(event.KindAgentStop, "a1111111111111111", missingPath)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Error("timed out waiting for the meter events")
	}
	cancel()
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	all := append(append([]event.Event{}, lifecycle...), log...)
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID }) // log order: ids are monotonic
	s := project.Fold(all)
	want := map[string][2]int{
		event.MainAgentID:   {63000, 200_000},
		"a66ac15846127ede3": {75289, 200_000},
		"a1111111111111111": {0, 0},
	}
	for id, w := range want {
		ag := s.Agents[id]
		if ag == nil || ag.PeakContext != w[0] || ag.ContextWindow != w[1] {
			t.Errorf("%s: projected %+v, want peak_context %d, context_window %d", id, ag, w[0], w[1])
		}
	}
	for _, e := range log {
		var p map[string]json.RawMessage
		if json.Unmarshal(e.Payload, &p) != nil {
			t.Fatalf("payload %s", e.Payload)
		}
		if string(p["unavailable"]) == "true" {
			continue
		}
		if n, ok := p["peak_context_tokens"]; !ok || string(n) == "0" {
			t.Errorf("usage.tokens without a peak: %s (FR-52: never a zero reading)", e.Payload)
		}
	}
}
