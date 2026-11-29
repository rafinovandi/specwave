package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Generated golden logs are too long to write by hand. Each is built by a
// function here, committed under testdata/sessions like any other session,
// and checked against its generator so the file and the code that explains
// it never drift. -update rewrites the log (then TestGoldenSessions rewrites
// its .state.json; see testdata/sessions/README.md).

const ringSession = "message-ring-overflow"

// ringMessages is the number of msg.* events in the ring session: more than
// MessageCapacity, so the oldest 234 are dropped (FR-44).
const ringMessages = 1234

// Message indexes with special texts in the ring session.
const (
	ringDroppedLong = 100  // 2,500 code points, truncated, then dropped by the ring
	ringKeptLong    = 1200 // 2,001 code points, truncated and kept
	ringLast        = ringMessages - 1
)

var msgKinds = []event.Kind{
	event.KindMsgBrief, event.KindMsgReport, event.KindMsgRelay,
	event.KindMsgFollowup, event.KindMsgResume, event.KindMsgError,
}

// crockford is the ULID alphabet; its characters sort in ASCII order, so
// fixed-width counters sort numerically.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// goldenID returns a canonical ULID: a fixed 20-character prefix, a session
// letter, and n in five Crockford digits.
func goldenID(letter byte, n int) string {
	var b [5]byte
	for i := 4; i >= 0; i-- {
		b[i] = crockford[n%32]
		n /= 32
	}
	return "01JDK3W8Q2M7X4T9B6N5" + string(letter) + string(b[:])
}

// ringText is the text of message i in the ring session.
func ringText(i int) string {
	switch i {
	case ringDroppedLong:
		return strings.Repeat("r", 2500)
	case ringKeptLong:
		return strings.Repeat("t", MaxMessageText+1)
	case ringLast:
		return "last message \U0001F642"
	}
	return fmt.Sprintf("message %04d", i)
}

// ringEvents builds the message-ring-overflow log: a session start, two
// sub-agents, ringMessages messages cycling through the six msg.* kinds and
// alternating between a1 (change add-auth) and b1 (Unassigned), a tool call
// every 100 messages, and a final event of an unknown kind so the cursor is
// not the last message.
func ringEvents() []event.Event {
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	var out []event.Event
	add := func(k event.Kind, ag event.Agent, change string, payload any) {
		n := len(out)
		e := event.Event{
			ID:        goldenID('P', n),
			TS:        base.Add(time.Duration(n) * 10 * time.Millisecond),
			Harness:   "claude-code",
			SessionID: "e8f0a2b4-6c7d-4e9f-8b1a-a00000000430",
			ChangeID:  change,
			Agent:     ag,
			Kind:      k,
		}
		if n == 0 {
			e.HarnessVersion = "2.1.332"
		}
		if payload != nil {
			b, err := json.Marshal(payload)
			if err != nil {
				panic(err)
			}
			e.Payload = b
		}
		out = append(out, e)
	}
	type m = map[string]any
	add(event.KindSessionStart, event.Agent{ID: "main", Model: "claude-opus"}, "", m{"cwd": "/work/demo", "permission_mode": "default"})
	add(event.KindAgentSpawn, event.Agent{ID: "a1", Type: "backend-engineer", ParentID: "main", ParentSource: "inferred"}, "add-auth", m{"transcript_path": "/t/agent-a1.jsonl"})
	add(event.KindAgentSpawn, event.Agent{ID: "b1", Type: "frontend-engineer", ParentID: "main", ParentSource: "inferred"}, "", m{"transcript_path": "/t/agent-b1.jsonl"})
	for i := 0; i < ringMessages; i++ {
		if i%100 == 0 {
			call := fmt.Sprintf("call-%04d", i)
			add(event.KindToolPre, event.Agent{ID: "a1"}, "add-auth", m{"tool": "Bash", "call_id": call, "summary": "Bash: step " + call})
			add(event.KindToolPost, event.Agent{ID: "a1"}, "add-auth", m{"tool": "Bash", "call_id": call})
		}
		k := msgKinds[i%len(msgKinds)]
		ag, change, peer := "a1", "add-auth", "b1"
		if i%2 == 1 {
			ag, change, peer = "b1", "", "a1"
		}
		p := m{"from": "main", "to": ag, "text": ringText(i)}
		if k == event.KindMsgReport || k == event.KindMsgError {
			p["from"], p["to"] = ag, "main"
		}
		if k == event.KindMsgRelay {
			p["via"] = peer
		}
		add(k, event.Agent{ID: ag}, change, p)
	}
	add("future.kind", event.Agent{ID: "main"}, "", m{"text": "only the cursor moves"})
	return out
}

// generated maps each generated session to its builder.
var generated = map[string]func() []event.Event{
	ringSession: ringEvents,
}

// TestGeneratedSessionsUpToDate: each generated log in testdata/sessions
// equals, event by event and compared as parsed JSON, what its generator
// builds (FR-72 golden set). -update rewrites the log.
func TestGeneratedSessionsUpToDate(t *testing.T) {
	for name, build := range generated {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			for _, e := range build() {
				b, err := json.Marshal(e)
				if err != nil {
					t.Fatal(err)
				}
				buf.Write(b)
				buf.WriteByte('\n')
			}
			path := filepath.Join(sessionsDir, name+eventsSuffix)
			if *update {
				if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			got := readEvents(t, path)
			want := build()
			if len(got) != len(want) {
				t.Fatalf("%s has %d events, generator builds %d (run with -update)", path, len(got), len(want))
			}
			for i := range want {
				g, _ := json.Marshal(got[i])
				w, _ := json.Marshal(want[i])
				if !reflect.DeepEqual(parse(t, "log", g), parse(t, "generator", w)) {
					t.Fatalf("event %d differs from the generator (run with -update)\nfile: %s\ngen:  %s", i+1, g, w)
				}
			}
		})
	}
}

// TestFR44GoldenRingOverflow checks the committed message-ring-overflow state
// against what FR-44 and the spec scenario "Capacity reached" require,
// computed from the generator and not from Fold: exactly MessageCapacity
// messages, the newest ones, oldest first; texts cut to MaxMessageText code
// points with truncated set only when cut; the cursor on the final
// unknown-kind event (FR-83, NFR-07).
func TestFR44GoldenRingOverflow(t *testing.T) {
	events := ringEvents()
	var msgs []event.Event
	for _, e := range events {
		if strings.HasPrefix(string(e.Kind), "msg.") {
			msgs = append(msgs, e)
		}
	}
	if len(msgs) != ringMessages || ringMessages <= MessageCapacity {
		t.Fatalf("generator built %d messages, want %d > %d", len(msgs), ringMessages, MessageCapacity)
	}
	raw, err := os.ReadFile(filepath.Join(sessionsDir, ringSession+stateSuffix))
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Messages []struct {
			ID        string `json:"id"`
			Kind      string `json:"kind"`
			Via       string `json:"via"`
			ChangeID  string `json:"change_id"`
			Text      string `json:"text"`
			Truncated bool   `json:"truncated"`
		} `json:"messages"`
		Cursor string `json:"cursor"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Messages) != MessageCapacity {
		t.Fatalf("FR-44: %d messages kept, want %d", len(st.Messages), MessageCapacity)
	}
	first := ringMessages - MessageCapacity // index of the oldest kept message
	for j, got := range st.Messages {
		i := first + j
		want := msgs[i]
		text, cut := []rune(ringText(i)), false
		if len(text) > MaxMessageText {
			text, cut = text[:MaxMessageText], true
		}
		if got.ID != want.ID || got.Kind != string(want.Kind) || got.ChangeID != want.ChangeID {
			t.Fatalf("FR-44: message %d is %s %s %q, want message %d: %s %s %q", j, got.ID, got.Kind, got.ChangeID, i, want.ID, want.Kind, want.ChangeID)
		}
		if got.Text != string(text) || got.Truncated != cut {
			t.Errorf("FR-44: message %d (index %d): %d code points truncated=%v, want %d truncated=%v", j, i, len([]rune(got.Text)), got.Truncated, len(text), cut)
		}
		if (want.Kind == event.KindMsgRelay) != (got.Via != "") {
			t.Errorf("message %d: via %q on %s", j, got.Via, got.Kind)
		}
	}
	if ringDroppedLong >= first || ringKeptLong < first {
		t.Fatalf("special messages fall on the wrong side of the ring: first kept %d", first)
	}
	if last := events[len(events)-1]; st.Cursor != last.ID || event.Known(last.Kind) {
		t.Errorf("FR-83: cursor %s, want the final unknown-kind event %s", st.Cursor, last.ID)
	}
}
