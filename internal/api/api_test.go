package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthz(t *testing.T) {
	h := NewHandler(Options{Version: "1.2.3", PID: 4242})

	tests := []struct {
		name       string
		method     string
		path       string
		header     map[string]string
		wantStatus int
		wantBody   bool
	}{
		{name: "GET without credentials", method: http.MethodGet, path: "/healthz", wantStatus: http.StatusOK, wantBody: true},
		{name: "GET with unrelated auth header", method: http.MethodGet, path: "/healthz",
			header: map[string]string{"Authorization": "Bearer wrong"}, wantStatus: http.StatusOK, wantBody: true},
		{name: "HEAD", method: http.MethodHead, path: "/healthz", wantStatus: http.StatusOK},
		{name: "POST not allowed", method: http.MethodPost, path: "/healthz", wantStatus: http.StatusMethodNotAllowed},
		{name: "unknown path", method: http.MethodGet, path: "/nope", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			for k, v := range tt.header {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			res := rec.Result()
			defer res.Body.Close()

			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if !tt.wantBody {
				return
			}
			if ct := res.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			raw, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			const want = `{"ok":true,"version":"1.2.3","pid":4242}`
			if string(raw) != want {
				t.Errorf("body = %s, want %s", raw, want)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("body is not a JSON object: %v", err)
			}
			if len(got) != 3 {
				t.Errorf("body has %d fields, want exactly ok, version, pid", len(got))
			}
		})
	}
}
