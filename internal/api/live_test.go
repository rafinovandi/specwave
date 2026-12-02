package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// stateDoc is the parts of a /v1/state body the tests look at.
type stateDoc struct {
	Session  project.Session            `json:"session"`
	Cursor   string                     `json:"cursor"`
	Agents   map[string]json.RawMessage `json:"agents"`
	Settings Settings                   `json:"settings"`
}

// Spec: State snapshot (FR-83, TRD §7.2).
func TestState_FR83(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	if code := env.getJSON("/v1/state", nil); code != http.StatusOK {
		t.Fatalf("no session: status %d, want 200", code)
	}
	var empty stateDoc
	env.getJSON("/v1/state", &empty)
	if empty.Cursor != "" || empty.Session.ID != "" || empty.Agents == nil {
		t.Fatalf("no session: %+v, want the empty projection", empty)
	}

	older := []event.Event{ev("older", event.KindSessionStart, ""), ev("older", event.KindToolPre, "c1")}
	for _, e := range older {
		env.emit(e)
	}
	newer := []event.Event{ev("newer", event.KindSessionStart, ""), ev("newer", event.KindToolPre, ""), ev("newer", event.KindToolPost, "")}
	for _, e := range newer {
		env.emit(e)
	}
	env.closeSession("older")

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantID     string
		wantCursor string
	}{
		{"current session", "/v1/state", 200, "newer", newer[2].ID},
		{"named open session", "/v1/state?session=newer", 200, "newer", newer[2].ID},
		{"named closed session", "/v1/state?session=older", 200, "older", older[1].ID},
		{"empty session param means current", "/v1/state?session=", 200, "newer", newer[2].ID},
		{"unknown session", "/v1/state?session=nope", 404, "", ""},
		{"invalid session id", "/v1/state?session=..%2Fetc", 404, "", ""},
		{"overlong session id", "/v1/state?session=" + strings.Repeat("a", 200), 404, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := env.get(tt.path, auth())
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status %d, want %d: %s", res.StatusCode, tt.wantStatus, body)
			}
			if ct := res.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type %q", ct)
			}
			if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control %q", cc)
			}
			if tt.wantStatus != 200 {
				if string(body) != `{"error":"not found"}` {
					t.Errorf("body %s", body)
				}
				return
			}
			var doc stateDoc
			if err := json.Unmarshal(body, &doc); err != nil {
				t.Fatal(err)
			}
			if doc.Session.ID != tt.wantID || doc.Cursor != tt.wantCursor {
				t.Errorf("session %q cursor %q, want %q %q", doc.Session.ID, doc.Cursor, tt.wantID, tt.wantCursor)
			}
		})
	}
}

// The current session follows the hub: after another session starts, a
// request without ?session= serves that one.
func TestStateCurrentFollowsSessionStart(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	env.emit(ev("a", event.KindSessionStart, ""))
	env.emit(ev("b", event.KindSessionStart, ""))
	env.emit(ev("a", event.KindToolPre, "")) // a is active, b is current
	var doc stateDoc
	env.getJSON("/v1/state", &doc)
	if doc.Session.ID != "b" {
		t.Fatalf("current = %q, want b (latest session.start)", doc.Session.ID)
	}
}

// The served projection is exactly the fold of the log: a golden session
// appended to the store comes back as its expected state (ADR-003).
func TestStateMatchesGoldenFold(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	dir := filepath.Join("..", "..", "testdata", "sessions")
	f, err := os.Open(filepath.Join(dir, "single-agent.events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var session string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		e, err := event.Decode(sc.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		session = e.SessionID
		env.emit(e)
	}
	want, err := os.ReadFile(filepath.Join(dir, "single-agent.state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/state", "/v1/state?session=" + session} {
		res := env.get(path, auth())
		body, _ := io.ReadAll(res.Body)
		var got, exp map[string]any
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(want, &exp); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["settings"]; !ok {
			t.Errorf("%s: no settings block", path)
		}
		delete(got, "settings")
		if !reflect.DeepEqual(got, exp) {
			t.Errorf("%s: served state differs from the golden fold\n got %s\nwant %s", path, body, want)
		}
	}
}

type fakeLive struct {
	st    project.State
	calls int
}

func (f *fakeLive) State(_ context.Context, id string) (project.State, bool) {
	f.calls++
	if id != f.st.Session.ID {
		return project.State{}, false
	}
	return f.st.Clone(), true
}

// A live session is served from the pipeline's snapshot, others from the log.
func TestStatePrefersLiveSnapshot(t *testing.T) {
	live := &fakeLive{st: project.New()}
	live.st.Session.ID = "live"
	live.st.Cursor = "FROM-THE-PIPELINE"
	env := newLiveEnv(t, liveOpt{opts: func(o *Options) { o.Live = live }})
	env.emit(ev("live", event.KindSessionStart, ""))
	env.emit(ev("logged", event.KindToolPre, ""))

	var doc stateDoc
	env.getJSON("/v1/state?session=live", &doc)
	if doc.Cursor != "FROM-THE-PIPELINE" {
		t.Errorf("live session cursor %q, want the snapshot's", doc.Cursor)
	}
	env.getJSON("/v1/state?session=logged", &doc)
	if doc.Session.ID != "logged" {
		t.Errorf("non-live session %q, want folded from the log", doc.Session.ID)
	}
	if live.calls != 2 {
		t.Errorf("Snapshot calls = %d, want 2", live.calls)
	}
}

// Spec: State snapshot, settings block (TRD §7.3 ui.language).
func TestStateSettingsUILanguage(t *testing.T) {
	tests := []struct {
		configured string
		want       string
	}{
		{"en", "en"},
		{"id", "id"},
		{"auto", ""},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run("ui.language="+tt.configured, func(t *testing.T) {
			env := newLiveEnv(t, liveOpt{opts: func(o *Options) { o.Config = config.Config{UI: config.UI{Language: tt.configured}} }})
			for _, path := range []string{"/v1/state", "/v1/state?session=x"} {
				env.emit(ev("x", event.KindSessionStart, ""))
				res := env.get(path, auth())
				body, _ := io.ReadAll(res.Body)
				var raw map[string]json.RawMessage
				if err := json.Unmarshal(body, &raw); err != nil {
					t.Fatal(err)
				}
				wantBlock := `{"ui":{"language":"` + tt.want + `"},"interaction":{"steer":false}}`
				if string(raw["settings"]) != wantBlock {
					t.Errorf("%s settings = %s, want %s", path, raw["settings"], wantBlock)
				}
			}
		})
	}
	// Not without the token: the settings ride on the token-gated route.
	env := newLiveEnv(t, liveOpt{opts: func(o *Options) { o.Config = config.Config{UI: config.UI{Language: "id"}} }})
	res := env.get("/v1/state", nil)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusUnauthorized || strings.Contains(string(body), "language") {
		t.Errorf("unauthenticated /v1/state = %d %s", res.StatusCode, body)
	}
}

// Spec: steer-composer, Disabled state explains itself (settings.interaction.steer).
func TestStateSettingsInteractionSteer(t *testing.T) {
	for _, on := range []bool{false, true} {
		env := newLiveEnv(t, liveOpt{opts: func(o *Options) { o.Config = config.Config{Interaction: config.Interaction{Steer: on}} }})
		env.emit(ev("x", event.KindSessionStart, ""))
		res := env.get("/v1/state", auth())
		body, _ := io.ReadAll(res.Body)
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(body, &raw); err != nil {
			t.Fatal(err)
		}
		want := `{"ui":{"language":""},"interaction":{"steer":` + strconv.FormatBool(on) + `}}`
		if string(raw["settings"]) != want {
			t.Errorf("steer=%v settings = %s, want %s", on, raw["settings"], want)
		}
	}
}

func TestStateWithoutStore(t *testing.T) {
	env := newLiveEnv(t, liveOpt{noStore: true})
	var doc stateDoc
	if code := env.getJSON("/v1/state", &doc); code != 200 || doc.Cursor != "" {
		t.Fatalf("current without store = %d %+v", code, doc)
	}
	if code := env.getJSON("/v1/state?session=s1", nil); code != 404 {
		t.Fatalf("named without store = %d, want 404", code)
	}
	var list SessionList
	if code := env.getJSON("/v1/sessions", &list); code != 200 || list.Sessions == nil || len(list.Sessions) != 0 {
		t.Fatalf("sessions without store = %d %+v", code, list)
	}
}

// failingStore makes every read fail.
type failingStore struct{ sessionStore }

var errDisk = errors.New("disk on fire")

func (failingStore) List() ([]store.Meta, error) { return nil, errDisk }
func (failingStore) ReadAfterFunc(string, string, func(event.Event) error) error {
	return errDisk
}

func TestStoreErrorsGive500(t *testing.T) {
	env := newLiveEnv(t, liveOpt{wrap: func(s sessionStore) sessionStore { return failingStore{s} }})
	for _, path := range []string{"/v1/state?session=s1", "/v1/sessions"} {
		res := env.get(path, auth())
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 500 || string(body) != `{"error":"internal error"}` {
			t.Errorf("%s = %d %s, want 500", path, res.StatusCode, body)
		}
	}
	// A failing List only loses the fallback: the current state is empty.
	var doc stateDoc
	if code := env.getJSON("/v1/state", &doc); code != 200 {
		t.Errorf("current with failing list = %d", code)
	}
}

// Spec: Session listing (TRD §7.2).
func TestSessions(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	env.emit(ev("first", event.KindSessionStart, ""))
	env.emit(ev("first", event.KindToolPre, "add-b"))
	env.emit(ev("first", event.KindToolPre, "add-a"))
	env.emit(ev("first", event.KindToolPre, "add-b"))
	env.closeSession("first")
	env.emit(ev("second", event.KindSessionStart, ""))
	env.emit(ev("second", event.KindToolPre, ""))

	var list SessionList
	if code := env.getJSON("/v1/sessions", &list); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(list.Sessions) != 2 {
		t.Fatalf("sessions %+v, want two", list.Sessions)
	}
	byID := map[string]SessionInfo{}
	for _, s := range list.Sessions {
		byID[s.ID] = s
	}
	first, second := byID["first"], byID["second"]
	if first.Events != 4 || second.Events != 2 {
		t.Errorf("event counts %d, %d; want 4, 2", first.Events, second.Events)
	}
	if !reflect.DeepEqual(first.ChangeIDs, []string{"add-b", "add-a"}) || second.ChangeIDs == nil || len(second.ChangeIDs) != 0 {
		t.Errorf("change ids %q, %q", first.ChangeIDs, second.ChangeIDs)
	}
	if first.StartedAt.IsZero() || first.LastEventAt.IsZero() || first.Harness != "claude-code" {
		t.Errorf("first %+v", first)
	}
	if !second.Current || first.Current {
		t.Errorf("current flags: first %v, second %v; want second", first.Current, second.Current)
	}

	// Raw shape: every field present, change_ids never null.
	res := env.get("/v1/sessions", auth())
	body, _ := io.ReadAll(res.Body)
	for _, key := range []string{`"id":`, `"harness":`, `"harness_version":`, `"started_at":`, `"last_event_at":`, `"events":`, `"change_ids":[]`, `"current":`} {
		if !strings.Contains(string(body), key) {
			t.Errorf("body lacks %s: %s", key, body)
		}
	}
}
