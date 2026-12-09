package main

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
)

// TestBinaryAdoptingHooksFailOpen_NFR05 is show-agent-models task 7.2 for
// the built binary (NFR-05, FR-06; design D3): the recorded
// UserPromptSubmit and Stop, whose notes now name the orchestrator's
// transcript, and two Stop payloads whose transcript_path is not a string
// or names a file outside the transcript root, sent as the fake harness
// sends them. With no server (no runtime file, then after stop: server
// down) the forwarder exits 0 and prints nothing. With serve running (its
// context meter on, its transcript root an empty scratch directory) the
// forwarder prints {} and a direct POST, as an HTTP hook sends it, gets 200
// {}. The log keeps each note, with transcript_path only for the paths the
// adapter accepts.
func TestBinaryAdoptingHooksFailOpen_NFR05(t *testing.T) {
	// Nothing outside the test may be read: the meter's root is empty.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	fx := loadHookFixtures(t)
	stopWith := func(path any) []byte {
		var m map[string]any
		if err := json.Unmarshal(fx["stop.json"], &m); err != nil {
			t.Fatal(err)
		}
		m["session_id"] = fixtureSession
		m["transcript_path"] = path
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var prompt map[string]any
	if err := json.Unmarshal(fx["user-prompt-submit.json"], &prompt); err != nil || prompt["session_id"] != fixtureSession {
		t.Fatalf("user-prompt-submit.json: %v, session %v", err, prompt["session_id"])
	}
	payloads := map[string][]byte{
		"UserPromptSubmit":                  fx["user-prompt-submit.json"],
		"Stop":                              stopWith(prompt["transcript_path"]),
		"Stop, transcript_path not a text":  stopWith(42),
		"Stop, outside the transcript root": stopWith(filepath.Join(string(filepath.Separator), "workspace", "outside", "x.jsonl")),
	}
	names := make([]string, 0, len(payloads))
	for n := range payloads {
		names = append(names, n)
	}
	sort.Strings(names)

	silent := func(phase, dir string) {
		t.Helper()
		for _, n := range names {
			r := runHookBin(t, dir, payloads[n])
			if r.code != 0 || r.stdout != "" || r.stderr != "" {
				t.Errorf("NFR-05, %s, %s: exit %d, stdout %q, stderr %q; want 0 and silence", phase, n, r.code, trunc(r.stdout), trunc(r.stderr))
			}
		}
	}
	silent("no server", t.TempDir())

	dir := t.TempDir()
	cleanupRecorded(t, dir)
	port := freePort(t)
	if r := runBin(t, dir, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
		t.Fatalf("serve: %d %q", r.code, r.stderr)
	}
	stopped := false
	defer func() {
		if !stopped {
			runBin(t, dir, "stop")
		}
	}()
	for _, n := range names {
		r := runHookBin(t, dir, payloads[n])
		harnessAccepts(t, r, false)
		if r.stdout != "{}" {
			t.Errorf("NFR-05, %s: forwarder stdout %q, want {}", n, trunc(r.stdout))
		}
		if code, body := postHook(t, port, payloads[n]); code != 200 || body != "{}" {
			t.Errorf("NFR-05, %s: direct POST: %d %q, want 200 {}", n, code, trunc(body))
		}
	}
	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: %d %q", r.code, r.stderr)
	}
	stopped = true
	silent("server stopped", dir)

	// Two posts per payload (forwarder, then HTTP): the notes keep
	// transcript_path only where the adapter accepts the path, and never
	// set transcript_rejected (claude-code-adapter spec).
	withPath, without := 0, 0
	for _, e := range readLog(t, filepath.Join(dir, brand.DirName), fixtureSession) {
		if e.Kind != event.KindNote {
			continue
		}
		var p map[string]json.RawMessage
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if _, rej := p["transcript_rejected"]; rej {
			t.Errorf("note %s carries transcript_rejected", e.ID)
		}
		if _, ok := p["transcript_path"]; ok {
			withPath++
		} else {
			without++
		}
	}
	if withPath != 6 || without != 2 {
		t.Errorf("notes with transcript_path %d, without %d; want 6 (prompt, turn end, outside path) and 2 (not a text)", withPath, without)
	}
}
