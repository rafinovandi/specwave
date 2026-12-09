package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// The launcher suite runs the shipped bin/ launchers, unmodified, against a
// loopback fake release. HOME and XDG_CACHE_HOME point into t.TempDir(), so
// the real ~/.cache is never touched, and PATH is stripped of any real
// binary of that name.

var (
	envBaseURL = strings.ToUpper(brand.Name) + "_RELEASE_BASE_URL"
	envProbe   = strings.ToUpper(brand.Name) + "_LAUNCHER_PROBE"
)

const (
	envFakeLog  = "PLUGINTEST_FAKE_LOG"
	envFakeExit = "PLUGINTEST_FAKE_EXIT"
)

// fakes are fakebin builds for the host platform.
type fakes struct {
	good     []byte // reports the plugin's version
	tampered []byte // same version, different bytes
	other    []byte // reports another version
	slow     []byte // reports the plugin's version after 20 s, like a hung binary
	err      error
}

var (
	fakesOnce sync.Once
	built     fakes
)

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func pluginVersion(t *testing.T) string {
	t.Helper()
	m, _ := loadPlugin(t)
	return m.Version
}

// hostAsset is the release asset name the launchers compute for this host.
func hostAsset(version string) string {
	arch := runtime.GOARCH
	if runtime.GOOS == "windows" {
		arch = "amd64" // the PowerShell launcher maps Windows on Arm to amd64 too
	}
	return fmt.Sprintf("%s_%s_%s_%s%s", brand.Name, version, runtime.GOOS, arch, exeSuffix())
}

func goTool() string {
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return filepath.Join(runtime.GOROOT(), "bin", "go"+exeSuffix())
}

func buildFakes(t *testing.T) fakes {
	t.Helper()
	version := pluginVersion(t)
	fakesOnce.Do(func() {
		dir, err := os.MkdirTemp("", "plugintest-fakebin-")
		if err != nil {
			built.err = err
			return
		}
		defer os.RemoveAll(dir)
		build := func(v, filler string, slow ...string) ([]byte, error) {
			out := filepath.Join(dir, fmt.Sprintf("fake-%s-%s%s", v, filler, exeSuffix()))
			ld := fmt.Sprintf("-s -w -X main.name=%s -X main.version=%s -X main.filler=%s", brand.Name, v, filler)
			if len(slow) > 0 {
				ld += " -X main.slow=" + slow[0]
			}
			cmd := exec.Command(goTool(), "build", "-trimpath", "-ldflags", ld, "-o", out, "./testdata/fakebin")
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
			if b, err := cmd.CombinedOutput(); err != nil {
				return nil, fmt.Errorf("go build fakebin: %v\n%s", err, b)
			}
			return os.ReadFile(out)
		}
		if built.good, err = build(version, ""); err != nil {
			built.err = err
			return
		}
		if built.tampered, err = build(version, "tampered"); err != nil {
			built.err = err
			return
		}
		if built.other, err = build("9.9.9", ""); err != nil {
			built.err = err
			return
		}
		built.slow, built.err = build(version, "slow", "20s")
	})
	if built.err != nil {
		t.Fatal(built.err)
	}
	if bytes.Equal(built.good, built.tampered) {
		t.Fatal("tampered fake is identical to the good one")
	}
	return built
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// release is a loopback fake of GitHub Releases.
type release struct {
	srv  *httptest.Server
	hits atomic.Int64
}

func newRelease(t *testing.T, version string, asset []byte) *release {
	t.Helper()
	r := &release{}
	want := "/v" + version + "/" + hostAsset(version)
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.hits.Add(1)
		if req.Method != http.MethodGet || req.URL.Path != want {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(asset)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

// deadURL is a loopback URL with nothing listening: the offline case.
func deadURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	u := srv.URL
	srv.Close()
	return u
}

// launcher describes one way to run a shipped launcher.
type launcher struct {
	name   string
	script string // path below the plugin root
	argv   func(script string) []string
	// hung is set once a run of this launcher exceeds runBudget; every later
	// case of the same launcher then fails at once instead of waiting again.
	hung *atomic.Bool
}

// runBudget bounds one launcher run, so a hang fails its own case by name
// instead of the whole package hitting go test's 10-minute timeout. The
// slowest legitimate run (download plus a first-run security scan of the new
// binary) takes a few seconds.
const runBudget = 30 * time.Second

func launchers(t *testing.T) []launcher {
	t.Helper()
	var out []launcher
	if runtime.GOOS != "windows" {
		out = append(out, launcher{"exec", filepath.Join("bin", brand.Name), func(s string) []string { return []string{s} }, new(atomic.Bool)})
		out = append(out, launcher{"sh", filepath.Join("bin", brand.Name), func(s string) []string { return []string{"/bin/sh", s} }, new(atomic.Bool)})
		if p, err := exec.LookPath("dash"); err == nil {
			out = append(out, launcher{"dash", filepath.Join("bin", brand.Name), func(s string) []string { return []string{p, s} }, new(atomic.Bool)})
		}
	}
	ps := []string{"pwsh"}
	if runtime.GOOS == "windows" {
		ps = []string{"powershell", "pwsh"}
	}
	for _, name := range ps {
		if p, err := exec.LookPath(name); err == nil {
			out = append(out, launcher{name, filepath.Join("bin", brand.Name+".ps1"), func(s string) []string {
				return []string{p, "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", s}
			}, new(atomic.Bool)})
		}
	}
	// Windows with Git Bash: Claude Code runs the shell-form hook command
	// through Git Bash, so bin/specwave takes its MINGW/MSYS branch and hands
	// over to bin/specwave.ps1 (design D10). The script path is given with
	// forward slashes, as Claude Code substitutes plugin paths on Windows.
	if runtime.GOOS == "windows" {
		if bash := gitBash(); bash != "" {
			out = append(out, launcher{"gitbash", filepath.Join("bin", brand.Name), func(s string) []string {
				return []string{bash, filepath.ToSlash(s)}
			}, new(atomic.Bool)})
		}
	}
	if len(out) == 0 {
		t.Skip("no shell for the launchers on this host")
	}
	return out
}

// gitBash returns Git for Windows' bash.exe, or "" when it is not installed.
// A bare "bash" on PATH may be WSL's, which is not what Claude Code uses.
func gitBash() string {
	for _, env := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if dir := os.Getenv(env); dir != "" {
			p := filepath.Join(dir, "Git", "bin", "bash.exe")
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	if p, err := exec.LookPath("bash"); err == nil && strings.Contains(strings.ToLower(p), `\git\`) {
		return p
	}
	return ""
}

// sandbox is one isolated plugin install plus home and cache directories.
type sandbox struct {
	t       *testing.T
	root    string // plugin root; its path contains a space on purpose
	home    string
	cache   string // XDG_CACHE_HOME
	log     string // fakebin invocation log
	version string
	baseURL string
	pathPre []string // directories put in front of PATH
	extra   []string // extra environment entries
	stdin   string   // fed to the launcher
}

func newSandbox(t *testing.T, sums string) *sandbox {
	t.Helper()
	repo := repoRoot(t)
	tmp := t.TempDir()
	s := &sandbox{
		t:       t,
		root:    filepath.Join(tmp, "plugin root"),
		home:    filepath.Join(tmp, "home"),
		cache:   filepath.Join(tmp, "cache"),
		log:     filepath.Join(tmp, "fake.log"),
		version: pluginVersion(t),
	}
	for _, d := range []string{filepath.Join(s.root, ".claude-plugin"), filepath.Join(s.root, "bin"), s.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	copyFile(t, filepath.Join(repo, ".claude-plugin", "plugin.json"), filepath.Join(s.root, ".claude-plugin", "plugin.json"), 0o644)
	copyFile(t, filepath.Join(repo, "bin", brand.Name), filepath.Join(s.root, "bin", brand.Name), 0o755)
	copyFile(t, filepath.Join(repo, "bin", brand.Name+".ps1"), filepath.Join(s.root, "bin", brand.Name+".ps1"), 0o644)
	s.writeSums(sums)
	return s
}

func copyFile(t *testing.T, from, to string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(to, readFile(t, from), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(to, mode); err != nil {
		t.Fatal(err)
	}
}

func (s *sandbox) writeSums(content string) {
	if err := os.WriteFile(filepath.Join(s.root, "bin", "checksums.txt"), []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// pin returns a checksums.txt that pins b for this host's asset.
func (s *sandbox) pin(b []byte) string {
	return "# test pins\n" + sha256Hex(b) + "  " + hostAsset(s.version) + "\n"
}

func (s *sandbox) cacheDir() string { return filepath.Join(s.cache, brand.Name, s.version) }
func (s *sandbox) cachedBin() string {
	return filepath.Join(s.cacheDir(), brand.Name+exeSuffix())
}

// seedCache caches b the way a launcher leaves it: mode 0700 (ADR-069).
func (s *sandbox) seedCache(b []byte) { s.seedCacheMode(b, 0o700) }

// seedCacheMode caches b with exactly mode (WriteFile alone is subject to the
// umask).
func (s *sandbox) seedCacheMode(b []byte, mode os.FileMode) {
	if err := os.MkdirAll(s.cacheDir(), 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(s.cachedBin(), b, mode); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Chmod(s.cachedBin(), mode); err != nil {
		s.t.Fatal(err)
	}
}

// wantCachedMode fails unless the cached binary has exactly mode (not on
// Windows, which has no mode bits).
func (s *sandbox) wantCachedMode(mode os.FileMode) {
	s.t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	fi, err := os.Stat(s.cachedBin())
	if err != nil {
		s.t.Fatalf("cached binary: %v", err)
	}
	if got := fi.Mode().Perm() | fi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky); got != mode {
		s.t.Errorf("cached binary mode = %v, want %v", got, mode)
	}
}

// pathDir makes a directory holding b as the launcher's binary name and
// puts it in front of PATH.
func (s *sandbox) pathDir(b []byte) {
	s.pathPre = append(s.pathPre, sharedPathDir(s.t, b))
}

// sharedPathDirs maps a fake's SHA-256 to a directory holding it under the
// launcher's binary name, written once per test process.
var (
	sharedPathMu   sync.Mutex
	sharedPathDirs = map[string]string{}
)

// sharedPathDir returns a directory, shared by every case, that holds b as
// the launcher's binary name. The binary is run once before first use:
// macOS checks a newly written binary the first time it runs, which can take
// seconds, and a case that wrote a fresh copy each time saw that delay
// inside the launcher's 1 s version probe. The directory is removed when
// the test binary exits (TestMain).
func sharedPathDir(t *testing.T, b []byte) string {
	t.Helper()
	sharedPathMu.Lock()
	defer sharedPathMu.Unlock()
	key := sha256Hex(b)
	if d, ok := sharedPathDirs[key]; ok {
		return d
	}
	d := filepath.Join(sharedRoot(t), "path bin "+key[:12])
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(d, brand.Name+exeSuffix())
	if err := os.WriteFile(bin, b, 0o755); err != nil {
		t.Fatal(err)
	}
	// Any argument but "version" returns at once, also for the slow fake.
	ctx, cancel := context.WithTimeout(context.Background(), runBudget)
	defer cancel()
	warm := exec.CommandContext(ctx, bin, "warm-up")
	warm.Env = []string{"PATH=" + os.Getenv("PATH")}
	if out, err := warm.CombinedOutput(); err != nil {
		t.Fatalf("warm up %s: %v\n%s", bin, err, out)
	}
	sharedPathDirs[key] = d
	return d
}

var (
	sharedRootOnce sync.Once
	sharedRootDir  string
	sharedRootErr  error
)

// sharedRoot is a temp directory for the whole test process.
func sharedRoot(t *testing.T) string {
	t.Helper()
	sharedRootOnce.Do(func() { sharedRootDir, sharedRootErr = os.MkdirTemp("", "plugintest-shared-") })
	if sharedRootErr != nil {
		t.Fatal(sharedRootErr)
	}
	return sharedRootDir
}

func TestMain(m *testing.M) {
	code := m.Run()
	if sharedRootDir != "" {
		_ = os.RemoveAll(sharedRootDir)
	}
	os.Exit(code)
}

// cleanPath is the host PATH without any directory that holds a real binary
// of the launcher's name.
func cleanPath() string {
	var keep []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == "" {
			continue
		}
		found := false
		for _, n := range []string{brand.Name, brand.Name + ".exe"} {
			if fi, err := os.Stat(filepath.Join(d, n)); err == nil && !fi.IsDir() {
				found = true
			}
		}
		if !found {
			keep = append(keep, d)
		}
	}
	return strings.Join(keep, string(os.PathListSeparator))
}

func (s *sandbox) env() []string {
	path := strings.Join(append(append([]string{}, s.pathPre...), cleanPath()), string(os.PathListSeparator))
	env := []string{
		"PATH=" + path,
		"HOME=" + s.home,
		"XDG_CACHE_HOME=" + s.cache,
		envFakeLog + "=" + s.log,
		"LANG=C",
	}
	if s.baseURL != "" {
		env = append(env, envBaseURL+"="+s.baseURL)
	}
	// Windows needs these to start processes and PowerShell at all.
	for _, k := range []string{"SYSTEMROOT", "SystemRoot", "SystemDrive", "WINDIR", "windir", "COMSPEC", "PATHEXT", "TEMP", "TMP",
		"USERPROFILE", "USERNAME", "USERDOMAIN", "COMPUTERNAME", "HOMEDRIVE", "HOMEPATH", "LOCALAPPDATA", "APPDATA",
		"PSModulePath", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "CommonProgramFiles", "ALLUSERSPROFILE",
		"PROCESSOR_ARCHITECTURE", "NUMBER_OF_PROCESSORS", "OS"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return append(env, s.extra...)
}

type result struct {
	stdout, stderr string
	code           int
}

func (s *sandbox) run(l launcher, args ...string) result {
	s.t.Helper()
	if l.hung != nil && l.hung.Load() {
		s.t.Fatalf("%s: not run: an earlier case of launcher %q exceeded %v", s.t.Name(), l.name, runBudget)
	}
	ctx, cancel := context.WithTimeout(context.Background(), runBudget)
	defer cancel()
	argv := append(l.argv(filepath.Join(s.root, l.script)), args...)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = s.env()
	cmd.Dir = s.home
	cmd.Stdin = strings.NewReader(s.stdin)
	// A child left holding the output pipes must not stall Wait after a kill.
	cmd.WaitDelay = 5 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	began := time.Now()
	err := cmd.Run()
	r := result{stdout: norm(out.String()), stderr: norm(errb.String())}
	if ctx.Err() != nil {
		if l.hung != nil {
			l.hung.Store(true)
		}
		s.t.Fatalf("%s: launcher %q %v timed out after %v (budget %v)\nstdout %q\nstderr %q",
			s.t.Name(), l.name, args, time.Since(began).Round(time.Millisecond), runBudget, r.stdout, r.stderr)
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		r.code = ee.ExitCode()
	default:
		s.t.Fatalf("run %v: %v", argv, err)
	}
	return r
}

func norm(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// invocation is one fakebin run, as recorded in its log.
type invocation struct {
	Args    []string `json:"args"`
	Version string   `json:"version"`
	Cwd     string   `json:"cwd"`
	Stdin   string   `json:"stdin"`
}

// key is the version followed by the arguments, for comparisons.
func (i invocation) key() []string { return append([]string{i.Version}, i.Args...) }

// invocations returns the runs fakebin recorded.
func (s *sandbox) invocations() []invocation {
	return readInvocations(s.t, s.log)
}

func readInvocations(t *testing.T, log string) []invocation {
	t.Helper()
	b, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []invocation
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var rec invocation
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("fake log: %v", err)
		}
		out = append(out, rec)
	}
	return out
}

func (s *sandbox) cacheEntries() []string {
	ents, err := os.ReadDir(s.cacheDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// wantFailOpen asserts the fail-open contract: exit 0, nothing on stdout,
// exactly one "<name>: ..." line on stderr containing want, nothing executed.
func (s *sandbox) wantFailOpen(r result, want string) {
	s.t.Helper()
	if r.code != 0 {
		s.t.Errorf("exit code = %d, want 0", r.code)
	}
	if r.stdout != "" {
		s.t.Errorf("stdout = %q, want empty", r.stdout)
	}
	if strings.Count(r.stderr, "\n") != 1 || !strings.HasSuffix(r.stderr, "\n") {
		s.t.Errorf("stderr must be exactly one line, got %q", r.stderr)
	}
	if !strings.HasPrefix(r.stderr, brand.Name+": ") || !strings.Contains(r.stderr, want) {
		s.t.Errorf("stderr = %q, want a %q line containing %q", r.stderr, brand.Name+": ", want)
	}
	if inv := s.invocations(); len(inv) != 0 {
		s.t.Errorf("a binary was executed: %v", inv)
	}
}

func (s *sandbox) wantRan(r result, version string, args ...string) {
	s.t.Helper()
	if r.code != 0 || r.stderr != "" || r.stdout != "fakebin ran\n" {
		s.t.Fatalf("run = %+v, want exit 0, fakebin stdout, empty stderr", r)
	}
	inv := s.invocations()
	if len(inv) == 0 {
		s.t.Fatal("binary was not executed")
	}
	want := append([]string{version}, args...)
	if got := inv[len(inv)-1].key(); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		s.t.Errorf("executed %q, want %q", got, want)
	}
}

// writeScript writes an executable POSIX shell script.
func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// unixOnly skips a case that relies on POSIX permissions, symlinks or shell
// scripts.
func unixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs POSIX permissions, symlinks or shell scripts")
	}
}

// TestLauncherFakeRelease runs each shipped launcher against a loopback fake
// release. Covers FR-06 and NFR-05 (fail open: exit 0, one stderr line,
// silent hook mode), NFR-12 (pinned SHA-256, no exec on mismatch, verified
// cache), FR-04 (the binary that serve runs is found, fetched or reused), and
// the plugin-packaging scenarios "Offline with no cached binary", "Tampered
// asset", "Cached binary reused" and "Forwarder without a binary".
func TestLauncherFakeRelease(t *testing.T) {
	f := buildFakes(t)
	hookArgs := []string{"serve", "--detach", "--quiet"}

	for _, l := range launchers(t) {
		t.Run(l.name, func(t *testing.T) {
			t.Run("download verify cache exec then reuse offline", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				if n := rel.hits.Load(); n != 1 {
					t.Errorf("release hits = %d, want 1", n)
				}
				if got := readFile(t, s.cachedBin()); !bytes.Equal(got, f.good) {
					t.Error("cached binary differs from the verified asset")
				}
				if e := s.cacheEntries(); len(e) != 1 {
					t.Errorf("cache dir holds %v, want only the binary", e)
				}
				// plugin-packaging "Downloaded binary is owner-only" (ADR-069).
				s.wantCachedMode(0o700)

				rel.srv.Close() // offline from here on
				s.wantRan(s.run(l, "status", "--json"), s.version, "status", "--json")
				if n := rel.hits.Load(); n != 1 {
					t.Errorf("cached run hit the network: hits = %d", n)
				}
			})

			t.Run("tampered asset is deleted and not executed", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				rel := newRelease(t, s.version, f.tampered)
				s.baseURL = rel.srv.URL
				s.wantFailOpen(s.run(l, hookArgs...), "checksum mismatch for "+hostAsset(s.version))
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v after a mismatch, want nothing", e)
				}
			})

			t.Run("pinned entry that does not match the release", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.tampered))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantFailOpen(s.run(l, hookArgs...), "checksum mismatch")
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v, want nothing", e)
				}
			})

			t.Run("offline with no cache", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.baseURL = deadURL(t)
				s.wantFailOpen(s.run(l, hookArgs...), "cannot download")
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v, want nothing", e)
				}
			})

			t.Run("no pinned checksum", func(t *testing.T) {
				// The shipped checksums.txt with its pin lines dropped, as it is before a
				// release is pinned: on a release branch the shipped file pins real
				// binaries, which the fake release here would not match.
				s := newSandbox(t, unpinned(readFile(t, filepath.Join(repoRoot(t), "bin", "checksums.txt"))))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantFailOpen(s.run(l, hookArgs...), "no pinned checksum for "+hostAsset(s.version))
				if n := rel.hits.Load(); n != 0 {
					t.Errorf("release hits = %d, want 0", n)
				}
			})

			t.Run("altered cache is replaced by a verified download", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.tampered)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				if got := readFile(t, s.cachedBin()); !bytes.Equal(got, f.good) {
					t.Error("altered cache was not replaced")
				}
			})

			t.Run("altered cache offline is removed and not executed", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.tampered)
				s.baseURL = deadURL(t)
				s.wantFailOpen(s.run(l, hookArgs...), "cannot download")
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v, want the altered binary removed", e)
				}
			})

			t.Run("matching binary on PATH", func(t *testing.T) {
				s := newSandbox(t, "")
				s.pathDir(f.good)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				if n := rel.hits.Load(); n != 0 {
					t.Errorf("release hits = %d, want 0", n)
				}
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v, want nothing", e)
				}
			})

			t.Run("other version on PATH is ignored", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.pathDir(f.other)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
			})

			t.Run("own bin directory on PATH does not recurse", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.pathPre = append(s.pathPre, filepath.Join(s.root, "bin"))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
			})

			t.Run("relative PATH entries are never searched", func(t *testing.T) {
				// A relative entry resolves against the project directory, which
				// may hold an untrusted file of the same name and version.
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				if err := os.WriteFile(filepath.Join(s.home, brand.Name+exeSuffix()), f.tampered, 0o755); err != nil {
					t.Fatal(err)
				}
				s.pathPre = append(s.pathPre, ".")
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				if n := rel.hits.Load(); n != 1 {
					t.Errorf("release hits = %d, want 1: the binary in the working directory was used", n)
				}
			})

			t.Run("another launcher copy on PATH does not recurse", func(t *testing.T) {
				// e.g. the bin/ of an older plugin version: only the probe guard stops this.
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				other := newSandbox(t, s.pin(f.good))
				s.pathPre = append(s.pathPre, filepath.Join(other.root, "bin"))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				if n := rel.hits.Load(); n != 1 {
					t.Errorf("release hits = %d, want 1", n)
				}
			})

			t.Run("exit status of the binary passes through", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.good)
				s.baseURL = deadURL(t)
				s.extra = append(s.extra, envFakeExit+"=3")
				if r := s.run(l, "stop"); r.code != 3 {
					t.Errorf("exit code = %d, want 3 (%+v)", r.code, r)
				}
			})

			t.Run("probe guard exits at once", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.extra = append(s.extra, envProbe+"=1")
				r := s.run(l, "version")
				if r.code != 0 || r.stdout != "" || r.stderr != "" || rel.hits.Load() != 0 {
					t.Errorf("probe run = %+v, hits %d; want silent exit 0 and no download", r, rel.hits.Load())
				}
			})

			t.Run("hook without a verified binary is silent and never downloads", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.stdin = `{"hook_event_name":"SessionEnd"}`
				start := time.Now()
				r := s.run(l, "hook")
				if r.code != 0 || r.stdout != "" || r.stderr != "" {
					t.Errorf("hook run = %+v, want silent exit 0", r)
				}
				if n := rel.hits.Load(); n != 0 {
					t.Errorf("hook downloaded: release hits = %d", n)
				}
				if inv := s.invocations(); len(inv) != 0 {
					t.Errorf("a binary was executed: %v", inv)
				}
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v, want nothing", e)
				}
				// SessionEnd gives the command 3 s (hooks.json).
				if d := time.Since(start); d > 3*time.Second {
					t.Errorf("hook took %v, want well under the 3 s SessionEnd timeout", d)
				}
			})

			t.Run("hook failure line only with debug on", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.extra = append(s.extra, strings.ToUpper(brand.Name)+"_DEBUG=1")
				s.wantFailOpen(s.run(l, "hook"), "hook not forwarded")
				if n := rel.hits.Load(); n != 0 {
					t.Errorf("hook downloaded: release hits = %d", n)
				}
			})

			t.Run("hook with no pinned checksum is silent", func(t *testing.T) {
				s := newSandbox(t, string(readFile(t, filepath.Join(repoRoot(t), "bin", "checksums.txt"))))
				s.baseURL = deadURL(t)
				if r := s.run(l, "hook"); r.code != 0 || r.stdout != "" || r.stderr != "" {
					t.Errorf("hook run = %+v, want silent exit 0", r)
				}
			})

			t.Run("hook with altered cache is silent and not executed", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.tampered)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				if r := s.run(l, "hook"); r.code != 0 || r.stdout != "" || r.stderr != "" {
					t.Errorf("hook run = %+v, want silent exit 0", r)
				}
				if inv := s.invocations(); len(inv) != 0 || rel.hits.Load() != 0 {
					t.Errorf("executed %v, hits %d; want nothing", inv, rel.hits.Load())
				}
			})

			t.Run("hook with cached binary gets stdin untouched", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.good)
				s.baseURL = deadURL(t)
				s.stdin = "{\"hook_event_name\":\"SessionEnd\",\"reason\":\"exit é\"}\n"
				s.wantRan(s.run(l, "hook"), s.version, "hook")
				if inv := s.invocations(); len(inv) != 1 || inv[0].Stdin != s.stdin {
					t.Errorf("binary got stdin %q, want %q", inv, s.stdin)
				}
			})

			t.Run("hook with matching binary on PATH", func(t *testing.T) {
				s := newSandbox(t, "")
				s.pathDir(f.good)
				s.baseURL = deadURL(t)
				s.stdin = `{"hook_event_name":"SessionStart"}`
				s.wantRan(s.run(l, "hook"), s.version, "hook")
				if inv := s.invocations(); len(inv) != 1 || inv[0].Stdin != s.stdin {
					t.Errorf("binary got stdin %v, want %q", inv, s.stdin)
				}
			})

			t.Run("slow candidate on PATH gets about 1 s", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.good)
				s.pathDir(f.slow)
				s.baseURL = deadURL(t)
				start := time.Now()
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				// Waiting for the candidate would take 20 s or more; the probe
				// kills it after about 1 s.
				if d := time.Since(start); d > 12*time.Second {
					t.Errorf("took %v: the 20 s candidate on PATH was waited for", d)
				}
			})

			t.Run("hung script on PATH does not hold the launcher", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.good)
				d := filepath.Join(t.TempDir(), "hung bin")
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
				// The sleep child keeps stdout open after the script is killed.
				writeScript(t, filepath.Join(d, brand.Name), "sleep 20\necho '"+brand.Name+" "+s.version+" (hung)'\n")
				s.pathPre = append(s.pathPre, d)
				s.baseURL = deadURL(t)
				start := time.Now()
				s.wantRan(s.run(l, "hook"), s.version, "hook")
				// Waiting for the script would take 20 s or more.
				if took := time.Since(start); took > 12*time.Second {
					t.Errorf("took %v: the hung candidate held the launcher", took)
				}
			})

			t.Run("hook with a cached binary that cannot start is silent", func(t *testing.T) {
				bad := []byte("#!/nonexistent/interpreter\n")
				s := newSandbox(t, "")
				s.writeSums(s.pin(bad))
				s.seedCache(bad)
				s.baseURL = deadURL(t)
				if r := s.run(l, "hook"); r.code != 0 || r.stdout != "" || r.stderr != "" {
					t.Errorf("hook run = %+v, want silent exit 0", r)
				}
			})

			t.Run("hook with a non-executable cached binary is silent", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.good)
				if err := os.Chmod(s.cachedBin(), 0o644); err != nil {
					t.Fatal(err)
				}
				s.baseURL = deadURL(t)
				if r := s.run(l, "hook"); r.code != 0 || r.stdout != "" || r.stderr != "" {
					t.Errorf("hook run = %+v, want silent exit 0", r)
				}
				if inv := s.invocations(); len(inv) != 0 {
					t.Errorf("executed %v", inv)
				}
			})

			// plugin-packaging "Verified download" (NFR-12, SEC-05, ADR-069): the
			// cached binary is owner-only, and a copy that others can write or
			// another user owns is deleted and never run.
			t.Run("writable cached binary is deleted, not run, and a fresh 0700 copy is fetched", func(t *testing.T) {
				unixOnly(t)
				for _, mode := range []os.FileMode{0o775, 0o777, 0o757, 0o722} {
					s := newSandbox(t, "")
					s.writeSums(s.pin(f.good))
					s.seedCacheMode(f.good, mode) // the right content: the hash alone would pass it
					rel := newRelease(t, s.version, f.good)
					s.baseURL = rel.srv.URL
					s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
					if n := rel.hits.Load(); n != 1 {
						t.Errorf("%v: release hits = %d, want 1 (a fresh copy)", mode, n)
					}
					s.wantCachedMode(0o700)
					if e := s.cacheEntries(); len(e) != 1 {
						t.Errorf("%v: cache dir holds %v, want only the binary", mode, e)
					}
				}
			})

			t.Run("writable cached binary offline is deleted and not run", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCacheMode(f.good, 0o775)
				s.baseURL = deadURL(t)
				s.wantFailOpen(s.run(l, hookArgs...), "cannot download")
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v, want the writable binary removed", e)
				}
			})

			t.Run("hook with a writable cached binary is silent, never downloads and does not run it", func(t *testing.T) {
				unixOnly(t)
				for _, mode := range []os.FileMode{0o775, 0o777} {
					s := newSandbox(t, "")
					s.writeSums(s.pin(f.good))
					s.seedCacheMode(f.good, mode)
					rel := newRelease(t, s.version, f.good)
					s.baseURL = rel.srv.URL
					s.stdin = `{"hook_event_name":"SessionEnd"}`
					if r := s.run(l, "hook"); r.code != 0 || r.stdout != "" || r.stderr != "" {
						t.Errorf("%v: hook run = %+v, want silent exit 0", mode, r)
					}
					if inv := s.invocations(); len(inv) != 0 || rel.hits.Load() != 0 {
						t.Errorf("%v: executed %v, hits %d; want nothing", mode, inv, rel.hits.Load())
					}
					if e := s.cacheEntries(); len(e) != 0 {
						t.Errorf("%v: cache dir holds %v, want the writable copy removed", mode, e)
					}
				}
				// With debug on: one stderr line, still exit 0 and no request.
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCacheMode(f.good, 0o777)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.extra = append(s.extra, strings.ToUpper(brand.Name)+"_DEBUG=1")
				s.wantFailOpen(s.run(l, "hook"), "hook not forwarded")
				if n := rel.hits.Load(); n != 0 {
					t.Errorf("hook downloaded: release hits = %d", n)
				}
			})

			t.Run("cached binary of an earlier launcher (0755) is tightened to 0700 and run offline", func(t *testing.T) {
				unixOnly(t)
				for _, mode := range []os.FileMode{0o755, 0o750, 0o705} {
					s := newSandbox(t, "")
					s.writeSums(s.pin(f.good))
					s.seedCacheMode(f.good, mode)
					rel := newRelease(t, s.version, f.good)
					s.baseURL = rel.srv.URL
					s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
					if n := rel.hits.Load(); n != 0 {
						t.Errorf("%v: release hits = %d, want 0", mode, n)
					}
					s.wantCachedMode(0o700)
				}
			})

			t.Run("hook with a 0755 cached binary runs it and tightens it", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCacheMode(f.good, 0o755)
				s.baseURL = deadURL(t)
				s.stdin = `{"hook_event_name":"SessionEnd"}`
				s.wantRan(s.run(l, "hook"), s.version, "hook")
				s.wantCachedMode(0o700)
			})

			t.Run("a tampered 0755 cached binary is still deleted and not run", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCacheMode(f.tampered, 0o755)
				s.baseURL = deadURL(t)
				s.wantFailOpen(s.run(l, hookArgs...), "cannot download")
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v, want the tampered binary removed", e)
				}
			})

			t.Run("failing chmod 700 on a cached binary fails open without running it", func(t *testing.T) {
				unixOnly(t)
				real, err := exec.LookPath("chmod")
				if err != nil {
					t.Skip("no chmod on PATH")
				}
				d := filepath.Join(t.TempDir(), "failing chmod")
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
				// Refuses the mode change of the cached binary, nothing else, and
				// says so on stderr as a real chmod does (EPERM, EROFS): the
				// launcher's one line must stay the only line, and a quiet hook
				// must stay silent (FR-06, NFR-05, ADR-029).
				writeScript(t, filepath.Join(d, "chmod"), "for a; do last=$a; done\ncase $last in */"+brand.Name+") if [ \"$1\" = 700 ]; then echo \"chmod: $last: Operation not permitted\" >&2; exit 1; fi ;; esac\nexec '"+real+"' \"$@\"\n")
				for _, c := range []struct {
					args  []string
					debug bool
				}{{hookArgs, false}, {[]string{"hook"}, true}, {[]string{"hook"}, false}} {
					s := newSandbox(t, "")
					s.writeSums(s.pin(f.good))
					s.seedCacheMode(f.good, 0o755)
					s.pathPre = append(s.pathPre, d)
					rel := newRelease(t, s.version, f.good)
					s.baseURL = rel.srv.URL
					if c.debug {
						s.extra = append(s.extra, strings.ToUpper(brand.Name)+"_DEBUG=1")
					}
					args := c.args
					if args[0] == "hook" {
						s.stdin = `{"hook_event_name":"SessionEnd"}`
					}
					r := s.run(l, args...)
					if args[0] == "hook" && !c.debug {
						// NFR-05: hook without SPECWAVE_DEBUG=1 prints nothing at all.
						if r.code != 0 || r.stdout != "" || r.stderr != "" {
							t.Errorf("quiet hook run = %+v, want silent exit 0", r)
						}
						if inv := s.invocations(); len(inv) != 0 {
							t.Errorf("quiet hook executed %v", inv)
						}
					} else {
						s.wantFailOpen(r, "cannot set the mode")
					}
					if n := rel.hits.Load(); n != 0 {
						t.Errorf("%v (debug %v): release hits = %d, want 0", args, c.debug, n)
					}
				}
			})

			t.Run("cached binary owned by another user is deleted and not run", func(t *testing.T) {
				unixOnly(t)
				real, err := exec.LookPath("ls")
				if err != nil {
					t.Skip("no ls on PATH")
				}
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.good)
				// An ls that reports another owner for the cached binary only.
				d := filepath.Join(t.TempDir(), "foreign ls")
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
				writeScript(t, filepath.Join(d, "ls"), "for a; do last=$a; done\ncase $last in\n*/"+s.version+"/"+brand.Name+") '"+real+"' \"$@\" | sed 's/^\\([^ ]*  *[^ ]*  *\\)[^ ]*/\\199999/' ;;\n*) exec '"+real+"' \"$@\" ;;\nesac\n")
				s.pathPre = append(s.pathPre, d)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				// Not a hook: the foreign copy is deleted, then a fresh one is fetched.
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				if n := rel.hits.Load(); n != 1 {
					t.Errorf("release hits = %d, want 1 (a fresh copy)", n)
				}
				// The stub still reports another owner, so a hook finds nothing it may run.
				s.stdin = `{"hook_event_name":"SessionEnd"}`
				before := len(s.invocations())
				if r := s.run(l, "hook"); r.code != 0 || r.stdout != "" || r.stderr != "" {
					t.Errorf("hook run = %+v, want silent exit 0", r)
				}
				if got := len(s.invocations()); got != before {
					t.Errorf("hook ran a binary another user owns")
				}
				if n := rel.hits.Load(); n != 1 {
					t.Errorf("hook downloaded: release hits = %d", n)
				}
			})

			t.Run("group-writable cache directory is not used", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				s.seedCache(f.good)
				if err := os.Chmod(s.cacheDir(), 0o770); err != nil {
					t.Fatal(err)
				}
				s.baseURL = deadURL(t)
				s.wantFailOpen(s.run(l, hookArgs...), "not a private directory")
			})

			t.Run("symlinked cache directory is not used", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				elsewhere := filepath.Join(t.TempDir(), "elsewhere")
				if err := os.MkdirAll(elsewhere, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(elsewhere, brand.Name), f.good, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(s.cacheDir()), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(elsewhere, s.cacheDir()); err != nil {
					t.Fatal(err)
				}
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantFailOpen(s.run(l, hookArgs...), "not a private directory")
				if n := rel.hits.Load(); n != 0 {
					t.Errorf("downloaded into a symlinked cache: hits = %d", n)
				}
			})

			t.Run("curl configuration is ignored", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				// A ~/.curlrc that routes everything through a dead proxy.
				rc := "proxy = " + deadURL(t) + "\n"
				if err := os.WriteFile(filepath.Join(s.home, ".curlrc"), []byte(rc), 0o600); err != nil {
					t.Fatal(err)
				}
				s.extra = append(s.extra, "CURL_HOME="+s.home)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
			})

			t.Run("failing chmod after the download leaves no temp file", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				// A chmod that refuses only the download's temp file, the step
				// after the verified download; the cache directories still work.
				d := filepath.Join(t.TempDir(), "failing chmod")
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
				real, err := exec.LookPath("chmod")
				if err != nil {
					t.Skip("no chmod on PATH")
				}
				// Like a real chmod, it says why on stderr; the launcher's one
				// line must stay the only line (FR-06, NFR-05).
				writeScript(t, filepath.Join(d, "chmod"), "case \"$*\" in *."+brand.Name+".download.*) echo \"chmod: $*: Operation not permitted\" >&2; exit 1 ;; esac\nexec '"+real+"' \"$@\"\n")
				s.pathPre = append(s.pathPre, d)
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantFailOpen(s.run(l, hookArgs...), "executable")
				if n := rel.hits.Load(); n != 1 {
					t.Errorf("release hits = %d, want 1 (the failure must come after the download)", n)
				}
				if e := s.cacheEntries(); len(e) != 0 {
					t.Errorf("cache dir holds %v after the failure, want no temp file", e)
				}
			})

			t.Run("tools planted in the working directory never run", func(t *testing.T) {
				unixOnly(t)
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				marker := filepath.Join(t.TempDir(), "planted-ran")
				for _, tool := range []string{"sha256sum", "shasum", "openssl", "uname", "curl", "sed", "awk", "mktemp",
					"chmod", "ls", "id", "dirname", "head", "tr", "mv", "rm", "sleep", "cygpath"} {
					writeScript(t, filepath.Join(s.home, tool), "echo "+tool+" >> '"+marker+"'\nexit 1\n")
				}
				s.pathPre = append(s.pathPre, ".") // the run's working directory is s.home
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, hookArgs...), s.version, hookArgs...)
				if b, err := os.ReadFile(marker); err == nil {
					t.Errorf("planted tools ran: %s", b)
				}
			})

			t.Run("unusable version in plugin.json", func(t *testing.T) {
				s := newSandbox(t, "")
				s.writeSums(s.pin(f.good))
				rel := newRelease(t, s.version, f.good)
				s.baseURL = rel.srv.URL
				bad := strings.Replace(string(readFile(t, filepath.Join(s.root, ".claude-plugin", "plugin.json"))),
					`"version": "`+s.version+`"`, `"version": "../../evil"`, 1)
				if err := os.WriteFile(filepath.Join(s.root, ".claude-plugin", "plugin.json"), []byte(bad), 0o644); err != nil {
					t.Fatal(err)
				}
				s.wantFailOpen(s.run(l, hookArgs...), "version")
				if n := rel.hits.Load(); n != 0 {
					t.Errorf("release hits = %d, want 0", n)
				}
			})
		})
	}
}

// commandFor returns the one command hook registered for ev in hooks.json.
func commandFor(t *testing.T, ev string) string {
	t.Helper()
	hf, _ := loadHooks(t)
	var cmds []string
	for _, g := range hf.Hooks[ev] {
		for _, h := range g.Hooks {
			if str(t, h["type"]) == "command" {
				cmds = append(cmds, str(t, h["command"]))
			}
		}
	}
	if len(cmds) != 1 {
		t.Fatalf("%s: want one command hook, got %d", ev, len(cmds))
	}
	return cmds[0]
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestForwarderHookCommands runs the exact SessionStart and SessionEnd
// commands from hooks.json through sh -c, as Claude Code does on macOS and
// Linux: CLAUDE_PLUGIN_ROOT and CLAUDE_PROJECT_DIR in the environment, the
// payload on stdin, and paths with spaces, quotes and "$". Here the shell
// expands $CLAUDE_PLUGIN_ROOT. Claude Code 2.1.332 instead substitutes it into
// the command text (RESEARCH §5.1), so the quoted plugin root shows only that
// the command is correct when expanded by the shell; the quote guarantee holds
// for $CLAUDE_PROJECT_DIR alone.
// Both commands must exit 0, run from the project root, and hand the payload
// to "hook" untouched (ADR-028). Covers FR-04 ("Server started and session
// forwarded on session start", "Session started below the project root"),
// FR-06 and NFR-05 ("Forwarder without a binary", "Server down mid-session").
func TestForwarderHookCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-form hooks run through Git Bash on Windows; the PowerShell launcher cases cover the launcher")
	}
	f := buildFakes(t)
	start, end := commandFor(t, "SessionStart"), commandFor(t, "SessionEnd")
	for _, c := range []string{start, end} {
		if strings.Contains(c, "${") {
			t.Fatalf("command %q uses a ${...} placeholder; Claude Code would splice the raw path into the shell string", c)
		}
	}
	const payload = `{"hook_event_name":"SessionStart","session_id":"s1"}` + "\n"

	type setup struct {
		cached     []byte // binary in the cache, or nil
		exit       string // PLUGINTEST_FAKE_EXIT
		projectDir string // "set", "unset", or "missing"
	}
	run := func(t *testing.T, command string, su setup) (s *sandbox, project, cwd string, r result, took time.Duration) {
		t.Helper()
		s = newSandbox(t, "")
		// A root that would break a substituted command: quotes and "$".
		tricky := filepath.Join(filepath.Dir(s.root), `plugin "root" $HOME`)
		if err := os.Rename(s.root, tricky); err != nil {
			t.Fatal(err)
		}
		s.root = tricky
		s.writeSums(s.pin(f.good))
		s.baseURL = deadURL(t)
		if su.cached != nil {
			s.seedCache(su.cached)
		}
		if su.exit != "" {
			s.extra = append(s.extra, envFakeExit+"="+su.exit)
		}
		project = filepath.Join(t.TempDir(), "my project")
		cwd = filepath.Join(project, "sub dir") // the session has cd'ed below the root
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		env := append(s.env(), "CLAUDE_PLUGIN_ROOT="+s.root)
		switch su.projectDir {
		case "set":
			env = append(env, "CLAUDE_PROJECT_DIR="+project)
		case "missing":
			env = append(env, "CLAUDE_PROJECT_DIR="+filepath.Join(project, "gone"))
		}
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Env = env
		cmd.Dir = cwd
		cmd.Stdin = strings.NewReader(payload)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		began := time.Now()
		err := cmd.Run()
		took = time.Since(began)
		r = result{stdout: out.String(), stderr: errb.String()}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			r.code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return s, project, cwd, r, took
	}

	t.Run("SessionStart serves then forwards from the project root", func(t *testing.T) {
		s, project, _, r, _ := run(t, start, setup{cached: f.good, projectDir: "set"})
		if r.code != 0 || r.stderr != "" {
			t.Fatalf("result %+v, want exit 0 and no stderr", r)
		}
		inv := s.invocations()
		if len(inv) != 2 {
			t.Fatalf("invocations %+v, want serve then hook", inv)
		}
		if got := strings.Join(inv[0].Args, " "); got != "serve --detach --quiet" {
			t.Errorf("first run %q, want serve --detach --quiet", got)
		}
		if got := strings.Join(inv[1].Args, " "); got != "hook" {
			t.Errorf("second run %q, want hook", got)
		}
		if inv[1].Stdin != payload {
			t.Errorf("hook got stdin %q, want the payload %q (serve must not consume it)", inv[1].Stdin, payload)
		}
		for _, i := range inv {
			if realPath(t, i.Cwd) != realPath(t, project) {
				t.Errorf("%v ran in %q, want the project root %q", i.Args, i.Cwd, project)
			}
		}
	})

	t.Run("SessionEnd forwards from the project root", func(t *testing.T) {
		s, project, _, r, _ := run(t, end, setup{cached: f.good, projectDir: "set"})
		inv := s.invocations()
		if r.code != 0 || r.stderr != "" || len(inv) != 1 || strings.Join(inv[0].Args, " ") != "hook" {
			t.Fatalf("result %+v, runs %+v; want one hook run, exit 0, no stderr", r, inv)
		}
		if inv[0].Stdin != payload || realPath(t, inv[0].Cwd) != realPath(t, project) {
			t.Errorf("hook got stdin %q in %q, want the payload in %q", inv[0].Stdin, inv[0].Cwd, project)
		}
	})

	for _, tc := range []struct{ name, projectDir string }{{"unset", "unset"}, {"missing", "missing"}} {
		t.Run("CLAUDE_PROJECT_DIR "+tc.name+" keeps the session directory", func(t *testing.T) {
			for _, command := range []string{start, end} {
				s, _, cwd, r, _ := run(t, command, setup{cached: f.good, projectDir: tc.projectDir})
				if r.code != 0 || r.stderr != "" {
					t.Errorf("result %+v, want exit 0 and no stderr", r)
				}
				for _, i := range s.invocations() {
					if realPath(t, i.Cwd) != realPath(t, cwd) {
						t.Errorf("%v ran in %q, want %q", i.Args, i.Cwd, cwd)
					}
				}
			}
		})
	}

	t.Run("binary that exits 1 does not fail either hook", func(t *testing.T) {
		for _, command := range []string{start, end} {
			if _, _, _, r, _ := run(t, command, setup{cached: f.good, exit: "1", projectDir: "set"}); r.code != 0 {
				t.Errorf("exit code %d, want 0 (%+v)", r.code, r)
			}
		}
	})

	t.Run("no binary and offline", func(t *testing.T) {
		s, _, _, r, _ := run(t, start, setup{projectDir: "set"})
		// Only serve may report (async hook: not shown by default); hook is silent.
		if r.code != 0 || r.stdout != "" || strings.Count(r.stderr, "\n") != 1 || len(s.invocations()) != 0 {
			t.Errorf("SessionStart result %+v, want exit 0, no stdout, one stderr line from serve", r)
		}
		s, _, _, r, took := run(t, end, setup{projectDir: "set"})
		if r.code != 0 || r.stdout != "" || r.stderr != "" || len(s.invocations()) != 0 {
			t.Errorf("SessionEnd result %+v, want silent exit 0", r)
		}
		if took > 3*time.Second {
			t.Errorf("SessionEnd took %v, past its 3 s timeout", took)
		}
	})
}

// TestPinChecksumsScript regenerates bin/checksums.txt from a fake release,
// both from a directory of assets and from a GoReleaser checksums.txt, and
// checks that the launcher accepts the result and rejects a mismatching entry.
// Covers NFR-12 (checksums pinned from the release), FR-06 and NFR-05 (a
// mismatch fails open), and FR-04 (the pinned binary is the one serve runs).
func TestPinChecksumsScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("release tool runs on the Linux release runner")
	}
	f := buildFakes(t)
	repo := repoRoot(t)
	script := filepath.Join(repo, "scripts", "pin-checksums.sh")
	version := pluginVersion(t)
	targets := []string{"darwin_arm64", "darwin_amd64", "linux_amd64", "linux_arm64", "windows_amd64"}

	assets := t.TempDir()
	var goreleaser strings.Builder
	goreleaser.WriteString("# unrelated lines are ignored\n")
	for _, target := range targets {
		name := fmt.Sprintf("%s_%s_%s", brand.Name, version, target)
		if strings.HasPrefix(target, "windows") {
			name += ".exe"
		}
		b := append([]byte("other platform "), target...)
		if name == hostAsset(version) {
			b = f.good
		}
		if err := os.WriteFile(filepath.Join(assets, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&goreleaser, "%s  %s\n", strings.ToUpper(sha256Hex(b)), name)
		fmt.Fprintf(&goreleaser, "%s  %s.tar.gz\n", sha256Hex([]byte(name)), name)
	}
	sumsFile := filepath.Join(t.TempDir(), "checksums.txt")
	if err := os.WriteFile(sumsFile, []byte(goreleaser.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	pinWith := func(t *testing.T, source string) (string, error) {
		t.Helper()
		out := filepath.Join(t.TempDir(), "pinned.txt")
		cmd := exec.Command("/bin/sh", script, source, out)
		if b, err := cmd.CombinedOutput(); err != nil {
			return string(b), err
		}
		return string(readFile(t, out)), nil
	}

	var fromDir string
	for _, tc := range []struct{ name, source string }{{"from asset directory", assets}, {"from goreleaser checksums", sumsFile}} {
		t.Run(tc.name, func(t *testing.T) {
			pinned, err := pinWith(t, tc.source)
			if err != nil {
				t.Fatalf("pin-checksums: %v\n%s", err, pinned)
			}
			entries := 0
			for _, l := range strings.Split(pinned, "\n") {
				if l != "" && !strings.HasPrefix(l, "#") {
					entries++
				}
			}
			if entries != len(targets) {
				t.Errorf("pinned %d entries, want %d:\n%s", entries, len(targets), pinned)
			}
			if !strings.Contains(pinned, sha256Hex(f.good)+"  "+hostAsset(version)+"\n") {
				t.Errorf("host asset not pinned correctly:\n%s", pinned)
			}
			if fromDir == "" {
				fromDir = pinned
			} else if pinned != fromDir {
				t.Errorf("checksums-file output differs from directory output:\n%s\n---\n%s", pinned, fromDir)
			}

			for _, l := range launchers(t) {
				s := newSandbox(t, pinned)
				rel := newRelease(t, version, f.good)
				s.baseURL = rel.srv.URL
				s.wantRan(s.run(l, "version-check"), version, "version-check")

				s2 := newSandbox(t, strings.Replace(pinned, sha256Hex(f.good), sha256Hex(f.tampered), 1))
				s2.baseURL = rel.srv.URL
				s2.wantFailOpen(s2.run(l, "version-check"), "checksum mismatch")
			}
		})
	}

	t.Run("missing asset fails and writes nothing", func(t *testing.T) {
		partial := t.TempDir()
		name := fmt.Sprintf("%s_%s_linux_amd64", brand.Name, version)
		if err := os.WriteFile(filepath.Join(partial, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "pinned.txt")
		cmd := exec.Command("/bin/sh", script, partial, out)
		if b, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("want failure, got success:\n%s", b)
		}
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("output written despite failure: %v", err)
		}
		left, _ := filepath.Glob(out + ".*")
		if len(left) != 0 {
			t.Errorf("temp files left behind: %v", left)
		}
	})
}

// TestPowerShellLauncherTiming logs, never fails: how long PowerShell takes
// to start the launcher and stop at the probe guard, against a hook run that
// works through the whole script and stops at the missing pin. A large gap
// points at the script body, as module auto-loading once did on Windows
// runners (about 22 s per run).
func TestPowerShellLauncherTiming(t *testing.T) {
	for _, l := range launchers(t) {
		if !strings.HasSuffix(l.script, ".ps1") && l.name != "gitbash" {
			continue
		}
		t.Run(l.name, func(t *testing.T) {
			s := newSandbox(t, string(readFile(t, filepath.Join(repoRoot(t), "bin", "checksums.txt"))))
			s.baseURL = deadURL(t)
			timeRun := func(extra ...string) time.Duration {
				saved := s.extra
				s.extra = append(append([]string{}, saved...), extra...)
				defer func() { s.extra = saved }()
				began := time.Now()
				s.run(l, "hook")
				return time.Since(began)
			}
			guard := timeRun(envProbe + "=1")
			body := timeRun()
			t.Logf("%s: start to probe guard %v, whole script to the missing pin %v", l.name, guard.Round(time.Millisecond), body.Round(time.Millisecond))
		})
	}
}

// unpinned keeps only the comment and blank lines of a checksums.txt.
func unpinned(b []byte) string {
	var out strings.Builder
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out.WriteString(line)
		}
	}
	return out.String()
}
