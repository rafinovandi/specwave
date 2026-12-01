package api

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/store"
)

// countingReaderAt counts the reads of the recording file.
type countingReaderAt struct {
	r     io.ReaderAt
	reads atomic.Int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	c.reads.Add(1)
	return c.r.ReadAt(p, off)
}

// getVia sends one GET with the token straight to h.
func getVia(h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "127.0.0.1:" + fmt.Sprint(testPort)
	req.Header.Set("Authorization", "Bearer "+goodToken)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func streamBody(t *testing.T, h http.Handler) string {
	t.Helper()
	rr := getVia(h, "/v1/stream")
	if rr.Code != http.StatusOK {
		t.Fatalf("stream = %d %s", rr.Code, rr.Body.String())
	}
	return rr.Body.String()
}

// The server holds an offset index, not the recording (NFR-02): every
// stream request reads the file again, and a line that changed after the
// scan is judged by what the file holds now, never by a copy kept from the
// scan. Holding the events or their frames (the round 1 shape) reads the
// file once, at the scan, and fails the first check.
func TestReplayStreamsReadTheFilePerRequest_NFR02(t *testing.T) {
	data := replayLog(t, replayEvent(1, event.KindSessionStart), replayEvent(2, event.KindNote), replayEvent(3, event.KindNote))
	mem := bytes.NewReader(data)
	src := &countingReaderAt{r: mem}
	rec, skipped, err := ScanRecording(src, int64(len(data)))
	if err != nil || skipped != 0 || rec.Len() != 3 {
		t.Fatalf("scan: %v, skipped %d, %d events", err, skipped, rec.Len())
	}
	afterScan := src.reads.Load()
	h := NewHandler(Options{Port: testPort, Token: goodToken, Replay: rec})

	body := streamBody(t, h)
	if got := strings.Count(body, "event: crew\n"); got != 3 {
		t.Fatalf("%d messages, want 3:\n%s", got, body)
	}
	afterOne := src.reads.Load()
	if afterOne <= afterScan {
		t.Fatalf("the stream read the file %d times, the scan %d: events are held in memory", afterOne, afterScan)
	}
	streamBody(t, h)
	if src.reads.Load() <= afterOne {
		t.Error("a second stream did not read the file again")
	}

	// The state and the session list come from the scan alone.
	before := src.reads.Load()
	for _, p := range []string{"/v1/state", "/v1/sessions"} {
		if rr := getVia(h, p); rr.Code != http.StatusOK {
			t.Errorf("%s = %d", p, rr.Code)
		}
	}
	if src.reads.Load() != before {
		t.Error("state or sessions read the file")
	}

	// A line whose id is corrupted after the scan (same length, so the
	// offsets hold) is skipped, not served from a copy.
	bad := bytes.Index(data, []byte("X00002"))
	data[bad-1] = '}'
	body = streamBody(t, h)
	if got := strings.Count(body, "event: crew\n"); got != 2 || strings.Contains(body, "X00002") {
		t.Errorf("a line broken after the scan: %d messages, want 2:\n%s", got, body)
	}
}

// Offsets stay right across every line shape the scan sees: a CRLF line
// end, blank lines, an unreadable line, an over-long line, and a last line
// with no newline. The stream sends exactly the valid events, in order,
// byte for byte what hub.Encode gives (FR-72, NFR-07).
func TestScanRecordingLineShapes(t *testing.T) {
	e1, e2, e3, e4 := replayEvent(1, event.KindSessionStart), replayEvent(2, "future.kind"), replayEvent(3, event.KindNote), replayEvent(4, event.KindNote)
	line := func(e event.Event) []byte { b, _ := e.MarshalJSON(); return b }
	var b bytes.Buffer
	b.Write(line(e1))
	b.WriteString("\r\n\n\r\n")
	b.WriteString("{not json}\n")
	b.Write(line(e2))
	b.WriteString("\n")
	b.Write(bytes.Repeat([]byte("x"), store.MaxLineBytes+10)) // over-long
	b.WriteString("\n")
	b.WriteString(strings.Repeat("y", 200<<10) + "\r\n") // longer than the read buffer, still unreadable
	b.Write(line(e3))
	b.WriteString("\r\n")
	b.Write(line(e4)) // no line end
	data := b.Bytes()

	rec, skipped, err := ScanRecording(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if rec.Len() != 4 || skipped != 3 {
		t.Fatalf("%d events, %d skipped; want 4 and 3", rec.Len(), skipped)
	}
	var want bytes.Buffer
	for _, e := range []event.Event{e1, e2, e3, e4} {
		f, err := hub.Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		want.Write(f.Data)
	}
	got := streamBody(t, NewHandler(Options{Port: testPort, Token: goodToken, Replay: rec}))
	if got != want.String() {
		t.Errorf("stream differs from the encoded events:\n got %q\nwant %q", got, want.String())
	}
}

// A recording of one very long valid line next to short ones scans with the
// right offsets (the line is longer than the scan buffer).
func TestScanRecordingLongValidLine(t *testing.T) {
	long := replayEvent(2, event.KindNote)
	long.Payload = []byte(`{"text":"` + strings.Repeat("a", 300<<10) + `"}`)
	data := replayLog(t, replayEvent(1, event.KindNote), long, replayEvent(3, event.KindNote))
	rec := replayRecording(t, data)
	body := streamBody(t, NewHandler(Options{Port: testPort, Token: goodToken, Replay: rec}))
	if got := strings.Count(body, "event: crew\n"); got != 3 || !strings.Contains(body, "X00003") {
		t.Errorf("%d messages, want 3", got)
	}
}

// The server keeps nothing of the recording but its index and fold (NFR-02,
// ARCHITECTURE §9): after the scan and after streams to 10 clients, the live
// heap is far below the file, for small and large payloads. Holding the
// events, or their encoded frames, as round 1 did, keeps 130 MB or more of
// the 1 KiB file live and fails the bound. The resident peak with 10 clients
// is measured end to end in cmd/specwave (TestReplayStaysWithinNFR02). With
// the race detector the file has 10k events and one client reads the stream.
func TestReplayHoldsOnlyAnIndex_NFR02(t *testing.T) {
	if testing.Short() {
		t.Skip("scale test")
	}
	events, clients := 100_000, 10
	if raceEnabled {
		events, clients = 10_000, 1 // the race detector multiplies the scan and stream cost
	}
	for _, payload := range []int{64, 1024} {
		t.Run(fmt.Sprintf("payload_%dB", payload), func(t *testing.T) {
			path := writeRecording(t, events, payload)
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			fi, _ := f.Stat()
			settleHeap()
			var before runtime.MemStats
			runtime.ReadMemStats(&before)

			rec, skipped, err := ScanRecording(f, fi.Size())
			if err != nil || skipped != 0 || rec.Len() != events {
				t.Fatalf("scan: %v, skipped %d, %d events, want %d", err, skipped, rec.Len(), events)
			}
			// The handler checks Host against the listener's port.
			srv := httptest.NewUnstartedServer(nil)
			srv.Start()
			defer srv.Close()
			srv.Config.Handler = NewHandler(Options{Port: portOf(t, srv.Listener.Addr().String()), Token: goodToken, Replay: rec})

			live := func(when string) {
				runtime.GC()
				runtime.GC()
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				grew := int64(m.HeapAlloc) - int64(before.HeapAlloc)
				t.Logf("%s: live heap grew by %.1f MB (file %.1f MB, %d events of %d bytes)", when, float64(grew)/1e6, float64(fi.Size())/1e6, events, payload)
				if grew > 16<<20 {
					t.Errorf("NFR-02: %s: the live heap grew by %.1f MB for a %.1f MB recording; want an index only (< 16 MB)", when, float64(grew)/1e6, float64(fi.Size())/1e6)
				}
			}
			live("after the scan")

			var wg sync.WaitGroup
			counts := make([]int, clients)
			errs := make([]error, clients)
			for i := 0; i < clients; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					counts[i], errs[i] = readStream(srv.URL+"/v1/stream", srv.Client())
				}()
			}
			wg.Wait()
			for i := range counts {
				if errs[i] != nil || counts[i] != events {
					t.Errorf("client %d: %d frames, %v; want %d", i, counts[i], errs[i], events)
				}
			}
			live("after the streams")
			runtime.KeepAlive(rec)
		})
	}
}

// readStream reads one whole stream and counts its messages.
func readStream(url string, c *http.Client) (int, error) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+goodToken)
	res, err := c.Do(req)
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

func portOf(t *testing.T, addr string) int {
	t.Helper()
	var p int
	if _, err := fmt.Sscanf(addr[strings.LastIndex(addr, ":")+1:], "%d", &p); err != nil {
		t.Fatal(err)
	}
	return p
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// replayID is a canonical, increasing ULID built from n.
func replayID(n int) string {
	b := []byte("01JDK3W8Q2" + "0000000000000000")
	for i := 25; i >= 10 && n > 0; i-- {
		b[i] = crockford[n%32]
		n /= 32
	}
	return string(b)
}

// writeRecording writes n events like the store scale test's session (50
// sub-agents, fixed ids and times, tool events with a payload of the given
// size) to a file and returns its path.
func writeRecording(t *testing.T, n, payload int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.events.jsonl")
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
			ID: replayID(i), TS: base.Add(time.Duration(i) * time.Millisecond), Harness: "claude-code",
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

// A canonical line that is unchanged since the scan is framed from its own
// bytes, without decoding it again (NFR-02): ten clients decoding and
// encoding every event each produced garbage the collector could not keep up
// with under load. Decoding every line allocates several objects per event;
// the fast path allocates a few for the whole stream. The frame is the one
// hub.Encode gives, byte for byte.
func TestReplayFramesCanonicalLinesWithoutDecoding_NFR02(t *testing.T) {
	const n = 1000
	events := make([]event.Event, n)
	for i := range events {
		events[i] = replayEvent(i%100, event.KindNote)
		events[i].ID = replayID(i + 1)
	}
	data := replayLog(t, events...)
	rec := replayRecording(t, data)
	if rec.Len() != n {
		t.Fatalf("%d events, want %d", rec.Len(), n)
	}
	for i, sp := range rec.lines {
		if sp.n&canonicalBit == 0 {
			t.Fatalf("line %d of a store-shaped log is not marked canonical", i)
		}
	}
	i := 0
	if err := rec.eachFrame(func(f hub.Frame) bool {
		want, err := hub.Encode(events[i])
		if err != nil || !bytes.Equal(f.Data, want.Data) {
			t.Fatalf("frame %d = %q, want %q (%v)", i, f.Data, want.Data, err)
		}
		i++
		return true
	}); err != nil || i != n {
		t.Fatalf("eachFrame: %v, %d frames, want %d", err, i, n)
	}
	allocs := testing.AllocsPerRun(5, func() {
		_ = rec.eachFrame(func(hub.Frame) bool { return true })
	})
	if allocs > 50 {
		t.Errorf("a stream of %d canonical events made %.0f allocations; want a few (no decode per event)", n, allocs)
	}
}

// A line that is not canonical, or that changed after the scan, is judged by
// its content: re-encoded to the canonical frame, skipped when it no longer
// decodes, and framed from what the file holds now when it changed to
// another valid event. The CRC saved at the scan, not the length, tells
// whether the line may be framed as it is.
func TestReplayFallsBackToDecodeForOtherLines_NFR02(t *testing.T) {
	e1, e2, e3 := replayEvent(1, event.KindSessionStart), replayEvent(2, event.KindNote), replayEvent(3, event.KindNote)
	line := func(e event.Event) string { b, _ := e.MarshalJSON(); return string(b) }
	// e2 written with spaces after the colons: valid, not canonical.
	spaced := strings.Replace(line(e2), `":`, `": `, -1)
	data := []byte(line(e1) + "\n" + spaced + "\n" + line(e3) + "\n")
	rec := replayRecording(t, data)
	if rec.Len() != 3 {
		t.Fatalf("%d events, want 3", rec.Len())
	}
	if rec.lines[0].n&canonicalBit == 0 || rec.lines[1].n&canonicalBit != 0 || rec.lines[2].n&canonicalBit == 0 {
		t.Fatalf("canonical marks = %v %v %v, want true false true",
			rec.lines[0].n&canonicalBit != 0, rec.lines[1].n&canonicalBit != 0, rec.lines[2].n&canonicalBit != 0)
	}
	h := NewHandler(Options{Port: testPort, Token: goodToken, Replay: rec})
	var want bytes.Buffer
	for _, e := range []event.Event{e1, e2, e3} {
		f, _ := hub.Encode(e)
		want.Write(f.Data)
	}
	if got := streamBody(t, h); got != want.String() {
		t.Errorf("the spaced line was not re-encoded:\n got %q\nwant %q", got, want.String())
	}

	// The third line changes after the scan to another valid event of the
	// same length (the session id): the stream sends what the file holds.
	at := bytes.LastIndex(data, []byte("replay-session"))
	copy(data[at:], "replay-sessioN")
	got := streamBody(t, h)
	if !strings.Contains(got, `"session_id":"replay-sessioN"`) || strings.Count(got, "event: crew\n") != 3 {
		t.Errorf("a line changed after the scan was framed from the scan:\n%s", got)
	}
	// And to a line that no longer decodes: skipped.
	copy(data[at-3:], "}}}")
	if got := streamBody(t, h); strings.Count(got, "event: crew\n") != 2 {
		t.Errorf("a line broken after the scan was sent:\n%s", got)
	}
}

// Ten clients on a recording that is not canonical all finish with every
// event, though only two of them decode and encode at a time.
func TestReplayFallbackStreamsComplete_NFR02(t *testing.T) {
	const n = 300
	var b bytes.Buffer
	for i := 1; i <= n; i++ {
		e := replayEvent(i%100, event.KindNote)
		e.ID = replayID(i)
		l, _ := e.MarshalJSON()
		b.WriteString(strings.Replace(string(l), `":`, `": `, -1))
		b.WriteByte('\n')
	}
	rec := replayRecording(t, b.Bytes())
	if rec.Len() != n {
		t.Fatalf("%d events, want %d", rec.Len(), n)
	}
	srv := httptest.NewUnstartedServer(nil)
	srv.Start()
	defer srv.Close()
	srv.Config.Handler = NewHandler(Options{Port: portOf(t, srv.Listener.Addr().String()), Token: goodToken, Replay: rec})
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := readStream(srv.URL+"/v1/stream", srv.Client()); err != nil || got != n {
				t.Errorf("client %d: %d messages, %v; want %d", i, got, err, n)
			}
		}()
	}
	wg.Wait()
}
