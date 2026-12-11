package doctor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/enrich/openspec"
)

// Check names, in the order doctor runs them (design.md, system flow).
const (
	NameHarness  = "harness version"
	NameOpenSpec = "openspec version"
	NamePort     = "port"
	NameHooks    = "hook wiring"
	NameModes    = "runtime files"
	NameServer   = "server health"
)

// Version is a parsed major.minor.patch.
type Version [3]int

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// Less reports whether v is older than w.
func (v Version) Less(w Version) bool {
	for i := range v {
		if v[i] != w[i] {
			return v[i] < w[i]
		}
	}
	return false
}

var versionRE = regexp.MustCompile(`(?:^|[^0-9.])v?(\d{1,6})\.(\d{1,6})(?:\.(\d{1,6}))?(?:[^0-9.]|$)`)

// FindVersion returns the first major.minor[.patch] in out, which may carry a
// "v" prefix or surrounding words ("openspec 1.17.2", "v2.2.0").
func FindVersion(out string) (Version, bool) {
	m := versionRE.FindStringSubmatch(out)
	if m == nil {
		return Version{}, false
	}
	var v Version
	for i, s := range m[1:] {
		if s == "" {
			continue
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return Version{}, false
		}
		v[i] = n
	}
	return v, true
}

// VersionTimeout bounds each `<tool> --version` probe (design.md); tests
// shorten it.
var VersionTimeout = 2 * time.Second

// maxVersionOutput bounds what a version probe keeps of stdout.
const maxVersionOutput = 4096

// errVersionTimeout matches, with errors.Is, the error RunVersion returns
// for a probe that did not answer within VersionTimeout.
var errVersionTimeout = errors.New("did not answer in time")

// versionTimeout is that error: "<name> --version did not answer within
// <after>", where name is the tool RunVersion was given.
type versionTimeout struct {
	name  string
	after time.Duration
}

func (e *versionTimeout) Error() string {
	return fmt.Sprintf("%s --version did not answer within %s", e.name, e.after)
}

func (e *versionTimeout) Unwrap() error { return errVersionTimeout }

// RunVersion runs `<name> --version` with VersionTimeout and returns its
// stdout. A missing tool gives an error matching exec.ErrNotFound, and a
// probe that does not answer in time one matching errVersionTimeout.
func RunVersion(ctx context.Context, name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	timeout := VersionTimeout
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Stdin = nil
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	if len(out) > maxVersionOutput {
		out = out[:maxVersionOutput]
	}
	if ctx.Err() != nil {
		return string(out), &versionTimeout{name: name, after: timeout}
	}
	return string(out), err
}

// Harness is the harness-specific part of the version and wiring checks,
// filled by internal/api from the adapter.
type Harness struct {
	Name      string // display name, "Claude Code"
	CLI       string // command whose --version is read, "claude"
	Min       string // oldest supported version (FR-14)
	UpdateFix string // command that updates the harness
	// Version extracts the version from the CLI's --version output, or "".
	Version func(out string) string
	// Supported reports whether a version from Version is at least Min.
	Supported func(v string) bool
	// ConfigDir returns the harness configuration directory for the
	// environment (KEY=value pairs) and the user's home directory.
	ConfigDir func(environ []string, home string) string
	// Wiring reads where the harness registers hooks, for configDir and
	// the project directory. It only reads.
	Wiring func(configDir, projectDir string) Wiring
}

// HarnessVersion judges the output of `<harness CLI> --version`. A missing
// CLI or an unreadable version is a warning (design.md); a version below the
// minimum fails, with the harness's update command as the fix (FR-14). A
// failed run is shown by probeCause, never with the tool's path (SEC-05).
func HarnessVersion(h Harness, out string, err error) Result {
	if errors.Is(err, exec.ErrNotFound) {
		return Result{Status: Warn, Reason: fmt.Sprintf("%s (%s) is not on PATH, so its version was not checked; %s or later is needed", h.CLI, h.Name, h.Min)}
	}
	if err != nil {
		return Result{Status: Warn, Reason: fmt.Sprintf("%s --version failed (%s); %s or later is needed", h.CLI, probeCause(err), h.Min)}
	}
	v := h.Version(out)
	if v == "" {
		return Result{Status: Warn, Reason: fmt.Sprintf("%s --version printed %q, which is not a version this build reads; %s or later is needed", h.CLI, oneLine(out), h.Min)}
	}
	if !h.Supported(v) {
		return Result{Status: Fail, Reason: fmt.Sprintf("%s %s is older than the supported minimum %s", h.Name, v, h.Min), Fix: h.UpdateFix}
	}
	return Result{Status: Pass, Reason: fmt.Sprintf("%s %s (minimum %s)", h.Name, v, h.Min)}
}

// OpenSpecCLI is the OpenSpec command line tool (ADR-009).
const OpenSpecCLI = "openspec"

// OpenSpecInstall is the fix doctor prints for a missing OpenSpec CLI or
// one older than the supported range.
const OpenSpecInstall = "npm install -g @fission-ai/openspec@latest"

const openSpecIncomplete = "the stage pipeline may be incomplete"

// OpenSpecVersion judges `openspec --version` with the one OpenSpec version
// policy the session notice uses (openspec.Policy, FR-26, ADR-082): the
// output is classified by openspec.Classify, exactly as the poller reads it,
// so doctor and the dashboard name the same band for the same output.
// Nothing about OpenSpec ever fails doctor: missing, below the floor,
// unreadable, or newer than the tested minor are all warnings; a supported
// version passes and its line names the range and the version Specwave is
// tested with. A failed run is shown by probeCause, never with the tool's
// path (SEC-05).
func OpenSpecVersion(out string, err error) Result {
	if errors.Is(err, exec.ErrNotFound) {
		return Result{Status: Warn, Reason: "openspec is not on PATH; " + openSpecIncomplete + ", the crew and messages still work", Fix: OpenSpecInstall}
	}
	if err != nil {
		return Result{Status: Warn, Reason: fmt.Sprintf("openspec --version failed (%s); %s", probeCause(err), openSpecIncomplete)}
	}
	p := openspec.Policy
	v, band := openspec.Classify(out)
	switch band {
	case openspec.BandSupported:
		return Result{Status: Pass, Reason: fmt.Sprintf("OpenSpec %s (supported %s, tested with %s)", v, p.Range(), p.Latest)}
	case openspec.BandBelowFloor:
		return Result{Status: Warn, Reason: fmt.Sprintf("OpenSpec %s is older than %d.%d, the oldest supported release (supported %s); %s", v, p.Floor.Major, p.Floor.Minor, p.Range(), openSpecIncomplete), Fix: OpenSpecInstall}
	case openspec.BandAboveTested:
		return Result{Status: Warn, Reason: fmt.Sprintf("OpenSpec %s is newer than the range this build is tested with (supported %s, tested with %s); %s", v, p.Range(), p.Latest, openSpecIncomplete)}
	}
	return Result{Status: Warn, Reason: fmt.Sprintf("openspec --version printed %q, a version this build does not recognise; %s", oneLine(out), openSpecIncomplete)}
}

// PortProbe is what doctor found on the configured port.
type PortProbe struct {
	Listening bool   // something accepts connections on 127.0.0.1:<port>
	OwnPID    int    // pid of this project's live server on that port, or 0
	OwnPort   int    // port of this project's live server, wherever it is, or 0
	HealthPID int    // pid from /healthz when a Specwave server answered, or 0
	Owner     string // process name the OS reported, or ""
	OwnerPID  int    // pid the OS reported, or 0
}

// goos is runtime.GOOS; tests replace it to check the Windows commands.
var goos = runtime.GOOS

// Port judges the configured port. Free, or held by this project's server,
// passes. Held by anything else fails and names the holder when the OS
// does (FR-05).
func Port(port int, p PortProbe) Result {
	if port == 0 {
		return Result{Status: Warn, Reason: "port is 0: the server picks a free port at start, which only the command hooks of hooks/hooks.command.json reach"}
	}
	switch {
	case !p.Listening && p.OwnPort != 0 && p.OwnPort != port:
		return Result{Status: Warn, Reason: fmt.Sprintf("port %d is free, but this project's server runs on port %d, which the HTTP hooks for port %d do not reach", port, p.OwnPort, port)}
	case !p.Listening:
		return Result{Status: Pass, Reason: fmt.Sprintf("port %d is free", port)}
	case p.OwnPID != 0 && p.HealthPID == p.OwnPID:
		return Result{Status: Pass, Reason: fmt.Sprintf("port %d is held by this project's server (pid %d)", port, p.OwnPID)}
	case p.HealthPID != 0:
		// The pid in an unauthenticated /healthz answer is only a claim:
		// suggest killing it only when the OS names the same process as
		// the listener, so a foreign listener cannot aim the fix at
		// another of the user's processes.
		fix := lookupFix(port)
		if p.OwnerPID == p.HealthPID {
			fix = killFix(p.HealthPID)
		}
		return Result{Status: Fail, Reason: fmt.Sprintf("port %d is held by another project's %s server (pid %d), so this project's hooks reach that server", port, brand.Name, p.HealthPID), Fix: fix}
	case p.OwnerPID != 0:
		who := fmt.Sprintf("pid %d", p.OwnerPID)
		if p.Owner != "" {
			who = fmt.Sprintf("%s (pid %d)", p.Owner, p.OwnerPID)
		}
		return Result{Status: Fail, Reason: fmt.Sprintf("port %d is held by %s, which is not %s", port, oneLine(who), brand.Name), Fix: killFix(p.OwnerPID)}
	}
	return Result{Status: Fail, Reason: fmt.Sprintf("port %d is held by a process that is not %s; the OS did not name it", port, brand.Name), Fix: lookupFix(port)}
}

func killFix(pid int) string {
	if goos == "windows" {
		return fmt.Sprintf("taskkill /PID %d", pid)
	}
	return fmt.Sprintf("kill %d", pid)
}

func lookupFix(port int) string {
	if goos == "windows" {
		return fmt.Sprintf("netstat -ano -p TCP | findstr :%d", port)
	}
	return fmt.Sprintf("lsof -nP -iTCP:%d -sTCP:LISTEN", port)
}

// Wiring is the hook registration found for the harness.
type Wiring struct {
	Required []string // every hook event that must reach the server
	Missing  []string // the required events with no handler
	Sources  []string // files that registered at least one event
	Warnings []string // files that could not be read
	Fix      string   // one command that wires the missing events
	// Project is the project directory the settings were read from. Hooks
	// shows Sources and Warnings relative to it (projectRelative), so the
	// directory's name reaches the reason only as the start of another
	// path, such as a sibling "<project>-claude", which is shown as it is.
	Project string
	// HTTPOnly maps each registered event that reaches the server only
	// through HTTP hooks (no forwarder command hook) to the ports those
	// hooks send to.
	HTTPOnly map[string][]int
}

// Hooks judges the hook wiring for the configured port: every required
// event must be registered (FR-10). Unreadable settings only warn, with the
// path, relative to w.Project when the file is in the project. An event whose only handlers are HTTP hooks to other ports than
// port is registered but never reaches the server, which also warns: the
// port check alone passes on this project's server on any port.
func Hooks(h Harness, w Wiring, port int) Result {
	if len(w.Missing) > 0 {
		reason := fmt.Sprintf("%s hooks are not registered for: %s", h.Name, strings.Join(w.Missing, ", "))
		if len(w.Warnings) > 0 {
			reason += "; also " + projectRelative(w.Project, w.Warnings[0])
		}
		return Result{Status: Fail, Reason: reason, Fix: w.Fix}
	}
	if off, ports := offPort(w, port); len(off) > 0 {
		return Result{Status: Warn, Reason: fmt.Sprintf("%d of %d hook events (%s) are sent only by HTTP hooks to port %s, but the configured port is %d, so they never reach the server; set port %s or wire the command hooks of hooks/hooks.command.json", len(off), len(w.Required), strings.Join(off, ", "), ports, port, ports)}
	}
	if len(w.Warnings) > 0 {
		return Result{Status: Warn, Reason: fmt.Sprintf("all %d hook events are registered, but %s", len(w.Required), projectRelative(w.Project, w.Warnings[0]))}
	}
	sources := make([]string, len(w.Sources))
	for i, s := range w.Sources {
		sources[i] = projectRelative(w.Project, s)
	}
	return Result{Status: Pass, Reason: fmt.Sprintf("all %d hook events are registered (%s)", len(w.Required), strings.Join(sources, ", "))}
}

// offPort returns, in Required order, the events whose HTTP hooks all send
// to ports other than port, and those ports as text.
func offPort(w Wiring, port int) ([]string, string) {
	var off []string
	seen := map[int]bool{}
	var ports []string
	for _, ev := range w.Required {
		hp, ok := w.HTTPOnly[ev]
		if !ok || slices.Contains(hp, port) {
			continue
		}
		off = append(off, ev)
		for _, p := range hp {
			if !seen[p] {
				seen[p] = true
				ports = append(ports, strconv.Itoa(p))
			}
		}
	}
	return off, strings.Join(ports, " or ")
}

// Server is what doctor found about this project's server.
type Server struct {
	Recorded bool   // .specwave/run/server.json exists
	ReadErr  error  // server.json exists but could not be used
	DirErr   bool   // ReadErr is about the runtime tree (.specwave/, run/, a run file)
	Refused  Entry  // with DirErr, the entry the runtime tree check refused
	PID      int    // from server.json
	Port     int    // from server.json
	Alive    bool   // the pid is running
	Healthy  bool   // /healthz answered ok with that pid
	Version  string // from /healthz
	URL      string // dashboard address without the token
	// Binary is this binary's own version, and Outdated reports that the
	// healthy server's Version is older than it by SemVer order, both
	// parsing (replace-older-server, design D7). The caller decides
	// Outdated; doctor only reports it.
	Binary   string
	Outdated bool
}

// Entry is a runtime entry that the server refuses to use (SEC-05), as
// Lstat saw it.
type Entry struct {
	Path      string // relative to the project directory, where doctor runs
	Dir       bool   // a directory itself, not a link to one
	LinkToDir bool   // not a directory, but resolves to one (a symbolic link or a Windows junction)
	Foreign   bool   // owned by another user
}

// RecordPath is server.json relative to the project directory, where
// doctor runs.
var RecordPath = filepath.Join(brand.DirName, "run", "server.json")

// removeFix returns one command that removes the entry at rel, a path
// relative to the project directory where doctor runs; dir reports that the
// entry is a link to a directory. Names under .specwave/ are untrusted (a
// cloned repository can commit .specwave/), so nothing is ever escaped: the
// fix names the entry only when printableName accepts rel, which leaves no
// character that sh, bash, zsh, dash, fish, cmd.exe, or PowerShell reads
// differently inside the fix's quotes (SEC-05).
//
// Any other name gets a fix that names no entry: on POSIX it removes every
// entry under .specwave/ that is neither a directory nor a regular file,
// which the server refuses anyway and which is the only class of entry an
// untrusted name reaches this function with (a link or an irregular
// entry); on Windows it lists the links.
func removeFix(rel string, dir bool) string {
	if !printableName(rel) {
		if goos == "windows" {
			return windowsLinksFix
		}
		return "find " + brand.DirName + " ! -type d ! -type f -exec rm -f {} +"
	}
	if goos == "windows" {
		// The Windows fixes are cmd.exe commands, and pasted into
		// PowerShell del and rmdir are Remove-Item; printableName leaves
		// nothing that either reads inside double quotes. rmdir removes a
		// directory link without touching its target, where del would
		// delete the target's files.
		if dir {
			return `rmdir "` + rel + `"`
		}
		return `del "` + rel + `"`
	}
	return "rm -f " + shellQuote(rel)
}

// printableName reports whether rel may be printed inside a fix. It must
// not be empty or start with - (a command would read it as an option,
// quoted or not), and every rune must be an ASCII letter or digit, . _ - /,
// the space, or on Windows the separator \. This is an allowlist on
// purpose: inside single quotes (sh, fish) or double quotes (cmd.exe,
// PowerShell) none of these is special, whereas \ and ' are escapes in
// fish's single quotes, and PowerShell also reads U+2018..U+201E as quote
// characters, so a deny list would only be as complete as its last review.
//
// On Windows no path part (between \ or / separators) may end in a space
// or a dot: Win32 path handling strips those, so del ".specwave\x " would
// act on .specwave\x, a neighbouring entry, and a part of . or .. would
// leave the entry altogether. A leading dot, as in .specwave, is kept.
func printableName(rel string) bool {
	if rel == "" || rel[0] == '-' {
		return false
	}
	for _, r := range rel {
		switch {
		case 'A' <= r && r <= 'Z', 'a' <= r && r <= 'z', '0' <= r && r <= '9':
		case r == '.', r == '_', r == '-', r == '/', r == ' ':
		case r == '\\' && goos == "windows":
		default:
			return false
		}
	}
	if goos == "windows" {
		for _, part := range strings.FieldsFunc(rel, func(r rune) bool { return r == '\\' || r == '/' }) {
			if last := part[len(part)-1]; last == ' ' || last == '.' {
				return false
			}
		}
	}
	return true
}

// removeDirFix returns one command that removes the directory at rel and
// everything below it without following a link inside (rm -r never does;
// nor does rmdir /S, which removes a junction, not its target). A directory
// owned by another user can only be removed with that user's rights, hence
// sudo. A name printableName refuses gets inspectFix.
func removeDirFix(rel string, foreign bool) string {
	if !printableName(rel) {
		return inspectFix()
	}
	if goos == "windows" {
		return `rmdir /S "` + rel + `"`
	}
	fix := "rm -r " + shellQuote(rel)
	if foreign {
		fix = "sudo " + fix
	}
	return fix
}

// inspectFix lists the runtime tree without following links, for a refused
// entry doctor cannot name.
func inspectFix() string {
	if goos == "windows" {
		return windowsLinksFix
	}
	return "ls -laR " + brand.DirName
}

// refusedFix is the one fix for a refused runtime entry: remove it, without
// following it. Never a chmod: the entry is refused for being a link, the
// wrong type, foreign-owned, or hard-linked, which no mode change repairs,
// and GNU chmod follows a link named on its command line, so a chmod of a
// linked .specwave would change a tree outside the project that a cloned
// repository chose (SEC-05).
func refusedFix(e Entry) string {
	switch {
	case e.Path == "":
		return inspectFix()
	case e.Dir:
		return removeDirFix(e.Path, e.Foreign)
	}
	return removeFix(e.Path, e.LinkToDir)
}

// windowsLinksFix lists the links and junctions under .specwave/.
const windowsLinksFix = "dir /AL /S " + brand.DirName

// shellQuote returns s, which printableName accepted, as one POSIX shell
// word: bare without a space, else in single quotes. Nothing inside needs
// escaping in sh or fish, since printableName admits no ' and no \.
func shellQuote(s string) string {
	if !strings.Contains(s, " ") {
		return s
	}
	return "'" + s + "'"
}

// StartFix starts the server and opens an authenticated dashboard tab.
const StartFix = brand.Name + " serve --open"

// ReplaceFix replaces a running server older than the binary: serve stops
// it and starts its own (replace-older-server, design D7).
const ReplaceFix = brand.Name + " serve"

// ServerHealth judges the server recorded for this project. A reason
// about an unusable runtime tree or server record shows the refused entry
// through shownName and the error through errorCause, never a raw name or
// path (SEC-05). A record that could not be checked (ErrRecordUnchecked)
// gets its own reason and a fix that removes nothing.
func ServerHealth(s Server) Result {
	switch {
	case s.ReadErr != nil && s.DirErr:
		return Result{Status: Fail, Reason: refusedReason(s.Refused, s.ReadErr), Fix: refusedFix(s.Refused)}
	case errors.Is(s.ReadErr, ErrRecordUnchecked):
		// Kept by serve and stop, so the fix removes nothing: run doctor
		// again once the interfaces can be listed.
		return Result{Status: Fail, Reason: RecordUncheckedReason, Fix: ReportFix}
	case s.ReadErr != nil:
		return Result{Status: Fail, Reason: "the server record cannot be used: " + errorCause(s.ReadErr), Fix: removeFix(RecordPath, false)}
	case !s.Recorded:
		return Result{Status: Fail, Reason: "no server is running for this project", Fix: StartFix}
	case !s.Alive:
		return Result{Status: Fail, Reason: fmt.Sprintf("the server record names pid %d, which is not running", s.PID), Fix: StartFix}
	case !s.Healthy:
		return Result{Status: Fail, Reason: fmt.Sprintf("pid %d is running but /healthz on port %d did not answer for it", s.PID, s.Port), Fix: StartFix}
	}
	if s.Outdated {
		// A warning, not a failure: the next hook-started serve replaces
		// it anyway (design D7), so doctor still exits 0.
		return Result{Status: Warn, Reason: fmt.Sprintf("server %s (pid %d) answers on %s, but it is older than this binary (%s)", s.Version, s.PID, s.URL, s.Binary), Fix: ReplaceFix}
	}
	return Result{Status: Pass, Reason: fmt.Sprintf("server %s (pid %d) answers on %s", s.Version, s.PID, s.URL)}
}
