package store

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Scale data for the recovery requirement (event-store spec "Large log":
// 100,000 events recovered in under one second; NFR-02 100k events per
// session and 50 concurrent sub-agents; ARCHITECTURE §9 "100k events replay
// in well under a second").
const (
	scaleEventCount = 100_000
	scaleAgents     = 50
	scaleSession    = "scale"
)

// scaleSizes are the payload sizes recovered at scale: a small observational
// event and a tool event carrying about 1 KiB of tool I/O.
var scaleSizes = []struct {
	name    string
	payload int
}{
	{"payload=64B", 64},
	{"payload=1KiB", 1024},
}

const filler = "the quick brown fox jumps over the lazy dog while the crew writes specs "

// scaleEvents returns n deterministic, valid events for sid: fixed ids from
// idGen, timestamps baseTS + i ms, 50 sub-agents under main, kinds rotating
// over tool.pre, tool.post, msg.report and note, and a payload whose text
// field is payload bytes long.
func scaleEvents(tb testing.TB, sid string, n, payload int) []event.Event {
	tb.Helper()
	g := idGen()
	text := strings.Repeat(filler, payload/len(filler)+1)[:payload]
	kinds := []event.Kind{event.KindToolPre, event.KindToolPost, event.KindMsgReport, event.KindNote}
	out := make([]event.Event, n)
	for i := range out {
		agent := fmt.Sprintf("agent-%02d", i%scaleAgents)
		p, err := json.Marshal(struct {
			N    int    `json:"n"`
			Tool string `json:"tool"`
			Text string `json:"text"`
		}{i, "Bash", text})
		if err != nil {
			tb.Fatal(err)
		}
		e := event.Event{
			V:              event.SchemaVersion,
			ID:             g.New(),
			TS:             baseTS.Add(time.Duration(i) * time.Millisecond),
			Harness:        "claude-code",
			HarnessVersion: "2.1.332",
			SessionID:      sid,
			Agent: event.Agent{
				ID: agent, Type: "general-purpose",
				ParentID: event.MainAgentID, ParentSource: event.ParentInferred,
			},
			Kind:    kinds[i%len(kinds)],
			Payload: p,
		}
		if i%1000 == 0 { // spot-check validity without paying for 100k Validate calls
			if err := e.Validate(); err != nil {
				tb.Fatalf("scale event %d invalid: %v", i, err)
			}
		}
		out[i] = e
	}
	return out
}

// writeScaleLog writes evs as sessions/<sid>/events.jsonl under dir, encoded
// exactly as Append encodes them (json.Marshal plus '\n'), and returns the
// file size.
func writeScaleLog(tb testing.TB, dir, sid string, evs []event.Event) int64 {
	tb.Helper()
	sdir := filepath.Join(dir, sessionsDir, sid)
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		tb.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(sdir, logName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		tb.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	var size int64
	for _, e := range evs {
		line, err := json.Marshal(e)
		if err != nil {
			tb.Fatal(err)
		}
		line = append(line, '\n')
		n, err := w.Write(line)
		if err != nil {
			tb.Fatal(err)
		}
		size += int64(n)
	}
	if err := w.Flush(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return size
}

// foldStub is a projector-like consumer for the streaming start path: it
// keeps what a fold keeps (counts per agent and kind, the last id, a ring of
// the newest 200 message sizes) and never retains an event or its payload.
type foldStub struct {
	n       int
	lastID  string
	agents  map[string]int
	kinds   map[event.Kind]int
	ring    [200]int
	ringPos int
}

func newFoldStub() *foldStub {
	return &foldStub{agents: make(map[string]int), kinds: make(map[event.Kind]int)}
}

func (f *foldStub) apply(e event.Event) error {
	f.n++
	f.lastID = e.ID
	f.agents[e.Agent.ID]++
	f.kinds[e.Kind]++
	f.ring[f.ringPos] = len(e.Payload)
	f.ringPos = (f.ringPos + 1) % len(f.ring)
	return nil
}

// recoverOnce opens the store at dir and the session sid through the server
// start path (OpenSessionFunc, events streamed to fn) and returns the
// recovery, the open session and the time Open plus OpenSessionFunc took.
// The caller closes the store.
func recoverOnce(tb testing.TB, dir, sid string, fn func(event.Event) error) (*Store, *Session, Recovery, time.Duration) {
	tb.Helper()
	start := time.Now()
	st, err := Open(Options{Dir: dir, Keep: true, floor: func(string) error { return nil }})
	if err != nil {
		tb.Fatalf("Open: %v", err)
	}
	sess, rec, err := st.OpenSessionFunc(sid, fn)
	elapsed := time.Since(start)
	if err != nil {
		_ = st.Close()
		tb.Fatalf("OpenSessionFunc: %v", err)
	}
	return st, sess, rec, elapsed
}

// BenchmarkRecover100k_NFR02_NFR06 measures recovery of a 100,000-event
// session log (event-store "Large log"; NFR-02 scale; NFR-06 recovery by
// replay). Each iteration is one server start: Open, OpenSessionFunc
// (replay streamed into a fold, index, meta.json rewrite). Without -race it
// fails when any iteration takes one second or more.
//
//	go test -run '^$' -bench BenchmarkRecover100k -benchtime 3x ./internal/store
func BenchmarkRecover100k_NFR02_NFR06(b *testing.B) {
	for _, sz := range scaleSizes {
		b.Run(sz.name, func(b *testing.B) {
			dir := filepath.Join(b.TempDir(), "store")
			size := writeScaleLog(b, dir, scaleSession, scaleEvents(b, scaleSession, scaleEventCount, sz.payload))
			b.SetBytes(size)
			b.ReportAllocs()
			var worst time.Duration
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				fold := newFoldStub()
				st, _, rec, d := recoverOnce(b, dir, scaleSession, fold.apply)
				b.StopTimer()
				if rec.Recovered != scaleEventCount || fold.n != scaleEventCount || rec.TornBytes != 0 || rec.Skipped.Total() != 0 {
					b.Fatalf("recovered %d (folded %d) events, torn %d, skipped %+v; want %d, 0, none",
						rec.Recovered, fold.n, rec.TornBytes, rec.Skipped, scaleEventCount)
				}
				if err := st.Close(); err != nil {
					b.Fatal(err)
				}
				worst = max(worst, d)
				b.StartTimer()
			}
			b.StopTimer()
			b.ReportMetric(float64(worst.Microseconds())/1000, "worst-ms")
			b.ReportMetric(float64(size)/(1<<20), "log-MiB")
			if !raceEnabled && worst >= time.Second {
				b.Fatalf("NFR-02/NFR-06: recovering %d events took %v, want < 1s", scaleEventCount, worst)
			}
		})
	}
}

// recoveryTolerant bounds the fastest of three recovery starts when timing
// is not strict: twice the NFR-02/NFR-06 one second.
const recoveryTolerant = 2 * time.Second

// TestRecover100kUnderOneSecond_NFR02_NFR06 is the "Large log" scenario as a
// test: a 100,000-event log is streamed completely and in order, with a
// usable index, and recovery takes under one second on each of three timed
// starts through the server start path. Under -race the time bound is not
// asserted and only the correctness start runs. On CI (strictTiming false)
// the fastest of the three starts must stay under recoveryTolerant: shared
// runners measured 938 ms to 1.23 s per start where a local run takes about
// 0.2 s, so the strict bound flaked there (PR #20, Go 1.23 job), while a
// recovery three times slower than CI's still fails.
func TestRecover100kUnderOneSecond_NFR02_NFR06(t *testing.T) {
	if testing.Short() {
		t.Skip("100k-event recovery skipped in -short mode")
	}
	for _, sz := range scaleSizes {
		t.Run(sz.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "store")
			evs := scaleEvents(t, scaleSession, scaleEventCount, sz.payload)
			size := writeScaleLog(t, dir, scaleSession, evs)

			// Correctness start (untimed): every event streamed in log order.
			i := 0
			check := func(e event.Event) error {
				if i >= len(evs) {
					return fmt.Errorf("streamed more than %d events", len(evs))
				}
				w := evs[i]
				if e.ID != w.ID || e.Agent != w.Agent || e.Kind != w.Kind || string(e.Payload) != string(w.Payload) || !e.TS.Equal(w.TS) {
					return fmt.Errorf("event %d streamed as %s/%s, want %s/%s", i, e.ID, e.Kind, w.ID, w.Kind)
				}
				i++
				return nil
			}
			st, sess, rec, _ := recoverOnce(t, dir, scaleSession, check)
			if rec.Recovered != scaleEventCount || i != scaleEventCount || rec.Events != nil {
				t.Fatalf("recovered %d, streamed %d, Events len %d; want %d, %d, nil",
					rec.Recovered, i, len(rec.Events), scaleEventCount, scaleEventCount)
			}
			if rec.TornBytes != 0 || rec.Skipped.Total() != 0 {
				t.Fatalf("torn %d, skipped %+v; want 0, none", rec.TornBytes, rec.Skipped)
			}
			if rec.LastID != evs[len(evs)-1].ID {
				t.Errorf("LastID %s, want %s", rec.LastID, evs[len(evs)-1].ID)
			}
			// FR-83 at scale: the index built during recovery serves resume reads.
			for _, at := range []int{0, scaleEventCount / 2, scaleEventCount - 2} {
				got, err := sess.ReadAfter(evs[at].ID)
				if err != nil {
					t.Fatal(err)
				}
				if want := scaleEventCount - at - 1; len(got) != want || got[0].ID != evs[at+1].ID {
					t.Fatalf("ReadAfter(event %d): %d events, want %d starting at %s", at, len(got), want, evs[at+1].ID)
				}
			}
			if m := sess.Meta(); m.Events != scaleEventCount || m.LastID != rec.LastID {
				t.Errorf("meta after recovery: events %d last %s", m.Events, m.LastID)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			if raceEnabled {
				return
			}

			var times []time.Duration
			for run := 0; run < 3; run++ {
				fold := newFoldStub()
				st, _, rec, d := recoverOnce(t, dir, scaleSession, fold.apply)
				times = append(times, d)
				if rec.Recovered != scaleEventCount || fold.n != scaleEventCount {
					t.Fatalf("recovered %d, folded %d, want %d", rec.Recovered, fold.n, scaleEventCount)
				}
				if err := st.Close(); err != nil {
					t.Fatal(err)
				}
			}
			t.Logf("NFR-02/NFR-06: %d events, %.1f MiB, recovery per start %v (strict=%v)",
				scaleEventCount, float64(size)/(1<<20), times, strictTiming())
			if !strictTiming() {
				if best := min(times[0], times[1], times[2]); best >= recoveryTolerant {
					t.Errorf("NFR-02/NFR-06 (tolerant): fastest recovery of %d events took %v, want < %v", scaleEventCount, best, recoveryTolerant)
				}
				return
			}
			if worst := max(times[0], times[1], times[2]); worst >= time.Second {
				t.Errorf("NFR-02/NFR-06: recovery of %d events took %v, want < 1s on every start", scaleEventCount, worst)
			}
		})
	}
}
