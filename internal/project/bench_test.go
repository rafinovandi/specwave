package project

import (
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// BenchmarkFold100k folds 100,000 events of a busy session (ARCHITECTURE §6:
// no persistent data structures needed at this size). A third are messages,
// so the ring is full for most of the run.
func BenchmarkFold100k(b *testing.B) {
	const n = 100_000
	events := make([]event.Event, 0, n)
	agents := []string{"main", "a1", "a2", "a3"}
	for i := 0; len(events) < n; i++ {
		a := agents[i%len(agents)]
		events = append(events,
			ev(i*3, event.KindToolPre, a, `{"tool":"Bash","summary":"Bash: go test ./...","call_id":"c"}`, change("add-auth")),
			ev(i*3+1, event.KindToolPost, a, `{"tool":"Bash","call_id":"c","duration_ms":12}`),
			ev(i*3+2, event.KindMsgReport, a, `{"from":"a1","to":"main","text":"Group 2 done; tests pass."}`),
		)
	}
	events = events[:n]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := Fold(events)
		if len(s.Messages) != MessageCapacity {
			b.Fatalf("messages = %d", len(s.Messages))
		}
	}
}
