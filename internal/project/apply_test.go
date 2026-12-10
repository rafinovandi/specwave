package project

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

const kindFuture event.Kind = "future.kind"

// withoutCursor returns s's JSON with cursor blanked, to compare everything
// else.
func withoutCursor(t *testing.T, s State) string {
	t.Helper()
	s.Cursor = ""
	return encode(t, s)
}

func TestApplyUnknownAndNoteOnlyAdvanceCursor(t *testing.T) {
	base := []event.Event{
		ev(1, event.KindSessionStart, "main", `{"cwd":"/w"}`),
		ev(2, event.KindAgentSpawn, "a1", "", change("add-auth")),
	}
	tests := []struct {
		name string
		e    event.Event
	}{
		{"future kind with agent, change and payload", ev(3, kindFuture, "new-agent", `{"text":"x"}`, change("new-change"), agentType("t"))},
		{"future kind without agent", ev(3, kindFuture, "", "")},
		{"empty kind", ev(3, "", "a1", "")},
		{"note with agent and change", ev(3, event.KindNote, "note-agent", `{"raw":{"event":"Future"}}`, change("note-change"))},
		{"note with harness version", ev(3, event.KindNote, "main", "", func(e *event.Event) { e.HarnessVersion = "9.9.9" })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := Fold(base)
			want := withoutCursor(t, before.Clone())
			got := Apply(before, tt.e)
			if got.Cursor != tt.e.ID {
				t.Errorf("cursor = %q, want %q", got.Cursor, tt.e.ID)
			}
			if g := withoutCursor(t, got); g != want {
				t.Errorf("state changed beyond cursor:\n got %s\nwant %s", g, want)
			}
		})
	}
	t.Run("zero state", func(t *testing.T) {
		got := Apply(State{}, ev(1, kindFuture, "x", ""))
		want := New()
		want.Cursor = ev(1, kindFuture, "x", "").ID
		if encode(t, got) != encode(t, want) {
			t.Errorf("got %s, want %s", encode(t, got), encode(t, want))
		}
	})
}

func TestCursorTracksLastEvent(t *testing.T) {
	a := ev(1, event.KindSessionStart, "main", "")
	b := ev(2, event.KindToolPre, "main", `{"tool":"Bash"}`)
	s := fold(a, b)
	if s.Cursor != b.ID {
		t.Errorf("cursor = %q, want %q", s.Cursor, b.ID)
	}
	if s = Fold(nil); s.Cursor != "" {
		t.Errorf("empty fold cursor = %q, want empty", s.Cursor)
	}
}

func TestZeroStateEncodesLikeNew(t *testing.T) {
	var zero State
	zero.normalize()
	if got, want := encode(t, zero), encode(t, New()); got != want {
		t.Errorf("normalized zero state = %s, want %s", got, want)
	}
	want := `{"session":{"id":"","harness":"","harness_version":"","cwd":"","root":"","permission_mode":"","started_at":null,"ended_at":null,"end_reason":""},"changes":{},"agents":{},"groups":{},"workflows":{},"messages":[],"requests":{},"cursor":"","dropped":{"agents":0,"changes":0,"requests":0,"notes":0,"workflows":0},"openspec":{"state":"","reason":"","version":"","notice":""}}`
	if got := encode(t, New()); got != want {
		t.Errorf("New() = %s\nwant %s", got, want)
	}
}

func TestSession(t *testing.T) {
	start := ev(1, event.KindSessionStart, "main", `{"cwd":"/work/demo","permission_mode":"default"}`, func(e *event.Event) { e.HarnessVersion = "2.1.332" })
	end := ev(9, event.KindSessionEnd, "main", `{"reason":"exit"}`)
	resume := ev(20, event.KindSessionStart, "main", `{"permission_mode":"plan"}`, func(e *event.Event) { e.HarnessVersion = "2.1.333" })
	tests := []struct {
		name   string
		events []event.Event
		want   Session
	}{
		{
			name:   "start",
			events: []event.Event{start},
			want: Session{ID: "sess-1", Harness: "claude-code", HarnessVersion: "2.1.332", Cwd: "/work/demo", Root: "/work/demo",
				PermissionMode: "default", StartedAt: Time{start.TS}},
		},
		{
			name:   "start then end",
			events: []event.Event{start, end},
			want: Session{ID: "sess-1", Harness: "claude-code", HarnessVersion: "2.1.332", Cwd: "/work/demo", Root: "/work/demo",
				PermissionMode: "default", StartedAt: Time{start.TS}, EndedAt: Time{end.TS}, EndReason: "exit"},
		},
		{
			name:   "resume reopens, keeps first start and cwd",
			events: []event.Event{start, end, resume},
			want: Session{ID: "sess-1", Harness: "claude-code", HarnessVersion: "2.1.333", Cwd: "/work/demo", Root: "/work/demo",
				PermissionMode: "plan", StartedAt: Time{start.TS}},
		},
		{
			name: "resume in a subdirectory moves cwd, never the root",
			events: []event.Event{start, end, ev(20, event.KindSessionStart, "main", `{"cwd":"/work/demo/web"}`),
				ev(21, event.KindSessionStart, "main", `{"cwd":"/work/demo/.claude/worktrees/wt"}`)},
			want: Session{ID: "sess-1", Harness: "claude-code", HarnessVersion: "2.1.332", Cwd: "/work/demo/.claude/worktrees/wt",
				Root: "/work/demo", PermissionMode: "default", StartedAt: Time{start.TS}},
		},
		{
			name:   "root from the first start that has a cwd",
			events: []event.Event{resume, start},
			want: Session{ID: "sess-1", Harness: "claude-code", HarnessVersion: "2.1.332", Cwd: "/work/demo", Root: "/work/demo",
				PermissionMode: "default", StartedAt: Time{resume.TS}},
		},
		{
			name:   "log starting mid-session takes id from any known event",
			events: []event.Event{ev(5, event.KindToolPre, "main", `{"tool":"Read"}`)},
			want:   Session{ID: "sess-1", Harness: "claude-code"},
		},
		{
			name:   "end with non-string reason",
			events: []event.Event{start, ev(9, event.KindSessionEnd, "main", `{"reason":7}`)},
			want: Session{ID: "sess-1", Harness: "claude-code", HarnessVersion: "2.1.332", Cwd: "/work/demo", Root: "/work/demo",
				PermissionMode: "default", StartedAt: Time{start.TS}, EndedAt: Time{end.TS}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Fold(tt.events).Session
			gj, _ := json.Marshal(got)
			wj, _ := json.Marshal(tt.want)
			if string(gj) != string(wj) {
				t.Errorf("session = %s\nwant      %s", gj, wj)
			}
		})
	}
}

func TestAgentLifecycle(t *testing.T) {
	spawn := func(n int) event.Event {
		return ev(n, event.KindAgentSpawn, "a1", `{"transcript_path":"/t/a1.jsonl"}`, agentType("backend-engineer"))
	}
	stop := func(n int, payload string) event.Event { return ev(n, event.KindAgentStop, "a1", payload) }
	tests := []struct {
		name     string
		events   []event.Event
		agent    string
		status   string
		runs     int
		ended    bool
		activity string
	}{
		{"spawn", []event.Event{spawn(1)}, "a1", AgentRunning, 1, false, ""},
		{"spawn then completed stop", []event.Event{spawn(1), stop(2, `{"exit":"completed"}`)}, "a1", AgentDone, 1, true, ""},
		{"stop without payload", []event.Event{spawn(1), stop(2, "")}, "a1", AgentDone, 1, true, ""},
		{"stop with exit error", []event.Event{spawn(1), stop(2, `{"exit":"error"}`)}, "a1", AgentFailed, 1, true, ""},
		{"stop with exit failed", []event.Event{spawn(1), stop(2, `{"exit":"failed"}`)}, "a1", AgentFailed, 1, true, ""},
		{"exit is case-sensitive", []event.Event{spawn(1), stop(2, `{"exit":"Error"}`)}, "a1", AgentDone, 1, true, ""},
		{"non-string exit reads as absent", []event.Event{spawn(1), stop(2, `{"exit":1}`)}, "a1", AgentDone, 1, true, ""},
		{"stop clears activity", []event.Event{spawn(1), ev(2, event.KindToolPre, "a1", `{"summary":"go test"}`), stop(3, "")}, "a1", AgentDone, 1, true, ""},
		{"respawn after stop", []event.Event{spawn(1), stop(2, ""), spawn(3)}, "a1", AgentRunning, 2, false, ""},
		{"first seen by a message stays queued", []event.Event{ev(1, event.KindMsgBrief, "a1", `{"from":"main","to":"a1","text":"go"}`)}, "a1", AgentQueued, 0, false, ""},
		{"queued agent running a tool is running", []event.Event{ev(1, event.KindTaskCreated, "a1", ""), ev(2, event.KindToolPre, "a1", `{"summary":"ls"}`)}, "a1", AgentRunning, 0, false, "ls"},
		{"queued agent finishing a tool is running", []event.Event{ev(1, event.KindTaskCreated, "a1", ""), ev(2, event.KindToolPost, "a1", "")}, "a1", AgentRunning, 0, false, ""},
		{"stopped agent with late tool event keeps its status", []event.Event{spawn(1), stop(2, ""), ev(3, event.KindToolPre, "a1", `{"summary":"x"}`)}, "a1", AgentDone, 1, true, "x"},
		{"session start runs main", []event.Event{ev(1, event.KindSessionStart, "main", "")}, "main", AgentRunning, 0, false, ""},
		{"session end finishes main", []event.Event{ev(1, event.KindSessionStart, "main", ""), ev(2, event.KindToolPre, "main", `{"tool":"Bash"}`), ev(3, event.KindSessionEnd, "main", "")}, "main", AgentDone, 0, true, ""},
		{"session end keeps a failed agent failed", []event.Event{ev(1, event.KindAgentStop, "main", `{"exit":"error"}`), ev(2, event.KindSessionEnd, "main", "")}, "main", AgentFailed, 0, true, ""},
		{"session end leaves sub-agents alone", []event.Event{spawn(1), ev(2, event.KindSessionEnd, "main", "")}, "a1", AgentRunning, 1, false, ""},
		{"session restart reopens main", []event.Event{ev(1, event.KindSessionStart, "main", ""), ev(2, event.KindSessionEnd, "main", ""), ev(3, event.KindSessionStart, "main", "")}, "main", AgentRunning, 0, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := agentOf(t, Fold(tt.events), tt.agent)
			if a.Status != tt.status {
				t.Errorf("status = %q, want %q", a.Status, tt.status)
			}
			if a.Runs != tt.runs {
				t.Errorf("runs = %d, want %d", a.Runs, tt.runs)
			}
			if got := !a.EndedAt.IsZero(); got != tt.ended {
				t.Errorf("ended = %v (ended_at %v), want %v", got, a.EndedAt, tt.ended)
			}
			if a.Activity != tt.activity {
				t.Errorf("activity = %q, want %q", a.Activity, tt.activity)
			}
		})
	}
}

func TestAgentIdentityAndTimes(t *testing.T) {
	s := fold(
		ev(1, event.KindMsgBrief, "a1", `{"from":"main","to":"a1","text":"hi"}`),
		ev(2, event.KindAgentSpawn, "a1", "", func(e *event.Event) {
			e.Agent = event.Agent{ID: "a1", Type: "backend-engineer", ParentID: "main", ParentSource: event.ParentInferred, Model: "claude-sonnet"}
		}),
		ev(3, event.KindToolPre, "a1", `{"tool":"Bash"}`), // no identity fields: kept
		ev(4, event.KindAgentStop, "a1", "", func(e *event.Event) { e.Agent.ParentSource = event.ParentExplicit }),
	)
	a := agentOf(t, s, "a1")
	want := Agent{ID: "a1", Type: "backend-engineer", Model: "claude-sonnet", ParentID: "main", ParentSource: event.ParentExplicit,
		Status: AgentDone, Notes: []Note{}, Files: []string{}, Runs: 1, Group: "a1", StartedAt: Time{t0.Add(2 * time.Millisecond)}, EndedAt: Time{t0.Add(4 * time.Millisecond)}}
	gj, _ := json.Marshal(a)
	wj, _ := json.Marshal(want)
	if string(gj) != string(wj) {
		t.Errorf("agent = %s\nwant    %s", gj, wj)
	}
	if _, ok := s.Agents[""]; ok {
		t.Error("an event without agent.id created an agent")
	}
}

func TestActivity(t *testing.T) {
	pre := func(n int, p string) event.Event { return ev(n, event.KindToolPre, "a1", p) }
	tests := []struct {
		name   string
		events []event.Event
		want   string
	}{
		{"summary", []event.Event{pre(1, `{"tool":"Bash","summary":"Bash: go test"}`)}, "Bash: go test"},
		{"tool name when no summary", []event.Event{pre(1, `{"tool":"Read"}`)}, "Read"},
		{"non-string summary falls back to tool", []event.Event{pre(1, `{"tool":"Read","summary":{"x":1}}`)}, "Read"},
		{"cleared by tool.post", []event.Event{pre(1, `{"summary":"a"}`), ev(2, event.KindToolPost, "a1", `{"summary":"a"}`)}, ""},
		{"cleared by tool.fail", []event.Event{pre(1, `{"summary":"a"}`), ev(2, event.KindToolFail, "a1", "")}, ""},
		{"matching call id clears", []event.Event{pre(1, `{"summary":"a","call_id":"c1"}`), ev(2, event.KindToolPost, "a1", `{"call_id":"c1"}`)}, ""},
		{"other call id keeps", []event.Event{pre(1, `{"summary":"a","call_id":"c1"}`), pre(2, `{"summary":"b","call_id":"c2"}`), ev(3, event.KindToolPost, "a1", `{"call_id":"c1"}`)}, "b"},
		{"post without call id clears", []event.Event{pre(1, `{"summary":"a","call_id":"c1"}`), ev(2, event.KindToolFail, "a1", `{}`)}, ""},
		{"pre without call id is cleared by any end", []event.Event{pre(1, `{"summary":"a"}`), ev(2, event.KindToolPost, "a1", `{"call_id":"zz"}`)}, ""},
		{"newest pre wins", []event.Event{pre(1, `{"summary":"a"}`), pre(2, `{"summary":"b"}`)}, "b"},
		{"other agent's post does not clear", []event.Event{pre(1, `{"summary":"a"}`), ev(2, event.KindToolPost, "a2", "")}, "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := agentOf(t, Fold(tt.events), "a1").Activity; got != tt.want {
				t.Errorf("activity = %q, want %q", got, tt.want)
			}
		})
	}
	t.Run("tool events without agent are harmless", func(t *testing.T) {
		s := fold(ev(1, event.KindToolPre, "", `{"summary":"a"}`), ev(2, event.KindToolPost, "", ""))
		if len(s.Agents) != 0 {
			t.Errorf("agents = %v, want none", keys(s.Agents))
		}
	})
}

func TestApproval(t *testing.T) {
	spawn := ev(1, event.KindAgentSpawn, "a1", "")
	req := func(n int, id string) event.Event {
		return ev(n, event.KindApprovalRequest, "a1", `{"request_id":"`+id+`","tool":"Bash","command":"rm -rf dist"}`, change("add-auth"))
	}
	dec := func(n int, id, outcome string) event.Event {
		return ev(n, event.KindApprovalDecision, "a1", `{"request_id":"`+id+`","outcome":"`+outcome+`","by":"user"}`)
	}
	tests := []struct {
		name    string
		events  []event.Event
		status  string
		pending []string
	}{
		{"request blocks", []event.Event{spawn, req(2, "r1")}, AgentBlocked, []string{"r1"}},
		{"decision unblocks", []event.Event{spawn, req(2, "r1"), dec(3, "r1", "allow")}, AgentRunning, nil},
		{"deny unblocks too", []event.Event{spawn, req(2, "r1"), dec(3, "r1", "deny")}, AgentRunning, nil},
		{"expired unblocks", []event.Event{spawn, req(2, "r1"), dec(3, "r1", "expired")}, AgentRunning, nil},
		{"blocked until every request resolves", []event.Event{spawn, req(2, "r1"), req(3, "r2"), dec(4, "r1", "allow")}, AgentBlocked, []string{"r2"}},
		{"both resolved", []event.Event{spawn, req(2, "r1"), req(3, "r2"), dec(4, "r1", "allow"), dec(5, "r2", "deny")}, AgentRunning, nil},
		{"unknown request id changes nothing", []event.Event{spawn, req(2, "r1"), dec(3, "nope", "allow")}, AgentBlocked, []string{"r1"}},
		{"agent stopped while blocked stays stopped", []event.Event{spawn, req(2, "r1"), ev(3, event.KindAgentStop, "a1", ""), dec(4, "r1", "released")}, AgentDone, nil},
		{"queued agent is blocked by a request", []event.Event{req(1, "r1")}, AgentBlocked, []string{"r1"}},
		{"late session start keeps blocked", []event.Event{spawn, req(2, "r1"), ev(3, event.KindSessionStart, "a1", `{"source":"compact"}`)}, AgentBlocked, []string{"r1"}},
		{"spawn while blocked keeps blocked", []event.Event{spawn, req(2, "r1"), ev(3, event.KindAgentSpawn, "a1", "")}, AgentBlocked, []string{"r1"}},
		{"respawn with a pending request is blocked", []event.Event{spawn, req(2, "r1"), ev(3, event.KindAgentStop, "a1", ""), ev(4, event.KindAgentSpawn, "a1", "")}, AgentBlocked, []string{"r1"}},
		{"session start after stop with a pending request is blocked", []event.Event{spawn, req(2, "r1"), ev(3, event.KindSessionEnd, "a1", ""), ev(4, event.KindSessionStart, "a1", "")}, AgentBlocked, []string{"r1"}},
		{"respawn after the request resolved runs", []event.Event{spawn, req(2, "r1"), dec(3, "r1", "allow"), ev(4, event.KindAgentStop, "a1", ""), ev(5, event.KindAgentSpawn, "a1", "")}, AgentRunning, nil},
		{"tool events while blocked keep blocked", []event.Event{spawn, req(2, "r1"), ev(3, event.KindToolPre, "a1", `{"summary":"x"}`), ev(4, event.KindToolPost, "a1", "")}, AgentBlocked, []string{"r1"}},
		{"another agent's pending request does not block", []event.Event{ev(1, event.KindApprovalRequest, "a2", `{"request_id":"r9"}`), spawn}, AgentRunning, []string{"r9"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Fold(tt.events)
			if got := agentOf(t, s, "a1").Status; got != tt.status {
				t.Errorf("status = %q, want %q", got, tt.status)
			}
			var pending []string
			for id, r := range s.Requests {
				if r.Status == RequestPending {
					pending = append(pending, id)
				}
			}
			if strings.Join(pending, ",") != strings.Join(tt.pending, ",") {
				t.Errorf("pending = %v, want %v", pending, tt.pending)
			}
		})
	}

	t.Run("request fields", func(t *testing.T) {
		s := fold(spawn, req(2, "r1"), dec(3, "r1", "allow"))
		want := Request{ID: "r1", AgentID: "a1", ChangeID: "add-auth", Tool: "Bash", Command: "rm -rf dist", Status: RequestResolved,
			Outcome: "allow", By: "user", RequestedAt: Time{t0.Add(2 * time.Millisecond)}, DecidedAt: Time{t0.Add(3 * time.Millisecond)}}
		gj, _ := json.Marshal(s.Requests["r1"])
		wj, _ := json.Marshal(want)
		if string(gj) != string(wj) {
			t.Errorf("request = %s\nwant      %s", gj, wj)
		}
	})
	t.Run("summary is kept for a tool with no command, cut like command, first request wins (FR-63)", func(t *testing.T) {
		write := ev(2, event.KindApprovalRequest, "a1", `{"request_id":"w1","tool":"Write","summary":"Write /workspace/project/config/prod.env"}`)
		again := ev(3, event.KindApprovalRequest, "a1", `{"request_id":"w1","tool":"Write","summary":"Write /elsewhere"}`)
		long := ev(4, event.KindApprovalRequest, "a1", `{"request_id":"w2","tool":"Write","summary":"`+strings.Repeat("\u00e9", 2100)+`"}`)
		none := ev(5, event.KindApprovalRequest, "a1", `{"request_id":"w3","tool":"Bash","command":"ls"}`)
		s := fold(spawn, write, again, long, none)
		if got := s.Requests["w1"]; got.Summary != "Write /workspace/project/config/prod.env" || got.Command != "" {
			t.Errorf("w1 = %+v, want the first summary and no command", got)
		}
		if got := len([]rune(s.Requests["w2"].Summary)); got != MaxMessageText {
			t.Errorf("w2 summary = %d code points, want %d", got, MaxMessageText)
		}
		if got := s.Requests["w3"].Summary; got != "" {
			t.Errorf("w3 summary = %q, want empty when the payload has none", got)
		}
	})
	t.Run("missing request_id keys by event id", func(t *testing.T) {
		e := ev(2, event.KindApprovalRequest, "a1", `{"tool":"Bash"}`)
		s := fold(spawn, e)
		if r, ok := s.Requests[e.ID]; !ok || r.Status != RequestPending {
			t.Errorf("requests = %v, want one pending under %q", keys(s.Requests), e.ID)
		}
	})
	t.Run("request without agent", func(t *testing.T) {
		s := fold(ev(1, event.KindApprovalRequest, "", `{"request_id":"r9"}`), ev(2, event.KindApprovalDecision, "", `{"request_id":"r9","outcome":"allow"}`))
		r := s.Requests["r9"]
		if r == nil || r.AgentID != "" || r.Status != RequestResolved {
			t.Errorf("request = %+v, want resolved with no agent", r)
		}
	})
}

func TestMessages(t *testing.T) {
	msg := func(n int, k event.Kind, text string) event.Event {
		p, _ := json.Marshal(map[string]string{"from": "main", "to": "a1", "text": text})
		return ev(n, k, "a1", string(p), change("add-auth"))
	}
	t.Run("fields", func(t *testing.T) {
		e := ev(1, event.KindMsgRelay, "main", `{"from":"main","to":"b2","via":"a1","text":"<b>ready</b> & done"}`, change("add-auth"))
		s := fold(e)
		want := []Message{{ID: e.ID, Kind: "msg.relay", From: "main", To: "b2", Via: "a1", ChangeID: "add-auth",
			Text: "<b>ready</b> & done", TS: Time{e.TS}}}
		gj, _ := json.Marshal(s.Messages)
		wj, _ := json.Marshal(want)
		if string(gj) != string(wj) {
			t.Errorf("messages = %s\nwant       %s", gj, wj)
		}
	})
	t.Run("every msg kind is a message", func(t *testing.T) {
		var events []event.Event
		var want []string
		for i, k := range event.Kinds() {
			if strings.HasPrefix(string(k), "msg.") {
				events = append(events, msg(i, k, string(k)))
				want = append(want, string(k))
			}
		}
		var got []string
		for _, m := range Fold(events).Messages {
			got = append(got, m.Kind)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") || len(want) != 6 {
			t.Errorf("message kinds = %v, want %v", got, want)
		}
	})

	long := strings.Repeat("x", 5000)
	emoji := strings.Repeat("a", 1990) + strings.Repeat("\U0001F642", 20) // 2010 code points, 4 bytes each emoji
	tests := []struct {
		name      string
		text      string
		wantLen   int // code points
		truncated bool
		prefix    string
	}{
		{"short", "hello", 5, false, "hello"},
		{"empty", "", 0, false, ""},
		{"exactly the limit", strings.Repeat("y", MaxMessageText), MaxMessageText, false, "yyy"},
		{"one over the limit", strings.Repeat("y", MaxMessageText+1), MaxMessageText, true, "yyy"},
		{"5000 characters", long, MaxMessageText, true, "xxx"},
		{"counts code points, not bytes or UTF-16 units", emoji, MaxMessageText, true, strings.Repeat("a", 1990) + strings.Repeat("\U0001F642", 10)},
		{"multibyte under the limit by code points", strings.Repeat("é", 1500), 1500, false, "é"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := fold(msg(1, event.KindMsgBrief, tt.text)).Messages[0]
			if n := utf8.RuneCountInString(m.Text); n != tt.wantLen {
				t.Errorf("text has %d code points, want %d", n, tt.wantLen)
			}
			if m.Truncated != tt.truncated {
				t.Errorf("truncated = %v, want %v", m.Truncated, tt.truncated)
			}
			if !utf8.ValidString(m.Text) {
				t.Error("truncated text is not valid UTF-8")
			}
			if !strings.HasPrefix(m.Text, tt.prefix) {
				t.Errorf("text does not start with %.20q…", tt.prefix)
			}
		})
	}
	t.Run("non-string text", func(t *testing.T) {
		m := fold(ev(1, event.KindMsgReport, "a1", `{"from":"a1","to":"main","text":["x"]}`)).Messages[0]
		if m.Text != "" || m.Truncated {
			t.Errorf("message = %+v, want empty untruncated text", m)
		}
	})
	t.Run("capacity drops the oldest", func(t *testing.T) {
		for _, total := range []int{MessageCapacity - 1, MessageCapacity, MessageCapacity + 1, 2*MessageCapacity + 7, 5 * MessageCapacity} {
			s := New()
			for i := 0; i < total; i++ {
				s = Apply(s, msg(i, event.KindMsgBrief, "m"))
			}
			wantLen := min(total, MessageCapacity)
			if len(s.Messages) != wantLen {
				t.Fatalf("total %d: len = %d, want %d", total, len(s.Messages), wantLen)
			}
			first := total - wantLen
			for j, m := range s.Messages {
				if want := msg(first+j, event.KindMsgBrief, "m").ID; m.ID != want {
					t.Fatalf("total %d: messages[%d] = %s, want %s (oldest first, newest last)", total, j, m.ID, want)
				}
			}
			if cap(s.Messages) > 2*MessageCapacity {
				t.Errorf("total %d: backing capacity %d exceeds 2×%d", total, cap(s.Messages), MessageCapacity)
			}
		}
	})
}

func TestChangeAssociation(t *testing.T) {
	s := fold(
		ev(1, event.KindSessionStart, "main", ""),
		ev(2, event.KindAgentSpawn, "a1", "", change("add-auth")),
		ev(3, event.KindAgentSpawn, "a2", ""),                      // no change: Unassigned
		ev(4, event.KindToolPre, "a1", `{"tool":"Bash"}`),          // no change_id: keeps add-auth
		ev(5, event.KindStageEnter, "", "", change("add-billing")), // no agent, still creates the change
		ev(6, event.KindAgentSpawn, "a3", "", change("add-auth")),  // existing change: same order
		ev(7, event.KindToolPre, "a3", "", change("add-billing")),  // latest change wins
	)
	if got := agentOf(t, s, "a1").ChangeID; got != "add-auth" {
		t.Errorf("a1 change = %q, want add-auth", got)
	}
	if got := agentOf(t, s, "a2").ChangeID; got != "" {
		t.Errorf("a2 change = %q, want empty (Unassigned)", got)
	}
	if got := agentOf(t, s, "main").ChangeID; got != "" {
		t.Errorf("main change = %q, want empty", got)
	}
	if got := agentOf(t, s, "a3").ChangeID; got != "add-billing" {
		t.Errorf("a3 change = %q, want add-billing", got)
	}
	want := map[string]int{"add-auth": 0, "add-billing": 1}
	if len(s.Changes) != len(want) {
		t.Fatalf("changes = %v, want %v", keys(s.Changes), want)
	}
	for id, order := range want {
		c := s.Changes[id]
		if c == nil || c.ID != id || c.Order != order || c.Stages == nil {
			t.Errorf("change %s = %+v, want order %d with stages {}", id, c, order)
		}
	}
}

func TestPayloadTolerance(t *testing.T) {
	payloads := []string{`[1,2]`, `"text"`, `7`, `null`, `{"summary":5,"tool":null,"text":{"a":1},"from":true}`, `{`, `{"summary":"ok"} trailing`}
	kinds := []event.Kind{event.KindSessionStart, event.KindSessionEnd, event.KindAgentSpawn, event.KindAgentStop, event.KindToolPre,
		event.KindToolPost, event.KindApprovalRequest, event.KindApprovalDecision, event.KindMsgBrief}
	for _, p := range payloads {
		for i, k := range kinds {
			e := ev(i, k, "a1", p)
			s := Apply(New(), e)
			if s.Cursor != e.ID {
				t.Errorf("%s %s: cursor = %q", k, p, s.Cursor)
			}
			if a := agentOf(t, s, "a1"); a.Activity != "" {
				t.Errorf("%s %s: activity = %q, want empty", k, p, a.Activity)
			}
		}
	}
}

func TestTimeJSON(t *testing.T) {
	jakarta := time.FixedZone("WIB", 7*3600)
	tests := []struct {
		name string
		in   Time
		want string
	}{
		{"zero is null", Time{}, `null`},
		{"three fractional digits", Time{time.Date(2026, 11, 28, 3, 14, 15, 100*1e6, time.UTC)}, `"2026-11-28T03:14:15.100Z"`},
		{"whole second", Time{time.Date(2026, 11, 28, 3, 14, 15, 0, time.UTC)}, `"2026-11-28T03:14:15.000Z"`},
		{"sub-millisecond dropped", Time{time.Date(2026, 11, 28, 3, 14, 15, 123999999, time.UTC)}, `"2026-11-28T03:14:15.123Z"`},
		{"offset converted to UTC", Time{time.Date(2026, 11, 28, 10, 14, 15, 5e6, jakarta)}, `"2026-11-28T03:14:15.005Z"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := json.Marshal(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tt.want {
				t.Errorf("got %s, want %s", b, tt.want)
			}
			var back Time
			if err := json.Unmarshal(b, &back); err != nil {
				t.Fatalf("unmarshal %s: %v", b, err)
			}
			if !back.Equal(tt.in.Truncate(time.Millisecond)) {
				t.Errorf("round trip = %v, want %v", back, tt.in)
			}
		})
	}
}

func TestClone(t *testing.T) {
	var events []event.Event
	events = append(events,
		ev(1, event.KindSessionStart, "main", ""),
		ev(2, event.KindAgentSpawn, "a1", "", change("add-auth")),
		ev(3, event.KindApprovalRequest, "a1", `{"request_id":"r1"}`),
	)
	for i := 0; i < MessageCapacity; i++ {
		events = append(events, ev(10+i, event.KindMsgBrief, "a1", `{"text":"m"}`))
	}
	orig := Fold(events)
	orig.Changes["add-auth"].Stages["apply"] = "running"
	orig.Agents["a1"].Notes = append(orig.Agents["a1"].Notes, Note{ID: "n1"})
	want := encode(t, orig)

	snap := orig.Clone()
	if encode(t, snap) != want {
		t.Fatal("clone differs from the original")
	}
	// Fold more into the original; the snapshot must not move.
	next := orig
	next = Apply(next, ev(5000, event.KindMsgReport, "a1", `{"text":"late"}`, change("add-billing")))
	next = Apply(next, ev(5001, event.KindApprovalDecision, "a1", `{"request_id":"r1","outcome":"allow"}`))
	next.Changes["add-auth"].Stages["apply"] = "done"
	next.Agents["a1"].Notes[0].Status = "delivered"
	if got := encode(t, snap); got != want {
		t.Error("applying to the original changed the clone")
	}
	// And the other way round.
	snap2 := next.Clone()
	before := encode(t, next)
	_ = Apply(snap2, ev(6000, event.KindMsgBrief, "a2", `{"text":"x"}`))
	if encode(t, next) != before {
		t.Error("applying to a clone changed the original")
	}
}

func TestEventsWithoutAgent(t *testing.T) {
	for i, k := range event.Kinds() {
		t.Run(string(k), func(t *testing.T) {
			e := ev(i, k, "", `{"request_id":"r1","summary":"x","text":"t","exit":"error"}`)
			s := Apply(New(), e)
			if len(s.Agents) != 0 {
				t.Errorf("agents = %v, want none", keys(s.Agents))
			}
			if s.Cursor != e.ID {
				t.Errorf("cursor = %q, want %q", s.Cursor, e.ID)
			}
		})
	}
}
