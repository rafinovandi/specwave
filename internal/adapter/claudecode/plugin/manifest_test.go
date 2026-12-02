package plugin

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

type pluginManifest struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Author      struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"author"`
	License    string `json:"license"`
	Homepage   string `json:"homepage"`
	Repository string `json:"repository"`
}

// knownPluginKeys are the plugin.json fields this plugin may set. Component
// keys (hooks, skills, commands, ...) are absent on purpose: the default
// hooks/hooks.json and skills/ locations load without them, and declaring
// hooks/hooks.json again would load it twice.
var knownPluginKeys = map[string]bool{
	"name": true, "version": true, "description": true, "author": true,
	"license": true, "homepage": true, "repository": true, "keywords": true,
}

// semver is the version form the launchers accept and the release uses.
var semver = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

func loadPlugin(t *testing.T) (pluginManifest, []byte) {
	t.Helper()
	b := readFile(t, filepath.Join(repoRoot(t), ".claude-plugin", "plugin.json"))
	var top map[string]json.RawMessage
	decodeStrict(t, b, &top)
	for _, k := range keys(top) {
		if !knownPluginKeys[k] {
			t.Errorf("plugin.json sets unexpected key %q", k)
		}
	}
	var m pluginManifest
	decodeStrict(t, b, &m)
	return m, b
}

// TestPluginManifest covers FR-01 ("Marketplace install"): the manifest the
// install reads, and the version line the launchers parse.
func TestPluginManifest(t *testing.T) {
	m, raw := loadPlugin(t)
	if m.Name != brand.Name {
		t.Errorf("name = %q, want brand.Name %q", m.Name, brand.Name)
	}
	if !semver.MatchString(m.Version) {
		t.Errorf("version %q is not MAJOR.MINOR.PATCH", m.Version)
	}
	if m.Description == "" || m.Author.Name == "" {
		t.Error("description and author.name are required for a clean claude plugin validate")
	}
	if m.License != "MIT" {
		t.Errorf("license = %q, want MIT", m.License)
	}
	// The launchers read the version with a line-oriented sed / ConvertFrom-Json;
	// keep it on its own line so the sed pattern sees it.
	if !regexp.MustCompile(`(?m)^\s*"version"\s*:\s*"` + regexp.QuoteMeta(m.Version) + `"`).Match(raw) {
		t.Error(`plugin.json must keep "version": "<v>" at the start of its own line`)
	}
}

// TestMarketplaceManifest covers FR-01 ("Clean install": install id
// specwave@specwave) and "Marketplace entry has no hooks".
func TestMarketplaceManifest(t *testing.T) {
	m, _ := loadPlugin(t)
	b := readFile(t, filepath.Join(repoRoot(t), ".claude-plugin", "marketplace.json"))
	var mp struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Owner       struct {
			Name string `json:"name"`
		} `json:"owner"`
		Plugins []map[string]json.RawMessage `json:"plugins"`
	}
	decodeStrict(t, b, &mp)
	if mp.Name != brand.Name {
		t.Errorf("marketplace name = %q, want %q (install id %s@%s)", mp.Name, brand.Name, brand.Name, brand.Name)
	}
	if mp.Owner.Name == "" || mp.Description == "" {
		t.Error("marketplace needs owner.name and description")
	}
	if len(mp.Plugins) != 1 {
		t.Fatalf("want one plugin entry, got %d", len(mp.Plugins))
	}
	e := mp.Plugins[0]
	if n := str(t, e["name"]); n != m.Name {
		t.Errorf("entry name %q differs from plugin.json name %q", n, m.Name)
	}
	if s := str(t, e["source"]); s != "./" {
		t.Errorf("entry source = %q, want \"./\" (the repository is the plugin)", s)
	}
	// Hooks on a marketplace entry do not run (RESEARCH §5.7); components and
	// version belong to plugin.json.
	for _, k := range []string{"hooks", "commands", "agents", "skills", "outputStyles", "themes", "mcpServers", "lspServers", "version", "strict"} {
		if _, ok := e[k]; ok {
			t.Errorf("marketplace entry must not set %q", k)
		}
	}
}

// TestSkill covers FR-01 ("/specwave is available") and the static shape of
// the /specwave skill (FR-90…FR-92, add-specwave-skill): user-invoked only,
// short, exactly four commands through the plugin launcher with status
// first, three actions, an export that is redacted unless the user asks
// (FR-71), no serve flag beyond --detach --open (SEC-01), and the text the
// agent relays when the binary is missing (FR-06, NFR-05), when no browser
// opens (FR-91), and when OpenSpec is not installed (FR-25, FR-92). The
// commands and flags it names are checked against the binary's help in
// cmd/specwave (TestSkillNamesOnlyRealCommands).
func TestSkill(t *testing.T) {
	b := string(readFile(t, filepath.Join(repoRoot(t), "skills", brand.Name, "SKILL.md")))
	if !strings.HasPrefix(b, "---\n") {
		t.Fatal("SKILL.md must start with YAML frontmatter")
	}
	end := strings.Index(b[4:], "\n---\n")
	if end < 0 {
		t.Fatal("SKILL.md frontmatter is not closed")
	}
	fm := b[4 : 4+end]
	for _, want := range []string{"name: " + brand.Name + "\n", "description: ", "disable-model-invocation: true\n"} {
		if !strings.Contains(fm+"\n", want) {
			t.Errorf("SKILL.md frontmatter lacks %q", strings.TrimSpace(want))
		}
	}
	if n := strings.Count(strings.TrimRight(b, "\n"), "\n") + 1; n > 60 {
		t.Errorf("SKILL.md has %d lines, want at most 60 (design: fewer ways to improvise)", n)
	}

	// Lines of every fenced block in order, whatever its info string, so no
	// command escapes these checks under another fence label.
	var cmds []string
	for _, block := range regexp.MustCompile("(?s)```[^\n]*\n(.*?)```").FindAllStringSubmatch(b, -1) {
		cmds = append(cmds, strings.Split(strings.TrimSpace(block[1]), "\n")...)
	}
	launcher := `"${CLAUDE_PLUGIN_ROOT}/bin/` + brand.Name + `" `
	bare := regexp.MustCompile(`(^|[;&|]\s*)` + regexp.QuoteMeta(brand.Name) + `\s`)
	want := []string{"status --json", "serve --detach --open", "export --session latest", "status"}
	if len(cmds) != len(want) {
		t.Fatalf("SKILL.md runs %d commands, want %d (%v): %q", len(cmds), len(want), want, cmds)
	}
	// Step 1 also tells whether the OpenSpec CLI is on PATH, without running
	// it (FR-25, FR-92; the skill never runs OpenSpec, TRD §1.4).
	probe := `; command -v openspec >/dev/null 2>&1 || echo "openspec: not found"`
	for i, c := range cmds {
		// Exactly these lines: no other flag (--host or --unsafe-bind would
		// leave loopback, SEC-01) and no other step.
		line := `cd "${CLAUDE_PROJECT_DIR}" && ` + launcher + want[i]
		if i == 0 {
			line += probe
		}
		if c != line {
			t.Errorf("command %d = %q, want exactly %q", i+1, c, line)
		}
		if bare.MatchString(c) {
			t.Errorf("command %d runs a bare %s (version skew; use the plugin launcher): %q", i+1, brand.Name, c)
		}
		if strings.Contains(c, "--include-content") {
			t.Errorf("command %d includes content by default (FR-71): %q", i+1, c)
		}
	}
	if m := regexp.MustCompile(regexp.QuoteMeta(launcher) + "[^\n]*--include-content").FindString(b); m != "" {
		t.Errorf("SKILL.md runs the binary with content by default (FR-71): %q", m)
	}
	for _, h := range []string{"## Live dashboard\n", "## Export HTML\n", "## Status\n"} {
		if !strings.Contains(b, h) {
			t.Errorf("SKILL.md lacks the action section %q (FR-90)", strings.TrimSpace(h))
		}
	}

	// What the agent relays when there is no binary, no browser, or no
	// OpenSpec, tied to the lines the launcher, serve --open, the README,
	// and the probe above produce.
	section := func(h string) string {
		_, s, _ := strings.Cut(b, h+"\n")
		s, _, _ = strings.Cut(s, "\n## ")
		return s
	}
	readme := string(readFile(t, filepath.Join(repoRoot(t), "README.md")))
	install := regexp.MustCompile(`(?m)^curl -fsSL \S+/scripts/install\.sh \| sh$`).FindString(readme)
	if install == "" {
		t.Fatal("README.md has no curl … /scripts/install.sh | sh line")
	}
	step1 := "## Step 1: read the status"
	for _, c := range []struct{ in, text, why string }{
		{step1, "`" + brand.Name + ":`", "the launcher's one stderr line when it has no binary (FR-06, NFR-05)"},
		{step1, "`" + install + "`", "the README install command, given when the binary is missing (FR-06)"},
		{step1, "`openspec: not found`", "the probe's line that says OpenSpec is missing (FR-25, FR-92)"},
		{step1, "The stage pipeline is hidden because OpenSpec was not found", "the note when OpenSpec is missing (FR-25, FR-92)"},
		{"## Live dashboard", brand.Name + " dashboard: http://127.0.0.1:", "the link line serve --open prints (FR-91)"},
		{"## Live dashboard", "could not open the browser", "serve --open's stderr line when no browser opens (FR-91)"},
	} {
		if !strings.Contains(section(c.in), c.text) {
			t.Errorf("SKILL.md %q lacks %q: %s", c.in, c.text, c.why)
		}
	}
}

// TestLauncherConstants keeps the launchers in step with internal/brand and
// plugin.json, so a rename (TRD R6) cannot leave a launcher behind (FR-01).
func TestLauncherConstants(t *testing.T) {
	root := repoRoot(t)
	m, _ := loadPlugin(t)
	base := strings.TrimSuffix(m.Homepage, "/") + "/releases/download"

	sh := string(readFile(t, filepath.Join(root, "bin", brand.Name)))
	if !strings.HasPrefix(sh, "#!/bin/sh\n") {
		t.Error("bin launcher must start with #!/bin/sh")
	}
	for _, want := range []string{"\nname=" + brand.Name + "\n", "\ndefault_base=" + base + "\n"} {
		if !strings.Contains(sh, want) {
			t.Errorf("bin/%s lacks %q", brand.Name, strings.TrimSpace(want))
		}
	}
	ps := string(readFile(t, filepath.Join(root, "bin", brand.Name+".ps1")))
	for _, want := range []string{"$Name = '" + brand.Name + "'", "$DefaultBase = '" + base + "'"} {
		if !strings.Contains(ps, want) {
			t.Errorf("bin/%s.ps1 lacks %q", brand.Name, want)
		}
	}
	pin := string(readFile(t, filepath.Join(root, "scripts", "pin-checksums.sh")))
	if !strings.Contains(pin, "\nname="+brand.Name+"\n") {
		t.Errorf("scripts/pin-checksums.sh lacks name=%s", brand.Name)
	}

	if runtime.GOOS != "windows" {
		for _, p := range []string{filepath.Join("bin", brand.Name), filepath.Join("scripts", "pin-checksums.sh")} {
			fi, err := os.Stat(filepath.Join(root, p))
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm()&0o111 != 0o111 {
				t.Errorf("%s is not executable (mode %v); commit it as 100755", p, fi.Mode().Perm())
			}
		}
	}
}

// TestGitAttributes checks that the plugin files keep LF line endings in
// every checkout, Windows included (FR-01; a CRLF shebang does not run).
func TestGitAttributes(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	root := repoRoot(t)
	if err := exec.Command(git, "-C", root, "rev-parse", "--is-inside-work-tree").Run(); err != nil {
		t.Skip("not a git work tree")
	}
	files := []string{
		"bin/" + brand.Name, "bin/" + brand.Name + ".ps1", "bin/checksums.txt", "scripts/pin-checksums.sh",
		"hooks/hooks.json", "hooks/hooks.command.json", ".claude-plugin/plugin.json", ".claude-plugin/marketplace.json",
	}
	out, err := exec.Command(git, append([]string{"-C", root, "check-attr", "eol", "--"}, files...)...).Output()
	if err != nil {
		t.Fatalf("git check-attr: %v", err)
	}
	for _, f := range files {
		if want := f + ": eol: lf"; !strings.Contains(string(out), want+"\n") {
			t.Errorf("git check-attr: missing %q in\n%s", want, out)
		}
	}
}

// TestPinnedChecksumsFormat accepts only comments and "<64 hex>  <asset>"
// lines naming a FR-03 target of the plugin's version.
func TestPinnedChecksumsFormat(t *testing.T) {
	m, _ := loadPlugin(t)
	b := string(readFile(t, filepath.Join(repoRoot(t), "bin", "checksums.txt")))
	line := regexp.MustCompile(`^[0-9a-f]{64}  ` + regexp.QuoteMeta(brand.Name+"_"+m.Version+"_") +
		`(darwin_arm64|darwin_amd64|linux_amd64|linux_arm64|windows_amd64\.exe)$`)
	for i, l := range strings.Split(strings.TrimRight(b, "\n"), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if !line.MatchString(l) {
			t.Errorf("bin/checksums.txt line %d is not a pinned entry for version %s: %q", i+1, m.Version, l)
		}
	}
}
