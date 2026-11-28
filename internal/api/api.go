// Package api composes the HTTP surface of the specwave server: handlers,
// and later auth, CSP, and Host/Origin checks (ARCHITECTURE §8, §11).
//
// It is the only package allowed to import internal/adapter/... (ARCHITECTURE §4).
package api

import (
	"encoding/json"
	"net/http"

	"github.com/santekno/specwave/internal/web"
)

// Options configures the handler returned by NewHandler.
type Options struct {
	// Version is the build-time version reported by /healthz.
	Version string
	// PID is the server process id reported by /healthz.
	PID int
}

// Health is the body of GET /healthz.
type Health struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	PID     int    `json:"pid"`
}

// NewHandler returns the server's root handler. Later changes register their
// routes on the same mux.
func NewHandler(opts Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz(opts))
	// The dashboard: "/" and its assets, with the CSP of ARCHITECTURE §11.
	// Mounted for every method so that web.Handler, not the mux, answers
	// non-GET requests (405 with the CSP headers, SEC-08). More specific
	// patterns (/healthz, later /v1/...) take precedence.
	mux.Handle("/", web.Handler())
	return mux
}

// healthz answers liveness probes. It requires no token (ARCHITECTURE §8).
func healthz(opts Options) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		body, err := json.Marshal(Health{OK: true, Version: opts.Version, PID: opts.PID})
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "application/json")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body) // a failed write means the client went away
	}
}
