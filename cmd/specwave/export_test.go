package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/store"
)

// recordSessions writes sessions into dir's default store: each id gets a
// session.start and a msg.brief whose text names it, at base + offset.
func recordSessions(t *testing.T, dir string, sessions map[string]time.Duration) {
	t.Helper()
	st, err := store.Open(store.Options{Dir: filepath.Join(dir, ".specwave"), Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	base := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	for id, off := range sessions {
		sess, _, err := st.OpenSessionFunc(id, func(event.Event) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		for i, kind := range []event.Kind{event.KindSessionStart, event.KindMsgBrief} {
			p, _ := json.Marshal(map[string]string{"cwd": "/work", "from": "main", "to": "w1", "text": "body of " + id})
			e := event.Event{V: 0, ID: event.NewID(), TS: base.Add(off + time.Duration(i)*time.Second), Harness: "claude-code",
				SessionID: id, ChangeID: "add-auth", Agent: event.Agent{ID: event.MainAgentID}, Kind: kind, Payload: p}
			if err := sess.Append(e); err != nil {
				t.Fatal(err)
			}
		}
		if err := sess.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

var dataBlock = regexp.MustCompile(`(?s)<script type="application/json" id="specwave-export">(.*?)</script>`)

func readExport(t *testing.T, htmlPath string) (content bool, n int, page, jsonl string) {
	t.Helper()
	b, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	m := dataBlock.FindSubmatch(b)
	if m == nil {
		t.Fatalf("no data block in %s", htmlPath)
	}
	var doc struct {
		Content bool              `json:"content"`
		Events  []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(m[1], &doc); err != nil {
		t.Fatal(err)
	}
	ev := strings.TrimSuffix(htmlPath, ".html") + ".events.jsonl"
	j, err := os.ReadFile(ev)
	if err != nil {
		t.Fatal(err)
	}
	if mode := fileMode0(t, htmlPath); mode != 0o600 {
		t.Errorf("%s mode %o, want 600", htmlPath, mode)
	}
	return doc.Content, len(doc.Events), string(b), string(j)
}

// session-export › Export command (FR-70; task 4.1): latest, an explicit
// id, and an unknown id.
func TestExportCommand(t *testing.T) {
	dir := t.TempDir()
	// "old" started first but was active last; latest is by last event.
	recordSessions(t, dir, map[string]time.Duration{"old": 10 * time.Hour, "new": time.Hour})

	t.Run("Export latest", func(t *testing.T) {
		code, out, errOut := runCmd(t, dir, "export", "--session", "latest", "-o", "run.html")
		if code != exitOK {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		content, n, page, jsonl := readExport(t, filepath.Join(dir, "run.html"))
		if content || n != 2 || !strings.Contains(out, "session old") || !strings.Contains(out, "run.events.jsonl") {
			t.Errorf("content=%v n=%d out=%q", content, n, out)
		}
		if strings.Contains(page+jsonl, "body of") {
			t.Error("default export holds a message body")
		}
		if strings.Count(jsonl, "\n") != 2 {
			t.Errorf("events.jsonl has %d lines", strings.Count(jsonl, "\n"))
		}
	})

	t.Run("explicit id and default name", func(t *testing.T) {
		code, _, errOut := runCmd(t, dir, "export", "--session", "new")
		if code != exitOK {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		if _, n, _, _ := readExport(t, filepath.Join(dir, brand.Name+"-new.html")); n != 2 {
			t.Errorf("n=%d", n)
		}
	})

	t.Run("Include content", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "with.htm")
		code, stdout, errOut := runCmd(t, dir, "export", "--session=new", "--include-content", "-o", out)
		if code != exitOK {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		b, _ := os.ReadFile(out)
		j, _ := os.ReadFile(strings.TrimSuffix(out, ".htm") + ".events.jsonl")
		if !strings.Contains(string(b), "body of new") || !strings.Contains(string(j), "body of new") ||
			!strings.Contains(stdout, "with content") || !strings.Contains(string(b), `"content":true`) {
			t.Errorf("content export lacks the body or the flag: %s", stdout)
		}
	})

	t.Run("Unknown session", func(t *testing.T) {
		code, _, errOut := runCmd(t, dir, "export", "--session", "nope", "-o", "x.html")
		if code == exitOK || !strings.Contains(errOut, `session "nope" not found`) {
			t.Errorf("exit %d stderr %q", code, errOut)
		}
		if _, err := os.Stat(filepath.Join(dir, "x.html")); err == nil {
			t.Error("a failed export left a file")
		}
	})
}

// session-export › Config does not silently include content (FR-71; task 4.3).
func TestExportRedactFalseStillNeedsOptIn(t *testing.T) {
	dir := t.TempDir()
	recordSessions(t, dir, map[string]time.Duration{"s1": 0})
	var out, errOut lockedBuffer
	e := env{dir: dir, environ: append(testEnviron(), ev("EXPORT_REDACT=false")), stdout: &out, stderr: &errOut}
	if code := run(context.Background(), e, []string{"export", "-o", "run.html"}); code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	content, _, page, jsonl := readExport(t, filepath.Join(dir, "run.html"))
	if content || strings.Contains(page+jsonl, "body of") {
		t.Error("export.redact: false included content without --include-content")
	}
	if !strings.Contains(errOut.String(), "content needs --include-content") {
		t.Errorf("no notice on stderr: %q", errOut.String())
	}
}

func TestExportUsageAndEmptyStore(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"export"}, exitError, "no recorded session"},
		{[]string{"export", "--session", "s1"}, exitError, `session "s1" not found`},
		{[]string{"export", "--session", "../x"}, exitUsage, "is not a session id"},
		{[]string{"export", "extra"}, exitUsage, "unexpected argument"},
		{[]string{"export", "--bogus"}, exitUsage, "flag provided but not defined"},
		{[]string{"export", "-o", "out" + string(filepath.Separator)}, exitUsage, "names a directory"},
	} {
		code, _, errOut := runCmd(t, dir, c.args...)
		if code != c.code || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: exit %d stderr %q, want %d %q", c.args, code, errOut, c.code, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".specwave")); err == nil {
		t.Error("export created the store directory")
	}
	if code, _, _ := runCmd(t, dir, "export", "-h"); code != exitOK {
		t.Errorf("-h exit %d", code)
	}
}

func TestExportPaths(t *testing.T) {
	for _, c := range []struct{ out, html, events string }{
		{"", "/p/" + brand.Name + "-s1.html", "/p/" + brand.Name + "-s1.events.jsonl"},
		{"run.html", "/p/run.html", "/p/run.events.jsonl"},
		{"run.HTML", "/p/run.HTML", "/p/run.events.jsonl"},
		{"/tmp/x/run.htm", "/tmp/x/run.htm", "/tmp/x/run.events.jsonl"},
		{"run", "/p/run", "/p/run.events.jsonl"},
	} {
		h, e := exportPaths("/p", c.out, "s1")
		if filepath.ToSlash(h) != c.html || filepath.ToSlash(e) != c.events {
			t.Errorf("%q: %s %s", c.out, h, e)
		}
	}
}
