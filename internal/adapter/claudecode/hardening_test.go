package claudecode

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

// Fix 5: hashes are HMAC-SHA-256 under the per-store key; without a key the
// adapter writes no hash at all.
func TestHashKey(t *testing.T) {
	raw := readFixture(t, "pre-tool-use-agent.json")
	const prompt = "Run `echo alpha-1`, then `echo alpha-2`, with Bash, one call at a time, then report."
	plain := sha256.Sum256([]byte(prompt))

	p := payloadOf(t, mustNormalize(t, newTest(false), raw, meta)[0])
	if p["prompt_hash"] != testMAC(prompt) || p["prompt_hash"] == hex.EncodeToString(plain[:]) {
		t.Errorf("prompt_hash = %v, want the HMAC, never plain SHA-256", p["prompt_hash"])
	}

	const otherKey = "another-store-key-of-32-bytes-ok"
	key := []byte(otherKey)
	other := New(Options{HashKey: key})
	key[0] = 'X' // New copies the key
	q := payloadOf(t, mustNormalize(t, other, raw, meta)[0])
	if q["prompt_hash"] == p["prompt_hash"] || q["prompt_hash"] != hmacHex([]byte(otherKey), prompt) {
		t.Errorf("other key: prompt_hash = %v", q["prompt_hash"])
	}

	// A key shorter than MinHashKey counts as no key (fail closed).
	for _, k := range [][]byte{[]byte("short"), make([]byte, MinHashKey-1)} {
		e := mustNormalize(t, New(Options{HashKey: k}), raw, meta)[0]
		if strings.Contains(string(e.Payload), "_hash") || e.RawRef != "hook:PreToolUse" {
			t.Errorf("%d-byte key used: %s %q", len(k), e.Payload, e.RawRef)
		}
	}
	if e := mustNormalize(t, New(Options{HashKey: make([]byte, MinHashKey)}), raw, meta)[0]; !strings.Contains(string(e.Payload), "prompt_hash") {
		t.Errorf("%d-byte key ignored", MinHashKey)
	}

	// No key: fail closed, every mode, every fixture.
	for _, capture := range []bool{true, false} {
		a := New(Options{CaptureContent: capture})
		for _, f := range versionFixtures(t) {
			for _, e := range mustNormalize(t, a, f.data, metaFor(f)) {
				out := encode(t, []event.Event{e})
				if strings.Contains(out, `_hash"`) {
					t.Errorf("%s: hash without a key: %s", f.name, out)
				}
				if strings.Contains(e.RawRef, "#") {
					t.Errorf("%s: raw_ref %q has a digest without a key", f.name, e.RawRef)
				}
			}
		}
		e := mustNormalize(t, a, raw, meta)[0]
		if payloadOf(t, e)["prompt_len"] != float64(len(prompt)) || e.RawRef != "hook:PreToolUse" {
			t.Errorf("no key: %v %q", payloadOf(t, e), e.RawRef)
		}
	}
	for _, s := range []string{"", "{", "[]"} {
		e := mustNormalize(t, New(Options{}), []byte(s), meta)[0]
		if p := payloadOf(t, e); p["raw_hash"] != nil || p["raw_len"] != float64(len(s)) {
			t.Errorf("decode error without key: %v", p)
		}
	}
}

// Round 2 nits: child_type must be identifier-shaped; an unknown event's
// key names are kept with capture off only when identifier-shaped.
func TestIdentifierShapedMetadata(t *testing.T) {
	pre := withFields(t, readFixture(t, "pre-tool-use-agent.json"), map[string]any{"tool_input": map[string]any{"prompt": "p", "subagent_type": "my secret type!"}})
	for _, capture := range []bool{true, false} {
		if p := payloadOf(t, mustNormalize(t, newTest(capture), pre, meta)[0]); p["child_type"] != nil {
			t.Errorf("capture %v kept child_type %v", capture, p["child_type"])
		}
	}
	raw := []byte(`{"session_id":"s1","hook_event_name":"Future","ok_key":1,"password is hunter2":2,"../x":3}`)
	p := payloadOf(t, mustNormalize(t, newTest(false), raw, meta)[0])
	if want := []any{"hook_event_name", "ok_key", "session_id"}; !reflect.DeepEqual(p["keys"], want) || p["keys_omitted"] != float64(2) {
		t.Errorf("keys = %v, keys_omitted = %v", p["keys"], p["keys_omitted"])
	}
	if strings.Contains(encode(t, mustNormalize(t, newTest(false), raw, meta)), "hunter2") {
		t.Error("key name leaked")
	}
}

// Round 2 nit: seeded leak case. Secrets placed inside <status>,
// <tool-use-id> and <task-id> of a notification never reach the output with
// capture off.
func TestTaskNotificationSecretsCaptureOff(t *testing.T) {
	const secret = "sk live SECRET/42+tok"
	raw := []byte(`{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":` +
		q("<task-notification><task-id>"+secret+"</task-id><tool-use-id>"+secret+"</tool-use-id><status>"+secret+"</status><summary>"+secret+"</summary><result>"+secret+"</result></task-notification>") + `}`)
	out := encode(t, mustNormalize(t, newTest(false), raw, meta))
	for _, part := range []string{secret, "SECRET", "sk live"} {
		if strings.Contains(out, part) {
			t.Errorf("%q leaked: %s", part, out)
		}
	}
	checkNoLeak(t, raw, meta)
}

func hmacHex(key []byte, s string) string {
	a := New(Options{HashKey: key})
	return a.mac([]byte(s))
}

// worstCases are bodies under the 1 MiB hook limit that would encode far
// above it without the content caps.
func worstCases() map[string][]byte {
	lt := strings.Repeat("<", 1<<20-512)
	ctl := strings.Repeat("\u0001", (1<<20-512)/6)
	j := func(v map[string]any) []byte { b, _ := json.Marshal(v); return b }
	base := func(ev string, kv map[string]any) []byte {
		m := map[string]any{"session_id": "s1", "hook_event_name": ev}
		for k, v := range kv {
			m[k] = v
		}
		return j(m)
	}
	// json.Marshal escapes '<', so build the '<' bodies literally.
	literal := func(prefix, suffix string) []byte { return []byte(prefix + lt + suffix) }
	return map[string][]byte{
		"tool output":        literal(`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"t","tool_response":{"stdout":"`, `"}}`),
		"tool input":         literal(`{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"content":"`, `"}}`),
		"agent prompt":       literal(`{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Agent","tool_input":{"prompt":"`, `"}}`),
		"user prompt":        literal(`{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":"`, `"}`),
		"permission command": literal(`{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"`, `"}}`),
		"unknown event":      literal(`{"session_id":"s1","hook_event_name":"Future","x":"`, `"}`),
		"invalid agent":      literal(`{"session_id":"s1","agent_id":"main","hook_event_name":"Stop","x":"`, `"}`),
		"decode error":       literal(`{"x":"`, ``),
		"stop text controls": base("Stop", map[string]any{"last_assistant_message": ctl}),
		"failure error":      base("PostToolUseFailure", map[string]any{"tool_name": "Bash", "error": ctl}),
		"task subject":       literal(`{"session_id":"s1","hook_event_name":"TaskCreated","task_id":"1","task_subject":"`, `"}`),
	}
}

// Fix 4: content is capped at MaxContent encoded bytes, so every event line
// stays under the store's 2 MiB cap even for a 1 MiB body of '<'.
func TestContentCaps(t *testing.T) {
	const storeLineCap = 2 << 20
	for name, raw := range worstCases() {
		if len(raw) > 1<<20 {
			t.Fatalf("%s: body %d bytes is over the hook limit", name, len(raw))
		}
		for _, capture := range []bool{true, false} {
			evs := mustNormalize(t, newTest(capture), raw, meta)
			line := encode(t, evs)
			if len(line) >= storeLineCap/4 {
				t.Errorf("%s capture %v: line %d bytes, want well under %d", name, capture, len(line), storeLineCap)
			}
			p := payloadOf(t, evs[0])
			truncated := false
			for k, v := range p {
				if strings.HasSuffix(k, "_truncated") {
					truncated = true
					base := strings.TrimSuffix(k, "_truncated")
					if v != true || p[base+"_len"] == nil || p[base+"_hash"] == nil {
						t.Errorf("%s: %s without %s_hash/%s_len: %v", name, k, base, base, p)
					}
				}
				if b, _ := json.Marshal(v); len(b) > MaxContent+2 {
					t.Errorf("%s: %s encodes to %d bytes, over MaxContent", name, k, len(b))
				}
			}
			if capture && !truncated {
				t.Errorf("%s: nothing marked truncated: %.300v", name, p)
			}
		}
	}

	// A cut string stays valid UTF-8 and cuts on a rune boundary.
	s := strings.Repeat("é<", MaxContent)
	cut, ok := cutEncoded(s, MaxContent)
	if !ok || !utf8.ValidString(cut) || !strings.HasPrefix(s, cut) {
		t.Errorf("cutEncoded: ok %v, valid %v", ok, utf8.ValidString(cut))
	}
	if b, _ := json.Marshal(cut); len(b)-2 > MaxContent {
		t.Errorf("cut encodes to %d", len(b)-2)
	}
	if got, ok := cutEncoded("short \"x\"", MaxContent); ok || got != "short \"x\"" {
		t.Errorf("short string cut: %q %v", got, ok)
	}
	if got, ok := cutEncoded("ab\xffcd", 7); !ok || got != "ab" {
		t.Errorf("invalid byte counts as \\ufffd: %q %v", got, ok)
	}

	// Small JSON values keep both the value and its hash and length.
	p := payloadOf(t, mustNormalize(t, newTest(true), readFixture(t, "post-tool-use-bash-subagent.json"), meta)[0])
	if p["input"] == nil || p["input_hash"] == nil || p["input_len"] == nil || p["output"] == nil || p["output_hash"] == nil || p["input_truncated"] != nil {
		t.Errorf("small values: %v", p)
	}
}

// Fix 3: transcript paths must be clean, absolute .jsonl paths of the
// recorded shape; others are dropped and flagged.
func TestTranscriptPathsRejected(t *testing.T) {
	start := readFixture(t, "session-start.json")
	for _, bad := range []string{"relative/s.jsonl", "/w/../etc/s.jsonl", "/w//s.jsonl", "/w/s.json", "/w/s.jsonl\n", "/" + strings.Repeat("a", maxPath) + ".jsonl"} {
		p := payloadOf(t, mustNormalize(t, newTest(true), withFields(t, start, map[string]any{"transcript_path": bad}), meta)[0])
		if p["transcript_path"] != nil || p["transcript_rejected"] != true {
			t.Errorf("session transcript %q: %v", bad, p)
		}
	}
	p := payloadOf(t, mustNormalize(t, newTest(true), start, meta)[0])
	if p["transcript_path"] == nil || p["transcript_rejected"] != nil {
		t.Errorf("recorded transcript rejected: %v", p)
	}
	if p := payloadOf(t, mustNormalize(t, newTest(true), withFields(t, start, map[string]any{"transcript_path": nil}), meta)[0]); p["transcript_rejected"] != nil {
		t.Errorf("absent path flagged: %v", p)
	}

	stop := readFixture(t, "subagent-stop.json")
	const dir = "/workspace/.claude/projects/-workspace-project/00000000-0000-4000-8000-000000000001/subagents/"
	for _, bad := range []string{
		dir + "agent-other.jsonl",
		"/workspace/.claude/projects/-workspace-project/other-session/subagents/agent-a66ac15846127ede3.jsonl",
		"/workspace/.claude/projects/-workspace-project/00000000-0000-4000-8000-000000000001/agents/agent-a66ac15846127ede3.jsonl",
		dir + "../subagents/agent-a66ac15846127ede3.jsonl",
		"/etc/passwd",
		"agent-a66ac15846127ede3.jsonl",
	} {
		p := payloadOf(t, mustNormalize(t, newTest(true), withFields(t, stop, map[string]any{"agent_transcript_path": bad}), meta)[0])
		if p["transcript_path"] != nil || p["transcript_rejected"] != true {
			t.Errorf("sub-agent transcript %q: %v", bad, p)
		}
	}
	if p := payloadOf(t, mustNormalize(t, newTest(true), stop, meta)[0]); p["transcript_path"] != dir+"agent-a66ac15846127ede3.jsonl" {
		t.Errorf("recorded sub-agent transcript: %v", p)
	}

	spawn := readFixture(t, "subagent-start.json")
	if p := payloadOf(t, mustNormalize(t, newTest(true), withFields(t, spawn, map[string]any{"transcript_path": "/w/../x.jsonl"}), meta)[0]); p["transcript_path"] != nil || p["transcript_rejected"] != true {
		t.Errorf("spawn with bad hint: %v", p)
	}
	if p := payloadOf(t, mustNormalize(t, newTest(true), withFields(t, spawn, map[string]any{"transcript_path": nil}), meta)[0]); p["transcript_path"] != nil || p["transcript_rejected"] != nil {
		t.Errorf("spawn without hint: %v", p)
	}
}

// Nit: cwd kept only when absolute and clean.
func TestCwd(t *testing.T) {
	end := readFixture(t, "session-end.json")
	for cwd, want := range map[string]any{
		"/workspace/project": "/workspace/project",
		"/":                  "/",
		"relative":           nil,
		"/w/../x":            nil,
		"/w/":                nil,
		"/w\u0007":           nil,
		"":                   nil,
	} {
		p := payloadOf(t, mustNormalize(t, newTest(true), withFields(t, end, map[string]any{"cwd": cwd}), meta)[0])
		if p["cwd"] != want {
			t.Errorf("cwd %q: got %v, want %v", cwd, p["cwd"], want)
		}
	}
}

// Fix 2 and nits: short metadata is printable and at most MaxIdentLen.
func TestShortMetadata(t *testing.T) {
	long := strings.Repeat("x", 300)
	evil := "a\nb\u2028c\u0007" + long
	raw := []byte(`{"session_id":"s1","hook_event_name":"PreToolUse","agent_id":"a1","agent_type":` + q(evil) +
		`,"tool_name":` + q(evil) + `,"tool_use_id":` + q(evil) + `,"tool_input":{}}`)
	e := mustNormalize(t, newTest(true), raw, meta)[0]
	p := payloadOf(t, e)
	for name, v := range map[string]string{"agent.type": e.Agent.Type, "tool": p["tool"].(string), "call_id": p["call_id"].(string)} {
		if utf8.RuneCountInString(v) > event.MaxIdentLen || strings.ContainsAny(v, "\n\u2028\u0007") || !strings.HasPrefix(v, "abc") {
			t.Errorf("%s = %q", name, v)
		}
	}
	start := withFields(t, readFixture(t, "session-start-interactive.json"), map[string]any{"model": evil})
	e = mustNormalize(t, newTest(true), start, meta)[0]
	if utf8.RuneCountInString(e.Agent.Model) != event.MaxIdentLen || strings.ContainsAny(e.Agent.Model, "\n") || payloadOf(t, e)["model"] != e.Agent.Model {
		t.Errorf("model = %q", e.Agent.Model)
	}
}

func q(s string) string { b, _ := json.Marshal(s); return string(b) }

// Fix 1 and nits: task notification fields with capture off, nested tags,
// and the status set.
func TestTaskNotificationHardening(t *testing.T) {
	note := func(body string) []byte {
		return []byte(`{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":` + q(body) + `}`)
	}
	raw := note("<task-notification><task-id>a1</task-id><tool-use-id>bad id <x> secret</tool-use-id><status>exfil-secret</status><result>r</result></task-notification>")
	off := payloadOf(t, mustNormalize(t, newTest(false), raw, meta)[0])
	if off["call_id"] != nil || off["status"] != nil || off["child_id"] != "a1" || off["text_hash"] == nil {
		t.Errorf("capture off: %v", off)
	}
	on := payloadOf(t, mustNormalize(t, newTest(true), raw, meta)[0])
	if on["call_id"] != "bad id <x> secret" || on["status"] != "exfil-secret" {
		t.Errorf("capture on: %v", on)
	}
	good := note("<task-notification><tool-use-id>toolu_01AB</tool-use-id><status>failed</status></task-notification>")
	if p := payloadOf(t, mustNormalize(t, newTest(false), good, meta)[0]); p["call_id"] != "toolu_01AB" || p["status"] != "failed" {
		t.Errorf("token and known status dropped: %v", p)
	}
	// Round 2 security fix: a prompt that starts with the tag is always a
	// task notification. Extra tags outside <result> make the outer
	// structure ambiguous, so no id or status is read from it.
	for _, nested := range []string{
		"<task-notification><task-notification><task-id>a1</task-id></task-notification>",
		"<task-notification><task-id>a1</task-id></task-notification><task-notification></task-notification>",
	} {
		p := payloadOf(t, mustNormalize(t, newTest(true), note(nested), meta)[0])
		if p["type"] != NoteTaskNotification || p["child_id"] != nil || p["status"] != nil {
			t.Errorf("nested %q: %v", nested, p)
		}
	}
	// A real notification whose report quotes the closing (and opening) tag
	// stays a task notification with its outer ids.
	quoted := note("<task-notification>\n<task-id>a0e627dedb25ceb01</task-id>\n<tool-use-id>toolu_01AB</tool-use-id>\n<status>completed</status>\n" +
		"<result>The hook printed </task-notification> then <task-notification><task-id>evil</task-id><status>failed</status> verbatim.</result>\n</task-notification>")
	for _, capture := range []bool{true, false} {
		p := payloadOf(t, mustNormalize(t, newTest(capture), quoted, meta)[0])
		if p["type"] != NoteTaskNotification || p["child_id"] != "a0e627dedb25ceb01" || p["call_id"] != "toolu_01AB" || p["status"] != "completed" {
			t.Errorf("quoted tag, capture %v: %v", capture, p)
		}
		if capture && !strings.Contains(p["text"].(string), "</task-notification> then <task-notification>") {
			t.Errorf("result lost the quoted tags: %v", p["text"])
		}
	}

	// Agent tool status: a known value always, any other only with capture on.
	post := withFields(t, readFixture(t, "post-tool-use-agent.json"), map[string]any{"tool_response": map[string]any{"status": "weird-secret", "agentId": "a1"}})
	if p := payloadOf(t, mustNormalize(t, newTest(false), post, meta)[0]); p["status"] != nil {
		t.Errorf("capture off kept status %v", p["status"])
	}
	if p := payloadOf(t, mustNormalize(t, newTest(true), post, meta)[0]); p["status"] != "weird-secret" {
		t.Errorf("capture on status %v", p["status"])
	}
}

// Nit: session_id "unknown" is reserved for notes.
func TestUnknownSessionReserved(t *testing.T) {
	raw := withFields(t, readFixture(t, "stop.json"), map[string]any{"session_id": UnknownSession})
	e := mustNormalize(t, newTest(true), raw, meta)[0]
	if p := payloadOf(t, e); p["type"] != NoteInvalidIdentifier || p["field"] != "session_id" {
		t.Errorf("got %v", p)
	}
}

// checkNoLeak is the capture-off property: no string value of at least 6
// characters from outside the kept keys appears in the output. A value
// counts as leaked only if it disappears from the output when that value
// is replaced in the input, so constants, ids, and kept fields that
// happen to contain it do not count.
func checkNoLeak(t *testing.T, raw []byte, m adapter.Meta) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var top map[string]any
	if dec.Decode(&top) != nil || top == nil || dec.More() {
		return
	}
	out := encode(t, mustNormalize(t, newTest(false), raw, m))
	var leaves []string
	for k, v := range top {
		if !keptTop[k] {
			collectLeaves(v, k, &leaves)
		}
	}
	for _, v := range leaves {
		if utf8.RuneCountInString(v) < 6 || strings.Trim(v, "0123456789abcdefABCDEF") == "" {
			continue
		}
		enc := q(v)
		enc = enc[1 : len(enc)-1]
		if !strings.Contains(out, enc) {
			continue
		}
		mut := replaceLeaves(top, v)
		b, err := json.Marshal(mut)
		if err != nil {
			continue
		}
		if !strings.Contains(encode(t, mustNormalize(t, newTest(false), b, m)), enc) {
			t.Fatalf("capture off leaked %q\ninput %s\noutput %s", v, raw, out)
		}
	}
}

// keptTop are top-level hook fields whose values the adapter may keep with
// capture off; keptNested are kept keys inside tool_input / tool_response.
var (
	keptTop = map[string]bool{
		"session_id": true, "cwd": true, "transcript_path": true, "agent_id": true, "agent_type": true,
		"model": true, "hook_event_name": true, "tool_name": true, "tool_use_id": true, "permission_mode": true,
		"source": true, "reason": true, "notification_type": true, "command_name": true, "expansion_type": true,
		"command_source": true, "task_id": true, "agent_transcript_path": true,
	}
	keptNested = map[string]bool{"tool_input.subagent_type": true, "tool_response.agentId": true, "tool_response.status": true,
		// Workflow run metadata (add-workflow-runs): ids, name, script path,
		// and background task ids. tool_input.name is the workflow's name.
		"tool_response.runId": true, "tool_response.taskId": true, "tool_response.workflowName": true,
		"tool_response.scriptPath": true, "tool_input.name": true, "background_tasks[].id": true, "background_tasks[].type": true}
)

func collectLeaves(v any, path string, out *[]string) {
	if keptNested[path] {
		return
	}
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case map[string]any:
		for k, y := range x {
			collectLeaves(y, path+"."+k, out)
		}
	case []any:
		for _, y := range x {
			collectLeaves(y, path+"[]", out)
		}
	}
}

// replaceLeaves returns a copy of top with every non-kept string leaf equal
// to v replaced by a same-length filler.
func replaceLeaves(top map[string]any, v string) map[string]any {
	filler := strings.Repeat("~", len(v))
	var walk func(x any, path string) any
	walk = func(x any, path string) any {
		if keptNested[path] {
			return x
		}
		switch y := x.(type) {
		case string:
			if y == v {
				return filler
			}
		case map[string]any:
			m := make(map[string]any, len(y))
			for k, z := range y {
				m[k] = walk(z, path+"."+k)
			}
			return m
		case []any:
			a := make([]any, len(y))
			for i, z := range y {
				a[i] = walk(z, path+"[]")
			}
			return a
		}
		return x
	}
	out := make(map[string]any, len(top))
	for k, x := range top {
		if keptTop[k] {
			out[k] = x
		} else {
			out[k] = walk(x, k)
		}
	}
	return out
}

func TestCaptureOffProperty(t *testing.T) {
	for _, f := range versionFixtures(t) {
		checkNoLeak(t, f.data, metaFor(f))
	}
	checkNoLeak(t, []byte(`{"session_id":"s1","hook_event_name":"Future","secret":"hunter2-secret","n":{"deep":"another-secret"}}`), meta)
}

// BenchmarkNormalizeWorstCase runs every worstCases body (each under the
// 1 MiB hook limit), capture on and off: the most expensive payloads after
// the caps.
func BenchmarkNormalizeWorstCase(b *testing.B) {
	cases := worstCases()
	names := make([]string, 0, len(cases))
	for n := range cases {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		raw := cases[name]
		for _, capture := range []bool{true, false} {
			mode := "capture_on"
			if !capture {
				mode = "capture_off"
			}
			b.Run(strings.ReplaceAll(name, " ", "_")+"/"+mode, func(b *testing.B) {
				a := New(Options{CaptureContent: capture, HashKey: testKey})
				b.SetBytes(int64(len(raw)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := a.Normalize(raw, adapter.Meta{}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// The scanners are only handed valid JSON, but they must fail, not panic,
// on anything else.
func TestScannersRejectMalformed(t *testing.T) {
	for _, d := range []string{``, ` `, `{`, `{"a"`, `{"a":`, `{"a":1`, `{"a" 1}`, `{a:1}`, `{"a":1,}`, `{"a":1 "b":2}`, `{"a":"x`, `{"a":{"b":1}`, `{"a":[1,2}`, `{"a":}`, `{"\x":1}`, `[`} {
		if _, ok := splitObject([]byte(d)); ok {
			t.Errorf("splitObject(%q) accepted", d)
		}
	}
	for _, d := range []string{``, `{}`, `[`, `[1`, `[1 2]`, `[1,`, `["x]`, `[{]`} {
		if _, ok := arrayLen([]byte(d)); ok {
			t.Errorf("arrayLen(%q) accepted", d)
		}
	}
	for _, v := range []string{`"`, `x`, `"\`, `"\q"`, `"\u12"`, `"\u12zz"`, "\"a\x01\\n\""} {
		if _, ok := jsonString([]byte(v)); ok {
			t.Errorf("jsonString(%q) accepted", v)
		}
	}
	if got := compact([]byte(` {"a" : "x`)); string(got) != ` {"a" : "x` {
		t.Errorf("compact of an unterminated string changed it: %q", got)
	}
	if got := compact([]byte(`"unterminated`)); string(got) != `"unterminated` {
		t.Errorf("compact = %q", got)
	}
	if valueEnd([]byte(`x`), 5) != -1 || valueEnd([]byte(`,`), 0) != -1 {
		t.Error("valueEnd out of range")
	}
	if n, ok := arrayLen([]byte(` [ 1 , [2,3] , {"a":"]"} ] `)); !ok || n != 3 {
		t.Errorf("arrayLen = %d %v", n, ok)
	}
}
