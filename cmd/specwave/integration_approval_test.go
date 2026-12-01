package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
)

// permissionSession is the session of the recorded PermissionRequest.
const permissionSession = "00000000-0000-4000-8000-000000000006"

// add-approval-broker task 4.3, spec "Server shuts down mid-hold", on the
// real binary: with a dashboard client connected, a PermissionRequest is
// held; stop answers it 200 with an empty body (no Content-Type) before the
// process exits, and the log records it released by shutdown. serve wires
// the broker to its hub, pipeline and configuration (cmd/specwave/serve.go).
func TestBinaryShutdownReleasesHeldApproval(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	_, exited := startBin(t, dir, "--port", strconv.Itoa(port))
	s := waitRecord(t, dir)
	tok, err := tokenForServer(pathsFor(dir).token, s)
	if err != nil {
		t.Fatal(err)
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}

	// One dashboard viewer: the hub counts it before the 200 is written.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/stream?session="+permissionSession, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	stream, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", stream.StatusCode)
	}
	go func() { _, _ = io.Copy(io.Discard, stream.Body) }()

	type answer struct {
		code  int
		body  string
		ctype string
		at    time.Time
		err   error
	}
	held := make(chan answer, 1)
	go func() {
		res, err := client.Post(base+hookPath, "application/json", bytes.NewReader(loadHookFixtures(t)["permission-request.json"]))
		if err != nil {
			held <- answer{err: err, at: time.Now()}
			return
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		held <- answer{code: res.StatusCode, body: string(b), ctype: res.Header.Get("Content-Type"), at: time.Now()}
	}()
	select {
	case a := <-held:
		t.Fatalf("PermissionRequest answered at once (%d %q): not held with a viewer", a.code, a.body)
	case <-time.After(300 * time.Millisecond):
	}

	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: exit %d stderr %q", r.code, r.stderr)
	}
	var a answer
	select {
	case a = <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("held hook not answered on shutdown")
	}
	var exitAt time.Time
	select {
	case <-exited:
		exitAt = time.Now()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not exit")
	}
	if a.err != nil || a.code != http.StatusOK || a.body != "" || a.ctype != "" {
		t.Fatalf("held hook on shutdown: %d %q (%s) %v, want 200 with an empty body", a.code, a.body, a.ctype, a.err)
	}
	if a.at.After(exitAt) {
		t.Errorf("held hook answered %v after the process exited", a.at.Sub(exitAt))
	}

	evs := readLog(t, filepath.Join(dir, brand.DirName), permissionSession)
	var requests, released int
	for _, e := range evs {
		switch e.Kind {
		case event.KindApprovalRequest:
			requests++
		case event.KindApprovalDecision:
			var p struct{ Outcome, By string }
			_ = json.Unmarshal(e.Payload, &p)
			if p.Outcome == "released" && p.By == "shutdown" {
				released++
			}
		}
	}
	if requests != 1 || released != 1 {
		t.Fatalf("log has %d approval.request and %d released-by-shutdown decisions, want 1 and 1", requests, released)
	}
}

// add-approval-broker task 6.1, "server restart mid-hold", on the real
// binary (FR-62, SEC-07, NFR-05). Holds are not persisted (design.md
// Non-Goals), so a restart fails open and never decides for the user:
//   - graceful (stop, then serve): the held hook gets 200 with an empty
//     body, recorded released by shutdown, and the new server answers a
//     decision for that request with 404 (and the old token with 401);
//   - crash (SIGKILL mid-hold): the fake harness sees the connection drop,
//     never a status or a body, so Claude Code shows its own prompt; the
//     restarted server answers a decision for the orphaned request with
//     404 and records no decision for it, and it still holds and decides a
//     new request.
func TestBinaryRestartMidHold(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	// No keep-alive: a connection to a stopped server is never reused.
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	payload := loadHookFixtures(t)["permission-request.json"]
	const allow = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`

	type server struct {
		cmd    *exec.Cmd
		exited <-chan struct{}
		token  string
	}
	start := func() server {
		t.Helper()
		cmd, exited := startBin(t, dir, "--port", strconv.Itoa(port))
		var tok string
		waitFor(t, 10*time.Second, "server.json and the token of the new server", func() bool {
			s, err := readServerInfo(pathsFor(dir).serverJSON)
			if err != nil || s.PID != cmd.Process.Pid || !liveServer(context.Background(), s) {
				return false
			}
			tok, err = tokenForServer(pathsFor(dir).token, s)
			return err == nil
		})
		return server{cmd: cmd, exited: exited, token: tok}
	}
	waitExit := func(s server) {
		t.Helper()
		select {
		case <-s.exited:
		case <-time.After(10 * time.Second):
			t.Fatal("server did not exit")
		}
	}
	// viewer connects one dashboard client (counted before the 200 is
	// written); the returned function disconnects it.
	viewer := func(tok string) context.CancelFunc {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/stream?session="+permissionSession, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := client.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			cancel()
			t.Fatalf("stream: %v %v", res, err)
		}
		go func() { _, _ = io.Copy(io.Discard, res.Body); _ = res.Body.Close() }()
		return cancel
	}
	pending := func(tok string) map[string]bool {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+"/v1/state?session="+permissionSession, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out := map[string]bool{}
		if res.StatusCode == http.StatusNotFound {
			return out // no event of the session yet
		}
		var st struct {
			Requests map[string]struct {
				Status string `json:"status"`
			} `json:"requests"`
		}
		if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&st) != nil {
			t.Fatalf("/v1/state: %d", res.StatusCode)
		}
		for id, r := range st.Requests {
			if r.Status == "pending" {
				out[id] = true
			}
		}
		return out
	}
	type answer struct {
		code  int
		body  string
		ctype string
		err   error
	}
	// hold posts a PermissionRequest as the HTTP hook does and returns its
	// answer channel and request id once the request is pending and the hook
	// is still open 300 ms later.
	hold := func(tok string) (<-chan answer, string) {
		t.Helper()
		before := pending(tok)
		ch := make(chan answer, 1)
		go func() {
			res, err := client.Post(base+hookPath, "application/json", bytes.NewReader(payload))
			if err != nil {
				ch <- answer{err: err}
				return
			}
			b, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			ch <- answer{code: res.StatusCode, body: string(b), ctype: res.Header.Get("Content-Type"), err: err}
		}()
		var id string
		waitFor(t, 10*time.Second, "the held request in /v1/state", func() bool {
			for p := range pending(tok) {
				if !before[p] {
					id = p
					return true
				}
			}
			return false
		})
		select {
		case a := <-ch:
			t.Fatalf("PermissionRequest answered with a viewer connected: %+v", a)
		case <-time.After(300 * time.Millisecond):
		}
		return ch, id
	}
	wait := func(ch <-chan answer) answer {
		t.Helper()
		select {
		case a := <-ch:
			return a
		case <-time.After(10 * time.Second):
			t.Fatal("held hook not answered")
		}
		return answer{}
	}
	decide := func(tok, id string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, base+"/v1/approvals/"+id+"/decision", strings.NewReader(`{"outcome":"allow"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		return res.StatusCode
	}

	// Graceful restart.
	s1 := start()
	leave := viewer(s1.token)
	held1, id1 := hold(s1.token)
	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: exit %d stderr %q", r.code, r.stderr)
	}
	if a := wait(held1); a.err != nil || a.code != http.StatusOK || a.body != "" || a.ctype != "" {
		t.Fatalf("held hook on stop: %d %q (%s) %v, want 200 with an empty body", a.code, a.body, a.ctype, a.err)
	}
	waitExit(s1)
	leave()
	s2 := start()
	if code := decide(s2.token, id1); code != http.StatusNotFound {
		t.Errorf("decision for a request held before the restart: %d, want 404", code)
	}
	if code := decide(s1.token, id1); code != http.StatusUnauthorized {
		t.Errorf("decision with the previous start's token: %d, want 401", code)
	}

	// Crash restart.
	leave = viewer(s2.token)
	held2, id2 := hold(s2.token)
	if err := s2.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	waitExit(s2)
	if a := wait(held2); a.err == nil {
		t.Fatalf("held hook after a crash: %d %q, want the connection to drop (the harness fails open)", a.code, a.body)
	}
	leave()
	s3 := start()
	if code := decide(s3.token, id2); code != http.StatusNotFound {
		t.Errorf("decision for a request orphaned by the crash: %d, want 404", code)
	}
	leave = viewer(s3.token)
	held3, id3 := hold(s3.token)
	if code := decide(s3.token, id3); code != http.StatusOK {
		t.Fatalf("decision after the restart: %d, want 200", code)
	}
	if a := wait(held3); a.err != nil || a.code != http.StatusOK || a.body != allow || a.ctype != "application/json" {
		t.Fatalf("decided hook after the restart: %d %q (%s) %v, want the allow body", a.code, a.body, a.ctype, a.err)
	}
	leave()
	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: exit %d stderr %q", r.code, r.stderr)
	}
	waitExit(s3)

	// Only the human decision on the restarted server is an allow; the
	// request orphaned by the crash has no decision at all.
	got := map[string][]string{}
	for _, e := range readLog(t, filepath.Join(dir, brand.DirName), permissionSession) {
		if e.Kind != event.KindApprovalDecision {
			continue
		}
		var p struct {
			RequestID string `json:"request_id"`
			Outcome   string `json:"outcome"`
			By        string `json:"by"`
		}
		_ = json.Unmarshal(e.Payload, &p)
		got[p.RequestID] = append(got[p.RequestID], p.Outcome+" by "+p.By)
	}
	want := map[string][]string{id1: {"released by shutdown"}, id3: {"allow by user"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("logged decisions %v, want %v (none for the orphaned %s)", got, want, id2)
	}
}
