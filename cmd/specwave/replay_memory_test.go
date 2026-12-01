package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// goResidentBytes is the Go runtime's resident estimate: memory it has mapped
// minus heap released to the OS (the measure of the api load tests).
func goResidentBytes() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 || s[1].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s[0].Value.Uint64() - s[1].Value.Uint64()
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// scaleID is a canonical, increasing ULID built from n.
func scaleID(n int) string {
	b := []byte("01JDK3W8Q20000000000000000")
	for i := 25; i >= 10 && n > 0; i-- {
		b[i] = crockford[n%32]
		n /= 32
	}
	return string(b)
}

// writeScaleRecording writes n events shaped like the store scale test's
// session (50 sub-agents, fixed ids and times, tool events carrying a payload
// of the given size) and returns the path.
func writeScaleRecording(t *testing.T, n, payload int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scale.events.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	text := strings.Repeat("a", payload)
	base := time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC)
	for i := 1; i <= n; i++ {
		e := event.Event{
			ID: scaleID(i), TS: base.Add(time.Duration(i) * time.Millisecond), Harness: "claude-code",
			SessionID: "scale", Agent: event.Agent{ID: fmt.Sprintf("sub-%02d", i%50)}, Kind: event.KindToolPost,
			Payload: []byte(fmt.Sprintf(`{"tool":"Bash","call_id":"c%d","output":%q}`, i, text)),
		}
		if i == 1 {
			e.Kind, e.Agent.ID, e.Payload = event.KindSessionStart, "main", nil
		}
		line, err := e.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		w.Write(line)
		w.WriteByte('\n')
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return path
}

// countCrew reads one whole stream and counts its messages.
func countCrew(url, token string) (int, error) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	r := bufio.NewReaderSize(res.Body, 64<<10)
	n := 0
	for {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			continue // the tail of a long data line
		}
		if bytes.HasPrefix(line, []byte("event: crew")) {
			n++
		}
		if err != nil {
			if err == io.EOF {
				return n, nil
			}
			return n, err
		}
	}
}

// NFR-02 (TRD §6): replay stays within the memory budget. A recording of
// 100k events, with small and with 1 KiB payloads, replayed through the real
// command (the same run() the binary calls) to 10 SSE clients that each read
// the whole stream, peaks below 150 MB resident (Go runtime estimate, as the
// load tests measure it) and does not grow with the file. Round 1 held every
// event and every frame: 176 MB resident at 64 B payloads and 503 MB at 1 KiB
// (stage 5 QA). Asserted without the race detector; with it the scale is cut
// and the figures only logged.
func TestReplayStaysWithinNFR02(t *testing.T) {
	if testing.Short() {
		t.Skip("scale test")
	}
	events := 100_000
	if raceEnabled {
		events = 10_000
	}
	for _, payload := range []int{64, 1024} {
		t.Run(fmt.Sprintf("payload_%dB", payload), func(t *testing.T) {
			path := writeScaleRecording(t, events, payload)
			fi, _ := os.Stat(path)
			runtime.GC()
			debug.FreeOSMemory()
			baseline := goResidentBytes()

			var peak atomic.Uint64
			stop := make(chan struct{})
			sampled := make(chan struct{})
			go func() {
				defer close(sampled)
				for {
					if r := goResidentBytes(); r > peak.Load() {
						peak.Store(r)
					}
					select {
					case <-stop:
						return
					case <-time.After(2 * time.Millisecond):
					}
				}
			}()

			s := startReplayWithin(t, 2*time.Minute, t.TempDir(), path)
			const clients = 10
			counts := make([]int, clients)
			errs := make([]error, clients)
			var wg sync.WaitGroup
			for i := 0; i < clients; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					counts[i], errs[i] = countCrew(s.base+"/v1/stream", s.token)
				}()
			}
			wg.Wait()
			close(stop)
			<-sampled
			for i := range counts {
				if errs[i] != nil || counts[i] != events {
					t.Errorf("client %d: %d messages, %v; want %d", i, counts[i], errs[i], events)
				}
			}
			t.Logf("%d events of %d bytes (file %.1f MB), %d clients: Go resident baseline %.1f MB, peak %.1f MB, race %v",
				events, payload, float64(fi.Size())/1e6, clients, float64(baseline)/1e6, float64(peak.Load())/1e6, raceEnabled)
			if !raceEnabled && peak.Load() >= 150_000_000 {
				t.Errorf("NFR-02: Go resident peak %.1f MB with %d events of %d bytes and %d clients, want < 150 MB",
					float64(peak.Load())/1e6, events, payload, clients)
			}
			s.stop(t)
		})
	}
}

// The memory limit the command sets is restored when it stops, and a
// GOMEMLIMIT the user set is left alone.
func TestLimitReplayMemory(t *testing.T) {
	prev := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(prev)

	debug.SetMemoryLimit(math.MaxInt64) // math.MaxInt64: no limit set
	restore := limitReplayMemory()
	if got := debug.SetMemoryLimit(-1); got != replayMemoryLimit {
		t.Errorf("limit = %d, want %d", got, replayMemoryLimit)
	}
	restore()
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Errorf("limit after restore = %d, want no limit", got)
	}

	debug.SetMemoryLimit(512 << 20) // the user's own GOMEMLIMIT
	limitReplayMemory()()
	if got := debug.SetMemoryLimit(-1); got != 512<<20 {
		t.Errorf("a user's limit was changed to %d", got)
	}
}
