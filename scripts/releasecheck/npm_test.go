package releasecheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

// The checks of the npm launcher package (change add-npm-launcher; FR-02,
// NFR-12, TRD R6). The launcher's behaviour is tested in Node
// (`node --test npm/spec/*.test.js`, run by `make test`); these tests tie the
// package to the rest of the release tooling.

type npmPackage struct {
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	License         string            `json:"license"`
	Bin             map[string]string `json:"bin"`
	Files           []string          `json:"files"`
	Scripts         map[string]string `json:"scripts"`
	Engines         map[string]string `json:"engines"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDeps         map[string]string `json:"devDependencies"`
	OptionalDeps    map[string]string `json:"optionalDependencies"`
	PeerDeps        map[string]string `json:"peerDependencies"`
	BundledDeps     []string          `json:"bundledDependencies"`
	BundleDeps      []string          `json:"bundleDependencies"`
	Gypfile         *bool             `json:"gypfile"`
	PublishConfig   map[string]any    `json:"publishConfig"`
	Homepage        string            `json:"homepage"`
	Private         bool              `json:"private"`
	WorkspacesField any               `json:"workspaces"`
}

func readNPM(t *testing.T) npmPackage {
	t.Helper()
	var p npmPackage
	if err := json.Unmarshal(readFile(t, "npm/package.json"), &p); err != nil {
		t.Fatalf("npm/package.json: %v", err)
	}
	return p
}

func pluginVersion(t *testing.T) string {
	t.Helper()
	var m struct {
		Version  string `json:"version"`
		Homepage string `json:"homepage"`
	}
	if err := json.Unmarshal(readFile(t, ".claude-plugin/plugin.json"), &m); err != nil {
		t.Fatal(err)
	}
	return m.Version
}

// Spec: No runtime dependencies › Package manifest; Download only from the
// release host › No postinstall.
func TestNPMManifest(t *testing.T) {
	p := readNPM(t)
	if p.Name != "@santekno/"+brand.Name {
		t.Errorf("name = %q, want @santekno/%s (TRD R6: never the unscoped name)", p.Name, brand.Name)
	}
	if !slices.Equal(mapKeys(p.Bin), []string{brand.Name}) || p.Bin[brand.Name] != "bin/"+brand.Name+".js" {
		t.Errorf("bin = %v, want {%s: bin/%s.js}", p.Bin, brand.Name, brand.Name)
	}
	if p.Engines["node"] != ">=18" {
		t.Errorf("engines.node = %q, want >=18 (TRD §9)", p.Engines["node"])
	}
	if len(p.Dependencies)+len(p.DevDeps)+len(p.OptionalDeps)+len(p.PeerDeps)+len(p.BundledDeps)+len(p.BundleDeps) != 0 {
		t.Error("the package must declare no dependencies of any kind (G6)")
	}
	if len(p.Scripts) != 0 || p.Gypfile != nil {
		t.Errorf("scripts = %v, gypfile = %v: no install, preinstall, postinstall or any other script (FR-02, NFR-10)", p.Scripts, p.Gypfile)
	}
	if p.Private || p.WorkspacesField != nil {
		t.Error("the package must be publishable and not a workspace root")
	}
	if p.License != "MIT" {
		t.Errorf("license = %q, want MIT", p.License)
	}
	if p.PublishConfig["access"] != "public" || p.PublishConfig["provenance"] != true {
		t.Errorf("publishConfig = %v, want public access with provenance", p.PublishConfig)
	}
	want := []string{"LICENSE", "README.md", "bin/specwave.js", "checksums.json", "lib/constants.js", "lib/download.js", "lib/launcher.js", "lib/platform.js"}
	got := slices.Clone(p.Files)
	sort.Strings(got)
	if !slices.Equal(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
}

func mapKeys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// R6: plugin, binary and npm package carry one version and one name.
func TestNPMNameAndVersionCopies(t *testing.T) {
	p := readNPM(t)
	if v := pluginVersion(t); p.Version != v {
		t.Errorf("npm/package.json version %q differs from plugin.json %q (R6)", p.Version, v)
	}
	consts := string(readFile(t, "npm/lib/constants.js"))
	m := regexp.MustCompile(`(?m)^const NAME = '([^']+)';$`).FindStringSubmatch(consts)
	if m == nil || m[1] != brand.Name {
		t.Errorf("npm/lib/constants.js NAME = %q, want %s", m, brand.Name)
	}
	// The download base is the plugin launchers' default (ARCHITECTURE §10).
	var manifest struct {
		Homepage string `json:"homepage"`
	}
	if err := json.Unmarshal(readFile(t, ".claude-plugin/plugin.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	base := regexp.MustCompile(`(?m)^const RELEASE_BASE = '([^']+)';$`).FindStringSubmatch(consts)
	if base == nil || base[1] != manifest.Homepage+"/releases/download" {
		t.Errorf("npm/lib/constants.js RELEASE_BASE = %q, want %s/releases/download", base, manifest.Homepage)
	}
	if !strings.HasPrefix(base[1], "https://") {
		t.Errorf("RELEASE_BASE %q is not HTTPS (FR-02)", base[1])
	}
	if !bytes.Equal(readFile(t, "npm/LICENSE"), readFile(t, "LICENSE")) {
		t.Error("npm/LICENSE differs from LICENSE")
	}
}

// The launcher must not carry a literal of the name outside constants.js, and
// no network call other than the one download (NFR-10).
func TestNPMLauncherSources(t *testing.T) {
	for _, rel := range []string{"npm/bin/specwave.js", "npm/lib/launcher.js", "npm/lib/download.js", "npm/lib/platform.js"} {
		src := string(readFile(t, rel))
		for _, banned := range []string{"require('node:dns')", "require('node:net').connect(", "XMLHttpRequest", "fetch(", "rejectUnauthorized"} {
			if strings.Contains(src, banned) {
				t.Errorf("%s contains %q", rel, banned)
			}
		}
		for _, line := range strings.Split(src, "\n") {
			code, _, _ := strings.Cut(line, "//")
			if strings.Contains(code, "'specwave'") || strings.Contains(code, `"specwave"`) {
				t.Errorf("%s: the name literal belongs in npm/lib/constants.js: %s", rel, strings.TrimSpace(line))
			}
		}
	}
	for _, rel := range []string{"npm/bin/specwave.js", "npm/lib/launcher.js", "npm/lib/download.js"} {
		src := string(readFile(t, rel))
		for _, m := range regexp.MustCompile(`require\('([^']+)'\)`).FindAllStringSubmatch(src, -1) {
			if !strings.HasPrefix(m[1], "node:") && !strings.HasPrefix(m[1], ".") {
				t.Errorf("%s requires %q: Node built-ins only (G6)", rel, m[1])
			}
		}
	}
}

// pinsOf returns asset -> sha256 for the raw-binary lines of a checksums file.
func pinsOf(t *testing.T, data []byte) map[string]string {
	t.Helper()
	pins := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if regexp.MustCompile(`^` + brand.Name + `_[^_]+_(darwin|linux|windows)_(amd64|arm64)(\.exe)?$`).MatchString(f[1]) {
			pins[f[1]] = strings.ToLower(f[0])
		}
	}
	return pins
}

// Spec: One version for all channels; Reproducible builds pinned before the
// tag (ADR-039): the npm pins are the plugin pins.
func TestNPMChecksumsEqualPins(t *testing.T) {
	var sums struct {
		Version string            `json:"version"`
		Assets  map[string]string `json:"assets"`
	}
	if err := json.Unmarshal(readFile(t, "npm/checksums.json"), &sums); err != nil {
		t.Fatalf("npm/checksums.json: %v", err)
	}
	if sums.Version != pluginVersion(t) {
		t.Errorf("npm/checksums.json version %q, want %q", sums.Version, pluginVersion(t))
	}
	want := pinsOf(t, readFile(t, "bin/checksums.txt"))
	if len(sums.Assets) == 0 {
		sums.Assets = map[string]string{}
	}
	if fmt.Sprint(sums.Assets) != fmt.Sprint(want) {
		t.Errorf("npm/checksums.json assets %v differ from bin/checksums.txt pins %v; run scripts/pin-npm-checksums.sh", sums.Assets, want)
	}
	if n := len(sums.Assets); n != 0 && n != 5 {
		t.Errorf("npm/checksums.json pins %d binaries, want 0 or 5", n)
	}
}

// pinFixture is a repository root holding the pin scripts, the plugin
// manifest, and a bin/checksums.txt with the five binaries pinned.
func pinFixture(t *testing.T, version string, scripts ...string) (root string, sums string) {
	t.Helper()
	root = fakeRoot(t, version, scripts...)
	var b strings.Builder
	for i, tg := range fiveTargets {
		fmt.Fprintf(&b, "%s  %s\n", hexSum([]byte{byte(i)}), asset(version, tg))
	}
	b.WriteString(strings.Repeat("a", 64) + "  " + brand.Name + "_" + version + "_darwin_arm64.tar.gz\n")
	write(t, filepath.Join(root, "bin", "checksums.txt"), []byte("# header\n"+b.String()), 0o644)
	return root, b.String()
}

// Spec: One version for all channels; scripts/pin-npm-checksums.sh writes and
// checks npm/checksums.json.
func TestPinNPMChecksums(t *testing.T) {
	needPOSIX(t, "awk", "cmp", "diff")
	const v = "1.2.3"
	root, _ := pinFixture(t, v, "pin-npm-checksums.sh")
	script := filepath.Join(root, "scripts", "pin-npm-checksums.sh")
	out := filepath.Join(root, "npm", "checksums.json")
	write(t, out, []byte("{}\n"), 0o644)

	if r := runSh(t, nil, script, "--check"); r.code != 1 || !strings.Contains(r.stderr, "differs") {
		t.Errorf("stale checksums.json: %+v, want exit 1 saying it differs", r)
	}
	if r := runSh(t, nil, script); r.code != 0 || !strings.Contains(r.stdout, "wrote") {
		t.Fatalf("write: %+v", r)
	}
	var got struct {
		Version string            `json:"version"`
		Assets  map[string]string `json:"assets"`
	}
	if err := json.Unmarshal(mustRead(t, out), &got); err != nil {
		t.Fatalf("written file is not JSON: %v", err)
	}
	if got.Version != v || len(got.Assets) != 5 {
		t.Fatalf("written %+v, want version %s and 5 assets (the archive line is not a pin)", got, v)
	}
	for i, tg := range fiveTargets {
		if got.Assets[asset(v, tg)] != hexSum([]byte{byte(i)}) {
			t.Errorf("%s pinned %q", asset(v, tg), got.Assets[asset(v, tg)])
		}
	}
	if r := runSh(t, nil, script, "--check"); r.code != 0 {
		t.Errorf("check after write: %+v", r)
	}
	if r := runSh(t, nil, script, "--check", "--strict"); r.code != 0 {
		t.Errorf("strict check after write: %+v", r)
	}

	// A release's own checksums.txt (archives too) works as the source.
	rel := filepath.Join(t.TempDir(), "checksums.txt")
	var rb strings.Builder
	for i, tg := range fiveTargets {
		fmt.Fprintf(&rb, "%s  %s\n%s  %s.tar.gz\n", hexSum([]byte{byte(i)}), asset(v, tg), hexSum([]byte{9, byte(i)}), brand.Name+"_"+v+"_"+tg)
	}
	write(t, rel, []byte(rb.String()), 0o644)
	if r := runSh(t, nil, script, "--check", "--strict", rel); r.code != 0 {
		t.Errorf("check against the release checksums: %+v", r)
	}
	// A different build is a mismatch.
	rb.Reset()
	for i, tg := range fiveTargets {
		fmt.Fprintf(&rb, "%s  %s\n", hexSum([]byte{7, byte(i)}), asset(v, tg))
	}
	write(t, rel, []byte(rb.String()), 0o644)
	if r := runSh(t, nil, script, "--check", "--strict", rel); r.code != 1 || !strings.Contains(r.stderr, "differs") {
		t.Errorf("different build: %+v, want exit 1", r)
	}

	// Four of five is an error, and nothing is written.
	write(t, filepath.Join(root, "bin", "checksums.txt"), []byte(strings.Join(strings.Split(rb.String(), "\n")[:4], "\n")+"\n"), 0o644)
	before := mustRead(t, out)
	if r := runSh(t, nil, script); r.code != 1 || !strings.Contains(r.stderr, "4 of the 5") {
		t.Errorf("partial pins: %+v, want exit 1", r)
	}
	if !bytes.Equal(before, mustRead(t, out)) {
		t.Error("a failed run changed checksums.json")
	}

	// Nothing pinned: an empty assets object, which --strict refuses.
	write(t, filepath.Join(root, "bin", "checksums.txt"), []byte("# nothing pinned yet\n"), 0o644)
	if r := runSh(t, nil, script); r.code != 0 {
		t.Fatalf("unpinned write: %+v", r)
	}
	if want := "{\n  \"version\": \"" + v + "\",\n  \"assets\": {}\n}\n"; string(mustRead(t, out)) != want {
		t.Errorf("unpinned file = %q, want %q", mustRead(t, out), want)
	}
	if r := runSh(t, nil, script, "--check", "--strict"); r.code != 1 {
		t.Errorf("strict check of an unpinned source: %+v, want exit 1", r)
	}
}

func evalPath(t *testing.T, p string) string {
	t.Helper()
	got, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Spec: the release dry run: scripts/npm-package.sh checks the assets against
// checksums.txt, pins the package to them, packs, lists, dry-runs the publish,
// and publishes nothing.
func TestNPMPackageDryRun(t *testing.T) {
	needPOSIX(t, "awk", "cmp", "diff", "npm", "tar")
	const v = "1.2.3"
	root := fakeRoot(t, v, "npm-package.sh", "pin-npm-checksums.sh", "release-version.sh")
	for _, rel := range []string{"package.json", "README.md", "LICENSE", "bin/specwave.js", "lib/constants.js", "lib/download.js", "lib/launcher.js", "lib/platform.js"} {
		write(t, filepath.Join(root, "npm", filepath.FromSlash(rel)), readFile(t, "npm/"+rel), 0o644)
	}
	// The package version is the one under test.
	pkg := regexp.MustCompile(`"version": "[^"]*"`).ReplaceAll(readFile(t, "npm/package.json"), []byte(`"version": "`+v+`"`))
	write(t, filepath.Join(root, "npm", "package.json"), pkg, 0o644)
	write(t, filepath.Join(root, "npm", "checksums.json"), []byte("{\n  \"version\": \""+v+"\",\n  \"assets\": {}\n}\n"), 0o644)

	assets := t.TempDir()
	var sums strings.Builder
	for i, tg := range fiveTargets {
		data := []byte(fmt.Sprintf("binary %d", i))
		write(t, filepath.Join(assets, asset(v, tg)), data, 0o755)
		fmt.Fprintf(&sums, "%s  %s\n", hexSum(data), asset(v, tg))
	}
	write(t, filepath.Join(assets, "checksums.txt"), []byte(sums.String()), 0o644)
	script := filepath.Join(root, "scripts", "npm-package.sh")
	env := []string{"SPECWAVE_VERSION=" + v, "npm_config_update_notifier=false", "npm_config_cache=" + t.TempDir()}

	out := t.TempDir()
	r := runSh(t, env, script, "pack", assets, out)
	if r.code != 0 {
		t.Fatalf("pack: %+v", r)
	}
	tarball := filepath.Join(out, "santekno-"+brand.Name+"-"+v+".tgz")
	if got, err := filepath.EvalSymlinks(strings.TrimSpace(r.stdout)); err != nil || got != evalPath(t, tarball) {
		t.Errorf("stdout = %q, want the tarball path %s", r.stdout, tarball)
	}
	if !strings.Contains(r.stderr, "publish --dry-run succeeded; nothing was published") {
		t.Errorf("stderr = %q, want the dry-run line", r.stderr)
	}
	tarOut, err := exec.Command("tar", "-xzOf", tarball, "package/checksums.json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var packed struct {
		Assets map[string]string `json:"assets"`
	}
	if err := json.Unmarshal(tarOut, &packed); err != nil {
		t.Fatal(err)
	}
	for i, tg := range fiveTargets {
		if packed.Assets[asset(v, tg)] != hexSum([]byte(fmt.Sprintf("binary %d", i))) {
			t.Errorf("the tarball pins %s as %q: it must match the archive's binary", asset(v, tg), packed.Assets[asset(v, tg)])
		}
	}
	// The committed checksums.json (unpinned here) is untouched.
	if !strings.Contains(string(mustRead(t, filepath.Join(root, "npm", "checksums.json"))), `"assets": {}`) {
		t.Error("npm-package.sh changed the committed npm/checksums.json")
	}
	// --pinned fails while the committed pins differ from this release.
	if r := runSh(t, env, script, "pack", assets, t.TempDir(), "--pinned"); r.code != 1 || !strings.Contains(r.stderr, "does not equal this release's pins") {
		t.Errorf("--pinned with stale pins: %+v, want exit 1", r)
	}

	// A binary that differs from checksums.txt stops the dry run.
	write(t, filepath.Join(assets, asset(v, "linux_amd64")), []byte("tampered"), 0o755)
	if r := runSh(t, env, script, "pack", assets, t.TempDir()); r.code != 1 || !strings.Contains(r.stderr, asset(v, "linux_amd64")) {
		t.Errorf("tampered asset: %+v, want exit 1 naming it", r)
	}
}

// ADR-039, R6: the workflows never publish to npm except from the gated job.
func TestNPMPublishGate(t *testing.T) {
	ci := string(readFile(t, ".github/workflows/ci.yml"))
	if strings.Contains(ci, "npm publish") && !regexp.MustCompile(`npm publish [^\n]*--dry-run`).MatchString(ci) {
		t.Error("ci.yml must not publish")
	}
	for _, line := range strings.Split(ci, "\n") {
		if strings.Contains(line, "npm publish") && !strings.Contains(line, "dry-run") && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			t.Errorf("ci.yml publishes: %s", line)
		}
	}
	rel := yamlMap(t, ".github/workflows/release.yml")
	jobs := asMap(t, rel["jobs"], "jobs")
	npm := asMap(t, jobs["npm"], "jobs.npm")
	if npm["if"] != "vars.NPM_PUBLISH == 'true'" {
		t.Errorf("jobs.npm.if = %v, want the NPM_PUBLISH variable gate (R6 checkpoint)", npm["if"])
	}
	if npm["environment"] != "npm" {
		t.Errorf("jobs.npm.environment = %v, want npm (required reviewers)", npm["environment"])
	}
	needs := strs(t, npm["needs"], "jobs.npm.needs")
	if !slices.Contains(needs, "release") {
		t.Errorf("jobs.npm.needs = %q, want release: publish only after the release is public", needs)
	}
	perms := asMap(t, npm["permissions"], "jobs.npm.permissions")
	if perms["id-token"] != "write" || perms["contents"] != "read" || len(perms) != 2 {
		t.Errorf("jobs.npm.permissions = %v, want contents: read and id-token: write", perms)
	}
	text := string(readFile(t, ".github/workflows/release.yml"))
	var published []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "npm publish") && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			published = append(published, strings.TrimSpace(line))
		}
	}
	if len(published) != 1 || !strings.Contains(published[0], "--provenance") || !strings.Contains(published[0], "--ignore-scripts") {
		t.Errorf("release.yml npm publish lines = %q, want exactly one, with --provenance and --ignore-scripts", published)
	}
	// The signing job never touches npm.
	npmCmd := regexp.MustCompile(`(^|\s)npm\s`)
	for i, step := range asList(t, asMap(t, jobs["release"], "jobs.release")["steps"], "jobs.release.steps") {
		if run, ok := asMap(t, step, "step")["run"].(string); ok && npmCmd.MatchString(run) {
			t.Errorf("jobs.release step %d runs npm (the job holds the signing identity): %s", i, run)
		}
	}
}
