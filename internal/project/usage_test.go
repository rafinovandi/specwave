package project

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestPayloadCount pins the number rule the TypeScript reducer mirrors:
// typeof v === "number" && Number.isSafeInteger(v) && v >= 1.
func TestPayloadCount(t *testing.T) {
	tests := []struct {
		raw  string
		want int
	}{
		{`1`, 1},
		{`61003`, 61003},
		{`1.0`, 1},
		{`1e0`, 1},
		{`2e5`, 200000},
		{`9007199254740991`, 9007199254740991},
		{`9007199254740992`, 0}, // above 2^53 - 1
		{`1e400`, 0},
		{`0`, 0},
		{`-0`, 0},
		{`-3`, 0},
		{`2.5`, 0},
		{`"7"`, 0},
		{`null`, 0},
		{`true`, 0},
		{`[7]`, 0},
		{`{"n":7}`, 0},
	}
	for _, tt := range tests {
		p := payload{"n": json.RawMessage(tt.raw)}
		if got := p.count("n"); got != tt.want {
			t.Errorf("count(%s) = %d, want %d", tt.raw, got, tt.want)
		}
	}
	if got := (payload{}).count("n"); got != 0 {
		t.Errorf("absent: %d", got)
	}
}

func TestPayloadFlag(t *testing.T) {
	for raw, want := range map[string]bool{`true`: true, `false`: false, `"true"`: false, `1`: false, `null`: false} {
		if got := (payload{"f": json.RawMessage(raw)}).flag("f"); got != want {
			t.Errorf("flag(%s) = %v, want %v", raw, got, want)
		}
	}
}

// TestUsageTokensMeter checks the usage.tokens rule (FR-50, FR-51, FR-52):
// the latest valid peak and window win, unavailable hides the meter, and an
// event without a valid peak changes nothing.
func TestUsageTokensMeter(t *testing.T) {
	ts := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	ev := func(i int, agent, payload string) event.Event {
		return event.Event{
			ID: "01JDK3W8Q2M7X4T9B6N5W000" + string("0123456789"[i/10]) + string("0123456789"[i%10]),
			TS: ts.Add(time.Duration(i) * time.Millisecond), Harness: "claude-code", SessionID: "s1",
			Agent: event.Agent{ID: agent}, Kind: event.KindUsageTokens, Payload: json.RawMessage(payload),
		}
	}
	tests := []struct {
		name       string
		payloads   []string
		peak, wind int
	}{
		{"peak and window", []string{`{"context_tokens":5,"peak_context_tokens":7,"window":200000}`}, 7, 200000},
		{"unknown model: no window", []string{`{"peak_context_tokens":7}`}, 7, 0},
		{"latest window wins, even absent", []string{`{"peak_context_tokens":7,"window":200000}`, `{"peak_context_tokens":8}`}, 8, 0},
		{"lower later peak replaces (latest wins)", []string{`{"peak_context_tokens":9,"window":200000}`, `{"peak_context_tokens":8,"window":200000}`}, 8, 200000},
		{"zero reading ignored", []string{`{"peak_context_tokens":7,"window":200000}`, `{"peak_context_tokens":0,"window":1}`}, 7, 200000},
		{"unavailable hides", []string{`{"peak_context_tokens":7,"window":200000}`, `{"unavailable":true,"reason":"read_error"}`}, 0, 0},
		{"reading after unavailable", []string{`{"unavailable":true}`, `{"peak_context_tokens":9,"window":200000}`}, 9, 200000},
		{"not an object", []string{`{"peak_context_tokens":7}`, `[1]`, `"x"`}, 7, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := New()
			for i, p := range tt.payloads {
				s = Apply(s, ev(i, "a1", p))
			}
			ag := s.Agents["a1"]
			if ag == nil || ag.PeakContext != tt.peak || ag.ContextWindow != tt.wind {
				t.Fatalf("agent %+v; want peak %d window %d", ag, tt.peak, tt.wind)
			}
		})
	}
	t.Run("no agent", func(t *testing.T) {
		s := Apply(New(), ev(0, "", `{"peak_context_tokens":7}`))
		if len(s.Agents) != 0 {
			t.Fatalf("agents %v", s.Agents)
		}
	})
}
