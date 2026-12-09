package project

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// oversizedEvents returns events whose every cut field (payload content and
// identifiers, envelope identifiers) is size bytes long, unique to round r.
func oversizedEvents(r, size int) []event.Event {
	big := func(tag string) string {
		prefix := fmt.Sprintf("%s-%d-", tag, r)
		return prefix + strings.Repeat("x", size-len(prefix))
	}
	p := func(m map[string]string) string {
		b, err := json.Marshal(m)
		if err != nil {
			panic(err)
		}
		return string(b)
	}
	agent := fmt.Sprintf("a%d", r)
	set := func(e *event.Event) {
		e.Agent.Type, e.Agent.Model, e.HarnessVersion = big("type"), big("model"), big("hv")
		e.Agent.ParentID = big("parent")
	}
	return []event.Event{
		ev(r*10, event.KindSessionStart, agent, p(map[string]string{"cwd": big("cwd"), "permission_mode": big("pm")}), set),
		ev(r*10+1, event.KindToolPre, agent, p(map[string]string{"summary": big("sum"), "call_id": big("call")}), change(big("change"))),
		ev(r*10+2, event.KindApprovalRequest, agent, p(map[string]string{"request_id": big("req"), "tool": big("tool"), "command": big("cmd")})),
		ev(r*10+3, event.KindMsgRelay, agent, p(map[string]string{"from": big("from"), "to": big("to"), "via": big("via"), "text": big("text")})),
		ev(r*10+4, event.KindSessionEnd, big("agent-id"), p(map[string]string{"reason": big("reason")})),
		ev(r*10+5, event.KindToolPost, agent, p(map[string]string{"file": big("file")})),
	}
}

func heapAlloc() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// TestCutFieldsDoNotRetainInput: a projected field cut from an oversized
// input must not keep the input alive. Each round folds events with 19
// fields of 128 KiB into its own State and keeps every State; if a cut
// shared memory with its input, the rounds would retain 19 × 128 KiB each
// (about 57 MiB over 24 rounds). With copies, the states hold at most
// 2,000 or 256 code points per field.
func TestCutFieldsDoNotRetainInput(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates about 57 MiB transiently")
	}
	const rounds, size = 24, 128 << 10
	kept := make([]State, 0, rounds)
	before := heapAlloc()
	for r := 0; r < rounds; r++ {
		kept = append(kept, Fold(oversizedEvents(r, size)))
	}
	after := heapAlloc()
	// Sanity: the folds really cut the fields.
	s := kept[rounds-1]
	if len(s.Session.Cwd) != MaxMessageText || len(s.Session.HarnessVersion) != MaxIdentText || len(s.Changes) != 1 {
		t.Fatalf("fields not cut: cwd %d, harness_version %d, changes %d", len(s.Session.Cwd), len(s.Session.HarnessVersion), len(s.Changes))
	}
	if f := agentOf(t, s, fmt.Sprintf("a%d", rounds-1)).Files; len(f) != 1 || len(f[0]) != MaxIdentText {
		t.Fatalf("file not cut: %d entries", len(f))
	}
	grown := int64(after) - int64(before)
	// Each State keeps roughly 19 cut fields of at most 2 KB plus map and
	// struct overhead: well under 100 KiB. Allow 8 MiB in total for noise
	// (race detector shadow memory is not in HeapAlloc).
	const limit = 8 << 20
	t.Logf("heap grew %d KiB for %d states", grown>>10, len(kept))
	if grown > limit {
		t.Errorf("heap grew %d MiB after folding %d rounds of oversized fields, want < %d MiB: cut fields retain their input", grown>>20, rounds, limit>>20)
	}
	runtime.KeepAlive(kept)
}
