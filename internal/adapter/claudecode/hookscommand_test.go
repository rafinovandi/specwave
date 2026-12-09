package claudecode

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

// The plugin root is the repository root; hooks/ sits next to go.mod.
const hooksDir = "../../../hooks"

// projectCd moves every command to the project root when Claude Code names
// it, so `serve` and `hook` agree on .specwave/run/server.json even after the
// session has changed directory. $CLAUDE_PROJECT_DIR is read from the
// environment, not substituted into the string (hooks/README.md).
var projectCd = `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null; `

// forwarderCommand is the command every hooks.command.json handler runs.
// `|| true` keeps a missing launcher from becoming a hook error.
var forwarderCommand = `"$CLAUDE_PLUGIN_ROOT/bin/` + brand.Name + `" hook || true`

// Command-hook timeouts, in seconds. The forwarder gives up after 2 s
// (observational) or approval.hold_seconds + 5 s, at most 145 s (PermissionRequest),
// measured from its own start; the harness timeout leaves room for the
// launcher and process start so the harness never kills a forwarder that is
// about to exit 0 on its own.
const (
	commandObservationalTimeout = 3
	commandPermissionTimeout    = 160
)

type hookHandler map[string]json.RawMessage

type hookGroup struct {
	Matcher *string       `json:"matcher"`
	Hooks   []hookHandler `json:"hooks"`
}

type hooksFile struct {
	Description string                 `json:"description"`
	Hooks       map[string][]hookGroup `json:"hooks"`
}

func loadHooksFile(t *testing.T, name string) (hooksFile, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(hooksDir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return hooksFile{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	strictDecode(t, name, b, &top)
	for k := range top {
		if k != "hooks" && k != "description" {
			t.Errorf("%s: unexpected top-level key %q", name, k)
		}
	}
	var hf hooksFile
	strictDecode(t, name, b, &hf)
	return hf, true
}

func strictDecode(t *testing.T, name string, b []byte, v any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if dec.More() {
		t.Fatalf("%s: trailing data after the JSON value", name)
	}
}

func rawString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("want a string, got %s", raw)
	}
	return s
}

func rawInt(t *testing.T, raw json.RawMessage) int {
	t.Helper()
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		t.Fatalf("want an integer, got %s", raw)
	}
	return n
}

func eventNames(hf hooksFile) []string {
	out := make([]string, 0, len(hf.Hooks))
	for ev := range hf.Hooks {
		out = append(out, ev)
	}
	sort.Strings(out)
	return out
}

func commandHooks(t *testing.T) hooksFile {
	t.Helper()
	hf, ok := loadHooksFile(t, "hooks.command.json")
	if !ok {
		t.Fatal("hooks/hooks.command.json is missing")
	}
	return hf
}

func TestHooksCommandCoversFR10(t *testing.T) {
	hf := commandHooks(t)
	if hf.Description == "" {
		t.Error("hooks.command.json has no description")
	}
	want := slices.Clone(fr10Events)
	sort.Strings(want)
	if got := eventNames(hf); !slices.Equal(got, want) {
		t.Errorf("events = %v, want the FR-10 list %v", got, want)
	}
}

// startCommand is the second UserPromptSubmit handler of both hooks files: it
// starts the server for a session whose SessionStart hook never ran, with
// stdin closed and all output discarded, and never forwards (ADR-075).
var startCommand = projectCd + `"$CLAUDE_PLUGIN_ROOT/bin/` + brand.Name + `" serve --detach --quiet </dev/null >/dev/null 2>&1 || true`

// TestHooksCommandHandlers checks every handler: a command hook through the
// forwarder, the right timeout, and nothing the contract forbids.
// UserPromptSubmit also has the start command, after its forwarder.
func TestHooksCommandHandlers(t *testing.T) {
	hf := commandHooks(t)
	for ev, groups := range hf.Hooks {
		if len(groups) != 1 {
			t.Errorf("%s: %d groups, want 1", ev, len(groups))
			continue
		}
		g := groups[0]
		handlers := 1
		if ev == "UserPromptSubmit" {
			handlers = 2
		}
		if len(g.Hooks) != handlers {
			t.Errorf("%s: %d handlers, want %d (handlers of one event run in parallel)", ev, len(g.Hooks), handlers)
			continue
		}
		if ev == "UserPromptSubmit" {
			checkStartCommand(t, g.Hooks[1])
		}
		h := g.Hooks[0]
		if typ := rawString(t, h["type"]); typ != "command" {
			t.Errorf("%s: type %q, want command", ev, typ)
		}
		for k := range h {
			switch k {
			case "type", "command", "timeout", "async":
			default:
				t.Errorf("%s: unexpected handler key %q", ev, k)
			}
		}
		cmd := rawString(t, h["command"])
		if !strings.HasPrefix(cmd, projectCd) {
			t.Errorf("%s: command %q does not start with %q", ev, cmd, projectCd)
		}
		if !strings.HasSuffix(cmd, forwarderCommand) {
			t.Errorf("%s: command %q does not end with %q", ev, cmd, forwarderCommand)
		}
		if ev == "SessionStart" {
			checkSessionStart(t, h, cmd)
			continue
		}
		if cmd != projectCd+forwarderCommand {
			t.Errorf("%s: command %q, want %q", ev, cmd, projectCd+forwarderCommand)
		}
		if _, ok := h["async"]; ok {
			t.Errorf("%s: async is set; only SessionStart may run in the background", ev)
		}
		want := commandObservationalTimeout
		if ev == "PermissionRequest" {
			want = commandPermissionTimeout
		}
		if got := rawInt(t, h["timeout"]); got != want {
			t.Errorf("%s: timeout %d, want %d", ev, got, want)
		}
	}
}

// SessionStart starts the server, then forwards, in one background command:
// handlers of one event run in parallel, so two handlers would race, and a
// first-run download must not delay the session.
func checkSessionStart(t *testing.T, h hookHandler, cmd string) {
	t.Helper()
	serve := `"$CLAUDE_PLUGIN_ROOT/bin/` + brand.Name + `" serve --detach --quiet </dev/null; `
	if want := projectCd + serve + forwarderCommand; cmd != want {
		t.Errorf("SessionStart: command %q, want %q", cmd, want)
	}
	raw, ok := h["async"]
	if !ok || string(raw) != "true" {
		t.Errorf("SessionStart: async = %s, want true", raw)
	}
	if _, ok := h["timeout"]; ok {
		t.Error("SessionStart: timeout is not enforced on an async hook; drop it")
	}
}

// checkStartCommand asserts the UserPromptSubmit start handler: exactly
// type, command and async, and the start command. No timeout (an async hook
// ignores it) and no once (ignored outside skill frontmatter, hooks/README.md).
func checkStartCommand(t *testing.T, h hookHandler) {
	t.Helper()
	if typ := rawString(t, h["type"]); typ != "command" {
		t.Errorf("UserPromptSubmit start handler: type %q, want command", typ)
	}
	for k := range h {
		switch k {
		case "type", "command", "async":
		default:
			t.Errorf("UserPromptSubmit start handler: unexpected key %q", k)
		}
	}
	if raw := h["async"]; string(raw) != "true" {
		t.Errorf("UserPromptSubmit start handler: async = %s, want true", raw)
	}
	if cmd := rawString(t, h["command"]); cmd != startCommand {
		t.Errorf("UserPromptSubmit start handler: command %q, want %q", cmd, startCommand)
	}
}

func TestHooksCommandForbiddenContent(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(hooksDir, "hooks.command.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"updatedInput", "continue", `"http"`, "4777", "matcher", "${"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("hooks.command.json contains %q", s)
		}
	}
}

// TestHooksCommandMirrorsHooksJSON asserts that hooks.json and
// hooks.command.json register the same events with the same matchers, and
// that every command hook in hooks.json (SessionStart, SessionEnd, the
// UserPromptSubmit start command) is an identical handler in
// hooks.command.json, so the two wirings start the server and forward from
// the same directory. It skips while hooks/hooks.json is absent from a branch.
func TestHooksCommandMirrorsHooksJSON(t *testing.T) {
	cmdHooks := commandHooks(t)
	httpHooks, ok := loadHooksFile(t, "hooks.json")
	if !ok {
		t.Skip("hooks/hooks.json is not on this branch yet; parity is checked once it is")
	}
	if got, want := eventNames(cmdHooks), eventNames(httpHooks); !slices.Equal(got, want) {
		t.Errorf("hooks.command.json events %v, hooks.json events %v", got, want)
	}
	for ev, groups := range httpHooks.Hooks {
		if got, want := matchers(cmdHooks.Hooks[ev]), matchers(groups); !slices.Equal(got, want) {
			t.Errorf("%s: matchers %v in hooks.command.json, %v in hooks.json", ev, got, want)
		}
		want := commandsOf(t, groups)
		if len(want) == 0 {
			continue
		}
		got := commandsOf(t, cmdHooks.Hooks[ev])
		if ev == "UserPromptSubmit" {
			// hooks.command.json forwards this event by command too; the
			// start command is the one both files share.
			got = slices.DeleteFunc(got, func(c string) bool { return c == projectCd+forwarderCommand })
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: commands %q in hooks.command.json, %q in hooks.json", ev, got, want)
		}
		for _, h := range commandHandlers(t, groups) {
			if !slices.ContainsFunc(commandHandlers(t, cmdHooks.Hooks[ev]), func(o map[string]any) bool { return reflect.DeepEqual(o, h) }) {
				t.Errorf("%s: hooks.json handler %v has no identical handler in hooks.command.json", ev, h)
			}
		}
	}
}

// commandHandlers returns the command hooks in groups, decoded, so two
// handlers compare equal whatever their key order or spacing.
func commandHandlers(t *testing.T, groups []hookGroup) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, g := range groups {
		for _, h := range g.Hooks {
			if rawString(t, h["type"]) != "command" {
				continue
			}
			m := map[string]any{}
			for k, v := range h {
				var x any
				if err := json.Unmarshal(v, &x); err != nil {
					t.Fatalf("handler key %q: %v", k, err)
				}
				m[k] = x
			}
			out = append(out, m)
		}
	}
	return out
}

// commandsOf returns the command strings of the command hooks in groups.
func commandsOf(t *testing.T, groups []hookGroup) []string {
	t.Helper()
	var out []string
	for _, g := range groups {
		for _, h := range g.Hooks {
			if rawString(t, h["type"]) == "command" {
				out = append(out, rawString(t, h["command"]))
			}
		}
	}
	return out
}

func matchers(groups []hookGroup) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		if g.Matcher == nil {
			out = append(out, "<none>")
		} else {
			out = append(out, *g.Matcher)
		}
	}
	sort.Strings(out)
	return out
}
