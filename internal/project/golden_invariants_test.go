package project

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// readGoldenState decodes a committed <name>.state.json (or
// <name>.expected.json): the contract, read without the projector.
func readGoldenState(t *testing.T, name string) State {
	t.Helper()
	path := statePath(name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s State
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("%s: %v", filepath.Base(path), err)
	}
	return s
}

// TestGoldenStateInvariants checks each committed expected state against the
// state-projection requirements directly, so a golden regenerated with
// -update from a wrong projector cannot pass review unnoticed.
func TestGoldenStateInvariants(t *testing.T) {
	for _, gs := range loadSessions(t) {
		t.Run(gs.name, func(t *testing.T) {
			s := readGoldenState(t, gs.name)

			// FR-83: cursor is the id of the last applied event.
			if last := gs.events[len(gs.events)-1].ID; s.Cursor != last {
				t.Errorf("FR-83: cursor %s, want last event %s", s.Cursor, last)
			}

			// FR-34: an agent is blocked exactly while it has a pending
			// request, unless it has ended (done or failed are final until
			// the next spawn or session start).
			pending := map[string]bool{}
			for id, r := range s.Requests {
				if r.ID != id {
					t.Errorf("requests[%q].id = %q", id, r.ID)
				}
				if (r.Status == RequestPending) != r.DecidedAt.IsZero() {
					t.Errorf("request %s: status %s with decided_at %v", id, r.Status, r.DecidedAt)
				}
				if r.Status == RequestPending && r.AgentID != "" {
					pending[r.AgentID] = true
				}
			}
			for id, a := range s.Agents {
				if a.ID != id {
					t.Errorf("agents[%q].id = %q", id, a.ID)
				}
				ended := a.Status == AgentDone || a.Status == AgentFailed
				if pending[id] && !ended && a.Status != AgentBlocked {
					t.Errorf("FR-34: agent %s is %s with a pending request, want blocked", id, a.Status)
				}
				if a.Status == AgentBlocked && !pending[id] {
					t.Errorf("FR-34: agent %s is blocked with no pending request", id)
				}
				if ended == a.EndedAt.IsZero() {
					t.Errorf("FR-34: agent %s is %s with ended_at %v", id, a.Status, a.EndedAt)
				}
				// FR-33: a change id is empty (Unassigned) or a known change.
				if _, ok := s.Changes[a.ChangeID]; a.ChangeID != "" && !ok {
					t.Errorf("FR-33: agent %s has change %q, not in changes", id, a.ChangeID)
				}
				if a.Activity == "" && a.ActivityCallID != "" {
					t.Errorf("FR-30: agent %s has activity_call_id %q without activity", id, a.ActivityCallID)
				}
				// FR-30, ADR-077 (crew-card-liveliness): files is always
				// present, at most MaxFilesPerAgent distinct non-empty
				// entries of at most MaxIdentText code points each.
				if a.Files == nil || len(a.Files) > MaxFilesPerAgent {
					t.Errorf("FR-30: agent %s files absent or over %d: %d entries", id, MaxFilesPerAgent, len(a.Files))
				}
				seenFiles := map[string]bool{}
				for _, f := range a.Files {
					if f == "" || !utf8.ValidString(f) || utf8.RuneCountInString(f) > MaxIdentText || seenFiles[f] {
						t.Errorf("FR-30: agent %s file %q is empty, not UTF-8, over %d code points, or repeated", id, f, MaxIdentText)
					}
					seenFiles[f] = true
				}
			}

			// FR-32: run groups agree with the agents' parent, type and
			// change.
			checkGroups(t, s)

			// Change order is 0..n-1 in order of first appearance.
			seen := make([]bool, len(s.Changes))
			for id, c := range s.Changes {
				if c.ID != id || c.Order < 0 || c.Order >= len(seen) || seen[c.Order] {
					t.Errorf("change %s: id %q order %d not a permutation of 0..%d", id, c.ID, c.Order, len(seen)-1)
					continue
				}
				seen[c.Order] = true
			}

			// FR-44: at most MessageCapacity messages, oldest first, each at
			// most MaxMessageText code points, truncated only when cut to
			// exactly the limit.
			if len(s.Messages) > MessageCapacity {
				t.Errorf("FR-44: %d messages, capacity %d", len(s.Messages), MessageCapacity)
			}
			for i, m := range s.Messages {
				n := utf8.RuneCountInString(m.Text)
				if n > MaxMessageText || (m.Truncated && n != MaxMessageText) {
					t.Errorf("FR-44: message %s: %d code points, truncated=%v", m.ID, n, m.Truncated)
				}
				if i > 0 && m.ID <= s.Messages[i-1].ID {
					t.Errorf("FR-44: message %s is not newer than %s", m.ID, s.Messages[i-1].ID)
				}
			}
		})
	}
}

// TestNFR07GoldenUnknownKindsOnlyMoveCursor: in every golden session,
// removing the events of unknown kind and the notes gives the same state
// except the cursor (spec: Tolerance of unknown kinds).
func TestNFR07GoldenUnknownKindsOnlyMoveCursor(t *testing.T) {
	sessions := loadSessions(t)
	// Counted over the whole set before any subtest runs, so a -run filter
	// that selects one session cannot fail the minimum.
	ignored := 0
	for _, gs := range sessions {
		for _, e := range gs.events {
			if !event.Known(e.Kind) || e.Kind == event.KindNote {
				ignored++
			}
		}
	}
	if ignored < 3 {
		t.Errorf("golden set has %d unknown-kind or note events, want at least 3", ignored)
	}
	for _, gs := range sessions {
		t.Run(gs.name, func(t *testing.T) {
			var kept []event.Event
			for _, e := range gs.events {
				if event.Known(e.Kind) && e.Kind != event.KindNote {
					kept = append(kept, e)
				}
			}
			full, filtered := Fold(gs.events), Fold(kept)
			full.Cursor, filtered.Cursor = "", ""
			if !bytes.Equal(marshalState(t, full), marshalState(t, filtered)) {
				t.Errorf("NFR-07: unknown kinds or notes changed more than the cursor")
			}
		})
	}
}

// TestFR44GoldenTruncationBoundaries pins the message-truncation session:
// code points, not bytes or UTF-16 units, are counted, and truncated is set
// only when text was cut (spec scenario "Long body").
func TestFR44GoldenTruncationBoundaries(t *testing.T) {
	s := readGoldenState(t, "message-truncation")
	want := []struct {
		kind      string
		runes     int
		truncated bool
		tail      string
	}{
		{"msg.brief", 2000, true, "x"},            // 5,000 ASCII
		{"msg.report", 2000, false, "y"},          // exactly the limit
		{"msg.relay", 2000, true, "z"},            // one over
		{"msg.followup", 2000, false, "界"},        // 6,000 bytes, 2,000 code points
		{"msg.resume", 2000, true, "a\U0001F642"}, // 2,001 UTF-16 units kept: pair not split
		{"msg.error", 2000, true, "bé"},          // combining mark counted on its own
		{"msg.brief", 0, false, ""},               // no text
		{"msg.report", 0, false, ""},              // non-string text
		{"msg.report", 28, false, " done"},        // HTML-sensitive text kept verbatim
	}
	if len(s.Messages) != len(want) {
		t.Fatalf("FR-44: %d messages, want %d", len(s.Messages), len(want))
	}
	for i, w := range want {
		m := s.Messages[i]
		n := utf8.RuneCountInString(m.Text)
		if m.Kind != w.kind || n != w.runes || m.Truncated != w.truncated || len(m.Text) < len(w.tail) || m.Text[len(m.Text)-len(w.tail):] != w.tail {
			t.Errorf("FR-44: message %d: %s %d code points truncated=%v tail %q; want %s %d %v %q",
				i, m.Kind, n, m.Truncated, m.Text[max(0, len(m.Text)-8):], w.kind, w.runes, w.truncated, w.tail)
		}
	}
	if s.Messages[8].Text != "</script><b>bold</b> &  done" {
		t.Errorf("SEC-09: text not kept verbatim: %q", s.Messages[8].Text)
	}
	if s.Messages[4].Via != "" || s.Messages[2].Via != "b1" {
		t.Errorf("via: relay %q, resume %q", s.Messages[2].Via, s.Messages[4].Via)
	}
}
