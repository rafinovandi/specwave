package claudecode

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/santekno/specwave/internal/brand"
)

// Hook wiring diagnosis for `specwave doctor` (change add-cli-diagnostics,
// FR-05). Claude Code reads hooks from its settings files and from enabled
// plugins (ARCHITECTURE §10). WiringOf reads both, without writing
// anything, and reports which FR-10 events reach Specwave.
//
// Settings layout (https://code.claude.com/docs/en/settings, hooks
// reference): "hooks" maps an event name to matcher groups, each with a
// "hooks" list of handlers {"type": "http", "url"} or {"type": "command",
// "command"}; "enabledPlugins" maps "<plugin>@<marketplace>" to a bool. The
// plugin registry <config>/plugins/installed_plugins.json maps the same id
// to install records with "installPath" (observed on 2.1.332 and 2.1.333,
// undocumented), so every read is defensive: an unreadable file is a
// warning, never a failure of its own.

// HookEvents returns the FR-10 hook events Specwave registers, in the order
// of hooks/hooks.json.
func HookEvents() []string {
	return []string{
		evSessionStart, evSessionEnd, evUserPromptSubmit, evUserPromptExpansion,
		evPreToolUse, evPostToolUse, evPostToolUseFailure, evSubagentStart,
		evSubagentStop, evTaskCreated, evTaskCompleted, eventPermissionRequest,
		evStop, evNotification,
	}
}

// DisplayName names the harness in diagnostics.
const DisplayName = "Claude Code"

// CLI is the harness command line tool doctor asks for its version.
const CLI = "claude"

// UpdateCommand updates Claude Code to its latest release.
const UpdateCommand = CLI + " update"

// PluginID is the install id of the Specwave plugin (FR-01).
const PluginID = brand.Name + "@" + brand.Name

// MarketplaceSource is the GitHub repository that is its own marketplace
// (README, TRD §3).
const MarketplaceSource = "santekno/" + brand.Name

// Wiring is what WiringOf found.
type Wiring struct {
	Wired    []string // FR-10 events with a Specwave handler, HookEvents order
	Missing  []string // FR-10 events without one, HookEvents order
	Sources  []string // files that wired at least one event
	Warnings []string // files that exist but could not be read or parsed
	// HTTPOnly maps each wired event with no forwarder command hook to the
	// sorted ports its Specwave HTTP hooks send to. Such an event reaches
	// the server only when it listens on one of them.
	HTTPOnly map[string][]int
	Plugin   PluginState
	// Fix is one command that would wire the missing events, or "".
	Fix string
}

// PluginState is how far the Specwave plugin is set up.
type PluginState int

// Plugin set-up states, in the order a user goes through them.
const (
	PluginNoMarketplace PluginState = iota // marketplace not added
	PluginNotInstalled                     // marketplace added, plugin not installed
	PluginDisabled                         // installed, disabled in settings
	PluginEnabled                          // installed and not disabled
)

// maxSettingsFile bounds each settings or registry read.
const maxSettingsFile = 1 << 20

// WiringOf reads the Claude Code settings in configDir (the user's
// ~/.claude, or $CLAUDE_CONFIG_DIR) and projectDir, and the hooks file of the
// installed Specwave plugin, and reports the FR-10 events that reach
// Specwave. It only reads.
func WiringOf(configDir, projectDir string) Wiring {
	var w Wiring
	wired := wiredSet{}
	enabled := map[string]bool{} // explicit enabledPlugins value, last file wins
	settings := []string{
		filepath.Join(configDir, "settings.json"),
		filepath.Join(projectDir, ".claude", "settings.json"),
		filepath.Join(projectDir, ".claude", "settings.local.json"),
	}
	for _, path := range settings {
		var s settingsFile
		ok, err := readJSON(path, &s)
		if err != nil {
			w.Warnings = append(w.Warnings, err.Error())
			continue
		}
		if !ok {
			continue
		}
		if markWired(s.Hooks, wired) {
			w.Sources = append(w.Sources, path)
		}
		for id, raw := range s.EnabledPlugins {
			var on bool
			if json.Unmarshal(raw, &on) == nil {
				enabled[id] = on
			}
		}
	}

	w.Plugin = PluginNoMarketplace
	if known, err := marketplaceKnown(configDir); err != nil {
		w.Warnings = append(w.Warnings, err.Error())
	} else if known {
		w.Plugin = PluginNotInstalled
	}
	installs, err := pluginInstalls(configDir, projectDir)
	if err != nil {
		w.Warnings = append(w.Warnings, err.Error())
	}
	if len(installs) > 0 {
		// Claude Code records an installed plugin as enabled; only an
		// explicit false disables it.
		w.Plugin = PluginEnabled
		if on, set := enabled[PluginID]; set && !on {
			w.Plugin = PluginDisabled
		}
	}
	if w.Plugin == PluginEnabled {
		for _, dir := range installs {
			path := filepath.Join(dir, "hooks", "hooks.json")
			var h settingsFile
			ok, err := readJSON(path, &h)
			if err != nil {
				w.Warnings = append(w.Warnings, err.Error())
				continue
			}
			if ok && markWired(h.Hooks, wired) {
				w.Sources = append(w.Sources, path)
			}
		}
	}

	for _, ev := range HookEvents() {
		if r, ok := wired[ev]; ok {
			w.Wired = append(w.Wired, ev)
			if !r.command {
				if w.HTTPOnly == nil {
					w.HTTPOnly = map[string][]int{}
				}
				w.HTTPOnly[ev] = slices.Sorted(maps.Keys(r.ports))
			}
		} else {
			w.Missing = append(w.Missing, ev)
		}
	}
	if len(w.Missing) > 0 {
		w.Fix = fixFor(w.Plugin)
	}
	return w
}

// fixFor returns the one command that moves the plugin set-up forward.
func fixFor(p PluginState) string {
	switch p {
	case PluginNoMarketplace:
		return CLI + " plugin marketplace add " + MarketplaceSource
	case PluginNotInstalled:
		return CLI + " plugin install " + PluginID
	case PluginDisabled:
		return CLI + " plugin enable " + PluginID
	}
	return CLI + " plugin update " + PluginID
}

// settingsFile is the part of a settings file or a plugin hooks file read.
type settingsFile struct {
	Hooks          map[string]json.RawMessage `json:"hooks"`
	EnabledPlugins map[string]json.RawMessage `json:"enabledPlugins"`
}

type matcherGroup struct {
	Hooks []handler `json:"hooks"`
}

type handler struct {
	Type    string `json:"type"`
	URL     string `json:"url"`
	Command string `json:"command"`
}

// reach is how one event reaches Specwave: through a forwarder command
// hook, or HTTP hooks to these ports.
type reach struct {
	command bool
	ports   map[int]bool
}

// wiredSet holds the FR-10 events with a Specwave handler.
type wiredSet map[string]*reach

// markWired records every FR-10 event in hooks that has a Specwave handler
// and reports whether it found any.
func markWired(hooks map[string]json.RawMessage, wired wiredSet) bool {
	found := false
	for ev, raw := range hooks {
		if !slices.Contains(HookEvents(), ev) {
			continue
		}
		var groups []matcherGroup
		if json.Unmarshal(raw, &groups) != nil {
			continue
		}
		for _, g := range groups {
			for _, h := range g.Hooks {
				port, ok := specwavePort(h)
				if !ok {
					continue
				}
				r := wired[ev]
				if r == nil {
					r = &reach{ports: map[int]bool{}}
					wired[ev] = r
				}
				if port == 0 {
					r.command = true
				} else {
					r.ports[port] = true
				}
				found = true
			}
		}
	}
	return found
}

// forwarderRun matches a command that runs the Specwave forwarder:
// the binary or a launcher (bin/specwave, specwave.exe, specwave.ps1),
// optionally quoted, followed by the hook subcommand.
var forwarderRun = regexp.MustCompile(`(?:^|[\s/\\"'])` + regexp.QuoteMeta(brand.Name) + `(?:\.exe|\.ps1)?["']?\s+hook(?:\s|$|;|\|)`)

// isSpecwave reports whether h sends the event to Specwave: an HTTP hook to
// the Claude Code hook route on a loopback host, or a command running the
// forwarder.
func isSpecwave(h handler) bool {
	_, ok := specwavePort(h)
	return ok
}

// specwavePort reports whether h sends the event to Specwave and, for an
// HTTP hook, the port it sends to (80 when the URL names none); a
// forwarder command, which finds the server's port itself, gives 0.
func specwavePort(h handler) (int, bool) {
	switch h.Type {
	case "http":
		u, err := url.Parse(h.URL)
		if err != nil || u.Scheme != "http" {
			return 0, false
		}
		host := u.Hostname()
		if (host != "127.0.0.1" && host != "localhost") || u.Path != "/v1/hooks/"+Harness {
			return 0, false
		}
		if u.Port() == "" {
			return 80, true
		}
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return 0, false
		}
		return port, true
	case "command":
		return 0, forwarderRun.MatchString(h.Command)
	}
	return 0, false
}

// marketplaceKnown reports whether the Specwave marketplace has been added.
func marketplaceKnown(configDir string) (bool, error) {
	var m map[string]json.RawMessage
	ok, err := readJSON(filepath.Join(configDir, "plugins", "known_marketplaces.json"), &m)
	if err != nil || !ok {
		return false, err
	}
	_, known := m[brand.Name]
	return known, nil
}

type installRecord struct {
	Scope       string `json:"scope"`
	InstallPath string `json:"installPath"`
	ProjectPath string `json:"projectPath"`
}

// pluginInstalls returns the install directories of the Specwave plugin
// that apply to projectDir: user-wide installs, and project or local ones
// recorded for projectDir.
func pluginInstalls(configDir, projectDir string) ([]string, error) {
	var reg struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	path := filepath.Join(configDir, "plugins", "installed_plugins.json")
	ok, err := readJSON(path, &reg)
	if err != nil || !ok {
		return nil, err
	}
	raw, found := reg.Plugins[PluginID]
	if !found {
		return nil, nil
	}
	var recs []installRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		return nil, fmt.Errorf("%s: unexpected layout for %s: %v", path, PluginID, err)
	}
	var dirs []string
	for _, r := range recs {
		if r.InstallPath == "" || !filepath.IsAbs(r.InstallPath) {
			continue
		}
		if r.ProjectPath != "" && filepath.Clean(r.ProjectPath) != filepath.Clean(projectDir) {
			continue
		}
		dirs = append(dirs, filepath.Clean(r.InstallPath))
	}
	return dirs, nil
}

// readJSON decodes the file at path into v. A missing file returns
// (false, nil); an unreadable, oversized, or malformed one an error that
// names the path.
//
// The file is opened non-blocking, so a FIFO (or a link to one) cannot hang
// doctor, and the regular-file check runs on the open descriptor. Links are
// followed: settings files kept in a dotfiles repository are often linked.
func readJSON(path string, v any) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|settingsOpenFlag, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cannot read %s: %v", path, err)
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return false, fmt.Errorf("cannot read %s: not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsFile+1))
	if err != nil {
		return false, fmt.Errorf("cannot read %s: %v", path, err)
	}
	if len(data) > maxSettingsFile {
		return false, fmt.Errorf("cannot read %s: larger than %d bytes", path, maxSettingsFile)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("cannot parse %s: %v", path, err)
	}
	return true, nil
}

// HarnessVersion returns the version in the output of `claude --version`
// ("2.1.333 (Claude Code)"), or "" when it has another shape.
func HarnessVersion(out string) string {
	s := strings.TrimSpace(out)
	if _, ok := parseVersion(s); !ok {
		return ""
	}
	return strings.Fields(s)[0]
}

// VersionSupported reports whether v is at least MinVersion; an
// unparseable v is not supported.
func VersionSupported(v string) bool {
	got, ok := parseVersion(v)
	if !ok {
		return false
	}
	min, _ := parseVersion(MinVersion)
	return !less(got, min)
}

// ConfigEnv names the Claude Code configuration directory when set.
const ConfigEnv = "CLAUDE_CONFIG_DIR"

// ConfigDir returns the Claude Code configuration directory: the last
// absolute ConfigEnv value in environ (KEY=value pairs), else
// <home>/.claude.
func ConfigDir(environ []string, home string) string {
	dir := ""
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, ConfigEnv+"="); ok {
			dir = v
		}
	}
	if dir != "" && filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Join(home, ".claude")
}
