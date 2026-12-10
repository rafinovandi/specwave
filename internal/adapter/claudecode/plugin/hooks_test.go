package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

// hookURL is the fixed ingest URL (TRD R1: no interpolation in an HTTP hook url).
const hookURL = "http://127.0.0.1:4777/v1/hooks/claude-code"

// fr10Events is the TRD FR-10 list: exactly these events are registered.
var fr10Events = []string{
	"SessionStart", "SessionEnd", "UserPromptSubmit", "UserPromptExpansion",
	"PreToolUse", "PostToolUse", "PostToolUseFailure", "SubagentStart",
	"SubagentStop", "TaskCreated", "TaskCompleted", "PermissionRequest",
	"Stop", "Notification",
}

// Timeouts in seconds: observational hooks 2, PermissionRequest 150, above
// the 120 s approval hold (ARCHITECTURE §7.4, §10).
const (
	observationalTimeout = 2
	permissionTimeout    = 150
)

type hooksFile struct {
	Description string                 `json:"description"`
	Hooks       map[string][]hookGroup `json:"hooks"`
}

type hookGroup struct {
	Matcher *string                      `json:"matcher"`
	Hooks   []map[string]json.RawMessage `json:"hooks"`
}

func loadHooks(t *testing.T) (hooksFile, map[string]json.RawMessage) {
	t.Helper()
	b := readFile(t, filepath.Join(repoRoot(t), "hooks", "hooks.json"))
	var top map[string]json.RawMessage
	decodeStrict(t, b, &top)
	var hf hooksFile
	decodeStrict(t, b, &hf)
	return hf, top
}

func str(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("want a string, got %s", raw)
	}
	return s
}

func TestHooksTopLevel(t *testing.T) {
	hf, top := loadHooks(t)
	for _, k := range keys(top) {
		if k != "hooks" && k != "description" {
			t.Errorf("unexpected top-level key %q in hooks.json", k)
		}
	}
	if hf.Description == "" {
		t.Error("hooks.json has no description")
	}
}

// TestHooksCoverExactlyFR10 covers FR-10 and FR-01 ("Hook table").
func TestHooksCoverExactlyFR10(t *testing.T) {
	hf, _ := loadHooks(t)
	var got []string
	for ev := range hf.Hooks {
		got = append(got, ev)
	}
	sort.Strings(got)
	want := slices.Clone(fr10Events)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("registered events\n got %v\nwant %v", got, want)
	}
}

// Command hooks through the specwave hook forwarder (ADR-028): Claude Code
// 2.1.332 skips HTTP SessionStart hooks and shows the user a failed
// SessionEnd HTTP hook. Both commands first move to the project root, where
// serve keeps .specwave/run/server.json; $CLAUDE_PROJECT_DIR is read from the
// environment, not substituted into the string, so a path with quotes cannot
// break the command.
var (
	projectCd     = `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null; `
	launcherPath  = `"$CLAUDE_PLUGIN_ROOT/bin/` + brand.Name + `"`
	commandEvents = map[string]string{
		"SessionStart": projectCd + launcherPath + ` serve --detach --quiet </dev/null; ` + launcherPath + ` hook || true`,
		"SessionEnd":   projectCd + launcherPath + ` hook || true`,
	}
	// userPromptStart is the second UserPromptSubmit handler: it starts the
	// server for a session whose SessionStart hook never ran, such as one
	// where the plugin was installed mid-session (ADR-075). Stdin is closed
	// and stdout and stderr are discarded, because plain stdout of a
	// UserPromptSubmit command hook becomes Claude context and Claude Code
	// shows hook stderr; `|| true` keeps it from ever failing. It does not
	// forward the payload: the HTTP handler of the same event already does.
	userPromptStart = projectCd + launcherPath + ` serve --detach --quiet </dev/null >/dev/null 2>&1 || true`
)

// sessionEndTimeout leaves room for the launcher around the forwarder's 2 s.
const sessionEndTimeout = 3

// noHTTPEvents may never carry an HTTP hook: Claude Code skips it on
// SessionStart and Setup, and a failed one on SessionEnd prints an error.
var noHTTPEvents = []string{"SessionStart", "Setup", "SessionEnd"}

// TestHookHandlers covers the plugin-packaging scenario "Hook table": one
// handler per FR-10 event, except UserPromptSubmit, which has the HTTP hook
// and, second, the start command (userPromptStart).
func TestHookHandlers(t *testing.T) {
	hf, _ := loadHooks(t)
	for _, ev := range fr10Events {
		t.Run(ev, func(t *testing.T) {
			groups := hf.Hooks[ev]
			handlers := 1
			if ev == "UserPromptSubmit" {
				handlers = 2
			}
			if len(groups) != 1 || len(groups[0].Hooks) != handlers {
				t.Fatalf("want one group with %d handler(s) (handlers of one event run in parallel), got %+v", handlers, groups)
			}
			if groups[0].Matcher != nil {
				t.Errorf("group sets matcher %q; omit it so every occurrence matches", *groups[0].Matcher)
			}
			if ev == "UserPromptSubmit" {
				checkStartHook(t, groups[0].Hooks[1])
			}
			h := groups[0].Hooks[0]
			if want, ok := commandEvents[ev]; ok {
				checkForwarderHook(t, ev, h, want)
				return
			}
			if typ := str(t, h["type"]); typ != "http" {
				t.Fatalf("type %q, want http", typ)
			}
			for k := range h {
				if k != "type" && k != "url" && k != "timeout" {
					t.Errorf("http hook sets %q; only type, url and timeout are allowed", k)
				}
			}
			if u := str(t, h["url"]); u != hookURL {
				t.Errorf("url = %q, want %q", u, hookURL)
			}
			want := observationalTimeout
			if ev == "PermissionRequest" {
				want = permissionTimeout
			}
			if got := intField(t, h, "timeout"); got != want {
				t.Errorf("timeout = %d, want %d", got, want)
			}
		})
	}
}

// checkForwarderHook asserts a SessionStart or SessionEnd command hook.
// SessionStart is async (no timeout: the harness would not apply one) so a
// first-run download never delays the session; SessionEnd is synchronous with
// a 3 s timeout. `|| true` keeps a missing launcher from becoming a hook error.
func checkForwarderHook(t *testing.T, ev string, h map[string]json.RawMessage, want string) {
	t.Helper()
	if typ := str(t, h["type"]); typ != "command" {
		t.Fatalf("type %q, want command", typ)
	}
	if c := str(t, h["command"]); c != want {
		t.Errorf("command\n got %q\nwant %q", c, want)
	}
	switch ev {
	case "SessionStart":
		for k := range h {
			if k != "type" && k != "command" && k != "async" {
				t.Errorf("SessionStart hook sets %q; only type, command and async are allowed", k)
			}
		}
		if string(h["async"]) != "true" {
			t.Errorf("SessionStart must set \"async\": true, got %s", h["async"])
		}
	default:
		for k := range h {
			if k != "type" && k != "command" && k != "timeout" {
				t.Errorf("%s hook sets %q; only type, command and timeout are allowed", ev, k)
			}
		}
		if got := intField(t, h, "timeout"); got != sessionEndTimeout {
			t.Errorf("timeout = %d, want %d", got, sessionEndTimeout)
		}
	}
}

// checkStartHook asserts the UserPromptSubmit start command: a command hook
// with exactly type, command and async. No timeout, which an async hook
// ignores, and no once: Claude Code 2.1.336 honours once only in skill
// frontmatter and ignores it in plugin hooks.json (hooks/README.md), so the
// command runs on every prompt and relies on serve --detach attaching.
func checkStartHook(t *testing.T, h map[string]json.RawMessage) {
	t.Helper()
	if typ := str(t, h["type"]); typ != "command" {
		t.Fatalf("start hook type %q, want command", typ)
	}
	for k := range h {
		if k != "type" && k != "command" && k != "async" {
			t.Errorf("start hook sets %q; only type, command and async are allowed", k)
		}
	}
	if string(h["async"]) != "true" {
		t.Errorf("start hook must set \"async\": true so the prompt never waits for it, got %s", h["async"])
	}
	if c := str(t, h["command"]); c != userPromptStart {
		t.Errorf("start command\n got %q\nwant %q", c, userPromptStart)
	}
}

// TestUserPromptStartCommand covers the plugin-packaging scenario "Nothing
// reaches Claude" on the command text: the same project prefix and launcher
// path as SessionStart, stdin closed, stdout and stderr discarded, exit code
// forced to 0, and no forwarding (the HTTP handler sends the event).
func TestUserPromptStartCommand(t *testing.T) {
	c := commandFor(t, "UserPromptSubmit")
	if c != userPromptStart {
		t.Fatalf("UserPromptSubmit command\n got %q\nwant %q", c, userPromptStart)
	}
	if !strings.HasPrefix(commandEvents["SessionStart"], projectCd) || !strings.HasPrefix(c, projectCd+launcherPath+" ") {
		t.Errorf("command %q does not start with the SessionStart prefix %q and the launcher", c, projectCd)
	}
	if !strings.Contains(c, launcherPath+" serve --detach --quiet ") {
		t.Errorf("command %q does not run serve --detach --quiet through the launcher", c)
	}
	for _, redirect := range []string{" </dev/null", " >/dev/null 2>&1"} {
		if !strings.Contains(c, redirect) {
			t.Errorf("command %q lacks %q", c, redirect)
		}
	}
	if !strings.HasSuffix(c, " || true") {
		t.Errorf("command %q does not end with || true", c)
	}
	if strings.Contains(c, " hook") {
		t.Errorf("command %q forwards the payload; the HTTP hook of the same event already sends it", c)
	}
	if strings.Contains(c, "${") {
		t.Errorf("command %q uses a ${...} placeholder", c)
	}
}

func intField(t *testing.T, h map[string]json.RawMessage, k string) int {
	t.Helper()
	var n int
	if err := json.Unmarshal(h[k], &n); err != nil {
		t.Fatalf("%s %s is not an integer: %v", k, h[k], err)
	}
	return n
}

func TestHooksNoHTTPOnSessionEvents(t *testing.T) {
	hf, _ := loadHooks(t)
	for _, ev := range noHTTPEvents {
		for _, g := range hf.Hooks[ev] {
			for _, h := range g.Hooks {
				if str(t, h["type"]) == "http" {
					t.Errorf("%s has an http hook; it must go through the forwarder (ADR-028)", ev)
				}
			}
		}
	}
}

// TestHooksForbiddenContent rejects fields that could block or alter a
// session. WorktreeCreate is excluded because an HTTP WorktreeCreate hook must
// return a worktree path and {} makes worktree creation fail (hooks/README.md).
func TestHooksForbiddenContent(t *testing.T) {
	b := string(readFile(t, filepath.Join(repoRoot(t), "hooks", "hooks.json")))
	for _, bad := range []string{"WorktreeCreate", "WorktreeRemove", "onFailure", "headers", "allowedEnvVars", `"if"`, "updatedInput", "continue", "${"} {
		if strings.Contains(b, bad) {
			t.Errorf("hooks.json must not contain %q", bad)
		}
	}
}

// neverRegistered lists the events the plugin must never register (ADR-030)
// although a recorded fixture of them exists: a WorktreeCreate hook replaces
// Claude Code's worktree creation, and WorktreeRemove fires only for worktrees
// such a hook made.
var neverRegistered = map[string]bool{"WorktreeCreate": true, "WorktreeRemove": true}

// TestHooksAgainstRecordedReference checks hooks.json against the event list
// recorded in hooks/README.md from the live hooks reference, and against the
// recorded payload fixtures.
func TestHooksAgainstRecordedReference(t *testing.T) {
	root := repoRoot(t)
	readme := string(readFile(t, filepath.Join(root, "hooks", "README.md")))
	if !strings.Contains(readme, "Checked: 2026-11-28") {
		t.Error("hooks/README.md does not record the reference check date")
	}
	section := readmeSection(t, readme, "## Events in the hooks reference")
	reference := map[string]bool{}
	for _, m := range regexp.MustCompile("`([A-Za-z]+)`").FindAllStringSubmatch(section, -1) {
		reference[m[1]] = true
	}
	if len(reference) != 34 {
		t.Errorf("recorded reference lists %d events, want 34", len(reference))
	}
	hf, _ := loadHooks(t)
	for ev := range hf.Hooks {
		if !reference[ev] {
			t.Errorf("%s is registered but not in the recorded hooks reference", ev)
		}
	}
	registered := readmeSection(t, readme, "## Events registered")
	for _, ev := range fr10Events {
		if !strings.Contains(registered, "`"+ev+"`") {
			t.Errorf("hooks/README.md \"Events registered\" does not list %s", ev)
		}
	}

	fixtures, err := filepath.Glob(filepath.Join(root, "testdata", "hooks", "claude-code", "*", "*.json"))
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("no recorded fixtures found: %v", err)
	}
	for _, f := range fixtures {
		var p struct {
			Event string `json:"hook_event_name"`
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if neverRegistered[p.Event] {
			// Recorded on purpose, so the adapter's unknown_event path is
			// tested on real input (add-worktree-labels, ADR-030); the
			// event must stay unregistered (TestHooksForbiddenContent).
			if _, ok := hf.Hooks[p.Event]; ok {
				t.Errorf("%s records %q, which hooks.json must never register (ADR-030)", filepath.Base(f), p.Event)
			}
			continue
		}
		if _, ok := hf.Hooks[p.Event]; !ok {
			t.Errorf("%s records %q, which hooks.json does not register", filepath.Base(f), p.Event)
		}
	}
}

func readmeSection(t *testing.T, doc, heading string) string {
	t.Helper()
	i := strings.Index(doc, heading+"\n")
	if i < 0 {
		t.Fatalf("hooks/README.md has no %q section", heading)
	}
	rest := doc[i+len(heading)+1:]
	if j := strings.Index(rest, "\n## "); j >= 0 {
		rest = rest[:j]
	}
	return rest
}
