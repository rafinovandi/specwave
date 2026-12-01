package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// Stage 3 (add-steering-queue): cases the stage 1 suite left open. Each test
// names the requirement it checks.

// Spec "Agent already ended" (FR-67, FR-6A) for a failed agent: the
// projection shows the agent failed, the queue never saw it end, and the
// note is refused with 409 and nothing queued. The Claude Code adapter never
// reports a failed stop, so the agent.stop is submitted as the pipeline
// carries it.
func TestNotesRefusedForFailedAgent_FR67(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	stop := event.Event{
		V: event.SchemaVersion, ID: event.NewID(), TS: time.Now().UTC().Truncate(time.Millisecond),
		Harness: claudecode.Harness, SessionID: fxSession, Agent: event.Agent{ID: fxSubagent},
		Kind: event.KindAgentStop, Payload: json.RawMessage(`{"exit":"failed"}`),
	}
	if !s.in.pipe.Submit(stop) {
		t.Fatal("agent.stop refused by the pipeline")
	}
	s.waitAgent(t, fxSubagent, project.AgentFailed)
	if code, out := s.api(t, http.MethodPost, "/v1/agents/"+fxSubagent+"/notes", `{"text":"too late"}`, true); code != http.StatusConflict || out["error"] != errNotRunning {
		t.Errorf("POST for a failed agent = %d %v, want 409 %s", code, out, errNotRunning)
	}
	if n := s.in.steer.q.Len(); n != 0 {
		t.Errorf("queued %d notes for a failed agent", n)
	}
}

// Spec "Delivery target follows the spike outcome" (TRD R7, ADR-016, user
// decision 2026-12-01: no steer.delivery key): the queue serve builds, with
// no test-only mode option, is Direct, so a sub-agent's own next tool hook
// carries its note.
func TestSteeringServerModeIsDirect_R7(t *testing.T) {
	it := newIngestT(t, func(o *IngestOptions) { o.Config.Interaction.Steer = true })
	if it.in.steer == nil || it.in.steer.q.Mode() != steer.Direct {
		t.Fatal("serve's steering queue is not in Direct mode")
	}
	s := &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: it.in})}
	s.start(t)
	s.mustPost(t, fxSubagent, "Direct to you.")
	if got := contextOf(t, s.hook(t, "pre-tool-use-bash-subagent.json", nil), "PreToolUse"); got != steer.Enveloped("Direct to you.") {
		t.Errorf("sub-agent's own hook carried %q", got)
	}
}

// SEC-11 and design "delivery event is emitted after the response is
// written": when the hook handler reports the body as not sent, the note
// goes back to its queue and is not logged as delivered; the next hook
// delivers it, and the log holds exactly one steer.delivered.
func TestSteeringSettleNotSentKeepsNote_SEC11(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	id := s.mustPost(t, fxSubagent, "Only once.")
	pre := event.Event{SessionID: fxSession, Agent: event.Agent{ID: fxSubagent}, Kind: event.KindToolPre}
	body, settle, ok := s.in.steer.RespondSettle(context.Background(), Hook{Harness: claudecode.Harness, Events: []event.Event{pre}, Accepted: true})
	if !ok || settle == nil || contextOf(t, string(body), "PreToolUse") != steer.Enveloped("Only once.") {
		t.Fatalf("RespondSettle = %q, settle %v, ok %v", body, settle != nil, ok)
	}
	settle(false)
	if got := s.in.steer.q.Queued(fxSession, fxSubagent); len(got) != 1 || got[0] != id {
		t.Fatalf("after settle(false) queued %v, want [%s]", got, id)
	}
	if got := contextOf(t, s.hook(t, "pre-tool-use-bash-subagent.json", nil), "PreToolUse"); got != steer.Enveloped("Only once.") {
		t.Errorf("next hook carried %q", got)
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("note delivered twice: %q", body)
	}
	var got []string
	for _, e := range steerEvents(t, s.logs(t)[fxSession]) {
		got = append(got, e["kind"]+" "+e["note_id"])
	}
	if want := "steer.queued " + id + "|steer.delivered " + id; strings.Join(got, "|") != want {
		t.Errorf("steer events %v, want %s", got, want)
	}
}

// Task 6.3 (NFR-05, TRD §5.8, SEC-11): the fake harness gets 200 and {} (or
// the event's empty body) for malformed hooks and while the ingest queue is
// full, with a note queued; the note is neither lost nor delivered by a hook
// whose own events the full queue refused. (A steer.delivered dropped after
// a delivery is the accepted v0.1 risk, design.md Risks.) With the flag off
// no recorded hook's response carries steering content. Server down is the forwarder's case
// (cmd/specwave TestHookFailsOpen, TestBinaryHookNoServer).
func TestSteeringFailOpen_NFR05(t *testing.T) {
	t.Run("malformed hook JSON with a note queued", func(t *testing.T) {
		s := newSteerT(t, true, steer.Direct)
		s.start(t)
		id := s.mustPost(t, fxSubagent, "Still here.")
		for _, raw := range [][]byte{
			[]byte(`{"session_id":`), []byte(`[1,2]`), nil, []byte("not json"), []byte(`null`),
			[]byte(`{"session_id":"` + fxSession + `","agent_id":"` + fxSubagent + `","hook_event_name":"FutureEvent"}`),
			[]byte(`{"session_id":"` + fxSession + `","agent_id":"../x","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"t1","tool_input":{}}`),
			bytes.Repeat([]byte("a"), 2<<20),
		} {
			if body := s.raw(t, raw); body != "{}" {
				t.Errorf("hook %.40q = %q, want {}", raw, body)
			}
		}
		if got := s.in.steer.q.Queued(fxSession, fxSubagent); len(got) != 1 || got[0] != id {
			t.Fatalf("queued %v after malformed hooks, want [%s]", got, id)
		}
		if got := contextOf(t, s.hook(t, "pre-tool-use-bash-subagent.json", nil), "PreToolUse"); got != steer.Enveloped("Still here.") {
			t.Errorf("next valid hook carried %q", got)
		}
	})

	t.Run("full ingest queue with a note queued", func(t *testing.T) {
		var blocking atomic.Bool
		release := make(chan struct{})
		stuck := make(chan struct{}, 1)
		it := newIngestT(t, func(o *IngestOptions) {
			o.Config.Interaction.Steer = true
			o.queueSize, o.sessionQueue = 1, 1
			o.Enrichers = []func(string) pipeline.Enricher{func(string) pipeline.Enricher {
				return pipeline.EnricherFunc(func(e event.Event) []event.Event {
					if blocking.Load() {
						select {
						case stuck <- struct{}{}:
						default:
						}
						<-release
					}
					return []event.Event{e}
				})
			}}
		})
		var once sync.Once
		unblock := func() { once.Do(func() { blocking.Store(false); close(release) }) }
		defer unblock()
		s := &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: it.in})}
		s.start(t)
		// Each note is projected before the next is posted, so no
		// steer.queued meets the one-slot queue while it is busy.
		texts := []string{"Wait for the green build.", "Then rebase.", "Then run the tests.", "Then report back."}
		var ids []string
		for _, text := range texts {
			id := s.mustPost(t, fxSubagent, text)
			s.waitNote(t, fxSubagent, id, project.NoteQueued)
			ids = append(ids, id)
		}
		stats := it.in.Pipeline().Stats
		blocking.Store(true)
		if body := s.hook(t, "user-prompt-submit.json", nil); body != "{}" {
			t.Fatalf("filler hook = %q", body)
		}
		select {
		case <-stuck:
		case <-time.After(10 * time.Second):
			t.Fatal("the session never got stuck in its enricher")
		}
		// Nothing leaves the pipeline now. A drop is a transient reading
		// while the dispatcher has not yet moved the queued event on, so
		// the queue counts as full only when a filler sent after a settle
		// is dropped as well.
		for i := 0; ; i++ {
			if i == 50 {
				t.Fatal("the ingest queue never filled")
			}
			before := stats().Dropped
			if body := s.hook(t, "user-prompt-submit.json", nil); body != "{}" {
				t.Fatalf("filler hook = %q", body)
			}
			if stats().Dropped == before {
				continue
			}
			time.Sleep(100 * time.Millisecond)
			before = stats().Dropped
			if body := s.hook(t, "user-prompt-submit.json", nil); body != "{}" {
				t.Fatalf("filler hook = %q", body)
			}
			if stats().Dropped > before {
				break
			}
		}
		// The design's guarantee: a hook whose own events the queue refused
		// delivers nothing, and its note stays queued. Should the
		// dispatcher still free a slot, the hook's event is accepted and
		// logged and the note may go out. The stuck pipeline has three
		// slots (session inbox, dispatcher, queue), each held for good by
		// the event that takes it, and the drops above mean one is taken
		// already, so at most two tool hooks are accepted and a note is
		// still queued for the refused one.
		remaining := ids
		for attempt := 0; ; attempt++ {
			before := stats()
			begin := time.Now()
			body := s.hook(t, "pre-tool-use-bash-subagent.json", nil)
			if d := time.Since(begin); d > 500*time.Millisecond {
				t.Errorf("tool hook waited %s on a full queue", d)
			}
			after := stats()
			if after.Accepted == before.Accepted {
				if after.Dropped == before.Dropped {
					t.Fatal("tool hook neither accepted nor dropped")
				}
				if body != "{}" {
					t.Errorf("tool hook whose events were refused = %q, want {} (its events and the delivery could not be logged)", body)
				}
				if got := s.in.steer.q.Queued(fxSession, fxSubagent); !slices.Equal(got, remaining) {
					t.Fatalf("queued %v while full, want %v", got, remaining)
				}
				break
			}
			if attempt == 2 {
				t.Fatalf("tool hook accepted %d times with the pipeline stuck", attempt+1)
			}
			t.Logf("attempt %d: the queue still had room, the tool hook's event was accepted", attempt)
			if body != "{}" {
				if got, want := contextOf(t, body, "PreToolUse"), steer.Enveloped(texts[len(ids)-len(remaining)]); got != want {
					t.Errorf("accepted tool hook carried %q, want %q", got, want)
				}
				remaining = remaining[1:]
			}
		}
		next := texts[len(ids)-len(remaining)]
		unblock()
		deadline := time.Now().Add(10 * time.Second)
		for {
			body := s.hook(t, "pre-tool-use-bash-subagent.json", nil)
			if body != "{}" {
				if got := contextOf(t, body, "PreToolUse"); got != steer.Enveloped(next) {
					t.Errorf("after the queue drained the hook carried %q, want %q", got, steer.Enveloped(next))
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the note was never delivered after the queue drained")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})

	t.Run("flag off, every recorded hook", func(t *testing.T) {
		s := newSteerT(t, false, steer.Direct)
		s.start(t)
		if code, _ := s.post(t, fxSubagent, "Use the scratch database, not staging."); code != http.StatusForbidden {
			t.Fatalf("POST with the flag off = %d, want 403", code)
		}
		for _, name := range fixtureNames(t) {
			want := "{}"
			if name == "permission-request.json" {
				want = "" // no decision: the terminal prompt appears (SEC-07)
			}
			if body := s.hook(t, name, nil); body != want || strings.Contains(body, steer.Envelope) {
				t.Errorf("%s with the flag off = %q, want %q", name, body, want)
			}
		}
		for _, body := range s.bodies {
			if steeringForbidden.MatchString(body) {
				t.Errorf("forbidden field with the flag off: %s", body)
			}
		}
	})
}

// Spec "Note refusals" and "Withdraw a queued note" (FR-67, FR-6A, SEC-11;
// the codes are named by the user decision of 2026-12-01): when steer.queued
// or steer.withdrawn cannot be recorded because the ingest queue is full,
// while the target's session still answers its snapshot, POST answers 503
// busy and queues nothing, and DELETE answers 503 busy and keeps the note
// queued. Another session stuck in its enricher holds the pipeline; the
// session selector asks only the target's session, so the lookup succeeds
// and the refusal comes from the event that cannot be submitted.
func TestNotesBusyWhenEventNotRecorded_FR67_FR6A(t *testing.T) {
	var blocking atomic.Bool
	release := make(chan struct{})
	stuck := make(chan struct{}, 1)
	it := newIngestT(t, func(o *IngestOptions) {
		o.Config.Interaction.Steer = true
		o.Config.Store.CaptureContent = true
		o.steerMode = steer.Direct
		o.queueSize, o.sessionQueue = 4, 1
		o.Enrichers = []func(string) pipeline.Enricher{func(sid string) pipeline.Enricher {
			return pipeline.EnricherFunc(func(e event.Event) []event.Event {
				if sid == forgedSession && blocking.Load() {
					select {
					case stuck <- struct{}{}:
					default:
					}
					<-release
				}
				return []event.Event{e}
			})
		}}
	})
	unblock := sync.OnceFunc(func() { blocking.Store(false); close(release) })
	defer unblock()
	s := &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: it.in})}
	s.start(t)
	id := s.mustPost(t, fxSubagent, "Queued before the pipeline stalled.")
	s.waitNote(t, fxSubagent, id, project.NoteQueued)
	s.hook(t, "session-start.json", map[string]any{"session_id": forgedSession})
	s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentRunning)

	stats := it.in.Pipeline().Stats
	filler := func() {
		t.Helper()
		if body := s.hook(t, "stop.json", map[string]any{"session_id": forgedSession}); body != "{}" {
			t.Fatalf("filler hook = %q", body)
		}
	}
	blocking.Store(true)
	filler()
	select {
	case <-stuck:
	case <-time.After(10 * time.Second):
		t.Fatal("the other session never got stuck in its enricher")
	}
	// Full only when a filler sent after a settle is dropped as well: a
	// first drop can be a transient reading (TestSteeringFailOpen_NFR05).
	for i := 0; ; i++ {
		if i == 50 {
			t.Fatal("the ingest queue never filled")
		}
		before := stats().Dropped
		filler()
		if stats().Dropped == before {
			continue
		}
		time.Sleep(100 * time.Millisecond)
		before = stats().Dropped
		filler()
		if stats().Dropped > before {
			break
		}
	}

	if code, body := s.postIn(t, fxSession, fxSubagent, "Refused: it cannot be recorded."); code != http.StatusServiceUnavailable || body["error"] != errNotLogged {
		t.Errorf("POST while steer.queued cannot be recorded = %d %v, want 503 %s", code, body, errNotLogged)
	}
	if got := s.in.steer.q.Queued(fxSession, fxSubagent); !slices.Equal(got, []string{id}) {
		t.Errorf("queued %v after the refused POST, want only %s", got, id)
	}
	del := "/v1/agents/" + fxSubagent + "/notes/" + id
	if code, body := s.api(t, http.MethodDelete, del, "", true); code != http.StatusServiceUnavailable || body["error"] != errNotLogged {
		t.Errorf("DELETE while steer.withdrawn cannot be recorded = %d %v, want 503 %s", code, body, errNotLogged)
	}
	if got := s.in.steer.q.Queued(fxSession, fxSubagent); !slices.Equal(got, []string{id}) {
		t.Errorf("queued %v after the refused DELETE, want %s kept", got, id)
	}

	// Once the pipeline drains, the kept note is withdrawn as usual.
	unblock()
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, body := s.api(t, http.MethodDelete, del, "", true)
		if code == http.StatusNoContent {
			break
		}
		if code != http.StatusServiceUnavailable || time.Now().After(deadline) {
			t.Fatalf("DELETE after the drain = %d %v, want 204", code, body)
		}
		time.Sleep(10 * time.Millisecond)
	}
	var got []string
	for _, e := range steerEvents(t, s.logs(t)[fxSession]) {
		got = append(got, e["kind"]+" "+e["note_id"])
	}
	if want := []string{"steer.queued " + id, "steer.withdrawn " + id}; !slices.Equal(got, want) {
		t.Errorf("steer events %v, want %v (nothing logged for the refused requests)", got, want)
	}
}
