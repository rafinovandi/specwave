package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

func TestLoadHashKey(t *testing.T) {
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	key, replaced, err := loadHashKey(p.hashKey)
	if err != nil || replaced || len(key) != hashKeyBytes {
		t.Fatalf("first load: %d bytes, replaced %v, err %v", len(key), replaced, err)
	}
	if runtime.GOOS != "windows" && fileMode0(t, p.hashKey) != 0o600 {
		t.Errorf("mode %v, want 0600", fileMode0(t, p.hashKey))
	}
	data, _ := os.ReadFile(p.hashKey)
	if string(data) != hex.EncodeToString(key)+"\n" {
		t.Errorf("file holds %q", data)
	}
	again, _, err := loadHashKey(p.hashKey)
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("second load changed the key: err %v", err)
	}

	// Not a key: replaced, and the new one is kept from then on.
	if err := os.WriteFile(p.hashKey, []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k2, replaced, err := loadHashKey(p.hashKey)
	if err != nil || !replaced || len(k2) != hashKeyBytes || bytes.Equal(k2, key) {
		t.Fatalf("replace: replaced %v err %v", replaced, err)
	}
	if k3, _, _ := loadHashKey(p.hashKey); !bytes.Equal(k3, k2) {
		t.Error("replacement not kept")
	}
	if _, ok := parseHashKey([]byte(strings.Repeat("zz", hashKeyBytes))); ok {
		t.Error("non-hex accepted")
	}
}

func TestLoadHashKeyRefusesUnsafeFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes and symlinks")
	}
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, p.hashKey); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadHashKey(p.hashKey); err == nil {
		t.Error("symlinked hash key accepted")
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Error("symlink target written")
	}
	_ = os.Remove(p.hashKey)
	if err := os.WriteFile(p.hashKey, []byte(strings.Repeat("ab", hashKeyBytes)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p.hashKey, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadHashKey(p.hashKey); err == nil {
		t.Error("group-readable hash key accepted")
	}
}

func TestStoreDir(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "logs")
	for _, tc := range []struct{ project, dir, want string }{
		{"/p", "./" + brand.DirName, filepath.Join("/p", brand.DirName)},
		{"/p", "logs/x", filepath.Join("/p", "logs", "x")},
		{"/p", abs + "/", abs},
	} {
		if got := storeDir(tc.project, tc.dir); got != tc.want {
			t.Errorf("storeDir(%q, %q) = %q, want %q", tc.project, tc.dir, got, tc.want)
		}
	}
}

// postHook sends payload to the real server as Claude Code's HTTP hooks do.
func postHook(t *testing.T, port int, payload []byte) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+hookPath, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := probeClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// readLog returns the events of session sid under storeDir, read line by
// line as the store writes them.
// readLog returns the hook-derived events of a session log. The OpenSpec
// poller (add-openspec-reconciler) logs change.sync events of its own, and
// whether it logs one at all depends on whether an openspec CLI is on the
// PATH of the machine running the tests (a runner without it logs the
// "unavailable" status, a developer machine may log changes), so tests
// that count or order the events of their hooks must not see them. Tests
// of the reconciler itself use readLogAll.
func readLog(t *testing.T, storeDir, sid string) []event.Event {
	t.Helper()
	var out []event.Event
	for _, e := range readLogAll(t, storeDir, sid) {
		if e.Kind != event.KindChangeSync {
			out = append(out, e)
		}
	}
	return out
}

// readLogAll returns every event of a session log, poller output included.
func readLogAll(t *testing.T, storeDir, sid string) []event.Event {
	t.Helper()
	f, err := os.Open(filepath.Join(storeDir, "sessions", sid, "events.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []event.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 4<<20)
	for sc.Scan() {
		e, err := event.Decode(sc.Bytes())
		if err != nil {
			t.Fatalf("log line: %v", err)
		}
		out = append(out, e)
	}
	return out
}

func noteType(e event.Event) string {
	var p struct{ Type string }
	_ = json.Unmarshal(e.Payload, &p)
	return p.Type
}

const fixtureSession = "00000000-0000-4000-8000-000000000001"

// End to end on the real binary (ROADMAP row 10): serve opens the store at
// store.dir, HTTP hooks land in events.jsonl, the forwarder's AI_AGENT
// version becomes harness_version with a version_warning note (FR-14), the
// hash key is created 0600 and kept across restarts.
func TestBinaryIngestEndToEnd(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(t.TempDir(), "logs")
	cleanupRecorded(t, dir)
	port := freePort(t)
	env := append(os.Environ(), ev("STORE_DIR="+logs))
	if r := runBinEnv(t, dir, env, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
		t.Fatalf("serve: exit %d stderr %q", r.code, r.stderr)
	}
	fx := loadHookFixtures(t)

	// SessionStart through the forwarder, as hooks.json wires it.
	r := runHookBin(t, dir, fx["session-start.json"], "AI_AGENT=claude-code_2-1-300_harness")
	harnessAccepts(t, r, false)
	if r.stdout != "{}" {
		t.Errorf("forwarder stdout %q, want {}", r.stdout)
	}
	for _, name := range []string{"user-prompt-submit.json", "pre-tool-use-agent.json", "subagent-start.json"} {
		if code, body := postHook(t, port, fx[name]); code != 200 || body != "{}" {
			t.Errorf("%s: %d %q", name, code, body)
		}
	}
	waitFor(t, 5*time.Second, "four hooks in the log", func() bool { return len(readLog(t, logs, fixtureSession)) >= 5 })
	evs := readLog(t, logs, fixtureSession)
	if evs[0].Kind != event.KindSessionStart || evs[0].HarnessVersion != "2.1.300" {
		t.Errorf("first event %s version %q, want session.start 2.1.300", evs[0].Kind, evs[0].HarnessVersion)
	}
	if evs[1].Kind != event.KindNote || noteType(evs[1]) != "version_warning" {
		t.Errorf("second event %s %s, want the version_warning note", evs[1].Kind, evs[1].Payload)
	}
	if !strings.Contains(evs[0].RawRef, "#") {
		t.Errorf("raw_ref %q has no HMAC", evs[0].RawRef)
	}
	if _, err := os.Stat(filepath.Join(dir, brand.DirName, "sessions")); err == nil {
		t.Error("logs written under ./.specwave although store.dir points elsewhere")
	}
	p := pathsFor(dir)
	key1, err := os.ReadFile(p.hashKey)
	if err != nil || len(key1) != 2*hashKeyBytes+1 {
		t.Fatalf("hash key file: %q %v", key1, err)
	}
	if runtime.GOOS != "windows" && fileMode0(t, p.hashKey) != 0o600 {
		t.Errorf("hash key mode %v", fileMode0(t, p.hashKey))
	}

	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: %d %q", r.code, r.stderr)
	}
	if key2, err := os.ReadFile(p.hashKey); err != nil || !bytes.Equal(key1, key2) {
		t.Error("stop removed or changed the hash key")
	}
	logText, _ := os.ReadFile(p.serverLog)
	if bytes.Contains(logText, bytes.TrimSpace(key1)) {
		t.Error("server.log contains the hash key")
	}
	if r := runBinEnv(t, dir, env, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
		t.Fatalf("restart: exit %d stderr %q", r.code, r.stderr)
	}
	if key2, _ := os.ReadFile(p.hashKey); !bytes.Equal(key1, key2) {
		t.Error("restart changed the hash key")
	}
	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: %d", r.code)
	}
}

// FR-11 as built (ADR-041): an event in the log survives SIGKILL, recovery
// keeps it, and the restarted server appends after it with larger ids. The
// handler answers before the session goroutine appends, so the test waits
// for the line (milliseconds) before killing; see the open FR-11 question.
func TestBinaryCrashAfterAppendRecovers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGKILL")
	}
	dir := t.TempDir()
	port := freePort(t)
	cmd, exited := startBin(t, dir, "--quiet", "--port", strconv.Itoa(port))
	waitRecord(t, dir)
	logs := filepath.Join(dir, brand.DirName)
	fx := loadHookFixtures(t)
	start := time.Now()
	if code, body := postHook(t, port, fx["subagent-start.json"]); code != 200 || body != "{}" {
		t.Fatalf("post: %d %q", code, body)
	}
	waitFor(t, 5*time.Second, "event in the log", func() bool { return len(readLog(t, logs, fixtureSession)) == 1 })
	t.Logf("200 to line in events.jsonl: %s", time.Since(start))
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	<-exited
	before := readLog(t, logs, fixtureSession)

	cmd2, exited2 := startBin(t, dir, "--quiet", "--port", strconv.Itoa(port))
	waitRecord(t, dir)
	if code, _ := postHook(t, port, fx["subagent-stop.json"]); code != 200 {
		t.Fatalf("post after restart: %d", code)
	}
	waitFor(t, 5*time.Second, "second event", func() bool { return len(readLog(t, logs, fixtureSession)) == 2 })
	_ = cmd2.Process.Signal(os.Interrupt)
	<-exited2
	after := readLog(t, logs, fixtureSession)
	if after[0].ID != before[0].ID || after[0].Kind != event.KindAgentSpawn {
		t.Errorf("recovered %v, want the logged spawn %s", after[0], before[0].ID)
	}
	if after[1].ID <= after[0].ID || after[1].Kind != event.KindAgentStop {
		t.Errorf("new event %s %s not after %s", after[1].Kind, after[1].ID, after[0].ID)
	}
}

// Stage 3 fail-open with the fake harness against the real hook route: the
// forwarder's answer is always exit 0, {} or nothing on stdout, no stderr
// (FR-06, NFR-05), for malformed JSON, an unknown event, a payload over
// 1 MiB, and secret-bearing bodies of exactly 1 MiB.
func TestIngestFailOpenFakeHarness(t *testing.T) {
	dir := t.TempDir()
	cleanupRecorded(t, dir)
	port := freePort(t)
	if r := runBin(t, dir, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
		t.Fatalf("serve: %d %q", r.code, r.stderr)
	}
	defer runBin(t, dir, "stop")
	secret := "sk-" + "ant-" + strings.Repeat("Q7x", 30)
	big := func(n int) []byte {
		head := `{"session_id":"s-big","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"toolu_9","tool_response":{"stdout":"KEY=` + secret + " "
		return []byte(head + strings.Repeat("<", n-len(head)-3) + `"}}`)
	}
	cases := []struct {
		name    string
		payload []byte
		stdout  string // exact forwarder stdout
		body    string // exact body of a direct POST, as an HTTP hook gets it
	}{
		// The server answers {}, and the forwarder prints it: {} is a
		// contract shape for any event name, "" included (ResponseAllowed).
		{"malformed JSON", []byte(`{"session_id":`), "{}", "{}"},
		{"unknown event", []byte(`{"session_id":"s1","hook_event_name":"FutureEvent"}`), "{}", "{}"},
		{"1 MiB secret-bearing", big(1 << 20), "{}", "{}"},
		// The forwarder refuses stdin over 1 MiB and sends nothing; the server
		// discards such a body and answers {} (SEC-04).
		{"over 1 MiB", big(1<<20 + 1), "", "{}"},
		// No decision: an empty body, so the terminal prompt appears (SEC-07).
		{"PermissionRequest, no decision", loadHookFixtures(t)["permission-request.json"], "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runHookBin(t, dir, tc.payload)
			harnessAccepts(t, r, false)
			if r.stdout != tc.stdout {
				t.Errorf("NFR-05: forwarder stdout %q, want %q", trunc(r.stdout), tc.stdout)
			}
			if code, body := postHook(t, port, tc.payload); code != 200 || body != tc.body {
				t.Errorf("NFR-05: direct POST: %d %q, want 200 %q", code, trunc(body), tc.body)
			}
		})
	}
}

// add-hook-forwarder task 4.3 (seam check): the same recorded session sent
// once through the forwarder binary, as hooks.command.json wires every
// event, and once as HTTP hooks, as hooks.json wires all but SessionStart
// and SessionEnd, gives the same projected dashboard state. Ids and
// timestamps are ingest-time values, so both logs are renumbered (same
// order, same fixed clock) before folding.
func TestForwarderAndHTTPGiveSameState(t *testing.T) {
	seq := []string{"session-start.json", "user-prompt-submit.json", "pre-tool-use-agent.json",
		"subagent-start.json", "pre-tool-use-bash-subagent.json", "post-tool-use-bash-subagent.json",
		"subagent-stop.json", "post-tool-use-agent.json", "session-end.json"}
	fx := loadHookFixtures(t)
	run := func(viaForwarder bool) []byte {
		dir := t.TempDir()
		cleanupRecorded(t, dir)
		port := freePort(t)
		if r := runBin(t, dir, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
			t.Fatalf("serve: %d %q", r.code, r.stderr)
		}
		for _, name := range seq {
			if viaForwarder {
				r := runHookBin(t, dir, fx[name], "AI_AGENT=claude-code_2-1-332_harness")
				harnessAccepts(t, r, false)
			} else if code, body := postHook(t, port, fx[name]); code != 200 || body != "{}" {
				t.Fatalf("%s: %d %q", name, code, body)
			}
		}
		if r := runBin(t, dir, "stop"); r.code != 0 {
			t.Fatalf("stop: %d", r.code)
		}
		evs := readLog(t, filepath.Join(dir, brand.DirName), fixtureSession)
		// The parent correlator adds a msg.brief and a msg.report for the
		// Agent call (add-parent-correlation).
		if len(evs) != len(seq)+2 {
			t.Fatalf("forwarder=%v: %d events, want %d", viaForwarder, len(evs), len(seq)+2)
		}
		gen := event.NewGenerator(func() time.Time { return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC) }, bytes.NewReader(make([]byte, 1<<12)))
		for i := range evs {
			evs[i].ID = gen.New()
			evs[i].TS = time.Date(2026, 11, 30, 0, 0, i, 0, time.UTC)
			evs[i].HarnessVersion = "" // only the forwarder path can carry it
		}
		b, err := json.Marshal(project.Fold(evs))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	viaForwarder, viaHTTP := run(true), run(false)
	if !bytes.Equal(viaForwarder, viaHTTP) {
		t.Errorf("states differ:\nforwarder %s\nhttp      %s", viaForwarder, viaHTTP)
	}
	t.Logf("projected state (%d bytes) identical over %d hooks", len(viaHTTP), len(seq))
}
