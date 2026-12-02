package api

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
)

// exportData returns the parsed data block of an export page.
func exportData(t *testing.T, page string) (content bool, events []map[string]any) {
	t.Helper()
	m := regexp.MustCompile(`(?s)<script type="application/json" id="specwave-export">(.*?)</script>`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no data block in page:\n%.400s", page)
	}
	var doc struct {
		Content bool             `json:"content"`
		Events  []map[string]any `json:"events"`
	}
	if err := json.Unmarshal([]byte(m[1]), &doc); err != nil {
		t.Fatalf("data block: %v", err)
	}
	return doc.Content, doc.Events
}

func exportEnv(t *testing.T) *liveEnv {
	t.Helper()
	env := newLiveEnv(t, liveOpt{})
	start := ev("s1", event.KindSessionStart, "")
	start.Payload = json.RawMessage(`{"cwd":"/work","prompt":"build the thing"}`)
	brief := ev("s1", event.KindMsgBrief, "add-auth")
	brief.Payload = json.RawMessage(`{"from":"main","to":"w1","text":"hand-off body"}`)
	env.emit(start)
	env.emit(brief)
	return env
}

// session-export › Export over HTTP (FR-70, FR-71, SEC-02; task 4.2).
func TestExportRoute(t *testing.T) {
	env := exportEnv(t)

	t.Run("Without token: 401", func(t *testing.T) {
		for _, h := range []map[string]string{nil, {"Authorization": "Bearer wrong"}} {
			res := env.get("/v1/export?session=s1", h)
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusUnauthorized || strings.Contains(string(body), "hand-off") {
				t.Errorf("export without a valid token = %d %s, want 401", res.StatusCode, body)
			}
		}
		// The query token is accepted only on the stream.
		if res := env.get("/v1/export?session=s1&token="+goodToken, nil); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("query token = %d, want 401", res.StatusCode)
		}
	})

	t.Run("default is redacted, as a download", func(t *testing.T) {
		res := env.get("/v1/export?session=s1", auth())
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d %s", res.StatusCode, body)
		}
		h := res.Header
		if h.Get("Content-Type") != "text/html; charset=utf-8" ||
			h.Get("Content-Disposition") != `attachment; filename="`+brand.Name+`-s1.html"` ||
			h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Content-Security-Policy") == "" {
			t.Errorf("headers %v", h)
		}
		content, events := exportData(t, string(body))
		if content || len(events) != 2 {
			t.Fatalf("content=%v events=%d", content, len(events))
		}
		for _, s := range []string{"build the thing", "hand-off body"} {
			if strings.Contains(string(body), s) {
				t.Errorf("redacted export contains %q", s)
			}
		}
	})

	t.Run("content=1 includes content", func(t *testing.T) {
		res := env.get("/v1/export?session=s1&content=1", auth())
		body, _ := io.ReadAll(res.Body)
		content, events := exportData(t, string(body))
		if res.StatusCode != 200 || !content || len(events) != 2 || !strings.Contains(string(body), "hand-off body") {
			t.Errorf("content export = %d content=%v events=%d", res.StatusCode, content, len(events))
		}
	})

	t.Run("latest and no session give the current one", func(t *testing.T) {
		for _, p := range []string{"/v1/export", "/v1/export?session=latest", "/v1/export?content=0"} {
			res := env.get(p, auth())
			body, _ := io.ReadAll(res.Body)
			if _, events := exportData(t, string(body)); res.StatusCode != 200 || len(events) != 2 {
				t.Errorf("%s = %d, %d events", p, res.StatusCode, len(events))
			}
		}
	})

	for _, c := range []struct {
		path, body string
		code       int
	}{
		{"/v1/export?session=nope", `{"error":"not found"}`, 404},
		{"/v1/export?session=..%2Fetc", `{"error":"not found"}`, 404},
		{"/v1/export?session=S1", `{"error":"not found"}`, 404},
		{"/v1/export?session=s1&content=2", `{"error":"invalid_export"}`, 400},
		{"/v1/export?session=s1&content=true", `{"error":"invalid_export"}`, 400},
		{"/v1/export?session=s1&content=0&content=1", `{"error":"invalid_export"}`, 400},
		{"/v1/export?session=s1&session=s2", `{"error":"invalid_export"}`, 400},
	} {
		res := env.get(c.path, auth())
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != c.code || string(body) != c.body {
			t.Errorf("%s = %d %s, want %d %s", c.path, res.StatusCode, body, c.code, c.body)
		}
	}
}

// degradedStore reports a failed store (ARCHITECTURE §15: export off).
type degradedStore struct{ sessionStore }

func (degradedStore) Degraded() bool { return true }

func TestExportUnavailable(t *testing.T) {
	for name, o := range map[string]liveOpt{
		"no store": {noStore: true},
		"degraded": {wrap: func(s sessionStore) sessionStore { return degradedStore{s} }},
	} {
		t.Run(name, func(t *testing.T) {
			env := newLiveEnv(t, o)
			res := env.get("/v1/export?session=s1", auth())
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusServiceUnavailable || string(body) != `{"error":"export_unavailable"}` {
				t.Errorf("= %d %s, want 503 export_unavailable", res.StatusCode, body)
			}
		})
	}
}

func TestExportNothingRecorded(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	res := env.get("/v1/export", auth())
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusNotFound || string(body) != `{"error":"not found"}` {
		t.Errorf("= %d %s, want 404", res.StatusCode, body)
	}
}

func TestExportStoreErrorGives500(t *testing.T) {
	env := newLiveEnv(t, liveOpt{wrap: func(s sessionStore) sessionStore { return hasFailing{s} }})
	res := env.get("/v1/export?session=s1", auth())
	if res.StatusCode != http.StatusInternalServerError {
		t.Errorf("= %d, want 500", res.StatusCode)
	}
}

type hasFailing struct{ sessionStore }

func (hasFailing) Has(string, string) (bool, error) { return false, errDisk }
