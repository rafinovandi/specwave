package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// The session and change lines of `specwave status` come from the running
// server's token-gated GET /v1/state and GET /v1/sessions (user decision
// 2026-12-01, option C; ADR-051). The token is read from
// .specwave/run/token, the file serve writes for an attaching serve --open:
// only when the run directory and the file are private to this user (no
// symlink, user-owned, one link, no group or other bits) and the token
// hashes to server.json's token_hash. It is sent only in the Authorization
// header, only to a loopback address, never through a proxy or a redirect,
// and never printed (SEC-02).

// statusDetailTimeout bounds both reads together.
const statusDetailTimeout = 2 * time.Second

// maxStatusBody bounds a /v1/state or /v1/sessions body. A full projection
// (1,000 messages of 2,000 code points, 513 agents, 1,256 requests) stays
// well below it.
const maxStatusBody = 64 << 20

// statusDial connects every statusClient request. Its dialer refuses, after
// any resolution and before connect, a remote address that is not on this
// machine (refuseOffMachine, the probe dialer's Control too; change
// fix-security-nits, design D3), so the connection that carries the token
// is checked again at connect time. Tests replace it to record each dial.
var statusDial = (&net.Dialer{Control: refuseOffMachine}).DialContext

// statusClient sends the token: no proxy, no redirects, no keep-alive, and
// every connection through statusDial.
var statusClient = &http.Client{
	Timeout: statusDetailTimeout,
	Transport: &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return statusDial(ctx, network, addr)
		},
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// errTokenNotServers: the token file is not the running server's.
var errTokenNotServers = errors.New("the token file does not belong to the running server; restart it with \"serve --open\"")

// errNotLoopback: the recorded host is an address of this machine, but not
// a loopback one, and the token is sent only to loopback (SEC-02). Its text
// never holds the address.
var errNotLoopback = errors.New("the server listens on an address that is not loopback; the token is sent only to loopback")

// tokenFileError is an error of statusToken about the token file (dir
// false) or one of its directories, .specwave/ or .specwave/run (dir true).
// Its text may name a path; status prints it only through doctor.Cause,
// after a prefix that names the file or the runtime directory (design D1 of
// fix-security-nits, SEC-05).
type tokenFileError struct {
	err error
	dir bool
}

func (e *tokenFileError) Error() string { return e.err.Error() }
func (e *tokenFileError) Unwrap() error { return e.err }

// routeError is a failed session read: the route, a constant of this file,
// and a fixed text. It never holds a path, the host, or the token.
type routeError struct{ route, text string }

func (e *routeError) Error() string { return e.route + ": " + e.text }

// statusToken returns this start's token from the run directory, or an
// error that never contains it.
func statusToken(p runtimePaths, s serverInfo) (string, error) {
	for _, d := range []string{p.root, p.run} {
		if err := checkPrivateDir(d); err != nil {
			return "", &tokenFileError{err: err, dir: true}
		}
	}
	b, err := readPrivateFile(p.token, maxTokenFile+1)
	if err != nil {
		return "", &tokenFileError{err: err}
	}
	if len(b) > maxTokenFile {
		// A fixed tail after the path, which doctor.Cause shows.
		return "", &tokenFileError{err: fmt.Errorf("%s: it is too large to be a token", p.token)}
	}
	tok := strings.TrimSpace(string(b))
	if !tokenMatches(tok, s.TokenHash) {
		return "", errTokenNotServers
	}
	return tok, nil
}

// fetchStatusDetail is the production statusDetail.
func fetchStatusDetail(ctx context.Context, p runtimePaths, s serverInfo) (*statusSession, []statusChange, error) {
	host, ok := dialHost(s.Host)
	if !ok {
		return nil, nil, fmt.Errorf("%w; the token is sent only to loopback", errHostNotLocal)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, nil, errNotLoopback
	}
	tok, err := statusToken(p, s)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, statusDetailTimeout)
	defer cancel()
	base := "http://" + net.JoinHostPort(host, strconv.Itoa(s.Port))
	var st struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
		Changes map[string]struct {
			ID       string            `json:"id"`
			Order    int               `json:"order"`
			Stages   map[string]string `json:"stages"`
			Archived bool              `json:"archived"`
		} `json:"changes"`
	}
	if err := getAuthed(ctx, base+"/v1/state", s.Port, tok, &st); err != nil {
		return nil, nil, err
	}
	if st.Session.ID == "" {
		return nil, nil, nil
	}
	var list struct {
		Sessions []struct {
			ID     string `json:"id"`
			Events int    `json:"events"`
		} `json:"sessions"`
	}
	if err := getAuthed(ctx, base+"/v1/sessions", s.Port, tok, &list); err != nil {
		return nil, nil, err
	}
	sess := &statusSession{ID: st.Session.ID}
	for _, m := range list.Sessions {
		if m.ID == sess.ID {
			sess.Events = m.Events
			break
		}
	}
	type ordered struct {
		order int
		c     statusChange
	}
	all := make([]ordered, 0, len(st.Changes))
	for key, c := range st.Changes {
		id := c.ID
		if id == "" {
			id = key
		}
		stage, status := currentStage(c.Stages)
		all = append(all, ordered{c.Order, statusChange{ID: id, Stage: stage, Status: status}})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].order != all[j].order {
			return all[i].order < all[j].order
		}
		return all[i].c.ID < all[j].c.ID
	})
	changes := make([]statusChange, len(all))
	for i, o := range all {
		changes[i] = o.c
	}
	return sess, changes, nil
}

// currentStage is the furthest stage in workflow order whose status is not
// queued, and that status; "", "" when no stage has started.
func currentStage(stages map[string]string) (string, string) {
	ids := event.StageIDs()
	for i := len(ids) - 1; i >= 0; i-- {
		if st, ok := stages[ids[i]]; ok && st != "" && st != event.StatusQueued {
			return ids[i], st
		}
	}
	return "", ""
}

// getAuthed GETs u with the bearer token and decodes the JSON body into v.
// Errors name the route, never the token.
func getAuthed(ctx context.Context, u string, port int, tok string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	// The guard accepts only 127.0.0.1:<port> or localhost:<port> (SEC-03).
	req.Host = net.JoinHostPort(defaultHost, strconv.Itoa(port))
	req.Header.Set("Authorization", "Bearer "+tok)
	route := req.URL.Path
	res, err := statusClient.Do(req)
	if err != nil {
		return &routeError{route, "the server did not answer"}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return &routeError{route, "the server refused the token"}
	case res.StatusCode != http.StatusOK:
		return &routeError{route, "status " + strconv.Itoa(res.StatusCode)}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxStatusBody)).Decode(v); err != nil {
		return &routeError{route, "unreadable answer"}
	}
	return nil
}
