package api

import (
	"bufio"
	"net/http"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/export"
	"github.com/santekno/specwave/internal/web"
)

// ExportPattern is the route of the HTML export (add-html-export, FR-70,
// FR-71, ARCHITECTURE §8 Others). It requires the token in the header.
const ExportPattern = "GET /v1/export"

// export serves GET /v1/export?session=<id>&content=0|1: the session's
// export page as a download, redacted unless content=1 (FR-71; the
// configuration never includes content, task 4.3). Without session, or
// with session=latest, it exports the session /v1/state serves. Answers:
//
//	200  text/html attachment, the page with the session's events inlined
//	400  {"error":"invalid_export"}: content other than 0 or 1, or a parameter given twice
//	404  {"error":"not found"}: no such session (or nothing recorded)
//	503  {"error":"export_unavailable"}: no store, or the store is degraded (§15)
//
// The page is streamed: an error after the first byte (the client went
// away, a read failed) ends the response early and is logged.
func (l *liveAPI) export(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if len(q["session"]) > 1 || len(q["content"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_export")
		return
	}
	var opts export.Options
	switch q.Get("content") {
	case "", "0":
	case "1":
		opts.IncludeContent = true
	default:
		writeError(w, http.StatusBadRequest, "invalid_export")
		return
	}
	if l.store == nil || l.store.Degraded() {
		writeError(w, http.StatusServiceUnavailable, "export_unavailable")
		return
	}
	id := q.Get("session")
	if id == "" || id == "latest" {
		id = l.currentSession()
	} else if !event.ValidIdent(id) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if id == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if _, err := l.store.Has(id, ""); err != nil {
		if notRecorded(err) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		l.logger.Warn("open session for /v1/export", "session", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h := w.Header()
	web.SetHeaders(h) // a download, but never rendered under a weaker policy (SEC-08)
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+brand.Name+"-"+id+`.html"`)
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	bw := bufio.NewWriterSize(w, 1<<16)
	tmpl, _ := web.ExportTemplate()
	ew, err := export.NewWriter(bw, nil, tmpl, opts)
	if err == nil {
		err = l.store.ReadAfterFunc(id, "", func(e event.Event) error {
			if err := r.Context().Err(); err != nil {
				return err
			}
			return ew.Add(e)
		})
	}
	if err == nil {
		err = ew.Close()
	}
	if err == nil {
		err = bw.Flush()
	}
	if err != nil && r.Context().Err() == nil {
		l.logger.Warn("write /v1/export", "session", id, "err", err)
	}
}
