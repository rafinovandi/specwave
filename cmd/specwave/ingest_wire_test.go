package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/store"
)

// Spec "Content-hash key", scenario "Unsafe key file" (SEC-05): a hash_key
// readable by group or others is neither read nor written, serve keeps
// going, and no logged event carries a *_hash field.
func TestStartIngestUnsafeKeyWritesNoHashes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	keyText := []byte(strings.Repeat("ab", hashKeyBytes) + "\n")
	if err := os.WriteFile(p.hashKey, keyText, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p.hashKey, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkRuntimeFiles(p); err != nil {
		t.Fatalf("serve would refuse to start on a group-readable key: %v", err)
	}
	var logBuf bytes.Buffer
	in, _ := startIngest(dir, p, config.Default(), nil, slog.New(slog.NewTextHandler(&logBuf, nil)), nil)
	h := api.NewHandler(api.Options{Port: 4777, Ingest: in})
	fx := loadHookFixtures(t)
	for _, name := range []string{"session-start.json", "user-prompt-submit.json", "pre-tool-use-bash-subagent.json"} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4777"+hookPath, bytes.NewReader(fx[name]))
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{}" {
			t.Fatalf("%s: %d %q", name, rec.Code, rec.Body.String())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := in.Close(ctx); err != nil {
		t.Fatal(err)
	}

	evs := readLog(t, filepath.Join(dir, brand.DirName), fixtureSession)
	if len(evs) < 3 {
		t.Fatalf("log has %d events, want at least 3", len(evs))
	}
	for _, e := range evs {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(e.Payload, &m); err != nil {
			t.Fatal(err)
		}
		for k := range m {
			if strings.HasSuffix(k, "_hash") {
				t.Errorf("%s carries %s without a usable key", e.Kind, k)
			}
		}
		if strings.Contains(e.RawRef, "#") {
			t.Errorf("raw_ref %q has an HMAC without a usable key", e.RawRef)
		}
	}
	if got, _ := os.ReadFile(p.hashKey); !bytes.Equal(got, keyText) {
		t.Error("the unsafe key file was rewritten")
	}
	if fileMode0(t, p.hashKey) != 0o644 {
		t.Error("the unsafe key file's mode was changed")
	}
	if !strings.Contains(logBuf.String(), "content hashes disabled") {
		t.Errorf("no warning logged:\n%s", logBuf.String())
	}
	if strings.Contains(logBuf.String(), strings.TrimSpace(string(keyText))) {
		t.Error("the key reached the log")
	}
}

// ARCHITECTURE §6 "Recovery at start": serve warms the session with the
// latest last_ts, and only that one.
func TestWarmLatest(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, s := range []struct {
		id  string
		age time.Duration
	}{{"older", 2 * time.Hour}, {"latest", time.Minute}, {"oldest", 5 * time.Hour}} {
		sess, _, err := st.OpenSession(s.id)
		if err != nil {
			t.Fatal(err)
		}
		e := event.Event{V: event.SchemaVersion, ID: event.NewID(), TS: now.Add(-s.age), Harness: "claude-code",
			SessionID: s.id, Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindSessionStart, Payload: json.RawMessage(`{}`)}
		if err := sess.Append(e); err != nil {
			t.Fatal(err)
		}
		if err := sess.Close(); err != nil {
			t.Fatal(err)
		}
	}
	p := pipeline.New(pipeline.Options{Store: st})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = p.Close(ctx)
		_ = st.Close()
	}()
	warmLatest(p, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	waitFor(t, 5*time.Second, "latest session warmed", func() bool {
		s, ok := p.State(context.Background(), "latest")
		return ok && s.Session.ID == "latest"
	})
	if got := p.Sessions(); !slices.Equal(got, []string{"latest"}) {
		t.Errorf("live sessions %v, want only latest", got)
	}

	// An empty store warms nothing and does not panic.
	empty, _ := store.Open(store.Options{Dir: t.TempDir(), Keep: true})
	defer empty.Close()
	warmLatest(p, empty, slog.New(slog.NewTextHandler(io.Discard, nil)))
}
