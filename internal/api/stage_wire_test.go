package api

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/event"
)

const stageWireSession = "00000000-0000-4000-8000-0000000000a1"

// hermeticStage is a detector that reads no real directory.
func hermeticStage(t *testing.T) *stage.Detector {
	t.Helper()
	d := stage.New(stage.Options{
		ReadDir: func(string) ([]fs.DirEntry, error) { return nil, os.ErrNotExist },
		Home:    "/home/u",
	})
	t.Cleanup(d.Wait)
	return d
}

// inSession returns a recorded payload moved into stageWireSession.
func inSession(t *testing.T, name string, edit func(m map[string]any)) []byte {
	t.Helper()
	return recorded(t, name, func(m map[string]any) {
		m["session_id"] = stageWireSession
		if edit != nil {
			edit(m)
		}
	})
}

func stagePayload(t *testing.T, e event.Event) (p struct {
	Source    string `json:"source"`
	Signal    string `json:"signal"`
	TriggerID string `json:"trigger_id"`
}) {
	t.Helper()
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// add-stage-detection tasks 4.x wiring: recorded hooks POSTed to the real
// route reach the detector in the pipeline, and the stage events it derives
// are appended right after their trigger, with later ids and the inferred
// source, while the hook answer stays {} (NFR-05).
func TestStageDetectionWiredIntoIngest(t *testing.T) {
	det := hermeticStage(t)
	it := newIngestT(t, func(o *IngestOptions) { o.Stage = det })
	if it.in.StageRequests() != det.Requests() {
		t.Fatal("StageRequests is not the detector's")
	}
	bash := func(file, call, cmd string) []byte {
		return inSession(t, file, func(m map[string]any) {
			m["tool_use_id"] = call
			m["tool_input"] = map[string]any{"command": cmd}
		})
	}
	bodies := [][]byte{
		inSession(t, "session-start.json", nil),
		inSession(t, "user-prompt-expansion.json", func(m map[string]any) {
			m["command_name"], m["command_args"] = "openspec-apply-change", "add-auth"
		}),
		bash("pre-tool-use-bash-subagent.json", "toolu_v", "openspec validate add-auth --strict"),
		bash("pre-tool-use-bash-subagent.json", "toolu_a", "openspec archive add-auth"),
		bash("post-tool-use-bash-subagent.json", "toolu_a", "openspec archive add-auth"),
		bash("post-tool-use-bash-subagent.json", "toolu_e", "echo hello"),
	}
	for _, b := range bodies {
		assertHookBody(t, it.post("/v1/hooks/claude-code", b, nil), "{}")
	}
	evs := it.logs(t)[stageWireSession]

	type want struct {
		kind  event.Kind
		stage string
	}
	wants := []want{
		{event.KindSessionStart, ""},
		{event.KindNote, ""}, {event.KindStageEnter, "apply"}, // skill expansion, then its transition
		{event.KindToolPre, ""}, {event.KindStageEnter, "verify"},
		{event.KindToolPre, ""}, {event.KindStageEnter, "archive"},
		{event.KindToolPost, ""}, {event.KindStageExit, "archive"},
		{event.KindToolPost, ""},
	}
	if len(evs) != len(wants) {
		var ks []string
		for _, e := range evs {
			ks = append(ks, string(e.Kind))
		}
		t.Fatalf("log has %d events %v, want %d", len(evs), ks, len(wants))
	}
	for i, w := range wants {
		e := evs[i]
		if e.Kind != w.kind || (w.stage != "" && (e.Stage == nil || e.Stage.ID != w.stage)) {
			t.Fatalf("event %d is %s %+v, want %s %s", i, e.Kind, e.Stage, w.kind, w.stage)
		}
		if i > 0 && e.ID <= evs[i-1].ID {
			t.Errorf("event %d id %s does not follow %s", i, e.ID, evs[i-1].ID)
		}
		if w.stage == "" {
			continue
		}
		p := stagePayload(t, e)
		trigger := evs[i-1]
		if e.ChangeID != "add-auth" || p.TriggerID != trigger.ID {
			t.Errorf("event %d change %q trigger %q, want add-auth after %s", i, e.ChangeID, p.TriggerID, trigger.ID)
		}
		wantSource := stage.SourceBash
		if i == 2 {
			wantSource = stage.SourceSkill
		}
		if p.Source != wantSource || p.Signal == "" {
			t.Errorf("event %d source %q signal %q, want %s", i, p.Source, p.Signal, wantSource)
		}
		if e.Agent.ID != trigger.Agent.ID {
			t.Errorf("event %d agent %q, trigger agent %q", i, e.Agent.ID, trigger.Agent.ID)
		}
	}
	if reqs := det.Requests().Take(); len(reqs) != 1 || reqs[0].SessionID != stageWireSession {
		t.Errorf("requests %+v, want one for the session", reqs)
	}
}

// Without a detector the pipeline derives nothing and StageRequests is nil.
func TestIngestWithoutStageDetector(t *testing.T) {
	it := newIngestT(t, nil)
	if it.in.StageRequests() != nil {
		t.Error("StageRequests not nil without a detector")
	}
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "user-prompt-expansion.json", func(m map[string]any) {
		m["command_name"] = "openspec-apply-change"
	}), nil), "{}")
	for _, e := range it.logs(t)[stageWireSession] {
		if e.Kind == event.KindStageEnter || e.Kind == event.KindStageExit {
			t.Errorf("stage event %s without a detector", e.Kind)
		}
	}
}

// A detector that cannot derive anything (a hostile agent id fails Validate)
// leaves the trigger event in the log, and the hook still answers {}.
func TestStageDetectorFailureKeepsTrigger(t *testing.T) {
	det := hermeticStage(t)
	it := newIngestT(t, func(o *IngestOptions) { o.Stage = det })
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "pre-tool-use-bash-subagent.json", func(m map[string]any) {
		m["agent_id"] = "bad id with spaces"
		m["tool_input"] = map[string]any{"command": "openspec archive x-y"}
	}), nil), "{}")
	evs := it.logs(t)[stageWireSession]
	for _, e := range evs {
		if e.Kind == event.KindStageEnter {
			t.Errorf("stage event derived from an invalid trigger: %+v", e)
		}
	}
}

// SEC-06 (stage 5 round 2): the envelope change_id is never masked, so an id
// copied from a skill argument or a command must not reach the log when the
// redactor would mask it. Both probe shapes go through the real route with
// the default config (capture on); no detector option is set by the test,
// NewIngest wires the redactor's test itself.
func TestStageChangeIDNeverCarriesSecret(t *testing.T) {
	// Built at run time so no source line holds a secret-shaped literal
	// (repository rule for redaction tests).
	dapi := "dapi" + strings.Repeat("0123456789abcdef", 2)
	slack := strings.Join([]string{"xoxb", "1234567890", "1234567890", strings.Repeat("abcdefgh", 2)}, "-")
	det := hermeticStage(t)
	it := newIngestT(t, func(o *IngestOptions) { o.Stage = det })
	bodies := [][]byte{
		inSession(t, "session-start.json", nil),
		inSession(t, "pre-tool-use-bash-subagent.json", func(m map[string]any) {
			m["tool_use_id"] = "toolu_sec1"
			m["tool_input"] = map[string]any{"command": "openspec validate " + dapi}
		}),
		inSession(t, "user-prompt-expansion.json", func(m map[string]any) {
			m["command_name"], m["command_args"] = "openspec-explore", slack+" why does this fail"
		}),
		inSession(t, "pre-tool-use-bash-subagent.json", func(m map[string]any) {
			m["tool_use_id"] = "toolu_ok"
			m["tool_input"] = map[string]any{"command": "openspec validate add-auth"}
		}),
	}
	for _, b := range bodies {
		assertHookBody(t, it.post("/v1/hooks/claude-code", b, nil), "{}")
	}
	var enters, ok int
	for _, e := range it.logs(t)[stageWireSession] {
		raw, _ := json.Marshal(e)
		if strings.Contains(string(raw), dapi) || strings.Contains(string(raw), slack) {
			t.Errorf("secret reached the log: %s", raw)
		}
		if e.Kind == event.KindStageEnter {
			enters++
			if e.ChangeID == "add-auth" {
				ok++
			} else if e.ChangeID != "" {
				t.Errorf("stage.enter change_id %q", e.ChangeID)
			}
		}
	}
	if enters != 3 || ok != 1 {
		t.Errorf("stage.enter events %d (add-auth %d), want 3 and 1", enters, ok)
	}
	for _, r := range det.Requests().Take() {
		for _, id := range r.ChangeIDs {
			if id != "add-auth" {
				t.Errorf("request names %q", id)
			}
		}
	}
}
