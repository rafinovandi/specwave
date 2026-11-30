package api

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/enrich/correlate"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/redact"
)

// add-parent-correlation task 3.4: the correlator is wired into the ingest
// pipeline. A recorded Agent pre → SubagentStart → SubagentStop → post
// sequence posted as hooks gives, in the log, an agent.spawn with a parent,
// a msg.brief after it and a msg.report after the call's result; derived
// events name a logged cause in raw_ref, ids increase along the log, and the
// folded state holds the explicit link. With capture off the messages carry
// no text, only its hash; with capture on the report text is the child's
// last message.
func TestHookCorrelation(t *testing.T) {
	const sid = "00000000-0000-4000-8000-000000000001"
	const child = "a66ac15846127ede3"
	seq := []string{"session-start.json", "pre-tool-use-agent.json", "subagent-start.json",
		"subagent-stop.json", "post-tool-use-agent.json"}
	for _, capture := range []bool{false, true} {
		t.Run(map[bool]string{false: "capture off", true: "capture on"}[capture], func(t *testing.T) {
			it := newIngestT(t, func(o *IngestOptions) {
				cfg := config.Default()
				cfg.Store.CaptureContent = capture
				o.Config = cfg
			})
			for _, name := range seq {
				assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, name), nil), "{}")
			}
			evs := it.logs(t)[sid]
			want := []event.Kind{event.KindSessionStart, event.KindToolPre, event.KindAgentSpawn, event.KindMsgBrief,
				event.KindAgentStop, event.KindToolPost, event.KindMsgReport}
			if len(evs) != len(want) {
				t.Fatalf("log has %d events (%v), want %v", len(evs), kindsOf(evs), want)
			}
			ids := map[string]bool{}
			for i, e := range evs {
				if e.Kind != want[i] {
					t.Errorf("event %d kind %s, want %s", i, e.Kind, want[i])
				}
				if i > 0 && e.ID <= evs[i-1].ID {
					t.Errorf("ids not increasing at %d", i)
				}
				if err := e.Validate(); err != nil {
					t.Errorf("event %d: %v", i, err)
				}
				ids[e.ID] = true
			}

			spawn, brief, report := evs[2], evs[3], evs[6]
			if spawn.Agent.ID != child || spawn.Agent.ParentID != event.MainAgentID || spawn.Agent.ParentSource != event.ParentInferred {
				t.Errorf("agent.spawn agent %+v, want %s under main, inferred (type order on 2.1.332)", spawn.Agent, child)
			}
			for _, d := range []event.Event{brief, report} {
				cause := strings.TrimPrefix(d.RawRef, correlate.DerivedRefPrefix)
				if cause == d.RawRef || !ids[cause] || cause >= d.ID {
					t.Errorf("%s raw_ref %q does not name an earlier logged event", d.Kind, d.RawRef)
				}
				if d.Agent.ID != child || d.SessionID != sid {
					t.Errorf("%s agent %q session %q", d.Kind, d.Agent.ID, d.SessionID)
				}
			}
			if brief.RawRef != correlate.DerivedRefPrefix+spawn.ID || report.RawRef != correlate.DerivedRefPrefix+evs[5].ID {
				t.Errorf("raw_ref brief %q report %q, want the spawn and the tool.post", brief.RawRef, report.RawRef)
			}
			if report.Agent.ParentID != event.MainAgentID || report.Agent.ParentSource != event.ParentExplicit {
				t.Errorf("msg.report agent %+v, want parent main, explicit (from the result's child id)", report.Agent)
			}
			bp, rp := payloadMap(t, brief), payloadMap(t, report)
			if bp["from"] != event.MainAgentID || bp["to"] != child || rp["from"] != child || rp["to"] != event.MainAgentID {
				t.Errorf("brief %v report %v: wrong from/to", bp, rp)
			}
			for _, p := range []map[string]any{bp, rp} {
				_, hasText := p["text"]
				_, hasHash := p["text_hash"]
				if capture != hasText || (!capture && !hasHash) {
					t.Errorf("capture %v: payload %v", capture, p)
				}
			}
			if capture {
				stop := payloadMap(t, evs[4])
				if rp["text"] != stop["text"] || rp["text"] == "" {
					t.Errorf("report text %q, want the child's last message %q", rp["text"], stop["text"])
				}
			}

			st := project.Fold(evs)
			a, ok := st.Agents[child]
			if !ok || a.ParentID != event.MainAgentID || a.ParentSource != event.ParentExplicit {
				t.Errorf("projected agent %+v, want parent main, explicit", a)
			}
			if len(st.Messages) != 2 || st.Messages[0].Kind != string(event.KindMsgBrief) || st.Messages[1].Kind != string(event.KindMsgReport) {
				b, _ := json.Marshal(st.Messages)
				t.Errorf("projected messages %s, want brief then report", b)
			}
		})
	}
}

// add-parent-correlation, SEC-06: the correlator copies the spawn prompt into
// msg.brief and the child's last message into msg.report. Those derived
// events pass the pipeline's redaction stage like the events they came from,
// so a secret in an Agent prompt or in a sub-agent's last message never
// reaches events.jsonl through them. Capture on, the only mode that keeps
// text.
func TestHookCorrelationRedacted_SEC06(t *testing.T) {
	const sid = "00000000-0000-4000-8000-000000000001"
	it := newIngestT(t, func(o *IngestOptions) {
		cfg := config.Default()
		cfg.Store.CaptureContent = true
		o.Config = cfg
	})
	secretLine := "export ANTHROPIC_API_KEY=" + fakeSecret
	edited := func(name string, set func(m map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal(fixture(t, name), &m); err != nil {
			t.Fatal(err)
		}
		set(m)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	bodies := [][]byte{
		fixture(t, "session-start.json"),
		edited("pre-tool-use-agent.json", func(m map[string]any) {
			m["tool_input"].(map[string]any)["prompt"] = "Deploy with " + secretLine + " and report."
		}),
		fixture(t, "subagent-start.json"),
		edited("subagent-stop.json", func(m map[string]any) {
			m["last_assistant_message"] = "Deployed with " + secretLine + " as asked."
		}),
		fixture(t, "post-tool-use-agent.json"),
	}
	for _, b := range bodies {
		assertHookBody(t, it.post("/v1/hooks/claude-code", b, nil), "{}")
	}
	evs := it.logs(t)[sid] // closes the ingest, so the log is complete
	raw, err := os.ReadFile(filepath.Join(it.dir, "sessions", sid, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(fakeSecret)) {
		t.Error("SEC-06: events.jsonl holds the secret")
	}
	found := map[event.Kind]bool{}
	for _, e := range evs {
		if e.Kind != event.KindMsgBrief && e.Kind != event.KindMsgReport {
			continue
		}
		found[e.Kind] = true
		p := payloadMap(t, e)
		text, _ := p["text"].(string)
		if !strings.Contains(text, redact.Mask) || strings.Contains(text, fakeSecret) {
			t.Errorf("SEC-06: %s text %q, want the secret masked", e.Kind, strings.ReplaceAll(text, fakeSecret, "<SECRET>"))
		}
		if n, _ := p[event.PayloadRedacted].(float64); n < 1 {
			t.Errorf("SEC-06: %s payload %s=%v, want the mask counted", e.Kind, event.PayloadRedacted, p[event.PayloadRedacted])
		}
	}
	if !found[event.KindMsgBrief] || !found[event.KindMsgReport] {
		t.Fatalf("log kinds %v, want a msg.brief and a msg.report", kindsOf(evs))
	}
}

func kindsOf(evs []event.Event) []event.Kind {
	out := make([]event.Kind, len(evs))
	for i, e := range evs {
		out[i] = e.Kind
	}
	return out
}
