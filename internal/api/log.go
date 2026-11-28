package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// redacted replaces credential values in the request log.
const redacted = "[redacted]"

// maxLoggedHeader bounds attacker-controlled Host and Origin values in the log.
const maxLoggedHeader = 128

// recorder captures the status for the request log and the rejection reason
// set by reject. It forwards Flush and Unwrap so streaming handlers keep
// working (http.ResponseController).
type recorder struct {
	http.ResponseWriter
	status int
	reason string
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// Flush supports streaming responses through the recorder.
func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		if r.status == 0 {
			r.status = http.StatusOK
		}
		f.Flush()
	}
}

// Unwrap exposes the underlying writer to http.ResponseController.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequest writes one record per request. Successful requests log at
// Debug; guard rejections log at Warn with the reason. The Authorization
// value and token query values never reach the log.
func (s *server) logRequest(r *http.Request, rec *recorder, d time.Duration) {
	status := rec.status
	if status == 0 {
		status = http.StatusOK
	}
	level := slog.LevelDebug
	if rec.reason != "" {
		level = slog.LevelWarn
	}
	ctx := context.Background()
	if !s.logger.Enabled(ctx, level) {
		return
	}
	// Rejections are attacker-triggerable (any web page can fire them), so
	// they are rate-limited; dropped ones are summed into one later record.
	if rec.reason != "" && !s.rejects.allow(time.Now()) {
		return
	}
	attrs := []slog.Attr{
		slog.String("method", sanitize(r.Method)),
		slog.String("path", sanitize(r.URL.Path)),
		slog.Int("status", status),
		slog.Duration("dur", d),
		slog.String("remote", r.RemoteAddr),
	}
	if q := redactQuery(r.URL.RawQuery); q != "" {
		attrs = append(attrs, slog.String("query", sanitize(q)))
	}
	if _, ok := r.Header["Authorization"]; ok {
		attrs = append(attrs, slog.String("authorization", redacted))
	}
	msg := "request"
	if rec.reason != "" {
		msg = "request rejected"
		attrs = append(attrs, slog.String("reason", rec.reason))
		switch rec.reason {
		case reasonHost:
			attrs = append(attrs, slog.String("host", sanitize(r.Host)))
		case reasonOrigin:
			attrs = append(attrs, slog.String("origin", sanitize(r.Header.Get("Origin"))))
		}
	}
	s.logger.LogAttrs(ctx, level, msg, attrs...)
}

// redactQuery returns raw with the value of every token parameter replaced.
// Keys are matched case-insensitively. A query that does not parse is
// replaced entirely, since its token value cannot be located reliably.
func redactQuery(raw string) string {
	if raw == "" {
		return ""
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return redacted
	}
	for k, vs := range values {
		if strings.EqualFold(k, tokenParam) || strings.EqualFold(k, "access_token") {
			for i := range vs {
				vs[i] = redacted
			}
		}
	}
	// Encode would percent-escape the brackets; keep the marker readable.
	return strings.ReplaceAll(values.Encode(), url.QueryEscape(redacted), redacted)
}

// sanitize prepares a client-supplied value for the log: clipped to
// maxLoggedHeader bytes, then with control characters, quotes, backslashes,
// and non-ASCII escaped Go-style, so no value can forge or split a record.
func sanitize(s string) string {
	clipped := len(s) > maxLoggedHeader
	if clipped {
		s = s[:maxLoggedHeader]
	}
	q := strconv.QuoteToASCII(s)
	q = q[1 : len(q)-1]
	if clipped {
		q += "..."
	}
	return q
}

// Rejection log limits: at most rejectLimit records per rejectWindow.
const (
	rejectLimit  = 20
	rejectWindow = time.Second
)

// rejectLimiter caps rejection records. Records over the limit are counted
// and reported in one summary record at the end of the window.
type rejectLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	start   time.Time
	count   int
	dropped int
	pending *time.Timer
	summary func(dropped int, window time.Duration)
}

func newRejectLimiter(limit int, window time.Duration, summary func(dropped int, window time.Duration)) *rejectLimiter {
	return &rejectLimiter{limit: limit, window: window, summary: summary}
}

// allow reports whether a rejection at now may be logged.
func (l *rejectLimiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.start) >= l.window {
		l.start, l.count = now, 0
	}
	if l.count < l.limit {
		l.count++
		return true
	}
	l.dropped++
	if l.pending == nil {
		l.pending = time.AfterFunc(l.start.Add(l.window).Sub(now), l.flush)
	}
	return false
}

// flush writes the summary of records dropped since the last one.
func (l *rejectLimiter) flush() {
	l.mu.Lock()
	n := l.dropped
	window := l.window
	l.dropped, l.pending = 0, nil
	l.mu.Unlock()
	if n > 0 {
		l.summary(n, window)
	}
}
