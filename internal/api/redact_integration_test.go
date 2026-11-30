package api

// Integration of the Claude Code adapter, secret redaction, and the event
// store, as add-hook-ingest will compose them in the pipeline goroutine
// (normalize, redact, append). It lives in internal/api because only the
// composition root may import both internal/adapter and the event-only
// packages (internal/archtest). Secrets are built at run time; see
// testdata/redact/README.md.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/redact"
	"github.com/santekno/specwave/internal/store"
)

const (
	redactFixtures = "../../testdata/redact/claude-code"
	hookFixtures   = "../../testdata/hooks/claude-code"
	redactSession  = "00000000-0000-4000-8000-0000000000a1"
)

var redactKey = []byte("specwave-test-hmac-key-not-secret")

// fakeFill returns n deterministic bytes from alphabet.
func fakeFill(alphabet string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteByte(alphabet[(i*11+5)%len(alphabet)])
	}
	return b.String()
}

// fakeSecrets are the placeholder values, built so that no source file
// holds a secret-shaped literal.
func fakeSecrets() map[string]string {
	const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	body := fakeFill(alnum+"+/", 70) + "\n" + fakeFill(alnum+"+/", 70) + "\n" + fakeFill(alnum, 24) + "==\n"
	return map[string]string{
		"ANTHROPIC_KEY": "sk-" + "ant-api03-" + fakeFill(alnum+"-_", 90) + "AA",
		"OPENAI_KEY":    "sk-" + "proj-" + fakeFill(alnum+"-_", 48),
		"GITHUB_TOKEN":  "gh" + "p_" + fakeFill(alnum, 36),
		"AWS_KEY_ID":    "AK" + "IA" + fakeFill("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", 16),
		"SLACK_TOKEN":   "xo" + "xb-" + fakeFill("0123456789", 12) + "-" + fakeFill(alnum, 24),
		"BEARER":        fakeFill(alnum+"._-", 48),
		"URL_PASSWORD":  "Pw" + fakeFill(alnum, 18),
		"DB_PASSWORD":   "db" + fakeFill(alnum, 22),
		"PRIVATE_KEY":   "-----" + "BEGIN OPENSSH PRIVATE KEY-----\n" + body + "-----END OPENSSH PRIVATE KEY-----",
	}
}

// fixturePayload reads a redaction fixture and fills its placeholders,
// JSON-escaped.
func fixturePayload(t *testing.T, path string, secrets map[string]string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for name, v := range secrets {
		q, _ := json.Marshal(v)
		s = strings.ReplaceAll(s, "{{"+name+"}}", string(q[1:len(q)-1]))
	}
	if strings.Contains(s, "{{") {
		t.Fatalf("%s: unknown placeholder left: %s", path, s)
	}
	if !json.Valid([]byte(s)) {
		t.Fatalf("%s: not JSON after substitution", path)
	}
	return []byte(s)
}

// fragments are pieces of each secret that must not appear in the log: the
// whole value and its tail (so a partly masked value also fails), and each
// line of a multi-line one.
func fragments(secrets map[string]string) map[string]string {
	out := map[string]string{}
	for name, v := range secrets {
		for i, line := range strings.Split(v, "\n") {
			if len(line) < 12 || strings.HasPrefix(line, "-----") {
				continue
			}
			out[name+"/line"+string(rune('0'+i))] = line
			out[name+"/tail"+string(rune('0'+i))] = line[len(line)-10:]
		}
	}
	return out
}

type pipelineRun struct {
	log    []byte        // events.jsonl
	events []event.Event // as appended
	spans  int
}

// runPipeline normalizes, redacts, and appends every redaction fixture.
func runPipeline(t *testing.T, capture bool, secrets map[string]string) pipelineRun {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sess, _, err := st.OpenSession(redactSession)
	if err != nil {
		t.Fatal(err)
	}
	a := claudecode.New(claudecode.Options{CaptureContent: capture, HashKey: redactKey})
	r := redact.New(redact.Options{HashKey: redactKey})
	paths, err := filepath.Glob(filepath.Join(redactFixtures, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	var run pipelineRun
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	for _, p := range paths {
		evs, err := a.Normalize(fixturePayload(t, p, secrets), adapter.Meta{Now: now, HarnessVersion: "2.1.332"})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range evs {
			out, res := r.Event(e)
			if res.Failed {
				t.Errorf("%s: redaction failed", filepath.Base(p))
			}
			if err := out.Validate(); err != nil {
				t.Errorf("%s: %v", filepath.Base(p), err)
			}
			if err := sess.Append(out); err != nil {
				t.Fatalf("%s: append: %v", filepath.Base(p), err)
			}
			run.events = append(run.events, out)
			run.spans += res.Spans
		}
	}
	if err := sess.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	run.log, err = os.ReadFile(filepath.Join(dir, "sessions", redactSession, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func payloadMap(t *testing.T, e event.Event) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.Payload, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func findEvent(t *testing.T, evs []event.Event, kind event.Kind, key, val string) event.Event {
	t.Helper()
	for _, e := range evs {
		if e.Kind == kind && (key == "" || payloadMap(t, e)[key] == val) {
			return e
		}
	}
	t.Fatalf("no %s event with %s=%q", kind, key, val)
	return event.Event{}
}

// TestRedactionPipeline is the spec scenario "Grep the log": with capture
// on and off, no fixture secret reaches events.jsonl (SEC-06), and the
// scenarios "API key in a tool command", "Private key in tool output",
// "Count shown" and "Capture off" hold for the stored events.
func TestRedactionPipeline(t *testing.T) {
	secrets := fakeSecrets()
	for _, capture := range []bool{true, false} {
		name := map[bool]string{true: "capture on", false: "capture off"}[capture]
		t.Run(name, func(t *testing.T) {
			run := runPipeline(t, capture, secrets)
			for what, frag := range fragments(secrets) {
				if bytes.Contains(run.log, []byte(frag)) {
					t.Errorf("events.jsonl contains secret %s", what)
				}
				q, _ := json.Marshal(frag)
				if bytes.Contains(run.log, q[1:len(q)-1]) {
					t.Errorf("events.jsonl contains secret %s (JSON-escaped)", what)
				}
			}
			if bytes.Contains(run.log, []byte("PRIVATE KEY")) {
				t.Error("events.jsonl contains a private key header")
			}
			if capture {
				checkCaptureOn(t, run)
			} else {
				checkCaptureOff(t, run)
			}
		})
	}
}

func checkCaptureOn(t *testing.T, run pipelineRun) {
	if run.spans == 0 {
		t.Fatal("nothing masked")
	}
	// API key in a tool command.
	pre := payloadMap(t, findEvent(t, run.events, event.KindToolPre, "call_id", "toolu_synthetic_01"))
	cmd := pre["input"].(map[string]any)["command"].(string)
	want := `export ANTHROPIC_API_KEY=[redacted] && curl -H "Authorization: Bearer [redacted]" https://[redacted]@example.com/api`
	if cmd != want {
		t.Errorf("tool.pre command\n got %q\nwant %q", strings.ReplaceAll(cmd, redact.Mask, "<M>"), strings.ReplaceAll(want, redact.Mask, "<M>"))
	}
	// The adapter cuts the summary at 200 characters, inside the bearer
	// token; the cut token is still masked (end-of-text rule).
	if sum := pre["summary"].(string); sum != `export ANTHROPIC_API_KEY=[redacted] && curl -H "Authorization: Bearer [redacted]` {
		t.Errorf("summary %q", strings.ReplaceAll(sum, redact.Mask, "<M>"))
	}
	if pre[event.PayloadRedacted] != 5.0 { // three in input.command, two in the cut summary
		t.Errorf("tool.pre redacted = %v", pre[event.PayloadRedacted])
	}
	// Private key in tool output: the whole block is one mask.
	post := payloadMap(t, findEvent(t, run.events, event.KindToolPost, "call_id", "toolu_synthetic_02"))
	stdout := post["output"].(map[string]any)["stdout"].(string)
	if stdout != "[redacted]\nDB_PASSWORD=[redacted]\nAWS_ACCESS_KEY_ID=[redacted]\nLOG_LEVEL=debug" {
		t.Errorf("stdout %q", stdout)
	}
	// Escaped JSON shown as text (stage 3 F1): `cat` of a JSON file puts
	// keys right after \n, \t and \u000a escapes, and one after a digit.
	cat := payloadMap(t, findEvent(t, run.events, event.KindToolPost, "call_id", "toolu_synthetic_05"))
	catOut := cat["output"].(map[string]any)["stdout"].(string)
	wantCat := `{"deploy":{"github":"first\n[redacted]","openai":"see\t[redacted]","slack":"\u000a[redacted]","aws":"id 0[redacted]"}}` + "\n"
	if catOut != wantCat || cat[event.PayloadRedacted] != 4.0 {
		t.Errorf("cat stdout %q (redacted %v)", strings.ReplaceAll(catOut, redact.Mask, "<M>"), cat[event.PayloadRedacted])
	}
	// Secret-like names that end in a holder word (stage 5 F7, SEC-06), and
	// a colon value with blanks (S5).
	hold := payloadMap(t, findEvent(t, run.events, event.KindToolPost, "call_id", "toolu_synthetic_07"))
	holdOut := hold["output"].(map[string]any)["stdout"].(string)
	wantHold := "DEBUG=1\nSECRET_KEY=[redacted]\npassword: [redacted]\nmodule.exports = { secretKey: '[redacted]' }\n"
	if holdOut != wantHold {
		t.Errorf("holder-name stdout %q", strings.ReplaceAll(holdOut, redact.Mask, "<M>"))
	}
	if cmd := hold["input"].(map[string]any)["command"]; cmd != "deploy --secret-key [redacted] && cat ."+"env config.js" {
		t.Errorf("holder-name command %q", cmd)
	}
	// Count shown: two secrets in one prompt.
	note := payloadMap(t, findEvent(t, run.events, event.KindNote, "type", claudecode.NoteUserPrompt))
	if note[event.PayloadRedacted] != 2.0 || note["prompt"] != "Deploy with GITHUB_TOKEN=[redacted] and the AWS key id [redacted], then report." {
		t.Errorf("user prompt %v", note)
	}
	if note["prompt_hash"] == "" || note["prompt_len"] == nil {
		t.Error("prompt hash and length lost")
	}
	// Approval request command and the unknown event's raw body.
	req := payloadMap(t, findEvent(t, run.events, event.KindApprovalRequest, "", ""))
	if req["command"] != "psql postgres://[redacted]@db.internal/app -c 'select 1'" {
		t.Errorf("approval command %q", req["command"])
	}
	unk := payloadMap(t, findEvent(t, run.events, event.KindNote, "type", claudecode.NoteUnknownEvent))
	extra := unk["raw"].(map[string]any)["extra"].(map[string]any)
	if extra["api_key"] != redact.Mask || extra["note"] != "Slack [redacted]" {
		t.Errorf("unknown event raw %v", extra)
	}
}

// checkCaptureOff is the spec scenario "Capture off": no content key holds
// text, hashes and lengths remain, and the Agent call still links parent
// and child by call id, child id and prompt hash.
func checkCaptureOff(t *testing.T, run pipelineRun) {
	content := map[string]bool{}
	for _, k := range event.ContentKeys() {
		content[k] = true
	}
	for _, e := range run.events {
		for k := range payloadMap(t, e) {
			if content[k] {
				t.Errorf("%s: content key %q stored with capture off", e.Kind, k)
			}
		}
	}
	pre := payloadMap(t, findEvent(t, run.events, event.KindToolPre, "call_id", "toolu_synthetic_04"))
	post := payloadMap(t, findEvent(t, run.events, event.KindToolPost, "call_id", "toolu_synthetic_04"))
	spawn := findEvent(t, run.events, event.KindAgentSpawn, "", "")
	if pre["prompt_hash"] == nil || pre["prompt_len"] == nil || pre["child_type"] != "rotator" {
		t.Errorf("tool.pre Agent lost correlation keys: %v", pre)
	}
	if post["child_id"] != spawn.Agent.ID || spawn.Agent.ID != "a0000000000000a01" {
		t.Errorf("tool.post child_id %v, agent.spawn %q", post["child_id"], spawn.Agent.ID)
	}
	if pre["summary"] != "Agent" {
		t.Errorf("summary %q, want the tool name", pre["summary"])
	}
}

// TestRedactionRecordedFixtures: redaction leaves every recorded Claude Code
// payload (no secrets) as it was, so it does not over-mask real traffic.
func TestRedactionRecordedFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(hookFixtures, "*", "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no recorded fixtures: %v", err)
	}
	a := claudecode.New(claudecode.Options{CaptureContent: true, HashKey: redactKey})
	r := redact.New(redact.Options{HashKey: redactKey})
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		evs, _ := a.Normalize(raw, adapter.Meta{Now: time.Unix(0, 0)})
		for _, e := range evs {
			out, res := r.Event(e)
			if res.Spans != 0 || res.Failed || !bytes.Equal(out.Payload, e.Payload) {
				t.Errorf("%s: %s changed (%d spans): %s", filepath.Base(p), e.Kind, res.Spans, out.Payload)
			}
		}
	}
}

// TestRedactionChildType is stage 3 F4 through the adapter: a provider key
// written as the subagent_type of an Agent call is stored as [redacted] in
// child_type with capture on and off, while the harness-generated cwd,
// transcript_path, and child_id are kept verbatim.
func TestRedactionChildType(t *testing.T) {
	tok := fakeSecrets()["GITHUB_TOKEN"]
	cwd := "/workspace/sk-learn-experiments-for-thesis-2026"
	hook := func(event string, extra map[string]any) []byte {
		m := map[string]any{
			"session_id": redactSession, "transcript_path": cwd + "/.claude/" + redactSession + ".jsonl", "cwd": cwd,
			"permission_mode": "default", "hook_event_name": event, "tool_name": "Agent", "tool_use_id": "toolu_synthetic_06",
			"tool_input": map[string]any{"description": "rotate", "prompt": "Rotate the keys.", "subagent_type": tok},
		}
		for k, v := range extra {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return b
	}
	for _, capture := range []bool{true, false} {
		a := claudecode.New(claudecode.Options{CaptureContent: capture, HashKey: redactKey})
		r := redact.New(redact.Options{HashKey: redactKey})
		for _, body := range [][]byte{
			hook("PreToolUse", nil),
			hook("PostToolUse", map[string]any{"tool_response": map[string]any{"agentId": "sk-learn-experiments-for-thesis", "status": "completed"}}),
		} {
			evs, err := a.Normalize(body, adapter.Meta{Now: time.Unix(1, 0), HarnessVersion: "2.1.332"})
			if err != nil || len(evs) == 0 {
				t.Fatalf("normalize: %v", err)
			}
			out, res := r.Event(evs[0])
			p := payloadMap(t, out)
			if res.Failed || p["child_type"] != redact.Mask || strings.Contains(string(out.Payload), tok) {
				t.Errorf("capture %v %s: child_type %v", capture, out.Kind, p["child_type"])
			}
			if p["cwd"] != nil && p["cwd"] != cwd {
				t.Errorf("capture %v %s: cwd changed: %v", capture, out.Kind, p["cwd"])
			}
			if out.Kind == event.KindToolPost && p["child_id"] != "sk-learn-experiments-for-thesis" {
				t.Errorf("capture %v: child_id changed: %v", capture, p["child_id"])
			}
		}
	}
}

// TestRedactionExemptPaths_SEC06 completes TestRedactionChildType on the
// events that carry cwd and transcript_path (session.start, session.end,
// agent.spawn, agent.stop): through the adapter, capture on and off, both
// stay verbatim although the path holds a word that a rule would mask.
func TestRedactionExemptPaths_SEC06(t *testing.T) {
	cwd := "/workspace/sk-learn-experiments-for-thesis-2026"
	if out, n := redact.Text(cwd); n == 0 || out == cwd {
		t.Fatal("the probe path triggers no rule; the check would prove nothing")
	}
	tp := cwd + "/.claude/projects/x/" + redactSession + ".jsonl"
	agentTP := cwd + "/.claude/projects/x/" + redactSession + "/subagents/agent-a0000000000000a07.jsonl"
	body := func(name string, extra map[string]any) []byte {
		m := map[string]any{"session_id": redactSession, "transcript_path": tp, "cwd": cwd, "permission_mode": "default", "hook_event_name": name}
		for k, v := range extra {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return b
	}
	bodies := [][]byte{
		body("SessionStart", map[string]any{"source": "startup", "model": "claude-opus"}),
		body("SessionEnd", map[string]any{"reason": "other"}),
		body("SubagentStart", map[string]any{"agent_id": "a0000000000000a07", "agent_type": "general-purpose"}),
		body("SubagentStop", map[string]any{"agent_id": "a0000000000000a07", "agent_type": "general-purpose",
			"agent_transcript_path": agentTP, "stop_hook_active": false, "last_assistant_message": "done"}),
	}
	seen := map[string]int{}
	for _, capture := range []bool{true, false} {
		a := claudecode.New(claudecode.Options{CaptureContent: capture, HashKey: redactKey})
		r := redact.New(redact.Options{HashKey: redactKey})
		for _, b := range bodies {
			evs, err := a.Normalize(b, adapter.Meta{Now: time.Unix(1, 0), HarnessVersion: "2.1.332"})
			if err != nil || len(evs) == 0 {
				t.Fatalf("normalize: %v", err)
			}
			for _, e := range evs {
				out, res := r.Event(e)
				in, got := payloadMap(t, e), payloadMap(t, out)
				for _, k := range []string{"cwd", "transcript_path"} {
					if v, ok := in[k]; ok {
						seen[k]++
						if res.Failed || got[k] != v {
							t.Errorf("capture %v %s: %s changed to %v", capture, e.Kind, k, got[k])
						}
					}
				}
			}
		}
	}
	if seen["cwd"] < 4 || seen["transcript_path"] < 4 {
		t.Errorf("too few events carried the exempt keys: %v", seen)
	}
}

// TestRedactionSummaryCut_SEC06 is stage 5 round 5 security item 1: the
// adapter's 200-character summary cuts a Bash command inside the quoted
// value of an auth parameter (-H 'Authorization: Token token="…"'); the
// cut value still masks, in the summary and in input.command.
func TestRedactionSummaryCut_SEC06(t *testing.T) {
	cred := "Mx" + strings.Repeat("9kQ2", 10)
	prefix := `curl -sS -X GET "https://api.internal.example.com/v2/organizations/acme/projects?limit=100&page=2" -H 'Authorization: Token token="`
	for _, into := range []int{1, 15, 40} { // bytes of the credential inside the summary
		pad := strings.Repeat("x", 200-len(prefix)-into)
		cmd := strings.Replace(prefix, "page=2", "page=2&q="+pad, 1) + cred + `"' -H "Accept: application/json"`
		body, _ := json.Marshal(map[string]any{
			"session_id": redactSession, "transcript_path": "/w/.claude/projects/w/" + redactSession + ".jsonl", "cwd": "/w",
			"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_use_id": "toolu_cut", "tool_input": map[string]any{"command": cmd},
		})
		a := claudecode.New(claudecode.Options{CaptureContent: true, HashKey: redactKey})
		r := redact.New(redact.Options{HashKey: redactKey})
		evs, err := a.Normalize(body, adapter.Meta{Now: time.Unix(1, 0), HarnessVersion: "2.1.332"})
		if err != nil || len(evs) != 1 {
			t.Fatalf("normalize: %v (%d events)", err, len(evs))
		}
		out, res := r.Event(evs[0])
		p := payloadMap(t, out)
		sum, _ := p["summary"].(string)
		if !strings.Contains(sum, "Token [redacted]") {
			t.Errorf("into=%d: summary %q", into, sum)
		}
		enc, _ := json.Marshal(out)
		if res.Failed || bytes.Contains(enc, []byte(cred[:min(into, 12)])) && into >= 4 {
			t.Errorf("into=%d: credential fragment stored: %s", into, out.Payload)
		}
	}
}
