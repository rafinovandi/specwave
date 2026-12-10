package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

// TestOrchestratorModelWithoutSessionStart is show-agent-models task 3.5
// and the spec scenario "Orchestrator start missed" (FR-30, FR-50; design
// D3): a server that never saw SessionStart (the plugin installed
// mid-session) meters the orchestrator and learns its model from the next
// UserPromptSubmit, whose prompt note names the transcript. The transcript
// lies under a temporary CLAUDE_CONFIG_DIR, so nothing under the real
// ~/.claude is read. The hook still answers 200 with the body it gave
// before this change ({}), with no permission decision, continue, or
// updatedInput.
func TestOrchestratorModelWithoutSessionStart(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	cfg := t.TempDir()
	getenv := func(k string) string {
		if k == claudecode.ConfigDirEnv {
			return cfg
		}
		return ""
	}
	root := filepath.Join(cfg, "projects")
	copyFixture(t, "main.jsonl", filepath.Join(root, "-workspace-project", session+".jsonl"))
	payload := hookUnder(t, "user-prompt-submit.json", root, "")

	// The body the same hook gets with no meter at all.
	before := newIngestT(t, nil).post("/v1/hooks/claude-code", payload, nil)
	if before.Code != http.StatusOK {
		t.Fatalf("baseline: status %d", before.Code)
	}

	env := newApprovalEnv(t, approvalOpt{ingest: func(o *IngestOptions) {
		o.Transcripts = TranscriptFormats(t.TempDir(), getenv)
		o.meter = meterFast
	}})
	r := waitHook(t, env.postPermission(context.Background(), payload), 5*time.Second)
	if r.err != nil || r.code != http.StatusOK {
		t.Fatalf("hook: %+v", r)
	}
	if string(r.body) != before.Body.String() || string(r.body) != "{}" {
		t.Errorf("hook body %q, want the unchanged %q", r.body, before.Body.String())
	}
	for _, bad := range []string{"continue", "updatedInput", "permissionDecision", "decision"} {
		if strings.Contains(string(r.body), bad) {
			t.Errorf("hook body %q holds %q", r.body, bad)
		}
	}

	var ag project.Agent
	waitUntil(t, "main's model and peak in /v1/state", func() bool {
		var doc stateDoc
		if env.getJSON("/v1/state?session="+session, &doc) != http.StatusOK {
			return false
		}
		raw, ok := doc.Agents[event.MainAgentID]
		if !ok || json.Unmarshal(raw, &ag) != nil {
			return false
		}
		return ag.Model != "" && ag.PeakContext > 0
	})
	if ag.Model != "claude-opus-4-5-20251101" || ag.PeakContext != 63000 || ag.ContextWindow != 200_000 {
		t.Errorf("main: model %q, peak %d, window %d; want claude-opus-4-5-20251101, 63000, 200000",
			ag.Model, ag.PeakContext, ag.ContextWindow)
	}

	// The model reached the projection on the tailer's usage.tokens, and
	// the prompt note in the log names the transcript it was read from.
	var noted, modelled bool
	for _, e := range env.logged(session) {
		switch e.Kind {
		case event.KindSessionStart:
			t.Errorf("a session.start was logged: the test needs none")
		case event.KindNote:
			var p struct {
				Type string `json:"type"`
				Path string `json:"transcript_path"`
			}
			if json.Unmarshal(e.Payload, &p) == nil && p.Type == "user_prompt" &&
				p.Path == filepath.Join(root, "-workspace-project", session+".jsonl") {
				noted = true
			}
		case event.KindUsageTokens:
			modelled = modelled || e.Agent.Model == "claude-opus-4-5-20251101"
		}
	}
	if !noted || !modelled {
		t.Errorf("log: user_prompt note naming the transcript %v, usage.tokens with the model %v", noted, modelled)
	}
}

// TestMeterModelFromFixtures checks the model the meter reports for each
// recorded 2.1.332 transcript, read through the real Claude Code parser
// (show-agent-models task 3.1, spec "Agent model reported with each
// reading"): the orchestrator's own turns are Opus, the sub-agent's Opus
// (its <synthetic> zero-usage record never replaces it), and the
// streaming-partials sub-agent's Sonnet.
func TestMeterModelFromFixtures(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	home := t.TempDir()
	root := claudecode.TranscriptRoot(home, "")
	proj := filepath.Join(root, "-workspace-project")
	paths := map[string]string{
		event.MainAgentID:   filepath.Join(proj, session+".jsonl"),
		"a66ac15846127ede3": filepath.Join(proj, session, "subagents", "agent-a66ac15846127ede3.jsonl"),
		"a0e627dedb25ceb01": filepath.Join(proj, session, "subagents", "agent-a0e627dedb25ceb01.jsonl"),
	}
	copyFixture(t, "main.jsonl", paths[event.MainAgentID])
	copyFixture(t, "subagent.jsonl", paths["a66ac15846127ede3"])
	copyFixture(t, "streaming-partials.jsonl", paths["a0e627dedb25ceb01"])
	want := map[string]string{
		event.MainAgentID:   "claude-opus-4-5-20251101",
		"a66ac15846127ede3": "claude-opus-4-5-20251101",
		"a0e627dedb25ceb01": "claude-sonnet-4-5-20250929",
	}

	it := newIngestT(t, func(o *IngestOptions) {
		o.Transcripts = TranscriptFormats(home, nil)
		o.meter = meterFast
	})
	ms := func() map[string]string {
		st, _ := it.in.Pipeline().State(context.Background(), session)
		got := map[string]string{}
		for id, ag := range st.Agents {
			got[id] = ag.Model
		}
		return got
	}
	for _, h := range [][]byte{
		hookUnder(t, "session-start.json", root, ""),
		hookUnder(t, "subagent-start.json", root, ""),
		hookUnder(t, "subagent-start.json", root, "a0e627dedb25ceb01"),
	} {
		assertHookBody(t, it.post("/v1/hooks/claude-code", h, nil), "{}")
	}
	waitUntil(t, "every agent's model", func() bool {
		got := ms()
		for id, w := range want {
			if got[id] != w {
				return false
			}
		}
		return true
	})
	for _, e := range it.logs(t)[session] {
		if e.Kind != event.KindUsageTokens {
			continue
		}
		var p struct {
			Unavailable bool `json:"unavailable"`
		}
		_ = json.Unmarshal(e.Payload, &p)
		switch {
		case p.Unavailable && e.Agent.Model != "":
			t.Errorf("unavailable reading carries agent.model %q", e.Agent.Model)
		case !p.Unavailable && e.Agent.Model != want[e.Agent.ID]:
			t.Errorf("%s: reading with agent.model %q, want %q (never <synthetic>)", e.Agent.ID, e.Agent.Model, want[e.Agent.ID])
		}
	}
}
