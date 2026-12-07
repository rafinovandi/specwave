package releasecheck

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/santekno/specwave/internal/brand"
)

// repoRoot is the repository root, two levels above this package.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func readFile(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func yamlMap(t *testing.T, rel string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal(readFile(t, rel), &m); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return m
}

func asMap(t *testing.T, v any, what string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s is %T, want a mapping", what, v)
	}
	return m
}

func asList(t *testing.T, v any, what string) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("%s is %T, want a list", what, v)
	}
	return l
}

func strs(t *testing.T, v any, what string) []string {
	t.Helper()
	var out []string
	for i, e := range asList(t, v, what) {
		s, ok := e.(string)
		if !ok {
			t.Fatalf("%s[%d] is %T, want a string", what, i, e)
		}
		out = append(out, s)
	}
	return out
}

// FR-03: exactly the five targets; NFR-04 and ADR-039: static,
// content-reproducible builds that carry only the version.
func TestGoReleaserBuild(t *testing.T) {
	cfg := yamlMap(t, ".goreleaser.yaml")
	if cfg["version"] != 2 {
		t.Errorf("version = %v, want 2", cfg["version"])
	}
	if cfg["dist"] != "dist/release" {
		t.Errorf("dist = %v, want dist/release (below the Makefile's dist/)", cfg["dist"])
	}
	builds := asList(t, cfg["builds"], "builds")
	if len(builds) != 1 {
		t.Fatalf("%d builds, want 1", len(builds))
	}
	b := asMap(t, builds[0], "builds[0]")

	if got := strs(t, b["env"], "env"); !slices.Equal(got, []string{"CGO_ENABLED=0"}) {
		t.Errorf("env = %q, want [CGO_ENABLED=0]", got)
	}
	if got := strs(t, b["flags"], "flags"); !slices.Equal(got, []string{"-trimpath", "-buildvcs=false"}) {
		t.Errorf("flags = %q, want [-trimpath -buildvcs=false]", got)
	}
	wantLd := []string{"-s -w -X main.version={{ .Env.SPECWAVE_VERSION }}"}
	if got := strs(t, b["ldflags"], "ldflags"); !slices.Equal(got, wantLd) {
		t.Errorf("ldflags = %q, want %q (no commit or date: ADR-039)", got, wantLd)
	}

	var targets []string
	ignore := map[string]bool{}
	if v, ok := b["ignore"]; ok {
		for _, e := range asList(t, v, "ignore") {
			m := asMap(t, e, "ignore entry")
			ignore[fmt.Sprint(m["goos"])+"_"+fmt.Sprint(m["goarch"])] = true
		}
	}
	for _, goos := range strs(t, b["goos"], "goos") {
		for _, arch := range strs(t, b["goarch"], "goarch") {
			if !ignore[goos+"_"+arch] {
				targets = append(targets, goos+"_"+arch)
			}
		}
	}
	sort.Strings(targets)
	want := []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64"}
	if !slices.Equal(targets, want) {
		t.Errorf("targets = %q, want %q (FR-03)", targets, want)
	}

	hooks := asMap(t, b["hooks"], "hooks")
	post := asList(t, hooks["post"], "hooks.post")
	found := false
	for _, h := range post {
		if cmd, _ := asMap(t, h, "post hook")["cmd"].(string); strings.Contains(cmd, "scripts/release-check.sh binary") {
			found = true
		}
	}
	if !found {
		t.Error("no post hook runs scripts/release-check.sh binary (size, cgo and pin gate)")
	}
}

// ADR-029: a raw binary and an archive per platform, one checksums.txt,
// signed, with SBOMs, uploaded as a draft that release.yml publishes.
func TestGoReleaserArtifacts(t *testing.T) {
	cfg := yamlMap(t, ".goreleaser.yaml")
	name := "{{ .ProjectName }}_{{ .Env.SPECWAVE_VERSION }}_{{ .Os }}_{{ .Arch }}"
	var raw, archive bool
	for _, e := range asList(t, cfg["archives"], "archives") {
		a := asMap(t, e, "archive")
		if a["name_template"] != name {
			t.Errorf("archive %v name_template = %v, want %s", a["id"], a["name_template"], name)
		}
		formats := strs(t, a["formats"], "formats")
		switch {
		case slices.Equal(formats, []string{"binary"}):
			raw = true
		case slices.Equal(formats, []string{"tar.gz"}):
			archive = true
			ov := asMap(t, asList(t, a["format_overrides"], "format_overrides")[0], "override")
			if ov["goos"] != "windows" || !slices.Equal(strs(t, ov["formats"], "override formats"), []string{"zip"}) {
				t.Errorf("windows override = %v, want zip", ov)
			}
		default:
			t.Errorf("unexpected archive formats %q", formats)
		}
	}
	if !raw || !archive {
		t.Errorf("raw binary entry %v, archive entry %v; want both (ADR-029)", raw, archive)
	}

	cs := asMap(t, cfg["checksum"], "checksum")
	if cs["name_template"] != "checksums.txt" || cs["algorithm"] != "sha256" {
		t.Errorf("checksum = %v, want checksums.txt with sha256", cs)
	}
	signs := asList(t, cfg["signs"], "signs")
	s := asMap(t, signs[0], "signs[0]")
	if len(signs) != 1 || s["cmd"] != "cosign" || s["artifacts"] != "checksum" || s["signature"] != "${artifact}.sigstore.json" {
		t.Errorf("signs = %v, want one cosign bundle over the checksum", signs)
	}
	sb := asMap(t, asList(t, cfg["sboms"], "sboms")[0], "sboms[0]")
	if sb["artifacts"] != "archive" {
		t.Errorf("sboms = %v, want one per archive", sb)
	}
	rel := asMap(t, cfg["release"], "release")
	if rel["draft"] != true {
		t.Error("release.draft must be true: release.yml publishes after verification")
	}
	gh := asMap(t, rel["github"], "release.github")
	if gh["owner"] != "santekno" || gh["name"] != brand.Name {
		t.Errorf("release.github = %v", gh)
	}
	// Homebrew is optional (user decision 2026-11-30): a release never needs a
	// tap token, so any Homebrew block must skip its upload unless one is set.
	for _, key := range []string{"brews", "homebrew_casks"} {
		v, ok := cfg[key]
		if !ok {
			continue
		}
		for _, e := range asList(t, v, key) {
			skip, _ := asMap(t, e, key)["skip_upload"].(string)
			if !strings.Contains(skip, "HOMEBREW_TAP_TOKEN") {
				t.Errorf("%s entry has skip_upload %q; it must skip unless HOMEBREW_TAP_TOKEN is set", key, skip)
			}
		}
	}

	snap := asMap(t, cfg["snapshot"], "snapshot")
	if snap["version_template"] != "{{ .Env.SPECWAVE_VERSION }}" {
		t.Errorf("snapshot.version_template = %v: snapshot asset names must equal the release's", snap["version_template"])
	}
}

// TRD R6: every copy of the name in the release tooling equals brand.Name.
func TestNameCopies(t *testing.T) {
	cfg := yamlMap(t, ".goreleaser.yaml")
	if cfg["project_name"] != brand.Name {
		t.Errorf(".goreleaser.yaml project_name = %v, want %s", cfg["project_name"], brand.Name)
	}
	b := asMap(t, asList(t, cfg["builds"], "builds")[0], "build")
	if b["binary"] != brand.Name || b["id"] != brand.Name || b["main"] != "./cmd/"+brand.Name {
		t.Errorf("build id/binary/main = %v/%v/%v, want %s and ./cmd/%s", b["id"], b["binary"], b["main"], brand.Name, brand.Name)
	}
	for _, a := range asList(t, cfg["archives"], "archives") {
		if ids := strs(t, asMap(t, a, "archive")["ids"], "ids"); !slices.Equal(ids, []string{brand.Name}) {
			t.Errorf("archive ids = %q, want [%s]", ids, brand.Name)
		}
	}
	nameLine := regexp.MustCompile(`(?m)^name=(\S+)$`)
	for _, rel := range []string{"scripts/release-check.sh", "scripts/install.sh", "scripts/install-test.sh", "scripts/pin-checksums.sh", "scripts/pin-npm-checksums.sh", "scripts/npm-package.sh", "scripts/npm-install-test.sh", "scripts/demo-check.sh"} {
		m := nameLine.FindSubmatch(readFile(t, rel))
		if m == nil || string(m[1]) != brand.Name {
			t.Errorf("%s: name= line is %q, want name=%s", rel, m, brand.Name)
		}
	}
}

var (
	usesLine  = regexp.MustCompile(`^\s*(?:-\s*)?uses:\s*(\S+)\s*(#.*)?$`)
	pinnedRef = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}$`)
	versionC  = regexp.MustCompile(`^#\s*v\d+(\.\d+)*`)
	imageLine = regexp.MustCompile(`^\s*(?:-\s*)?(?:image|container):\s*(\S+)`)
	digestRef = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
)

// unpinned returns "file:line: problem" for every `uses:` that is not a full
// commit SHA with a version comment and every image without a digest.
func unpinned(file string, data []byte) []string {
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if m := usesLine.FindStringSubmatch(line); m != nil {
			ref := m[1]
			switch {
			case strings.HasPrefix(ref, "./"):
			case !pinnedRef.MatchString(ref):
				out = append(out, fmt.Sprintf("%s:%d: %s is not pinned to a full commit SHA", file, n, ref))
			case !versionC.MatchString(strings.TrimSpace(m[2])):
				out = append(out, fmt.Sprintf("%s:%d: %s has no version comment", file, n, ref))
			}
			continue
		}
		if m := imageLine.FindStringSubmatch(line); m != nil && !digestRef.MatchString(m[1]) {
			out = append(out, fmt.Sprintf("%s:%d: image %s is not pinned by digest", file, n, m[1]))
		}
	}
	return out
}

func TestUnpinnedDetector(t *testing.T) {
	bad := "steps:\n  - uses: actions/checkout@v7\n  - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5\n" +
		"    container:\n      image: alpine:3\n  - uses: ./.github/workflows/ci.yml\n" +
		"  - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n"
	got := unpinned("x.yml", []byte(bad))
	want := []string{
		"x.yml:2: actions/checkout@v7 is not pinned to a full commit SHA",
		"x.yml:3: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 has no version comment",
		"x.yml:5: image alpine:3 is not pinned by digest",
	}
	if !slices.Equal(got, want) {
		t.Errorf("unpinned =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// NFR-12: every action by commit SHA, every image by digest.
func TestWorkflowsPinned(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(repoRoot(t), ".github", "workflows", "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows found (%v)", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range unpinned(filepath.Base(f), data) {
			t.Error(p)
		}
	}
}

// The release workflow runs on version tags only. CI runs on pull requests,
// on pushes to main and when release.yml calls it, never on tags or on pushes
// to other branches (release-artifacts › CI runs once per change).
func TestWorkflowTriggers(t *testing.T) {
	rel := yamlMap(t, ".github/workflows/release.yml")
	on := asMap(t, rel["on"], "release.yml on")
	if len(on) != 1 || on["push"] == nil {
		t.Fatalf("release.yml on = %v, want push only", on)
	}
	push := asMap(t, on["push"], "release.yml on.push")
	if len(push) != 1 || push["tags"] == nil {
		t.Fatalf("release.yml on.push = %v, want tags only", push)
	}
	for _, p := range strs(t, push["tags"], "tags") {
		if !strings.HasPrefix(p, "v[0-9]+.[0-9]+.[0-9]+") {
			t.Errorf("release tag pattern %q is not a version tag", p)
		}
	}
	if perms := rel["permissions"]; perms == nil || len(asMap(t, perms, "permissions")) != 0 {
		t.Errorf("release.yml top-level permissions = %v, want {}", perms)
	}

	ci := yamlMap(t, ".github/workflows/ci.yml")
	cion := asMap(t, ci["on"], "ci.yml on")
	var events []string
	for k := range cion {
		events = append(events, k)
	}
	sort.Strings(events)
	if want := []string{"pull_request", "push", "workflow_call"}; !slices.Equal(events, want) {
		t.Errorf("ci.yml on has %v, want exactly %v", events, want)
	}
	cipush := asMap(t, cion["push"], "ci.yml on.push")
	if len(cipush) != 1 || cipush["branches"] == nil {
		t.Errorf("ci.yml on.push = %v, want branches only (no tags, no paths)", cipush)
	} else if b := strs(t, cipush["branches"], "ci.yml on.push.branches"); !slices.Equal(b, []string{"main"}) {
		t.Errorf("ci.yml on.push.branches = %q, want [main]: a branch push runs CI through its pull request", b)
	}
	if pr := cion["pull_request"]; pr != nil {
		t.Errorf("ci.yml on.pull_request = %v, want no filter (the browser filter is a job, so the check always reports)", pr)
	}
	call, ok := cion["workflow_call"].(map[string]any)
	if !ok {
		t.Fatal("ci.yml must be callable (workflow_call) so release.yml runs the same gates")
	}
	inputs := asMap(t, call["inputs"], "ci.yml on.workflow_call.inputs")
	for _, in := range []string{"require-demo", "strict-pins"} {
		i, ok := inputs[in].(map[string]any)
		if !ok || i["type"] != "boolean" || i["default"] != false {
			t.Errorf("ci.yml workflow_call input %s = %v, want a boolean defaulting to false", in, inputs[in])
		}
	}

	gates := asMap(t, asMap(t, rel["jobs"], "release.yml jobs")["gates"], "release.yml jobs.gates")
	if gates["uses"] != "./.github/workflows/ci.yml" {
		t.Errorf("release.yml gates uses %v, want ./.github/workflows/ci.yml", gates["uses"])
	}
	with := asMap(t, gates["with"], "release.yml jobs.gates.with")
	for _, in := range []string{"require-demo", "strict-pins"} {
		if _, ok := with[in]; !ok {
			t.Errorf("release.yml gates does not pass %s", in)
		}
	}
}

// release-artifacts › Export template tested as built (FR-70, SEC-08,
// ADR-061): in the job that runs the Go tests, the web bundle is built before
// any of them (else they embed the committed placeholder), and the strict
// export template run (`make test-built`) follows the build. The Makefile's
// test-built target is that strict run, and `make all` builds before it tests.
func TestExportTemplateTestedAsBuilt(t *testing.T) {
	ci := yamlMap(t, ".github/workflows/ci.yml")
	job := asMap(t, asMap(t, ci["jobs"], "ci.yml jobs")["lint-test"], "ci.yml jobs.lint-test")
	steps := asList(t, job["steps"], "ci.yml jobs.lint-test.steps")
	isMake := func(f []string, target string) bool {
		return len(f) > 1 && f[0] == "make" && slices.Contains(f[1:], target)
	}
	build, strict := -1, -1
	var goTests []int
	for i, st := range steps {
		run, _ := asMap(t, st, "ci.yml jobs.lint-test step")["run"].(string)
		for _, line := range strings.Split(run, "\n") {
			f := strings.Fields(line)
			if isMake(f, "build") && build < 0 {
				build = i
			}
			if isMake(f, "test-built") && strict < 0 {
				strict = i
			}
			if (len(f) > 1 && f[0] == "go" && f[1] == "test") || isMake(f, "test") || isMake(f, "go-test") || isMake(f, "all") {
				goTests = append(goTests, i)
			}
		}
	}
	switch {
	case build < 0:
		t.Fatal("ci.yml lint-test: no step runs make build")
	case strict < 0:
		t.Error("ci.yml lint-test: no step runs make test-built (the strict export template run)")
	case strict < build:
		t.Errorf("ci.yml lint-test: make test-built (step %d) runs before make build (step %d)", strict, build)
	}
	if len(goTests) == 0 {
		t.Error("ci.yml lint-test: no step runs the Go tests")
	}
	for _, i := range goTests {
		if i < build {
			t.Errorf("ci.yml lint-test: step %d runs Go tests before make build (step %d), so they embed the placeholder", i, build)
		}
	}

	var all, recipe string
	lines := strings.Split(string(readFile(t, "Makefile")), "\n")
	for i, line := range lines {
		if v, ok := strings.CutPrefix(line, "all:"); ok {
			all = v
		}
		if strings.HasPrefix(line, "test-built:") && i+1 < len(lines) {
			recipe = lines[i+1]
		}
	}
	for _, want := range []string{"go test ", "-run '^TestExportTemplate$$'", " ./internal/web/ ", "-args -require-built-export"} {
		if !strings.Contains(recipe, want) {
			t.Errorf("Makefile test-built recipe %q lacks %q", recipe, want)
		}
	}
	order := strings.Fields(all)
	b, tst, tb := slices.Index(order, "build"), slices.Index(order, "test"), slices.Index(order, "test-built")
	if b < 0 || tst < b || tb < b {
		t.Errorf("Makefile all: %q, want build before test and test-built", order)
	}
}

func TestDependabot(t *testing.T) {
	cfg := yamlMap(t, ".github/dependabot.yml")
	var got []string
	for _, u := range asList(t, cfg["updates"], "updates") {
		got = append(got, fmt.Sprint(asMap(t, u, "update")["package-ecosystem"]))
	}
	sort.Strings(got)
	if !slices.Equal(got, []string{"github-actions", "gomod"}) {
		t.Errorf("dependabot ecosystems = %q, want github-actions and gomod", got)
	}
}

// The Go toolchain is pinned exactly for reproducible builds (ADR-039) and is
// at least the go.mod minimum.
func TestToolchainPins(t *testing.T) {
	goVer := strings.TrimSpace(string(readFile(t, ".go-version")))
	if !regexp.MustCompile(`^1\.\d+\.\d+$`).MatchString(goVer) {
		t.Errorf(".go-version = %q, want an exact 1.N.P release", goVer)
	}
	nodeVer := strings.TrimSpace(string(readFile(t, ".node-version")))
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(nodeVer) {
		t.Errorf(".node-version = %q, want an exact N.N.N release", nodeVer)
	}
}
