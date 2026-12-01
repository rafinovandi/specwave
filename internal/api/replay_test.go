package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// replayEvent is a valid event with a canonical id built from n.
func replayEvent(n int, kind event.Kind) event.Event {
	id := "01JDK3W8Q2M7X4T9B6N5X000" + strconv.Itoa(n/10) + strconv.Itoa(n%10)
	return event.Event{
		ID: id, TS: time.Date(2026, 11, 28, 7, 0, n, 0, time.UTC), Harness: "claude-code",
		SessionID: "replay-session", Agent: event.Agent{ID: "main"}, Kind: kind,
	}
}

// replayLog is the recording file of events, one line each.
func replayLog(t *testing.T, events ...event.Event) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, e := range events {
		line, err := e.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// replayRecording scans data as a recording file.
func replayRecording(t *testing.T, data []byte) *Recording {
	t.Helper()
	rec, _, err := ScanRecording(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func replayServerFor(t *testing.T, events ...event.Event) (*httptest.Server, int) {
	t.Helper()
	var port int
	srv := httptest.NewUnstartedServer(nil)
	srv.Start()
	t.Cleanup(srv.Close)
	u := srv.Listener.Addr().String()
	port, _ = strconv.Atoi(u[strings.LastIndex(u, ":")+1:])
	srv.Config.Handler = NewHandler(Options{Port: port, Token: goodToken, Replay: replayRecording(t, replayLog(t, events...))})
	return srv, port
}

func replayGet(t *testing.T, srv *httptest.Server, method, path, auth string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// Replay mode sends every event with a canonical id, in file order, keeps
// unknown kinds, drops an event that cannot be an SSE message, and ends
// (FR-72, NFR-07, ADR-058).
func TestReplayStreamSendsEveryEventThenEnds(t *testing.T) {
	bad := replayEvent(3, event.KindNote)
	bad.ID = "not-a-ulid"
	srv, _ := replayServerFor(t, replayEvent(1, event.KindSessionStart), replayEvent(2, "future.kind"), bad, replayEvent(4, event.KindNote))
	code, body := replayGet(t, srv, http.MethodGet, "/v1/stream", "Bearer "+goodToken)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if got := strings.Count(body, "event: crew\n"); got != 3 {
		t.Errorf("%d crew messages, want 3:\n%s", got, body)
	}
	i1, i2, i4 := strings.Index(body, "X00001"), strings.Index(body, "X00002"), strings.Index(body, "X00004")
	if !(0 < i1 && i1 < i2 && i2 < i4) || strings.Contains(body, "not-a-ulid") {
		t.Errorf("events out of order, or the bad id was sent:\n%s", body)
	}
}

// An empty recording serves an empty state and no session; every mutating
// route is 409 behind the token, and the route list matches the TRD table
// (FR-72, SEC-07, SEC-02; ADR-058).
func TestReplayMutationRoutes(t *testing.T) {
	srv, _ := replayServerFor(t)
	if code, body := replayGet(t, srv, http.MethodGet, "/v1/sessions", "Bearer "+goodToken); code != http.StatusOK || !strings.Contains(body, `"sessions":[]`) {
		t.Errorf("sessions = %d %s", code, body)
	}
	if code, body := replayGet(t, srv, http.MethodGet, "/v1/state", "Bearer "+goodToken); code != http.StatusOK || !strings.Contains(body, `"cursor":""`) {
		t.Errorf("state = %d %s", code, body)
	}
	for _, p := range replayMutations {
		method, pattern, _ := strings.Cut(p, " ")
		path := strings.NewReplacer("{id}", "x", "{note_id}", "n").Replace(pattern)
		if code, body := replayGet(t, srv, method, path, "Bearer "+goodToken); code != http.StatusConflict || !strings.Contains(body, ReplayMessage) {
			t.Errorf("%s = %d %s, want 409 %q", p, code, body, ReplayMessage)
		}
		if code, _ := replayGet(t, srv, method, path, ""); code != http.StatusUnauthorized {
			t.Errorf("%s without a token = %d, want 401", p, code)
		}
	}
}
