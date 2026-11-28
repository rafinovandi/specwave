package claudecode

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

// hooksRoot holds one directory of recorded payloads per Claude Code version.
const hooksRoot = "../../../testdata/hooks/claude-code"

// fixedNow is the ingest time used for golden output; the nanoseconds check
// the millisecond truncation.
var fixedNow = time.Date(2026, 11, 28, 3, 14, 15, 926535897, time.UTC)

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// testKey is the fixed per-store HMAC key of the tests and goldens.
var testKey = []byte("specwave-test-hmac-key-not-secret")

// testMAC is the hash the adapter writes for s under testKey.
func testMAC(s string) string {
	m := hmac.New(sha256.New, testKey)
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

// newTest returns an adapter with deterministic ids and testKey.
func newTest(capture bool) *Adapter {
	g := event.NewGenerator(func() time.Time { return fixedNow }, zeroReader{})
	return New(Options{CaptureContent: capture, HashKey: testKey, NewID: g.New})
}

// meta is the Meta used for single 2.1.332 fixtures: fixed time and version.
var meta = adapter.Meta{Now: fixedNow, HarnessVersion: "2.1.332"}

// metaFor is the Meta for a fixture from versionFixtures: fixed time, and
// the harness version named by its directory.
func metaFor(f fixture) adapter.Meta {
	version, _, _ := strings.Cut(f.name, "/")
	return adapter.Meta{Now: fixedNow, HarnessVersion: version}
}

// versionFixtures returns every recorded payload, grouped by version
// directory, as "<version>/<file>".
func versionFixtures(t testing.TB) []fixture {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(hooksRoot, "*"))
	if err != nil {
		t.Fatal(err)
	}
	var out []fixture
	for _, d := range dirs {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			continue
		}
		paths, err := filepath.Glob(filepath.Join(d, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fixture{name: filepath.Base(d) + "/" + filepath.Base(p), data: b})
		}
	}
	if len(out) == 0 {
		t.Fatalf("no fixtures under %s", hooksRoot)
	}
	return out
}

// mustNormalize runs Normalize and checks the contract every call must
// keep: no error, at least one event, every event valid.
func mustNormalize(t testing.TB, a *Adapter, raw []byte, m adapter.Meta) []event.Event {
	t.Helper()
	evs, err := a.Normalize(raw, m)
	if err != nil {
		t.Fatalf("Normalize error: %v", err)
	}
	if len(evs) == 0 {
		t.Fatalf("Normalize returned no events for %.200q", raw)
	}
	for i, e := range evs {
		if err := e.Validate(); err != nil {
			t.Fatalf("event %d invalid: %v", i, err)
		}
	}
	return evs
}

// payloadOf decodes an event payload into a map.
func payloadOf(t testing.TB, e event.Event) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.Payload, &m); err != nil {
		t.Fatalf("payload not an object: %v: %s", err, e.Payload)
	}
	return m
}

// encode marshals events the way the store writes them.
func encode(t testing.TB, evs []event.Event) string {
	t.Helper()
	var sb strings.Builder
	for _, e := range evs {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return sb.String()
}

// withFields returns raw (a JSON object) with the given top-level fields
// set, replacing any existing value.
func withFields(t testing.TB, raw []byte, kv map[string]any) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range kv {
		if v == nil {
			delete(m, k)
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		m[k] = b
	}
	// No HTML escaping, so values keep the harness's own escapes and the
	// compact form (what content hashes cover) is unchanged.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(buf.Bytes())
}

func readFixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtureDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
