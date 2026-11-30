package transcript

import "testing"

// knownModelIDs are model ids as Anthropic's models overview lists them
// (docs.anthropic.com, "Models overview", checked 2026-11-30 against the
// ids the table was written for), each with its standard context window.
// Every windows entry must prefix at least one of them, and every one of
// them must get its window, so the table holds no guessed entry.
var knownModelIDs = map[string]int64{
	"claude-3-opus-20240229":     200_000,
	"claude-3-haiku-20240307":    200_000,
	"claude-3-5-sonnet-20241022": 200_000,
	"claude-3-5-haiku-20241022":  200_000,
	"claude-3-7-sonnet-20250219": 200_000,
	"claude-opus-4-20250514":     200_000,
	"claude-opus-4-1-20250805":   200_000,
	"claude-opus-4-5-20251101":   200_000,
	"claude-sonnet-4-20250514":   200_000,
	"claude-sonnet-4-5-20250929": 200_000,
	"claude-haiku-4-5-20251001":  200_000,
}

func TestWindowTableEntries(t *testing.T) {
	for prefix, w := range windows {
		matched := false
		for id, want := range knownModelIDs {
			if prefixMatch(id, prefix) {
				matched = true
				if w != want {
					t.Errorf("windows[%q] = %d, but documented %s has %d", prefix, w, id, want)
				}
			}
		}
		if !matched {
			t.Errorf("windows[%q] prefixes no documented model id; cite it in knownModelIDs or remove it", prefix)
		}
	}
	for id, want := range knownModelIDs {
		if got := Window(id); got != want {
			t.Errorf("Window(%q) = %d, documented %d", id, got, want)
		}
	}
}
