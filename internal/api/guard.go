package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/web"
)

// Access is the authentication a route requires on top of the Host and
// Origin checks, which every route gets.
type Access int

const (
	// Public routes need only a valid Host and Origin.
	Public Access = iota
	// TokenRequired routes need Authorization: Bearer <token>.
	TokenRequired
	// TokenOrQuery routes accept the bearer header or ?token=. Only
	// streamPattern may use it (SEC-02).
	TokenOrQuery
)

func (a Access) String() string {
	switch a {
	case Public:
		return "public"
	case TokenRequired:
		return "token-required"
	case TokenOrQuery:
		return "token-required (header or query)"
	}
	return "Access(" + strconv.Itoa(int(a)) + ")"
}

// streamPattern is the only route allowed to take the token as a query
// parameter, because EventSource cannot set headers (ARCHITECTURE §8).
const streamPattern = "GET /v1/stream"

// tokenParam is the query parameter carrying the token on streamPattern.
const tokenParam = "token"

// Rejection reasons, recorded in the request log.
const (
	reasonHost   = "host"
	reasonOrigin = "origin"
	reasonToken  = "token"
)

// route is one registered pattern and its access, kept so tests can check
// every route against the guard.
type route struct {
	pattern string
	access  Access
}

// server is the guarded root handler.
type server struct {
	mux     *http.ServeMux
	guard   guard
	auth    authenticator
	logger  *slog.Logger
	rejects *rejectLimiter
	routes  []route
}

// handle registers h on pattern behind the given access. Query-token access
// on any pattern but streamPattern is a programming error and panics, like
// a conflicting ServeMux pattern.
func (s *server) handle(pattern string, access Access, h http.Handler) {
	switch access {
	case Public:
	case TokenRequired:
		h = s.auth.require(h, false)
	case TokenOrQuery:
		if pattern != streamPattern {
			panic(fmt.Sprintf("api: %q may not accept a query token; only %q may", pattern, streamPattern))
		}
		h = s.auth.require(h, true)
	default:
		panic(fmt.Sprintf("api: unknown access %d for %q", int(access), pattern))
	}
	s.mux.Handle(pattern, h)
	s.routes = append(s.routes, route{pattern: pattern, access: access})
}

// ServeHTTP runs the Host and Origin checks, then the route, and logs the
// request with credentials redacted.
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec := &recorder{ResponseWriter: w}
	start := time.Now()
	if reason := s.guard.check(r); reason != "" {
		reject(rec, http.StatusForbidden, reason)
	} else {
		s.mux.ServeHTTP(rec, r)
	}
	s.logRequest(r, rec, time.Since(start))
}

// guard validates Host and Origin against the listening port (SEC-03).
type guard struct {
	hosts   [2]string // compared case-insensitively
	origins [2]string // compared exactly; browsers send lower-case origins
}

func newGuard(port int) guard {
	if port <= 0 || port > 65535 {
		return guard{} // empty strings never match a request: reject everything
	}
	p := strconv.Itoa(port)
	return guard{
		hosts:   [2]string{"127.0.0.1:" + p, "localhost:" + p},
		origins: [2]string{"http://127.0.0.1:" + p, "http://localhost:" + p},
	}
}

// check returns "" when Host and Origin are acceptable, otherwise the reason.
func (g guard) check(r *http.Request) string {
	if !g.hostOK(r.Host) {
		return reasonHost
	}
	origins, present := r.Header["Origin"]
	if present && (len(origins) != 1 || !g.originOK(origins[0])) {
		return reasonOrigin
	}
	return ""
}

func (g guard) hostOK(host string) bool {
	if g.hosts[0] == "" {
		return false
	}
	return strings.EqualFold(host, g.hosts[0]) || strings.EqualFold(host, g.hosts[1])
}

func (g guard) originOK(origin string) bool {
	if g.origins[0] == "" {
		return false
	}
	return origin == g.origins[0] || origin == g.origins[1]
}

// authenticator checks the bearer token. It holds only the token's SHA-256,
// so comparing digests in constant time also hides the token length.
type authenticator struct {
	digest [sha256.Size]byte
	set    bool
}

func newAuthenticator(token string) authenticator {
	if token == "" {
		return authenticator{}
	}
	return authenticator{digest: sha256.Sum256([]byte(token)), set: true}
}

// valid reports whether presented is the token.
func (a authenticator) valid(presented string) bool {
	if !a.set || presented == "" {
		return false
	}
	d := sha256.Sum256([]byte(presented))
	return subtle.ConstantTimeCompare(d[:], a.digest[:]) == 1
}

// require wraps h so it runs only for a request carrying the token. With
// allowQuery, a request without an Authorization header may pass the token
// as ?token=. A request that sends Authorization is judged on it alone.
func (a authenticator) require(h http.Handler, allowQuery bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.authenticated(r, allowQuery) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			reject(w, http.StatusUnauthorized, reasonToken)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (a authenticator) authenticated(r *http.Request, allowQuery bool) bool {
	if values, ok := r.Header["Authorization"]; ok {
		if len(values) != 1 {
			return false
		}
		cred, ok := bearer(values[0])
		return ok && a.valid(cred)
	}
	if !allowQuery {
		return false
	}
	values := r.URL.Query()[tokenParam]
	return len(values) == 1 && a.valid(values[0])
}

// bearer extracts the credential from an "Authorization: Bearer <token>"
// value. The scheme is case-insensitive (RFC 9110 §11.1).
func bearer(v string) (string, bool) {
	scheme, cred, ok := strings.Cut(v, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	cred = strings.TrimLeft(cred, " ")
	if cred == "" || strings.ContainsAny(cred, " \t") {
		return "", false
	}
	return cred, true
}

// reject writes a small JSON error. It names no detail an attacker could use.
func reject(w http.ResponseWriter, status int, reason string) {
	if rec, ok := w.(*recorder); ok {
		rec.reason = reason
	}
	h := w.Header()
	web.SetHeaders(h) // CSP, nosniff, Referrer-Policy on every rejection (SEC-08)
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if status == http.StatusUnauthorized {
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
		return
	}
	_, _ = w.Write([]byte(`{"error":"forbidden"}`))
}
