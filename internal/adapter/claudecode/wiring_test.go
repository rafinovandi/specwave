package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

// repoFile reads a file at the repository root.
func repoFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, b)
}

// installPlugin records the plugin in the registry with hooksJSON as its
// hooks file, as `claude plugin install` does.
func installPlugin(t *testing.T, cfg string, hooksJSON []byte, projectPath string) string {
	t.Helper()
	dir := filepath.Join(cfg, "plugins", "cache", brand.Name, brand.Name, "0.1.0")
	writeFile(t, filepath.Join(dir, "hooks", "hooks.json"), hooksJSON)
	rec := map[string]any{"scope": "user", "installPath": dir, "version": "0.1.0"}
	if projectPath != "" {
		rec["scope"], rec["projectPath"] = "project", projectPath
	}
	writeJSON(t, filepath.Join(cfg, "plugins", "installed_plugins.json"), map[string]any{
		"version": 2,
		"plugins": map[string]any{PluginID: []any{rec}, "other@elsewhere": []any{map[string]any{"installPath": "/x"}}},
	})
	return dir
}

func addMarketplace(t *testing.T, cfg string) {
	t.Helper()
	writeJSON(t, filepath.Join(cfg, "plugins", "known_marketplaces.json"), map[string]any{brand.Name: map[string]any{}})
}

// TestHookEventsMatchHooksJSON ties the required list to the plugin's own
// hooks/hooks.json, which the plugin tests tie to FR-10.
func TestHookEventsMatchHooksJSON(t *testing.T) {
	var h struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(repoFile(t, "hooks/hooks.json"), &h); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range h.Hooks {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	want := slices.Sorted(slices.Values(HookEvents()))
	if !slices.Equal(keys, want) {
		t.Errorf("hooks.json events %v, HookEvents %v", keys, want)
	}
	if len(want) != 14 {
		t.Errorf("%d events, FR-10 lists 14", len(want))
	}
}

// TestWiringOf covers the hook wiring read for doctor: every FR-10 event,
// from settings and the enabled plugin, with one fix for the plugin's
// set-up state (FR-05).
func TestWiringOf(t *testing.T) {
	hooksJSON := repoFile(t, "hooks/hooks.json")
	commandJSON := repoFile(t, "hooks/hooks.command.json")
	tests := []struct {
		name        string
		setup       func(t *testing.T, cfg, proj string)
		wantMissing int // -1: all
		wantPlugin  PluginState
		wantFix     string
		wantWarn    string
	}{
		{
			name:        "nothing set up",
			setup:       func(*testing.T, string, string) {},
			wantMissing: -1, wantPlugin: PluginNoMarketplace,
			wantFix: "claude plugin marketplace add santekno/" + brand.Name,
		},
		{
			name:        "marketplace added",
			setup:       func(t *testing.T, cfg, _ string) { addMarketplace(t, cfg) },
			wantMissing: -1, wantPlugin: PluginNotInstalled,
			wantFix: "claude plugin install " + brand.Name + "@" + brand.Name,
		},
		{
			name: "plugin installed",
			setup: func(t *testing.T, cfg, _ string) {
				addMarketplace(t, cfg)
				installPlugin(t, cfg, hooksJSON, "")
				writeJSON(t, filepath.Join(cfg, "settings.json"), map[string]any{"enabledPlugins": map[string]bool{PluginID: true}})
			},
			wantMissing: 0, wantPlugin: PluginEnabled,
		},
		{
			name: "plugin installed, no enabledPlugins entry",
			setup: func(t *testing.T, cfg, _ string) {
				installPlugin(t, cfg, hooksJSON, "")
			},
			wantMissing: 0, wantPlugin: PluginEnabled,
		},
		{
			name: "plugin disabled in project settings",
			setup: func(t *testing.T, cfg, proj string) {
				installPlugin(t, cfg, hooksJSON, "")
				writeJSON(t, filepath.Join(cfg, "settings.json"), map[string]any{"enabledPlugins": map[string]bool{PluginID: true}})
				writeJSON(t, filepath.Join(proj, ".claude", "settings.local.json"), map[string]any{"enabledPlugins": map[string]bool{PluginID: false}})
			},
			wantMissing: -1, wantPlugin: PluginDisabled,
			wantFix: "claude plugin enable " + PluginID,
		},
		{
			name: "old plugin without PermissionRequest",
			setup: func(t *testing.T, cfg, _ string) {
				var h struct {
					Hooks map[string]json.RawMessage `json:"hooks"`
				}
				if err := json.Unmarshal(hooksJSON, &h); err != nil {
					t.Fatal(err)
				}
				delete(h.Hooks, "PermissionRequest")
				b, _ := json.Marshal(h)
				installPlugin(t, cfg, b, "")
			},
			wantMissing: 1, wantPlugin: PluginEnabled,
			wantFix: "claude plugin update " + PluginID,
		},
		{
			name: "project install for another project",
			setup: func(t *testing.T, cfg, _ string) {
				addMarketplace(t, cfg)
				installPlugin(t, cfg, hooksJSON, "/some/other/project")
			},
			wantMissing: -1, wantPlugin: PluginNotInstalled,
			wantFix: "claude plugin install " + PluginID,
		},
		{
			name: "command hooks in project settings",
			setup: func(t *testing.T, _, proj string) {
				writeFile(t, filepath.Join(proj, ".claude", "settings.json"), commandJSON)
			},
			wantMissing: 0, wantPlugin: PluginNoMarketplace,
		},
		{
			name: "malformed settings warn",
			setup: func(t *testing.T, cfg, proj string) {
				installPlugin(t, cfg, hooksJSON, proj)
				writeFile(t, filepath.Join(cfg, "settings.json"), []byte("{not json"))
			},
			wantMissing: 0, wantPlugin: PluginEnabled,
			wantWarn: "cannot parse",
		},
		{
			name: "malformed registry warns",
			setup: func(t *testing.T, cfg, _ string) {
				writeJSON(t, filepath.Join(cfg, "plugins", "installed_plugins.json"), map[string]any{"plugins": map[string]any{PluginID: "nope"}})
			},
			wantMissing: -1, wantPlugin: PluginNoMarketplace,
			wantWarn: "unexpected layout",
			wantFix:  "claude plugin marketplace add santekno/" + brand.Name,
		},
		{
			name: "settings is a directory",
			setup: func(t *testing.T, cfg, _ string) {
				if err := os.MkdirAll(filepath.Join(cfg, "settings.json"), 0o700); err != nil {
					t.Fatal(err)
				}
			},
			wantMissing: -1, wantPlugin: PluginNoMarketplace,
			wantWarn: "not a regular file",
			wantFix:  "claude plugin marketplace add santekno/" + brand.Name,
		},
		{
			name: "oversized settings",
			setup: func(t *testing.T, cfg, _ string) {
				writeFile(t, filepath.Join(cfg, "settings.json"), []byte(`{"x":"`+strings.Repeat("a", maxSettingsFile)+`"}`))
			},
			wantMissing: -1, wantPlugin: PluginNoMarketplace,
			wantWarn: "larger than",
			wantFix:  "claude plugin marketplace add santekno/" + brand.Name,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, proj := t.TempDir(), t.TempDir()
			tt.setup(t, cfg, proj)
			w := WiringOf(cfg, proj)
			want := tt.wantMissing
			if want < 0 {
				want = len(HookEvents())
			}
			if len(w.Missing) != want {
				t.Errorf("missing %v, want %d", w.Missing, want)
			}
			if len(w.Missing)+len(w.Wired) != len(HookEvents()) {
				t.Errorf("wired %v + missing %v do not cover FR-10", w.Wired, w.Missing)
			}
			if w.Plugin != tt.wantPlugin {
				t.Errorf("plugin = %d, want %d", w.Plugin, tt.wantPlugin)
			}
			if w.Fix != tt.wantFix {
				t.Errorf("fix = %q, want %q", w.Fix, tt.wantFix)
			}
			if tt.wantMissing == 0 && len(w.Sources) == 0 {
				t.Error("wired without a source")
			}
			gotWarn := strings.Join(w.Warnings, "|")
			if tt.wantWarn == "" && gotWarn != "" || !strings.Contains(gotWarn, tt.wantWarn) {
				t.Errorf("warnings %q, want %q", gotWarn, tt.wantWarn)
			}
		})
	}
}

// TestWiringMissingPermissionRequest is the spec scenario "Hooks not
// wired": the missing event is named (FR-05, FR-10).
func TestWiringMissingPermissionRequest(t *testing.T) {
	cfg, proj := t.TempDir(), t.TempDir()
	writeJSON(t, filepath.Join(proj, ".claude", "settings.json"), map[string]any{"hooks": map[string]any{
		"PreToolUse": []any{map[string]any{"hooks": []any{map[string]any{"type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code"}}}},
	}})
	w := WiringOf(cfg, proj)
	if !slices.Contains(w.Missing, "PermissionRequest") || slices.Contains(w.Missing, "PreToolUse") {
		t.Errorf("missing = %v", w.Missing)
	}
}

// TestWiringHTTPOnly reports, per event, the ports of HTTP-only wiring so
// doctor can warn when the configured port is not theirs (FR-05, FR-10;
// QA round 1). The repository's hooks.json sends 12 events by HTTP to
// 4777 and SessionStart/SessionEnd through the forwarder; hooks.command.json
// sends every event through the forwarder.
func TestWiringHTTPOnly(t *testing.T) {
	cfg, proj := t.TempDir(), t.TempDir()
	addMarketplace(t, cfg)
	installPlugin(t, cfg, repoFile(t, "hooks/hooks.json"), "")
	w := WiringOf(cfg, proj)
	if len(w.Missing) != 0 {
		t.Fatalf("missing = %v", w.Missing)
	}
	if len(w.HTTPOnly) != len(HookEvents())-2 {
		t.Errorf("HTTPOnly has %d events, want %d: %v", len(w.HTTPOnly), len(HookEvents())-2, w.HTTPOnly)
	}
	for _, ev := range []string{evSessionStart, evSessionEnd} {
		if _, ok := w.HTTPOnly[ev]; ok {
			t.Errorf("%s is a command hook, reported HTTP-only", ev)
		}
	}
	for ev, ports := range w.HTTPOnly {
		if !slices.Equal(ports, []int{4777}) {
			t.Errorf("%s ports = %v, want [4777]", ev, ports)
		}
	}

	cfg2 := t.TempDir()
	addMarketplace(t, cfg2)
	installPlugin(t, cfg2, repoFile(t, "hooks/hooks.command.json"), "")
	if w := WiringOf(cfg2, proj); len(w.Missing) != 0 || len(w.HTTPOnly) != 0 {
		t.Errorf("hooks.command.json: missing %v, HTTPOnly %v", w.Missing, w.HTTPOnly)
	}

	// A settings file adding a forwarder command for one event makes it
	// reachable on any port; a second HTTP port is listed too.
	writeJSON(t, filepath.Join(proj, ".claude", "settings.json"), map[string]any{"hooks": map[string]any{
		"PreToolUse":  []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": brand.Name + " hook"}}}},
		"PostToolUse": []any{map[string]any{"hooks": []any{map[string]any{"type": "http", "url": "http://localhost/v1/hooks/claude-code"}}}},
	}})
	w = WiringOf(cfg, proj)
	if _, ok := w.HTTPOnly["PreToolUse"]; ok {
		t.Errorf("PreToolUse has a command hook: %v", w.HTTPOnly["PreToolUse"])
	}
	if got := w.HTTPOnly["PostToolUse"]; !slices.Equal(got, []int{80, 4777}) {
		t.Errorf("PostToolUse ports = %v, want [80 4777]", got)
	}
}

// TestIsSpecwave: only a loopback HTTP hook to the Claude Code route or a
// command running the forwarder counts as wired (FR-10).
func TestIsSpecwave(t *testing.T) {
	tests := []struct {
		h    handler
		want bool
	}{
		{handler{Type: "http", URL: "http://127.0.0.1:4777/v1/hooks/claude-code"}, true},
		{handler{Type: "http", URL: "http://localhost:9000/v1/hooks/claude-code"}, true},
		{handler{Type: "http", URL: "http://example.com:4777/v1/hooks/claude-code"}, false},
		{handler{Type: "http", URL: "https://127.0.0.1:4777/v1/hooks/claude-code"}, false},
		{handler{Type: "http", URL: "http://127.0.0.1:4777/v1/hooks/codex"}, false},
		{handler{Type: "http", URL: "%zz"}, false},
		{handler{Type: "http", URL: "http://127.0.0.1:0/v1/hooks/claude-code"}, false},
		{handler{Type: "http", URL: "http://127.0.0.1:70000/v1/hooks/claude-code"}, false},
		{handler{Type: "http", URL: "http://127.0.0.1/v1/hooks/claude-code"}, true},
		{handler{Type: "command", Command: `"$CLAUDE_PLUGIN_ROOT/bin/` + brand.Name + `" hook || true`}, true},
		{handler{Type: "command", Command: brand.Name + " hook"}, true},
		{handler{Type: "command", Command: `C:\tools\` + brand.Name + `.exe hook`}, true},
		{handler{Type: "command", Command: brand.Name + " hooker"}, false},
		{handler{Type: "command", Command: "not" + brand.Name + " hook"}, false},
		{handler{Type: "command", Command: brand.Name + " serve --detach"}, false},
		{handler{Type: "mcp_tool", Command: brand.Name + " hook"}, false},
	}
	for _, tt := range tests {
		if got := isSpecwave(tt.h); got != tt.want {
			t.Errorf("isSpecwave(%+v) = %v, want %v", tt.h, got, tt.want)
		}
	}
}

// TestHarnessVersionAndSupport covers reading `claude --version` and the
// supported minimum (FR-14).
func TestHarnessVersionAndSupport(t *testing.T) {
	tests := []struct {
		out, want string
		ok        bool
	}{
		{"2.1.333 (Claude Code)\n", "2.1.333", true},
		{"2.1.307", "2.1.307", true},
		{"2.1.306 (Claude Code)", "2.1.306", false},
		{"3.0.0", "3.0.0", true},
		{"Claude Code 2.1.333", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		got := HarnessVersion(tt.out)
		if got != tt.want || VersionSupported(got) != tt.ok {
			t.Errorf("HarnessVersion(%q) = %q (supported %v), want %q (%v)", tt.out, got, VersionSupported(got), tt.want, tt.ok)
		}
	}
}

// TestConfigDir: where doctor looks for Claude Code settings (FR-05).
func TestConfigDir(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "home", "u")
	abs := filepath.Join(string(filepath.Separator), "cfg", "cc")
	if got := ConfigDir(nil, home); got != filepath.Join(home, ".claude") {
		t.Errorf("default = %q", got)
	}
	if got := ConfigDir([]string{ConfigEnv + "=" + abs}, home); got != abs {
		t.Errorf("env = %q", got)
	}
	if got := ConfigDir([]string{ConfigEnv + "=relative"}, home); got != filepath.Join(home, ".claude") {
		t.Errorf("relative env = %q", got)
	}
}
