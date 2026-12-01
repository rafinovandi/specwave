package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
)

// pauseSubagent is the sub-agent of the recorded 2.1.332 fixtures.
const pauseSubagent = "a66ac15846127ede3"

// add-soft-pause task 5.3, "server down while paused (the agent continues
// on restart)", on the real binary and the real forwarder (NFR-05, FR-6C):
// with interaction.steer on in the project file, a paused sub-agent's
// PreToolUse comes back through `specwave hook` as exactly the pause deny;
// with the server stopped the forwarder exits 0 and prints nothing (so the
// tool call runs) and an HTTP hook gets no status or body at all; after a
// restart, which clears every pause, the same PreToolUse gets {} and the
// log shows agent.pause (user) then agent.resume (expired).
func TestBinaryPauseServerDownFailsOpen_NFR05(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, brand.DirName)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte("interaction:\n  steer: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	// No keep-alive: a connection to a stopped server is never reused.
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	fx := loadHookFixtures(t)

	start := func() (<-chan struct{}, string) {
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
		return exited, tok
	}
	stop := func(exited <-chan struct{}) {
		t.Helper()
		if r := runBin(t, dir, "stop"); r.code != 0 {
			t.Fatalf("stop: exit %d stderr %q", r.code, r.stderr)
		}
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			t.Fatal("server did not exit")
		}
	}
	// hook runs the forwarder as the command hook does: it always exits 0
	// and writes nothing on stderr.
	hook := func(name string) string {
		t.Helper()
		r := runHookBin(t, dir, fx[name])
		if r.code != 0 || r.stderr != "" {
			t.Fatalf("hook %s: exit %d, stderr %q; want 0 and silence", name, r.code, r.stderr)
		}
		return r.stdout
	}

	exited, tok := start()
	for _, name := range []string{"session-start.json", "subagent-start.json"} {
		if out := hook(name); out != respEmptyObject {
			t.Fatalf("hook %s = %q", name, out)
		}
	}
	// 409 until the projection shows the sub-agent live, then 204.
	waitFor(t, 10*time.Second, "PUT /v1/agents/{id}/pause to answer 204", func() bool {
		req, _ := http.NewRequest(http.MethodPut, base+"/v1/agents/"+pauseSubagent+"/pause", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		switch res.StatusCode {
		case http.StatusNoContent:
			return true
		case http.StatusConflict:
			return false
		}
		t.Fatalf("PUT pause = %d", res.StatusCode)
		return false
	})
	if out := hook("pre-tool-use-bash-subagent.json"); out != respPause {
		t.Fatalf("paused PreToolUse through the forwarder = %q, want the pause deny", out)
	}
	if out := hook("pre-tool-use-agent.json"); out != respEmptyObject {
		t.Errorf("orchestrator PreToolUse while the sub-agent is paused = %q", out)
	}

	stop(exited)
	// Server down while paused: nothing denies the call.
	if out := hook("pre-tool-use-bash-subagent.json"); out != "" {
		t.Errorf("PreToolUse with the server down = %q, want nothing", out)
	}
	if res, err := client.Post(base+hookPath, "application/json", bytes.NewReader(fx["pre-tool-use-bash-subagent.json"])); err == nil {
		_ = res.Body.Close()
		t.Errorf("HTTP hook answered %d with the server down", res.StatusCode)
	}

	// Restart: the pause is gone and the log says so.
	exited, _ = start()
	if out := hook("pre-tool-use-bash-subagent.json"); out != respEmptyObject {
		t.Errorf("PreToolUse after the restart = %q, want {}", out)
	}
	stop(exited)
	var got []string
	for _, e := range readLog(t, filepath.Join(dir, brand.DirName), fixtureSession) {
		if e.Kind != event.KindAgentPause && e.Kind != event.KindAgentResume {
			continue
		}
		var p struct{ Reason string }
		_ = json.Unmarshal(e.Payload, &p)
		got = append(got, string(e.Kind)+" "+e.Agent.ID+" "+p.Reason)
	}
	want := []string{"agent.pause " + pauseSubagent + " user", "agent.resume " + pauseSubagent + " expired"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("pause events %q, want %q", got, want)
	}
}
