package doctor

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/santekno/specwave/internal/brand"
)

// TestFixShellParse checks the cli-diagnostics requirement "Printed fixes
// are checked by the shells they target" (FR-05, SEC-05): every remove fix
// doctor prints for a refused runtime entry is parsed, never run, by each
// installed shell it targets, and must yield exactly its intended words,
// with a named entry as one word.
//
// The intended words come from the table (posixFixRows, windowsFixRows,
// intendedWords), never from the fix or from printableName (design D1).
// The POSIX fixes become printf arguments in sh, dash, bash, zsh, and fish
// (D3); the Windows fixes become the set of a for loop in cmd.exe (D4) and
// parser input in Windows PowerShell 5.1 and PowerShell 7 (D5). Control
// lines prove that each harness can fail (D6), and a sentinel tree proves
// that nothing was removed (D7). A shell that is not available is skipped
// by name with the reason; fish runs only where it is already installed,
// since CI never installs it (GPL-2.0, ADR-040).
func TestFixShellParse(t *testing.T) {
	posix := fixParseCases(t, false)
	windows := fixParseCases(t, true)
	t.Logf("%d distinct POSIX fixes, %d distinct Windows fixes", len(posix), len(windows))
	for _, sh := range posixFixShells {
		t.Run(sh[0], func(t *testing.T) {
			testPOSIXFixParse(t, sh, posix, sentinelPaths(posixFixRows, posixControlPaths...), posixLinkSentinels)
		})
	}
	t.Run("cmd", func(t *testing.T) {
		testCmdFixParse(t, windows, sentinelPaths(windowsFixRows, windowsControlPaths...))
	})
	for _, ps := range []string{"powershell", "pwsh"} {
		t.Run(ps, func(t *testing.T) { testPowerShellFixParse(t, ps, windows) })
	}
}

// TestFixShellParseDecoding checks the parts of the PowerShell harness of
// TestFixShellParse that run on every host, since PowerShell itself may be
// absent (FR-05, SEC-05): the -EncodedCommand encoding, the decoding of a
// result line, and the version check that the Windows CI step relies on.
func TestFixShellParseDecoding(t *testing.T) {
	if got, want := encodePowerShell("a\u00e9"), base64.StdEncoding.EncodeToString([]byte{'a', 0, 0xe9, 0}); got != want {
		t.Errorf("encodePowerShell = %q, want %q (base64 of UTF-16LE)", got, want)
	}

	want := []string{"rmdir", "/S", swDir + `\a  b`}
	var line []string
	for _, w := range want {
		line = append(line, base64.StdEncoding.EncodeToString([]byte(w)))
	}
	if words, marker, err := powerShellWords(strings.Join(line, " ")); err != nil || marker != "" || !slices.Equal(words, want) {
		t.Errorf("powerShellWords = %q, %q, %v, want %q", words, marker, err, want)
	}
	if words, marker, err := powerShellWords("!statements"); err != nil || marker != "!statements" || words != nil {
		t.Errorf("powerShellWords(marker) = %q, %q, %v, want the marker", words, marker, err)
	}
	if _, _, err := powerShellWords("del x"); err == nil {
		t.Error("powerShellWords accepted a line that is not base64")
	}

	for _, tt := range []struct {
		name, line string
		want       bool
	}{
		{"powershell", "version 5.1.20348.2849 Desktop", true},
		{"powershell", "version 7.4.6 Core", false},
		{"powershell", "version 5.1.20348.2849 Core", false},
		{"pwsh", "version 7.4.6 Core", true},
		{"pwsh", "version 8.0.0 Core", true},
		{"pwsh", "version 6.2.7 Core", false},
		{"pwsh", "version 5.1.20348.2849 Desktop", false},
		{"pwsh", "7.4.6 Core", false},
		{"pwsh", "", false},
		{"fish", "version 7.4.6 Core", false},
	} {
		if got := powerShellIs(tt.name, tt.line); got != tt.want {
			t.Errorf("powerShellIs(%q, %q) = %v, want %v", tt.name, tt.line, got, tt.want)
		}
	}
}

// TestFixShellParseSentinels checks the POSIX sentinel tree of
// TestFixShellParse (design D7; scenario "The check runs no remove
// command"; FR-05, SEC-05). Below .specwave the tree must hold an entry that
// the name-free link fix, find .specwave ! -type d ! -type f -exec rm -f {}
// +, would remove if it ran: a symbolic link, since every other sentinel is
// a directory or a regular file. checkSentinels must report that link once
// it is moved aside, replaced by a file, or pointed elsewhere. Nothing is
// removed: entries are only renamed within the temporary directory.
func TestFixShellParseSentinels(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the POSIX sentinel tree is used on Linux and macOS only, and a symbolic link needs a privilege on Windows")
	}
	paths := sentinelPaths(posixFixRows, posixControlPaths...)
	dir := sentinelTree(t, paths, posixLinkSentinels)
	problems := func() []string {
		r := &sentinelRecorder{TB: t}
		checkSentinels(r, dir, paths, posixLinkSentinels)
		return r.errs
	}
	if p := problems(); len(p) > 0 {
		t.Fatalf("fresh sentinel tree: %q", p)
	}

	// What the name-free link fix would remove: every entry below
	// .specwave that is neither a directory nor a regular file. Neither
	// find nor WalkDir follows a link.
	nameFree := strings.Join(intendedWords(false, Entry{Path: swDir + "/it's"}, false), " ")
	var doomed []string
	err := filepath.WalkDir(filepath.Join(dir, swDir), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		doomed = append(doomed, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(doomed) == 0 {
		t.Fatalf("no sentinel below %s is neither a directory nor a regular file, so the check could not see the name-free fix %q run (FR-05, SEC-05)", swDir, nameFree)
	}
	for _, p := range doomed {
		if !slices.ContainsFunc(posixLinkSentinels, func(l sentinelLink) bool { return l.path == p }) {
			t.Errorf("%q, which %q would remove, is not a link that checkSentinels reads (FR-05, SEC-05)", p, nameFree)
		}
	}

	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	for i, l := range posixLinkSentinels {
		full := filepath.Join(dir, l.path)
		aside := filepath.Join(dir, "aside-"+strconv.Itoa(i))
		want := func(what, problem string) {
			t.Helper()
			probs := problems()
			if len(probs) != 1 || !strings.Contains(probs[0], strconv.Quote(l.path)) || !strings.Contains(probs[0], problem) {
				t.Errorf("link %s: sentinel problems %q, want one naming %q that says %q (FR-05, SEC-05)", what, probs, l.path, problem)
			}
		}
		move(full, aside)
		want("moved aside", "is gone")
		if err := os.WriteFile(full, []byte(l.target), 0o600); err != nil {
			t.Fatal(err)
		}
		want("replaced by a file", "is no longer a symbolic link")
		move(full, aside+"-file")
		if err := os.Symlink(l.target+".other", full); err != nil {
			t.Fatal(err)
		}
		want("pointed elsewhere", "points to")
		move(full, aside+"-other")
		move(aside, full)
	}
	if p := problems(); len(p) > 0 {
		t.Errorf("restored sentinel tree: %q", p)
	}
}

// swDir is the runtime directory, .specwave.
const swDir = brand.DirName

// fixRow is one name of the TestFixShellParse table and whether a fix may
// print it; any other name must get the name-free fix (design D1).
type fixRow struct {
	name    string
	printed bool
}

// posixFixRows are the names whose fixes are built under goos linux and
// darwin. Every non-ASCII or control character is written as an escape.
var posixFixRows = []fixRow{
	{swDir, true},
	{swDir + "/run/server.json", true},
	{swDir + "/a b", true},
	{swDir + "/run/a b", true},
	{"my proj/" + swDir, true},
	{swDir + "/ a", true},   // leading space
	{swDir + "/a  b", true}, // two spaces
	{swDir + "/x ", true},   // trailing space
	{swDir + "/x.", true},   // trailing dot
	{swDir + "/--x", true},  // a part starting with --
	{swDir + "/plain-name_1.x", true},

	{"", false},
	{"-x", false},
	// Backslashes and quotes: \' and \\ are escapes in fish's single quotes.
	{swDir + `/x\'`, false},
	{swDir + `/a\b`, false},
	{swDir + `/a\\b`, false},
	{swDir + "/it's", false},
	{swDir + `/a"b`, false},
	// Shell metacharacters.
	{swDir + "/$x", false},
	{swDir + "/a`b`", false},
	{swDir + "/a;b", false},
	{swDir + "/a*", false},
	{swDir + "/a{b,c}", false},
	{swDir + "/a!b", false},
	{"~/x", false},
	{swDir + "/a+b", false},
	{swDir + "/a&b", false},
	{swDir + "/a|b", false},
	{swDir + "/a<b>", false},
	{swDir + "/a(b)", false},
	{swDir + "/a#b", false},
	{swDir + "/a?b", false},
	{swDir + "/a[1]", false},
	// cmd.exe metacharacters and argument delimiters.
	{swDir + "/%PATH%", false},
	{swDir + "/a^b", false},
	{swDir + "/a,b", false},
	{swDir + "/a=b", false},
	// Control characters, non-ASCII letters, and the typographic quotes.
	{swDir + "/a\tb", false},
	{swDir + "/a\nb", false},
	{swDir + "/caf\u00e9", false},
	{swDir + "/a\u2018b\u2019", false},
	{swDir + "/a\u201ab\u201b", false},
	{swDir + "/a\u201cb\u201d", false},
	{swDir + "/a\u201eb", false},
}

// windowsFixRows are the names whose fixes are built under goos windows.
// Every non-ASCII or control character is written as an escape.
var windowsFixRows = []fixRow{
	{swDir, true},
	{swDir + `\run\server.json`, true},
	{swDir + `\a b`, true},
	{swDir + `\run\a b`, true},
	{`my proj\` + swDir, true},
	{swDir + `\ a`, true},   // leading space
	{swDir + `\a  b`, true}, // two spaces
	{swDir + `\.x`, true},
	{swDir + `\a.b`, true},
	{swDir + `\--x`, true}, // a part starting with --
	{swDir + `\plain-name_1.x`, true},

	{"", false},
	{"-x", false},
	// Quotes and cmd.exe metacharacters.
	{swDir + `\a"b`, false},
	{swDir + `\it's`, false},
	{swDir + `\%PATH%`, false},
	{swDir + `\a!b`, false},
	{swDir + "\\a`b", false},
	{swDir + `\$x`, false},
	{swDir + `\a&b`, false},
	{swDir + `\a^b`, false},
	{swDir + `\a|b`, false},
	{swDir + `\a<b>`, false},
	{swDir + `\a(b)`, false},
	// cmd.exe argument delimiters.
	{swDir + `\a,b`, false},
	{swDir + `\a;b`, false},
	{swDir + `\a=b`, false},
	// Parts that Win32 would change.
	{swDir + `\x `, false},
	{swDir + `\x.`, false},
	{swDir + `\..`, false},
	// Typographic quotes, which PowerShell reads as quotes.
	{swDir + "\\a\u2018b\u2019", false},
	{swDir + "\\a\u201ab\u201b", false},
	{swDir + "\\a\u201cb\u201d", false},
	{swDir + "\\a\u201eb", false},
	// Non-ASCII letters and control characters.
	{swDir + "\\caf\u00e9", false},
	{swDir + "\\a\tb", false},
	{swDir + "\\a\nb", false},
}

// fixKinds are the kinds of refused entry, each with its own fixes.
var fixKinds = []struct {
	label string
	entry func(name string) Entry
}{
	{"link", func(n string) Entry { return Entry{Path: n} }},
	{"link to a directory", func(n string) Entry { return Entry{Path: n, LinkToDir: true} }},
	{"directory", func(n string) Entry { return Entry{Path: n, Dir: true} }},
	{"directory of another user", func(n string) Entry { return Entry{Path: n, Dir: true, Foreign: true} }},
}

// intendedWords is the word list a target shell must make of the fix for
// e, whose name the table marks printed or not (design D1). An empty name
// gets the inspect fix for every kind.
func intendedWords(windows bool, e Entry, printed bool) []string {
	switch {
	case windows && !printed:
		return []string{"dir", "/AL", "/S", swDir}
	case windows && e.Dir:
		return []string{"rmdir", "/S", e.Path}
	case windows && e.LinkToDir:
		return []string{"rmdir", e.Path}
	case windows:
		return []string{"del", e.Path}
	case e.Path == "" || (!printed && e.Dir):
		return []string{"ls", "-laR", swDir}
	case !printed:
		return []string{"find", swDir, "!", "-type", "d", "!", "-type", "f", "-exec", "rm", "-f", "{}", "+"}
	case e.Dir && e.Foreign:
		return []string{"sudo", "rm", "-r", e.Path}
	case e.Dir:
		return []string{"rm", "-r", e.Path}
	}
	return []string{"rm", "-f", e.Path}
}

// The control lines of design D6, and the paths they name.
var (
	// An unquoted space: each shell must split the name in two.
	posixSplitControl   = "rm -f " + swDir + "/a b"
	windowsSplitControl = "del " + swDir + `\a b`
	// A second command after the name: printf shows only the words of
	// the first, so only the exit status and stderr can show it.
	posixHiddenControl = "rm -f " + swDir + "/a; rm -f " + swDir + "/b"
	// Two statements, which the PowerShell harness must refuse.
	powerShellTwoStatements = "del " + swDir + `\a; del ` + swDir + `\b`

	posixControlPaths   = []string{swDir + "/a", swDir + "/b", "b"}
	windowsControlPaths = []string{swDir + `\a`, "b"}
)

// parseCase is one distinct fix with its intended words, and the first
// table row that gave it.
type parseCase struct {
	fix  string
	want []string
	from string
}

// fixParseCases builds every fix of the POSIX or the Windows table through
// refusedFix, which ServerHealth prints and whose removeFix Modes prints
// (design D1). A name off the allowlist must not appear in its fix, and two
// rows that give one fix different intended words fail the test; both pairs
// are still parsed, so a shell also shows the difference.
func fixParseCases(t *testing.T, windows bool) []parseCase {
	t.Helper()
	rows, systems := posixFixRows, []string{"linux", "darwin"}
	if windows {
		rows, systems = windowsFixRows, []string{"windows"}
	}
	var cases []parseCase
	first := map[string]parseCase{}
	seen := map[string]bool{}
	for _, row := range rows {
		for _, system := range systems {
			for _, k := range fixKinds {
				e := k.entry(row.name)
				c := parseCase{
					fix:  fixUnder(system, e),
					want: intendedWords(windows, e, row.printed),
					from: fmt.Sprintf("%s, %s %q", system, k.label, row.name),
				}
				if !row.printed && row.name != "" && strings.Contains(c.fix, row.name) {
					t.Errorf("%s: fix %q names an entry off the allowlist (FR-05, SEC-05)", c.from, c.fix)
				}
				if f, ok := first[c.fix]; !ok {
					first[c.fix] = c
				} else if !slices.Equal(f.want, c.want) {
					t.Errorf("fix %q is intended as %q for %s but as %q for %s: a fix lost a word, or the table is wrong (FR-05)", c.fix, f.want, f.from, c.want, c.from)
				}
				if key := c.fix + "\x00" + strings.Join(c.want, "\x00"); !seen[key] {
					seen[key] = true
					cases = append(cases, c)
				}
			}
		}
	}
	return cases
}

// fixUnder returns the fix doctor prints for e on system.
func fixUnder(system string, e Entry) string {
	old := goos
	goos = system
	defer func() { goos = old }()
	return refusedFix(e)
}

// sentinelPaths are the names of the printed rows, plus extra.
func sentinelPaths(rows []fixRow, extra ...string) []string {
	var paths []string
	for _, r := range rows {
		if r.printed {
			paths = append(paths, r.name)
		}
	}
	return append(paths, extra...)
}

// sentinelLink is a symbolic link of a sentinel tree, with its target.
type sentinelLink struct{ path, target string }

// posixLinkSentinels are the symbolic links of the POSIX sentinel tree. The
// name-free POSIX link fix, find .specwave ! -type d ! -type f -exec rm -f
// {} +, would remove only entries that are neither a directory nor a
// regular file, so without a link the sentinel check could not see that fix
// run (design D7). The Windows tree has none: its name-free fix only lists,
// and a link there needs a privilege.
var posixLinkSentinels = []sentinelLink{{swDir + "/run/link", "server.json"}}

// sentinelTree creates an entry at every path below a fresh temporary
// directory and returns that directory (design D7): a directory where
// another path continues below it, else a file that holds its own path.
// Then it creates each link.
func sentinelTree(t *testing.T, paths []string, links []sentinelLink) string {
	t.Helper()
	dir := t.TempDir()
	for _, p := range paths {
		full := filepath.Join(dir, p)
		if hasBelow(p, paths) {
			if err := os.MkdirAll(full, 0o700); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(p), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range links {
		full := filepath.Join(dir, l.path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(l.target, full); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// checkSentinels fails for every entry of the sentinel tree in dir that is
// gone or changed: the check must run no remove command (design D7). A
// link is read with Lstat and Readlink, never followed.
func checkSentinels(t testing.TB, dir string, paths []string, links []sentinelLink) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(dir, p)
		fi, err := os.Lstat(full)
		switch {
		case err != nil:
			t.Errorf("sentinel %q is gone after the parse: %v (FR-05, SEC-05: nothing may run)", p, err)
		case hasBelow(p, paths):
			if !fi.IsDir() {
				t.Errorf("sentinel directory %q is no longer a directory (FR-05, SEC-05)", p)
			}
		default:
			if b, err := os.ReadFile(full); err != nil || string(b) != p {
				t.Errorf("sentinel %q changed after the parse: %q, %v (FR-05, SEC-05)", p, b, err)
			}
		}
	}
	for _, l := range links {
		full := filepath.Join(dir, l.path)
		fi, err := os.Lstat(full)
		switch {
		case err != nil:
			t.Errorf("sentinel link %q is gone after the parse: %v (FR-05, SEC-05: nothing may run)", l.path, err)
		case fi.Mode()&fs.ModeSymlink == 0:
			t.Errorf("sentinel link %q is no longer a symbolic link after the parse: mode %v (FR-05, SEC-05)", l.path, fi.Mode())
		default:
			if got, err := os.Readlink(full); err != nil || got != l.target {
				t.Errorf("sentinel link %q points to %q after the parse, %v, want %q (FR-05, SEC-05)", l.path, got, err, l.target)
			}
		}
	}
}

// sentinelRecorder keeps what checkSentinels reports instead of failing,
// for TestFixShellParseSentinels.
type sentinelRecorder struct {
	testing.TB
	errs []string
}

func (r *sentinelRecorder) Helper() {}

func (r *sentinelRecorder) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

// hasBelow reports whether another of paths continues below p.
func hasBelow(p string, paths []string) bool {
	for _, q := range paths {
		if strings.HasPrefix(q, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// shellRun is what one shell made of one line: the words it printed, one
// per line between pre and post, and how it exited.
type shellRun struct {
	words  []string
	bad    string // why the output is not one bracketed word per line, or ""
	stderr string
	err    error // from Run: nil only for exit status 0
}

// runShell runs c and splits its output into words between pre and post.
// crlf allows cmd.exe's line ends and its blank lines, which never hold a
// word (an empty word prints as pre+post).
func runShell(c *exec.Cmd, pre, post string, crlf bool) shellRun {
	var stdout, stderr strings.Builder
	c.Stdout, c.Stderr = &stdout, &stderr
	c.WaitDelay = 5 * time.Second
	r := shellRun{err: c.Run(), stderr: stderr.String()}
	out := stdout.String()
	if crlf {
		out = strings.ReplaceAll(out, "\r\n", "\n")
	}
	if out == "" {
		return r
	}
	if !strings.HasSuffix(out, "\n") {
		r.bad = fmt.Sprintf("output %q does not end in a newline", out)
		return r
	}
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if crlf && l == "" {
			continue
		}
		if len(l) < len(pre)+len(post) || !strings.HasPrefix(l, pre) || !strings.HasSuffix(l, post) {
			r.words, r.bad = nil, fmt.Sprintf("output %q is not one %sword%s per line", out, pre, post)
			return r
		}
		r.words = append(r.words, l[len(pre):len(l)-len(post)])
	}
	return r
}

// verdict is nil when the run printed exactly want, exited 0, and wrote
// nothing to stderr (design D3, D4); else it lists every difference.
func (r shellRun) verdict(want []string) error {
	var p []string
	if r.err != nil {
		p = append(p, "exit: "+r.err.Error())
	}
	if r.stderr != "" {
		p = append(p, fmt.Sprintf("stderr %q", r.stderr))
	}
	if r.bad != "" {
		p = append(p, r.bad)
	} else if !slices.Equal(r.words, want) {
		p = append(p, fmt.Sprintf("words %q, want %q", r.words, want))
	}
	if len(p) == 0 {
		return nil
	}
	return errors.New(strings.Join(p, "; "))
}

// posixFixShells are the POSIX target shells, each as the argv that runs
// the script after it with no startup file read, as posixShells.
var posixFixShells = [][]string{
	{"sh", "-c"},
	{"dash", "-c"},
	{"bash", "--norc", "--noprofile", "-c"},
	{"zsh", "-f", "-c"},
	{"fish", "--no-config", "-c"},
}

// testPOSIXFixParse parses every POSIX fix as the arguments of printf in
// the shell argv[0] (design D3), so the fix's own command word is only an
// argument and nothing else runs; then the control lines (D6). The shell
// runs in the sentinel tree (D7), with its links.
func testPOSIXFixParse(t *testing.T, argv []string, cases []parseCase, sentinels []string, links []sentinelLink) {
	name := argv[0]
	if runtime.GOOS == "windows" {
		t.Skipf("%s: the POSIX fixes are printed on Linux and macOS only, and Git Bash's MSYS runtime re-splits a command line", name)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		if name == "fish" {
			t.Skip("fish: not on PATH; CI never installs fish (GPL-2.0, ADR-040)")
		}
		t.Skipf("%s: not on PATH", name)
	}
	dir := sentinelTree(t, sentinels, links)
	env := posixEnv(t)
	run := func(line string) shellRun {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, path, slices.Concat(argv[1:], []string{`printf '<%s>\n' ` + line})...)
		c.Dir, c.Env = dir, env
		return runShell(c, "<", ">", false)
	}

	for _, c := range cases {
		if err := run(c.fix).verdict(c.want); err != nil {
			t.Errorf("%s parses fix %q (%s) wrongly: %v (FR-05, SEC-05)", name, c.fix, c.from, err)
		}
	}

	split := run(posixSplitControl)
	if want := []string{"rm", "-f", swDir + "/a", "b"}; split.verdict(want) != nil {
		t.Errorf("%s: split control %q: %v, want the name split in two", name, posixSplitControl, split.verdict(want))
	}
	if split.verdict([]string{"rm", "-f", swDir + "/a b"}) == nil {
		t.Errorf("%s: the verdict passed the split control %q as one word", name, posixSplitControl)
	}

	hidden := run(posixHiddenControl)
	first := []string{"rm", "-f", swDir + "/a"}
	var exit *exec.ExitError
	if hidden.bad != "" || !slices.Equal(hidden.words, first) {
		t.Errorf("%s: hidden-command control %q printed %q (%s), want %q", name, posixHiddenControl, hidden.words, hidden.bad, first)
	}
	if !errors.As(hidden.err, &exit) || exit.ExitCode() != 127 || !strings.Contains(hidden.stderr, "rm") {
		t.Errorf("%s: hidden-command control %q: exit %v, stderr %q; want exit status 127 and rm named on stderr, since no program can start", name, posixHiddenControl, hidden.err, hidden.stderr)
	}
	if hidden.verdict(first) == nil {
		t.Errorf("%s: the verdict passed the hidden-command control %q", name, posixHiddenControl)
	}

	checkSentinels(t, dir, sentinels, links)
	if !t.Failed() {
		t.Logf("%s (%s): %d fixes parsed as intended; the split and hidden-command controls failed as they must; the sentinel tree is intact", name, path, len(cases))
	}
}

// posixEnv is the whole environment of a POSIX shell (design D3). Nothing
// is inherited, so BASH_ENV, ENV, and SHELLOPTS cannot act. PATH is an
// empty directory, so no program can start. HOME and the XDG directories
// are temporary.
func posixEnv(t *testing.T) []string {
	t.Helper()
	base := t.TempDir()
	env := []string{"LANG=C"}
	for _, k := range []string{"PATH", "HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
		d := filepath.Join(base, strings.ToLower(k))
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		env = append(env, k+"="+d)
	}
	return env
}

// setRawCmdLine gives c the raw Windows command line line, which cmd.exe
// reads as it is, where Go would escape the inner quotes for the C runtime
// (design D4). Only Windows has the field, so fixparse_windows_test.go sets
// it; elsewhere it is nil.
var setRawCmdLine func(c *exec.Cmd, line string)

// testCmdFixParse echoes every Windows fix as the set of a for loop in
// cmd.exe (design D4): for splits its set by cmd.exe's rules for the
// arguments of an internal command, and the words of the fix are only set
// elements, so del, rmdir, and dir never run. Then the split control (D6).
// cmd.exe runs in the sentinel tree (D7) with PATH an empty directory.
func testCmdFixParse(t *testing.T, cases []parseCase, sentinels []string) {
	if runtime.GOOS != "windows" {
		t.Skip("cmd: cmd.exe is Windows only")
	}
	if setRawCmdLine == nil {
		t.Fatal("cmd: no raw command line on Windows: fixparse_windows_test.go did not set setRawCmdLine")
	}
	path, err := exec.LookPath("cmd.exe")
	if err != nil {
		t.Skipf("cmd: not on PATH: %v", err)
	}
	dir := sentinelTree(t, sentinels, nil)
	var env []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !strings.EqualFold(k, "PATH") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+t.TempDir())
	run := func(line string) shellRun {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, path)
		// /d skips the AutoRun command, /v:on is the stricter expansion a
		// user's registry can choose, and /s /c strips only the outer quotes.
		setRawCmdLine(c, `cmd.exe /d /e:on /v:on /s /c "for %a in (`+line+`) do @echo [%~a]"`)
		c.Dir, c.Env = dir, env
		return runShell(c, "[", "]", true)
	}

	for _, c := range cases {
		if err := run(c.fix).verdict(c.want); err != nil {
			t.Errorf("cmd.exe parses fix %q (%s) wrongly: %v (FR-05, SEC-05)", c.fix, c.from, err)
		}
	}

	split := run(windowsSplitControl)
	if want := []string{"del", swDir + `\a`, "b"}; split.verdict(want) != nil {
		t.Errorf("cmd: split control %q: %v, want the name split in two", windowsSplitControl, split.verdict(want))
	}
	if split.verdict([]string{"del", swDir + `\a b`}) == nil {
		t.Errorf("cmd: the verdict passed the split control %q as one word", windowsSplitControl)
	}

	checkSentinels(t, dir, sentinels, nil)
	if !t.Failed() {
		t.Logf("cmd (%s): %d fixes parsed as intended; the split control failed as it must; the sentinel tree is intact", path, len(cases))
	}
}

// testPowerShellFixParse parses every Windows fix with the PowerShell
// parser in one process of the PowerShell name, and runs none (design D5);
// then the split and two-statement controls (D6). It runs on any host where
// that PowerShell is installed, since the parser is the same on every OS.
func testPowerShellFixParse(t *testing.T, name string, cases []parseCase) {
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s: not on PATH", name)
	}
	lines := make([]string, 0, len(cases)+2)
	for _, c := range cases {
		lines = append(lines, c.fix)
	}
	lines = append(lines, windowsSplitControl, powerShellTwoStatements)
	encoded := encodePowerShell(powerShellParseScript(lines))
	if len(encoded) > 30000 {
		t.Fatalf("%s: the encoded parse script has %d characters, near the 32767 of a Windows command line", name, len(encoded))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, path, "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", encoded)
	c.Dir = t.TempDir()
	c.Env = powerShellEnv(t)
	var stdout, stderr strings.Builder
	c.Stdout, c.Stderr = &stdout, &stderr
	c.WaitDelay = 5 * time.Second
	err = c.Run()
	if stderr.Len() > 0 {
		// Not a failure by itself: nothing runs, and Windows PowerShell
		// can write a CLIXML progress record there (design D5).
		t.Logf("%s stderr: %q", name, stderr.String())
	}
	out := strings.Split(strings.TrimRight(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\n"), "\n")
	if err != nil || len(out) != 1+len(lines) {
		t.Fatalf("%s: exit %v, %d output lines, want exit 0 and %d (a version line and one per fix)\nstdout:\n%s\nstderr:\n%s", name, err, len(out), 1+len(lines), stdout.String(), stderr.String())
	}
	t.Logf("%s (%s): %s", name, path, out[0])
	if runtime.GOOS == "windows" && !powerShellIs(name, out[0]) {
		// The CI step requires both: Windows PowerShell 5.1 is powershell,
		// PowerShell 7 is pwsh.
		t.Errorf("%s reports %q, want Windows PowerShell 5 (Desktop) for powershell, PowerShell 7 or later (Core) for pwsh", name, out[0])
	}

	results := out[1:]
	for i, c := range cases {
		words, marker, err := powerShellWords(results[i])
		switch {
		case err != nil:
			t.Errorf("%s: fix %q (%s): %v", name, c.fix, c.from, err)
		case marker != "":
			t.Errorf("%s refuses fix %q (%s) with %s, want the words %q (FR-05, SEC-05)", name, c.fix, c.from, marker, c.want)
		case !slices.Equal(words, c.want):
			t.Errorf("%s parses fix %q (%s) as %q, want %q (FR-05, SEC-05)", name, c.fix, c.from, words, c.want)
		}
	}

	split, marker, err := powerShellWords(results[len(cases)])
	if want := []string{"del", swDir + `\a`, "b"}; err != nil || marker != "" || !slices.Equal(split, want) {
		t.Errorf("%s: split control %q gave %q %s %v, want the name split in two: %q", name, windowsSplitControl, split, marker, err, want)
	}
	if _, marker, err := powerShellWords(results[len(cases)+1]); err != nil || marker != "!statements" {
		t.Errorf("%s: two-statement control %q gave %q %v, want the marker !statements", name, powerShellTwoStatements, results[len(cases)+1], err)
	}
	if !t.Failed() {
		t.Logf("%s: %d fixes parsed as intended; the split and two-statement controls failed as they must", name, len(cases))
	}
}

// powerShellIs reports whether the version line of the parse script, as in
// "version 5.1.20348.1 Desktop", is from the PowerShell that name targets:
// Windows PowerShell 5 for powershell, PowerShell 7 or later for pwsh.
func powerShellIs(name, line string) bool {
	f := strings.Fields(line)
	if len(f) != 3 || f[0] != "version" {
		return false
	}
	major, _, _ := strings.Cut(f[1], ".")
	n, err := strconv.Atoi(major)
	switch name {
	case "powershell":
		return err == nil && n == 5 && f[2] == "Desktop"
	case "pwsh":
		return err == nil && n >= 7 && f[2] == "Core"
	}
	return false
}

// powerShellEnv is the environment of a PowerShell (design D5): no
// telemetry and no update check (NFR-10, SEC-10). Outside Windows, HOME, the
// XDG directories, and TMPDIR are temporary, so its caches stay in the
// test's temporary directory. On Windows it keeps the inherited
// environment, which Windows PowerShell needs.
func powerShellEnv(t *testing.T) []string {
	t.Helper()
	env := os.Environ()
	if runtime.GOOS != "windows" {
		base := t.TempDir()
		for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "TMPDIR"} {
			d := filepath.Join(base, strings.ToLower(k))
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			env = append(env, k+"="+d)
		}
	}
	return append(env, "POWERSHELL_TELEMETRY_OPTOUT=1", "POWERSHELL_UPDATECHECK=Off")
}

// powerShellParseScript is the script of design D5 for lines, each held as
// base64: it prints the PowerShell version and edition, then one result line
// per line, in order. A line yields its words, each as base64 and separated
// by spaces, only when it parses with no error into exactly one statement,
// a pipeline of exactly one command, with no invocation operator, no
// redirection, no background &, and only string constants as elements (a
// double-quoted string with no embedded expression included). Anything else
// prints a marker word that starts with ! (never base64) and names the check.
// It uses only .NET types and language statements, no cmdlet, so no module
// loads, and only syntax that Windows PowerShell 5.1 accepts. Nothing is run:
// every fix starts with del, rmdir, or dir, so no using statement, the one
// construct the parser may act on, can appear.
func powerShellParseScript(lines []string) string {
	quoted := make([]string, len(lines))
	for i, l := range lines {
		quoted[i] = "'" + base64.StdEncoding.EncodeToString([]byte(l)) + "'"
	}
	return strings.Replace(powerShellParseTemplate, "@LINES@", strings.Join(quoted, ", "), 1)
}

const powerShellParseTemplate = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
	$utf8 = [System.Text.Encoding]::UTF8
	$v = $PSVersionTable
	[Console]::Out.WriteLine('version ' + $v.PSVersion.ToString() + ' ' + $v.PSEdition)
	foreach ($b64 in @(@LINES@)) {
		$src = $utf8.GetString([System.Convert]::FromBase64String($b64))
		$tokens = $null
		$errs = $null
		$ast = [System.Management.Automation.Language.Parser]::ParseInput($src, [ref]$tokens, [ref]$errs)
		$end = $ast.EndBlock
		if ($errs.Count -ne 0) {
			$result = '!parse'
		} elseif ($null -ne $ast.ParamBlock -or $null -ne $ast.BeginBlock -or $null -ne $ast.ProcessBlock -or $null -ne $ast.DynamicParamBlock -or $null -ne $ast.CleanBlock -or $null -eq $end -or $ast.UsingStatements.Count -ne 0 -or $end.Traps.Count -ne 0) {
			$result = '!blocks'
		} elseif ($end.Statements.Count -ne 1) {
			$result = '!statements'
		} else {
			$p = $end.Statements[0]
			if ($p -isnot [System.Management.Automation.Language.PipelineAst] -or $p.PipelineElements.Count -ne 1 -or $p.Background) {
				$result = '!pipeline'
			} else {
				$c = $p.PipelineElements[0]
				if ($c -isnot [System.Management.Automation.Language.CommandAst] -or $c.InvocationOperator -ne [System.Management.Automation.Language.TokenKind]::Unknown -or $c.Redirections.Count -ne 0) {
					$result = '!command'
				} else {
					$words = @()
					foreach ($e in $c.CommandElements) {
						if ($e -is [System.Management.Automation.Language.StringConstantExpressionAst] -or ($e -is [System.Management.Automation.Language.ExpandableStringExpressionAst] -and $e.NestedExpressions.Count -eq 0)) {
							$words += [System.Convert]::ToBase64String($utf8.GetBytes([string]$e.Value))
						} else {
							$words += '!element'
						}
					}
					$result = $words -join ' '
					if ($words -contains '!element') {
						$result = '!element'
					}
				}
			}
		}
		[Console]::Out.WriteLine($result)
	}
} catch {
	[Console]::Error.WriteLine($_.ToString())
	exit 3
}
`

// encodePowerShell returns script as the argument of -EncodedCommand:
// base64 of its UTF-16LE bytes.
func encodePowerShell(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, r := range u {
		binary.LittleEndian.PutUint16(b[2*i:], r)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// powerShellWords decodes one result line of the parse script: the words,
// or the marker that refused the line.
func powerShellWords(line string) (words []string, marker string, err error) {
	if strings.HasPrefix(line, "!") {
		return nil, line, nil
	}
	for _, f := range strings.Split(line, " ") {
		b, err := base64.StdEncoding.DecodeString(f)
		if err != nil {
			return nil, "", fmt.Errorf("result %q is not base64 words: %v", line, err)
		}
		words = append(words, string(b))
	}
	return words, "", nil
}
