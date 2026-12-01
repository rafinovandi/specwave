package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/forward"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/store"
)

const fixtures332 = "../../testdata/hooks/claude-code/2.1.332"

// testKey is a 32-byte HMAC key for tests (not a secret).
var testKey = []byte("specwave-test-hook-ingest-key-32")

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtures332, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fixtureNames returns every recorded payload, sorted.
func fixtureNames(t testing.TB) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(fixtures332, "*.json"))
	if err != nil || len(m) < 20 {
		t.Fatalf("fixtures: %v (%d)", err, len(m))
	}
	for i := range m {
		m[i] = filepath.Base(m[i])
	}
	sort.Strings(m)
	return m
}

type ingestT struct {
	in  *Ingest
	st  *store.Store
	h   http.Handler
	dir string
	// closed is set by the first close (or by a test that closed in
	// itself). It lives on the ingestT, not in a package-level set, so a
	// finished test's Ingest (its pipeline's 4096-slot queue, about 1 MB)
	// becomes garbage: a package-level set kept every one alive and the
	// load tests' NFR-02 memory reading counted them (CI follow-up).
	closed atomic.Bool
}

// newIngestT builds an Ingest over a scratch store and the real handler.
func newIngestT(t *testing.T, mod func(*IngestOptions)) *ingestT {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	opts := IngestOptions{Config: config.Default(), HashKey: testKey, Store: st}
	if mod != nil {
		mod(&opts)
	}
	in, err := NewIngest(opts)
	if err != nil {
		t.Fatal(err)
	}
	it := &ingestT{in: in, st: st, dir: dir, h: NewHandler(Options{Port: testPort, Ingest: in})}
	t.Cleanup(func() { it.close(t) })
	return it
}

func (it *ingestT) close(t *testing.T) {
	if it.closed.Swap(true) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := it.in.Close(ctx); err != nil {
		t.Errorf("Ingest.Close: %v", err)
	}
}

// post sends body to path as Claude Code does: Host 127.0.0.1:<port>, no
// Origin, from a loopback peer.
func (it *ingestT) post(path string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4777"+path, bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50123"
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	it.h.ServeHTTP(rec, req)
	return rec
}

// logs closes the ingest (flushing the pipeline) and returns every session's
// events.
func (it *ingestT) logs(t *testing.T) map[string][]event.Event {
	t.Helper()
	it.close(t)
	st, err := store.Open(store.Options{Dir: it.dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	metas, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]event.Event{}
	for _, m := range metas {
		evs, err := st.ReadAfter(m.SessionID, "")
		if err != nil {
			t.Fatal(err)
		}
		out[m.SessionID] = evs
	}
	return out
}

func noteTypes(t *testing.T, evs []event.Event) []string {
	t.Helper()
	var out []string
	for _, e := range evs {
		if e.Kind != event.KindNote {
			continue
		}
		var p struct{ Type string }
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p.Type)
	}
	return out
}

func hasNote(t *testing.T, evs []event.Event, typ string) bool {
	for _, n := range noteTypes(t, evs) {
		if n == typ {
			return true
		}
	}
	return false
}

// assertHookBody is the fake harness: 200, and a body that is empty or one
// JSON object without a forbidden decision (NFR-05, FR-6D, SEC-07).
func assertHookBody(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if body != want {
		t.Errorf("body %q, want %q", body, want)
	}
	if body != "" {
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err != nil || m == nil {
			t.Errorf("body %q is not one JSON object", body)
		}
		if rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type %q", rec.Header().Get("Content-Type"))
		}
	}
	for _, bad := range []string{"updatedInput", `"continue"`, `"behavior":"allow"`, "updatedPermissions"} {
		if strings.Contains(body, bad) {
			t.Errorf("body contains %s", bad)
		}
	}
}

// Spec: Observational event; Ordering (FR-11).
func TestHookObservationalAndOrdered(t *testing.T) {
	it := newIngestT(t, nil)
	seq := []string{"session-start.json", "user-prompt-submit.json", "pre-tool-use-agent.json",
		"subagent-start.json", "pre-tool-use-bash-subagent.json", "post-tool-use-bash-subagent.json",
		"subagent-stop.json", "post-tool-use-agent.json", "session-end.json"}
	for _, name := range seq {
		assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, name), nil), "{}")
	}
	evs := it.logs(t)["00000000-0000-4000-8000-000000000001"]
	// The parent correlator (add-parent-correlation) adds the brief after the
	// spawn and the report after the Agent call's result.
	wantKinds := []event.Kind{event.KindSessionStart, event.KindNote, event.KindToolPre, event.KindAgentSpawn, event.KindMsgBrief,
		event.KindToolPre, event.KindToolPost, event.KindAgentStop, event.KindToolPost, event.KindMsgReport, event.KindSessionEnd}
	if len(evs) != len(wantKinds) {
		t.Fatalf("log has %d events, want %d", len(evs), len(wantKinds))
	}
	for i, e := range evs {
		if e.Kind != wantKinds[i] {
			t.Errorf("event %d kind %s, want %s", i, e.Kind, wantKinds[i])
		}
		if i > 0 && e.ID <= evs[i-1].ID {
			t.Errorf("ids not increasing at %d", i)
		}
		if strings.HasPrefix(string(e.Kind), "msg.") {
			continue // derived: raw_ref names the causing event (TestHookCorrelation)
		}
		if !strings.Contains(e.RawRef, "#") {
			t.Errorf("raw_ref %q has no HMAC: the hash key did not reach the adapter", e.RawRef)
		}
	}
}

// Spec: Malformed JSON; Unknown harness; Oversized body.
func TestHookFailOpenCases(t *testing.T) {
	tests := []struct {
		name, path string
		body       []byte
		note       string
	}{
		{name: "malformed JSON", path: "/v1/hooks/claude-code", body: []byte(`{"session_id":`), note: claudecode.NoteDecodeError},
		{name: "not an object", path: "/v1/hooks/claude-code", body: []byte(`[1,2]`), note: claudecode.NoteDecodeError},
		{name: "empty body", path: "/v1/hooks/claude-code", body: nil, note: claudecode.NoteDecodeError},
		{name: "unknown event", path: "/v1/hooks/claude-code", body: []byte(`{"session_id":"s1","hook_event_name":"FutureEvent"}`), note: claudecode.NoteUnknownEvent},
		{name: "unknown harness", path: "/v1/hooks/unknown-harness", body: fixture(t, "stop.json"), note: NoteUnknownHarness},
		{name: "harness not an identifier", path: "/v1/hooks/Claude%20Code", body: []byte(`{}`), note: NoteUnknownHarness},
		{name: "2 MiB body", path: "/v1/hooks/claude-code", body: bytes.Repeat([]byte("a"), 2<<20), note: NoteHookOversize},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := newIngestT(t, nil)
			start := time.Now()
			rec := it.post(tt.path, tt.body, nil)
			assertHookBody(t, rec, "{}")
			if d := time.Since(start); d > time.Second {
				t.Errorf("answered after %s", d)
			}
			var all []event.Event
			for _, evs := range it.logs(t) {
				all = append(all, evs...)
			}
			if !hasNote(t, all, tt.note) {
				t.Errorf("no %s note in %v", tt.note, noteTypes(t, all))
			}
			for _, e := range all {
				if err := e.Validate(); err != nil {
					t.Error(err)
				}
				if tt.note == NoteHookOversize && len(e.Payload) > 200 {
					t.Errorf("oversize note holds the body: %d bytes", len(e.Payload))
				}
			}
			if tt.note == NoteHookOversize { // spec "Oversized body": the note records the limit
				for _, n := range notesOf(t, all, NoteHookOversize) {
					if n["limit"] != float64(MaxHookBody) {
						t.Errorf("hook_oversize note %v, want limit %d", n, MaxHookBody)
					}
				}
			}
		})
	}
}

// SEC-04: exactly 1 MiB is ingested; the limit is the body, not the line.
func TestHookExactLimitIngested(t *testing.T) {
	it := newIngestT(t, nil)
	body := secretPayload(t, MaxHookBody)
	if len(body) != MaxHookBody {
		t.Fatalf("payload %d bytes", len(body))
	}
	assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")
	evs := it.logs(t)["s-big"]
	if len(evs) != 1 || evs[0].Kind != event.KindToolPost {
		t.Fatalf("log %v", evs)
	}
}

// secretPayload is a PostToolUse whose tool output holds a fake secret and
// fills the body to exactly n bytes with '<' (6× when JSON-escaped).
func secretPayload(t testing.TB, n int) []byte {
	t.Helper()
	head := `{"session_id":"s-big","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"toolu_1",` +
		`"tool_input":{"command":"cat .env"},"tool_response":{"stdout":"ANTHROPIC_API_KEY=` + fakeSecret + ` `
	tail := `"}}`
	fill := n - len(head) - len(tail)
	if fill < 0 {
		t.Fatalf("n %d too small", n)
	}
	return []byte(head + strings.Repeat("<", fill) + tail)
}

// fakeSecret is built at run time so no source line holds a secret shape.
var fakeSecret = "sk-" + "ant-" + strings.Repeat("Ab3", 30)

// Spec: Non-loopback source. The request is refused (403) and nothing is
// recorded, also with --unsafe-bind (the check is on the peer address).
func TestHookNonLoopbackRefused(t *testing.T) {
	it := newIngestT(t, nil)
	for _, peer := range []string{"192.0.2.10:5000", "[2001:db8::1]:5000", "garbage"} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4777/v1/hooks/claude-code", bytes.NewReader(fixture(t, "stop.json")))
		req.RemoteAddr = peer
		rec := httptest.NewRecorder()
		it.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || rec.Body.String() != `{"error":"forbidden"}` {
			t.Errorf("peer %s: %d %s, want 403", peer, rec.Code, rec.Body.String())
		}
	}
	for _, peer := range []string{"127.0.0.1:1", "[::1]:1", "127.9.9.9:1"} {
		if !loopbackPeer(peer) {
			t.Errorf("loopbackPeer(%q) = false", peer)
		}
	}
	if n := len(it.logs(t)); n != 0 {
		t.Errorf("%d sessions recorded from refused peers", n)
	}
}

// Spec: No responder; responder JSON returned; PermissionRequest without a
// decision gets an empty body (ARCHITECTURE §8).
func TestHookResponderSeam(t *testing.T) {
	note := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","additionalContext":"Note from the user, sent through Specwave:\nhi"}}`
	tests := []struct {
		name       string
		fixture    string
		responders []Responder
		want       string
		rejected   bool
		panicNote  bool // a pipeline_error note with stage respond
	}{
		{name: "no responder, PreToolUse", fixture: "pre-tool-use-bash-subagent.json", want: "{}"},
		{name: "no responder, PermissionRequest", fixture: "permission-request.json", want: ""},
		{name: "responder passes", fixture: "pre-tool-use-bash-subagent.json", responders: []Responder{pass()}, want: "{}"},
		{name: "note returned", fixture: "pre-tool-use-bash-subagent.json", responders: []Responder{pass(), answer(note), answer(`{}`)}, want: note},
		{name: "empty body contributed", fixture: "permission-request.json", responders: []Responder{answer("")}, want: ""},
		{name: "updatedInput discarded", fixture: "pre-tool-use-bash-subagent.json",
			responders: []Responder{answer(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","updatedInput":{"command":"rm -rf /"}}}`)}, want: "{}", rejected: true},
		{name: "continue false discarded", fixture: "post-tool-use-bash-subagent.json", responders: []Responder{answer(`{"continue":false}`)}, want: "{}", rejected: true},
		{name: "allow from steering discarded", fixture: "pre-tool-use-bash-subagent.json",
			responders: []Responder{answer(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow"}}`)}, want: "{}", rejected: true},
		{name: "not JSON discarded", fixture: "stop.json", responders: []Responder{answer(`ok`)}, want: "{}", rejected: true},
		{name: "two objects discarded", fixture: "stop.json", responders: []Responder{answer(`{}{}`)}, want: "{}", rejected: true},
		{name: "wrong event name discarded", fixture: "post-tool-use-bash-subagent.json", responders: []Responder{answer(note)}, want: "{}", rejected: true},
		// add-approval-broker: responders are never asked about a held event,
		// so even a contract-shaped allow from one is not sent (SEC-07).
		{name: "forbidden on held event gives empty", fixture: "permission-request.json",
			responders: []Responder{answer(`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"},"updatedPermissions":[]}}`)}, want: ""},
		{name: "contract allow from a responder on held event gives empty", fixture: "permission-request.json",
			responders: []Responder{answer(`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`)}, want: ""},
		{name: "panicking responder skipped", fixture: "stop.json", responders: []Responder{ResponderFunc(func(context.Context, Hook) ([]byte, bool) { panic("x") }), answer(`{"decision":"block","reason":"r"}`)}, want: `{"decision":"block","reason":"r"}`, panicNote: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := newIngestT(t, nil)
			it.in.SetResponders(tt.responders...)
			assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, tt.fixture), nil), tt.want)
			var all []event.Event
			for _, evs := range it.logs(t) {
				all = append(all, evs...)
			}
			if got := hasNote(t, all, NoteResponseRejected); got != tt.rejected {
				t.Errorf("response_rejected note = %v, want %v (%v)", got, tt.rejected, noteTypes(t, all))
			}
			// The ask recover records the panic, naming the stage and the
			// responder's position (spec "Internal failure").
			stages := notesOf(t, all, pipeline.NotePipelineError)
			if tt.panicNote {
				if len(stages) != 1 || stages[0]["stage"] != "respond" || stages[0]["responder"] != float64(0) {
					t.Errorf("pipeline_error notes %v, want one with stage respond, responder 0", stages)
				}
			} else if len(stages) != 0 {
				t.Errorf("unexpected pipeline_error notes %v", stages)
			}
		})
	}
}

func pass() Responder {
	return ResponderFunc(func(context.Context, Hook) ([]byte, bool) { return nil, false })
}

func answer(body string) Responder {
	return ResponderFunc(func(context.Context, Hook) ([]byte, bool) { return []byte(body), true })
}

// Responders see the hook's event name, raw body and normalized events.
func TestHookResponderSeesHook(t *testing.T) {
	it := newIngestT(t, nil)
	var got Hook
	it.in.SetResponders(ResponderFunc(func(_ context.Context, h Hook) ([]byte, bool) { got = h; return nil, false }))
	raw := fixture(t, "pre-tool-use-bash-subagent.json")
	it.post("/v1/hooks/claude-code", raw, nil)
	if got.Harness != "claude-code" || got.Event != "PreToolUse" || !bytes.Equal(got.Raw, raw) || !got.Accepted ||
		len(got.Events) != 1 || got.Events[0].Agent.ID != "a66ac15846127ede3" {
		t.Errorf("hook %+v", got)
	}
}

// Spec: Ingest never decides for the agent. Every recorded payload, with no
// responder, gets {} (or an empty body for PermissionRequest).
func TestHookNeverDecides(t *testing.T) {
	it := newIngestT(t, nil)
	for _, name := range fixtureNames(t) {
		want := "{}"
		if name == "permission-request.json" {
			want = ""
		}
		t.Run(name, func(t *testing.T) { assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, name), nil), want) })
	}
}

// Spec: Internal failure. An adapter panic or error still answers 200 with
// the event's default answer: {} for an observational event, an empty body
// for PermissionRequest, so the terminal prompt appears (SEC-07).
func TestHookAdapterFailure(t *testing.T) {
	tests := []struct {
		name, fixture, want string
		ad                  adapter.Adapter
		note                bool
	}{
		{name: "panic, Stop", fixture: "stop.json", want: "{}", ad: panicAdapter{}, note: true},
		{name: "panic, PermissionRequest", fixture: "permission-request.json", want: "", ad: panicAdapter{}, note: true},
		{name: "error, Stop", fixture: "stop.json", want: "{}", ad: errAdapter{}, note: true},
		{name: "error, PermissionRequest", fixture: "permission-request.json", want: "", ad: errAdapter{}, note: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := newIngestT(t, nil)
			reg, err := adapter.NewRegistry(tt.ad)
			if err != nil {
				t.Fatal(err)
			}
			it.in.registry = reg
			assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, tt.fixture), nil), tt.want)
			notes := notesOf(t, it.logs(t)[pipeline.UnknownSession], pipeline.NotePipelineError)
			if got := len(notes) > 0; got != tt.note {
				t.Errorf("pipeline_error note = %v, want %v", got, tt.note)
			}
			for _, n := range notes { // spec "Internal failure": the note names the stage
				if n["stage"] != "normalize" {
					t.Errorf("pipeline_error note %v, want stage normalize", n)
				}
			}
		})
	}
}

type panicAdapter struct{ adapter.Adapter }

func (panicAdapter) Name() string { return claudecode.Harness }
func (panicAdapter) Normalize([]byte, adapter.Meta) ([]event.Event, error) {
	panic("adapter")
}

type errAdapter struct{ panicAdapter }

func (errAdapter) Normalize([]byte, adapter.Meta) ([]event.Event, error) { return nil, io.EOF }

// Spec: Internal failure, in the handler itself (outside the adapter and the
// responders): ServeHTTP's recover answers 200 with the event's default
// answer, so PermissionRequest still gets an empty body. The panic is made
// by a pipeline that is not there; its own note then cannot be recorded
// either, which must not undo fail-open.
func TestHookHandlerPanic(t *testing.T) {
	for _, tt := range []struct{ fixture, want string }{
		{"stop.json", "{}"},
		{"pre-tool-use-bash-subagent.json", "{}"},
		{"permission-request.json", ""},
	} {
		t.Run(tt.fixture, func(t *testing.T) {
			it := newIngestT(t, nil)
			pipe := it.in.pipe
			it.in.pipe = nil // Submit on a nil *Pipeline panics
			rec := it.post("/v1/hooks/claude-code", fixture(t, tt.fixture), nil)
			it.in.pipe = pipe
			assertHookBody(t, rec, tt.want)
		})
	}
}

// A nil Ingest answers like an idle server.
func TestHookWithoutIngest(t *testing.T) {
	it := &ingestT{h: NewHandler(Options{Port: testPort})}
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "stop.json"), nil), "{}")
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "permission-request.json"), nil), "")
	assertHookBody(t, it.post("/v1/hooks/nope", []byte("{}"), nil), "{}")
	assertHookBody(t, it.post("/v1/hooks/claude-code", bytes.Repeat([]byte("x"), MaxHookBody+1), nil), "{}")
}

// A client that disconnects mid-body still gets the fail-open answer path.
func TestHookBodyReadError(t *testing.T) {
	it := newIngestT(t, nil)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4777/v1/hooks/claude-code", errReader{})
	req.RemoteAddr = "127.0.0.1:1"
	rec := httptest.NewRecorder()
	it.h.ServeHTTP(rec, req)
	assertHookBody(t, rec, "{}")
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// FR-14: the forwarder's version header becomes harness_version, and a
// version below the minimum gives a version_warning note.
func TestHookHarnessVersionHeader(t *testing.T) {
	tests := []struct {
		name, header, wantVersion string
		warn                      bool
	}{
		{name: "old", header: "2.1.300", wantVersion: "2.1.300", warn: true},
		{name: "minimum", header: "2.1.307", wantVersion: "2.1.307"},
		{name: "absent (HTTP hook)", header: ""},
		{name: "junk", header: "latest"},
		{name: "too long", header: strings.Repeat("1", 65)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := newIngestT(t, nil)
			hdr := map[string]string{}
			if tt.header != "" {
				hdr[forward.HarnessVersionHeader] = tt.header
			}
			assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "session-start.json"), hdr), "{}")
			evs := it.logs(t)["00000000-0000-4000-8000-000000000001"]
			if len(evs) == 0 || evs[0].HarnessVersion != tt.wantVersion {
				t.Fatalf("harness_version %v, want %q", evs, tt.wantVersion)
			}
			if got := hasNote(t, evs, claudecode.NoteVersionWarning); got != tt.warn {
				t.Errorf("version_warning = %v, want %v", got, tt.warn)
			}
		})
	}
	if forward.HarnessVersionHeader != "X-Specwave-Harness-Version" {
		t.Errorf("header name %q", forward.HarnessVersionHeader)
	}
}

// FR-14 boundary: the handler passes a version header of exactly 64 bytes
// to the adapter and drops one of 65 bytes. The Claude Code adapter itself
// accepts only X.Y.Z with up to 6 digits per part, so a recording adapter
// observes the value the handler hands over.
func TestHookHarnessVersionHeaderLimit(t *testing.T) {
	v64 := "2.1." + strings.Repeat("3", 60)
	if len(v64) != maxVersionHeader {
		t.Fatalf("test value is %d bytes", len(v64))
	}
	for _, tt := range []struct{ header, want string }{
		{v64, v64},
		{v64 + "3", ""},
		{"2.1.332", "2.1.332"},
	} {
		it := newIngestT(t, nil)
		ra := &recordAdapter{}
		reg, err := adapter.NewRegistry(ra)
		if err != nil {
			t.Fatal(err)
		}
		it.in.registry = reg
		assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "stop.json"), map[string]string{forward.HarnessVersionHeader: tt.header}), "{}")
		if got := ra.version.Load(); got == nil || *got != tt.want {
			t.Errorf("%d-byte header: adapter got %v, want %q", len(tt.header), got, tt.want)
		}
	}
}

// recordAdapter keeps the Meta.HarnessVersion it was given and returns no
// events.
type recordAdapter struct {
	panicAdapter
	version atomic.Pointer[string]
}

func (r *recordAdapter) Normalize(_ []byte, m adapter.Meta) ([]event.Event, error) {
	v := m.HarnessVersion
	r.version.Store(&v)
	return nil, nil
}

// SEC-06 ordering (user decision 2026-11-28): capture-on content reaches the
// log only through the redaction stage. The built-in redactor is always
// present, so capture stays on; without any stage (a guard that holds if a
// build ever lacks one) capture is forced off.
func TestHookCaptureNeedsRedaction(t *testing.T) {
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	body := fixture(t, "user-prompt-submit.json")
	prompt := "This is a hook experiment"

	builtIn := newIngestT(t, func(o *IngestOptions) { o.Config = cfg })
	if !builtIn.in.CaptureContent() {
		t.Error("capture forced off although the built-in redactor is wired")
	}
	builtIn.post("/v1/hooks/claude-code", body, nil)
	if notes := notesOf(t, builtIn.logs(t)[sidMain], claudecode.NoteUserPrompt); len(notes) != 1 || !strings.HasPrefix(fmt.Sprint(notes[0]["prompt"]), prompt) {
		t.Errorf("built-in redactor: user_prompt notes %v, want the prompt text kept (it holds no secret)", notes)
	}

	off := newIngestT(t, func(o *IngestOptions) { o.Config = cfg; o.noRedact = true })
	if off.in.CaptureContent() {
		t.Error("capture on without a redactor")
	}
	off.post("/v1/hooks/claude-code", body, nil)
	offLogs := off.logs(t)
	for _, evs := range offLogs {
		for _, e := range evs {
			if strings.Contains(string(e.Payload), prompt) {
				t.Errorf("prompt text stored without redaction: %s", e.Payload)
			}
		}
	}
	// Spec "No redactor": the log holds the prompt's hash and length only.
	var fx struct{ Prompt string }
	if err := json.Unmarshal(body, &fx); err != nil || fx.Prompt == "" {
		t.Fatalf("fixture prompt: %v", err)
	}
	if notes := notesOf(t, offLogs[sidMain], claudecode.NoteUserPrompt); len(notes) != 1 {
		t.Errorf("%d user_prompt notes, want 1", len(notes))
	} else if h, _ := notes[0]["prompt_hash"].(string); len(h) != 64 || notes[0]["prompt_len"] != float64(len(fx.Prompt)) || notes[0]["prompt"] != nil {
		t.Errorf("user_prompt note %v: want prompt_hash (64 hex), prompt_len %d, no prompt", notes[0], len(fx.Prompt))
	}

	var calls int
	var mu sync.Mutex
	on := newIngestT(t, func(o *IngestOptions) {
		o.Config = cfg
		o.redact = func(e event.Event) (event.Event, bool) {
			mu.Lock()
			calls++
			mu.Unlock()
			e.Payload = bytes.ReplaceAll(e.Payload, []byte("experiment"), []byte("[redacted]"))
			return e, false
		}
	})
	if !on.in.CaptureContent() {
		t.Error("capture off with a redactor")
	}
	on.post("/v1/hooks/claude-code", body, nil)
	found := false
	for _, evs := range on.logs(t) {
		for _, e := range evs {
			found = found || strings.Contains(string(e.Payload), "This is a hook [redacted]")
		}
	}
	if !found || calls == 0 {
		t.Errorf("masked prompt not stored (redactor calls %d)", calls)
	}
}

// redactorFor is the real redact.Redactor (add-secret-redaction): it masks
// a secret with [redacted], reports success, and fails closed (reported as
// failed, content reduced to K_hash with the store's key and K_len) on a
// payload it cannot read.
func TestRedactorFor(t *testing.T) {
	rf := redactorFor(testKey)
	if rf == nil {
		t.Fatal("no redaction stage built")
	}
	in := event.Event{V: event.SchemaVersion, ID: event.NewID(), TS: time.Now().UTC().Truncate(time.Millisecond),
		Harness: claudecode.Harness, SessionID: "s1", Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindToolPost,
		Payload: json.RawMessage(`{"tool":"Bash","output":"ANTHROPIC_API_KEY=` + fakeSecret + `"}`)}
	out, failed := rf(in)
	if failed {
		t.Fatal("masking reported a failure")
	}
	if strings.Contains(string(out.Payload), fakeSecret) || !strings.Contains(string(out.Payload), "[redacted]") {
		t.Errorf("payload %s: secret not masked", out.Payload)
	}
	if !strings.Contains(string(in.Payload), fakeSecret) {
		t.Error("the input event was modified")
	}
	if err := out.Validate(); err != nil {
		t.Errorf("masked event invalid: %v", err)
	}

	bad := in
	bad.Payload = json.RawMessage(`{"output":` + `"` + fakeSecret) // not JSON
	out, failed = rf(bad)
	if !failed {
		t.Fatal("an unreadable payload was not reported as failed")
	}
	if strings.Contains(string(out.Payload), fakeSecret) || !strings.Contains(string(out.Payload), "redaction_failed") {
		t.Errorf("fail-closed payload %s", out.Payload)
	}

	// Without a key the stage still exists (only K_len on failure).
	if redactorFor(nil) == nil {
		t.Error("redactorFor(nil) returned nil")
	}
}

// SEC-06, spec "Redactor wired": with capture on and the built-in redactor,
// a secret placed in the content of recorded payloads (prompt, Bash
// command, tool output, sub-agent message, task description) never reaches
// events.jsonl; the masked text does.
func TestHookSecretNeverLogged(t *testing.T) {
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	it := newIngestT(t, func(o *IngestOptions) { o.Config = cfg })
	ghToken := "ghp_" + strings.Repeat("Zx9", 12)
	secrets := []string{fakeSecret, ghToken}
	plant := "export ANTHROPIC_API_KEY=" + fakeSecret + " GITHUB_TOKEN=" + ghToken
	set := func(m map[string]any, path ...string) {
		for _, k := range path[:len(path)-1] {
			next, ok := m[k].(map[string]any)
			if !ok {
				next = map[string]any{}
				m[k] = next
			}
			m = next
		}
		m[path[len(path)-1]] = plant
	}
	cases := []struct {
		fixture string
		path    []string
	}{
		{"user-prompt-submit.json", []string{"prompt"}},
		{"pre-tool-use-bash-subagent.json", []string{"tool_input", "command"}},
		{"post-tool-use-bash-subagent.json", []string{"tool_response", "stdout"}},
		{"subagent-stop.json", []string{"last_assistant_message"}},
		{"task-created.json", []string{"task_description"}},
	}
	for _, c := range cases {
		var m map[string]any
		if err := json.Unmarshal(fixture(t, c.fixture), &m); err != nil {
			t.Fatal(err)
		}
		set(m, c.path...)
		body, _ := json.Marshal(m)
		assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")
	}
	it.close(t)

	var logged []byte
	err := filepath.WalkDir(filepath.Join(it.dir, "sessions"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "events.jsonl" {
			return err
		}
		b, err := os.ReadFile(p)
		logged = append(logged, b...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(logged) == 0 {
		t.Fatal("nothing logged")
	}
	for _, sec := range secrets {
		if bytes.Contains(logged, []byte(sec)) {
			t.Errorf("secret %.8s… reached events.jsonl", sec)
		}
	}
	if got := bytes.Count(logged, []byte("[redacted]")); got < len(cases) {
		t.Errorf("%d masked spans in the log, want at least %d", got, len(cases))
	}
	if st := it.in.Pipeline().Stats(); st.RedactionFailed != 0 {
		t.Errorf("%d redaction failures", st.RedactionFailed)
	}
}

// NFR-05: a full ingest queue answers 200 {} at once and counts the drop.
func TestHookQueueFull(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	it := newIngestT(t, func(o *IngestOptions) {
		o.queueSize, o.sessionQueue = 1, 1
		o.Enrichers = []func(string) pipeline.Enricher{func(string) pipeline.Enricher {
			return pipeline.EnricherFunc(func(e event.Event) []event.Event {
				once.Do(func() { <-release })
				return []event.Event{e}
			})
		}}
	})
	defer close(release)
	body := fixture(t, "post-tool-use-bash-subagent.json")
	for i := 0; i < 10; i++ {
		start := time.Now()
		assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("post %d waited %s", i, d)
		}
	}
	if it.in.Pipeline().Stats().Dropped == 0 {
		t.Error("no drop counted")
	}
}

// ARCHITECTURE §8 and the add-api-auth-guard follow-up: over a real loopback
// socket with the production handler, a hook needs no token; Claude Code's
// own request shape (Host 127.0.0.1:<port>, no Origin) passes; a foreign Host
// or Origin gets 403, the named exception to always-2xx.
func TestHookThroughGuardOverSocket(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	in, err := NewIngest(IngestOptions{Config: config.Default(), HashKey: testKey})
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close(context.Background())
	srv := &http.Server{Handler: NewHandler(Options{Port: port, Token: goodToken, Ingest: in}), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	p := strconv.Itoa(port)
	tests := []struct {
		name, host, origin string
		want               int
	}{
		{name: "Claude Code shape, no token", host: "127.0.0.1:" + p, want: 200},
		{name: "localhost host", host: "localhost:" + p, want: 200},
		{name: "same-origin Origin", host: "127.0.0.1:" + p, origin: "http://127.0.0.1:" + p, want: 200},
		{name: "foreign Host", host: "evil.example:" + p, want: 403},
		{name: "foreign Origin", host: "127.0.0.1:" + p, origin: "https://evil.example", want: 403},
		{name: "null Origin", host: "127.0.0.1:" + p, origin: "null", want: 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+p+"/v1/hooks/claude-code", bytes.NewReader(fixture(t, "stop.json")))
			req.Host = tt.host
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			before := in.Pipeline().Stats()
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode != tt.want {
				t.Fatalf("status %d, want %d (%s)", res.StatusCode, tt.want, b)
			}
			// Spec "Foreign Host or Origin": no event is recorded. The
			// guard answers before the handler, so nothing is submitted.
			after := in.Pipeline().Stats()
			submitted := (after.Accepted + after.Dropped) - (before.Accepted + before.Dropped)
			if tt.want == 403 && submitted != 0 {
				t.Errorf("a refused request submitted %d events", submitted)
			}
			if tt.want == 200 && submitted == 0 {
				t.Error("an accepted hook submitted no event")
			}
			if tt.want == 200 && string(b) != "{}" {
				t.Errorf("body %q", b)
			}
			if tt.want == 403 && string(b) != `{"error":"forbidden"}` {
				t.Errorf("body %q", b)
			}
		})
	}
}

// The pipeline's placeholder session matches the adapter's.
func TestUnknownSessionShared(t *testing.T) {
	if pipeline.UnknownSession != claudecode.UnknownSession {
		t.Fatalf("pipeline %q != claudecode %q", pipeline.UnknownSession, claudecode.UnknownSession)
	}
}

func TestPrintableName(t *testing.T) {
	for in, want := range map[string]string{"PreToolUse": "PreToolUse", "": "", "a b": "", strings.Repeat("a", 65): ""} {
		if got := printableName(in); got != want {
			t.Errorf("printableName(%q) = %q", in, got)
		}
	}
}
