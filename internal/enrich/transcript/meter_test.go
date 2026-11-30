package transcript

import (
	"fmt"
	"testing"
)

// TestRecordContext pins the formula (FR-50, spec requirement "Peak context
// per agent"): input plus cache-read plus cache-creation tokens.
func TestRecordContext(t *testing.T) {
	tests := []struct {
		name string
		r    Record
		want int64
	}{
		{"sum of the three input counts (FR-50)", Record{InputTokens: 2, CacheRead: 3245, CacheCreation: 37796}, 41043},
		{"zero", Record{}, 0},
		{"negatives read as zero", Record{InputTokens: -5, CacheRead: 10, CacheCreation: -1}, 10},
		{"saturates", Record{InputTokens: maxContext, CacheRead: maxContext, CacheCreation: 1}, maxContext},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.r.Context(); got != tt.want {
				t.Errorf("Context() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestMeterStreamingPartials is the spec scenario "Streaming partial
// records": three partial records for one message id count as one turn,
// with the latest record's usage (FR-50).
func TestMeterStreamingPartials(t *testing.T) {
	var m meter
	for _, cc := range []int64{500, 600, 700} {
		m.add(Record{MessageID: "msg_p", InputTokens: 4, CacheRead: 1000, CacheCreation: cc})
	}
	if m.turns != 1 || m.peak() != 1704 || m.last != 1704 {
		t.Fatalf("turns %d peak %d last %d; want 1 turn, peak 1704", m.turns, m.peak(), m.last)
	}
	// A later, smaller record for the same id replaces it (latest wins).
	m.add(Record{MessageID: "msg_p", InputTokens: 4, CacheRead: 1000, CacheCreation: 100})
	if m.turns != 1 || m.peak() != 1104 {
		t.Fatalf("after a smaller record: turns %d peak %d; want 1, 1104", m.turns, m.peak())
	}
}

func TestMeterRules(t *testing.T) {
	t.Run("zero-size records are no measurement", func(t *testing.T) {
		var m meter
		m.add(Record{MessageID: "synthetic", Model: "<synthetic>"})
		if m.turns != 0 || m.peak() != 0 || m.model != "" {
			t.Fatalf("turns %d peak %d model %q", m.turns, m.peak(), m.model)
		}
	})
	t.Run("records without an id each count", func(t *testing.T) {
		var m meter
		m.add(Record{InputTokens: 5})
		m.add(Record{InputTokens: 3})
		if m.turns != 2 || m.peak() != 5 || m.last != 3 {
			t.Fatalf("turns %d peak %d last %d", m.turns, m.peak(), m.last)
		}
	})
	t.Run("latest non-empty model kept", func(t *testing.T) {
		var m meter
		m.add(Record{MessageID: "a", Model: "claude-opus-4-5", InputTokens: 1})
		m.add(Record{MessageID: "b", InputTokens: 1})
		if m.model != "claude-opus-4-5" {
			t.Fatalf("model %q", m.model)
		}
	})
	t.Run("evicted turns still count toward the peak", func(t *testing.T) {
		var m meter
		m.add(Record{MessageID: "big", InputTokens: 1_000_000})
		for i := range dedupeWindow + 10 {
			m.add(Record{MessageID: fmt.Sprint("m", i), InputTokens: int64(i + 1)})
		}
		if len(m.recent) != dedupeWindow {
			t.Fatalf("recent holds %d turns, want %d", len(m.recent), dedupeWindow)
		}
		if m.peak() != 1_000_000 || m.turns != dedupeWindow+11 {
			t.Fatalf("peak %d turns %d", m.peak(), m.turns)
		}
	})
}

// TestWindow covers the window table (FR-51, spec requirement "Context
// window denominator"): listed models get their window, unknown ones 0.
func TestWindow(t *testing.T) {
	tests := []struct {
		model string
		want  int64
	}{
		{"claude-opus-4-5-20251101", 200_000},
		{"claude-opus-4-1@20250805", 200_000},
		{"claude-opus-4", 200_000},
		{"claude-sonnet-4-5-20250929", 200_000},
		{"claude-haiku-4-5", 200_000},
		{"claude-3-7-sonnet-20250219", 200_000},
		{"us.anthropic.claude-sonnet-4-5-20250929-v1:0", 200_000},
		{"claude-sonnet-4-5[1m]", 1_000_000},
		{"claude-opus-40", 0},  // prefix boundary
		{"claude-opus-5-5", 0}, // not in the table
		{"<synthetic>", 0},     // not a model
		{"xclaude-opus-4", 0},  // no provider dot
		{"gpt-5", 0},           // another vendor
		{"", 0},                // unknown
		{"claude-sonnet-4-", 200_000},
	}
	for _, tt := range tests {
		if got := Window(tt.model); got != tt.want {
			t.Errorf("Window(%q) = %d, want %d", tt.model, got, tt.want)
		}
	}
	if got := windowFor("claude-opus-4-5", 200_001); got != 0 {
		t.Errorf("windowFor above the table window = %d, want 0 (larger window in use)", got)
	}
	if got := windowFor("claude-opus-4-5", 200_000); got != 200_000 {
		t.Errorf("windowFor at the window = %d, want 200000", got)
	}
}
