package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

// fixture is a temporary project directory plus a temporary home. Load never
// reads the process environment, so the real user config is never touched;
// HOME and XDG_CONFIG_HOME exist only in the Environ handed to Load.
type fixture struct {
	dir, home string
	environ   []string
}

func newFixture(t *testing.T, env ...string) *fixture {
	t.Helper()
	f := &fixture{dir: t.TempDir(), home: t.TempDir()}
	f.environ = append([]string{"HOME=" + f.home, "XDG_CONFIG_HOME=" + filepath.Join(f.home, ".config")}, env...)
	return f
}

func (f *fixture) userPath() string {
	return filepath.Join(f.home, ".config", brand.Name, "config.yaml")
}

func (f *fixture) writeUser(t *testing.T, yaml string) { t.Helper(); writeFile(t, f.userPath(), yaml) }

func (f *fixture) writeProject(t *testing.T, yaml string) {
	t.Helper()
	writeFile(t, ProjectFile(f.dir), yaml)
}

func (f *fixture) load(flags ...Flag) (Config, []Warning, error) {
	return Load(Options{Dir: f.dir, Environ: f.environ, Flags: flags})
}

// ev returns an environment string under the brand prefix, e.g. ev("PORT=1").
func ev(s string) string { return envPrefix + s }

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustLoad(t *testing.T, f *fixture, flags ...Flag) (Config, []Warning) {
	t.Helper()
	cfg, warns, err := f.load(flags...)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg, warns
}

func TestDefaultsMatchTRD(t *testing.T) {
	want := Config{
		Port:        4777,
		OpenBrowser: true,
		Approval:    Approval{HoldSeconds: 120},
		Interaction: Interaction{Steer: false, PauseMaxSeconds: 600},
		OpenSpec:    OpenSpec{PollSeconds: 5},
		Store:       Store{Dir: "./" + brand.DirName, CaptureContent: true, Keep: false},
		Export:      Export{Redact: true},
		UI:          UI{Language: "auto"},
	}
	if got := Default(); !reflect.DeepEqual(got, want) {
		t.Errorf("Default() = %+v\nwant        %+v", got, want)
	}
	if err := Default().Validate(); err != nil {
		t.Errorf("defaults do not validate: %v", err)
	}
}

// Spec: "No configuration present".
func TestLoadEmptyYieldsDefaults(t *testing.T) {
	tests := []struct {
		name string
		opts func(t *testing.T) Options
	}{
		{"zero options", func(*testing.T) Options { return Options{} }},
		{"nil environment", func(t *testing.T) Options { return Options{Dir: t.TempDir()} }},
		{"home without files", func(t *testing.T) Options { f := newFixture(t); return Options{Dir: f.dir, Environ: f.environ} }},
		{"unrelated variables", func(t *testing.T) Options {
			f := newFixture(t, "PATH=/bin", strings.ToUpper(brand.Name)+"X=1", "NOEQUALS")
			return Options{Dir: f.dir, Environ: f.environ}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, warns, err := Load(tt.opts(t))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cfg, Default()) {
				t.Errorf("got %+v, want defaults", cfg)
			}
			if len(warns) != 0 {
				t.Errorf("warnings %v", warns)
			}
			for _, k := range Keys() {
				if o, ok := cfg.Origin(k); !ok || o.Source != SourceDefault {
					t.Errorf("Origin(%s) = %+v, %v", k, o, ok)
				}
			}
		})
	}
}

// sourceSetter sets port to value in one source of f.
type sourceSetter struct {
	src Source
	set func(t *testing.T, f *fixture, value int) []Flag
}

var setters = []sourceSetter{
	{SourceUser, func(t *testing.T, f *fixture, v int) []Flag { f.writeUser(t, fmt.Sprintf("port: %d\n", v)); return nil }},
	{SourceProject, func(t *testing.T, f *fixture, v int) []Flag {
		f.writeProject(t, fmt.Sprintf("port: %d\n", v))
		return nil
	}},
	{SourceEnv, func(_ *testing.T, f *fixture, v int) []Flag {
		f.environ = append(f.environ, fmt.Sprintf(ev("PORT=%d"), v))
		return nil
	}},
	{SourceFlag, func(_ *testing.T, _ *fixture, v int) []Flag {
		return []Flag{{Key: KeyPort, Name: "--port", Value: fmt.Sprint(v)}}
	}},
}

// Every ordered pair of sources: the higher one wins whichever is written first.
func TestPrecedenceEveryPair(t *testing.T) {
	for lo := range setters {
		for hi := lo + 1; hi < len(setters); hi++ {
			low, high := setters[lo], setters[hi]
			t.Run(fmt.Sprintf("%s beats %s", high.src, low.src), func(t *testing.T) {
				f := newFixture(t)
				flags := append(high.set(t, f, 6000), low.set(t, f, 5000)...)
				cfg, _ := mustLoad(t, f, flags...)
				if cfg.Port != 6000 {
					t.Errorf("port = %d, want 6000 from %s", cfg.Port, high.src)
				}
				if o, _ := cfg.Origin(KeyPort); o.Source != high.src {
					t.Errorf("origin = %+v, want %s", o, high.src)
				}
			})
		}
	}
	for _, s := range setters {
		t.Run(fmt.Sprintf("%s beats default", s.src), func(t *testing.T) {
			f := newFixture(t)
			cfg, _ := mustLoad(t, f, s.set(t, f, 5001)...)
			if o, _ := cfg.Origin(KeyPort); cfg.Port != 5001 || o.Source != s.src {
				t.Errorf("port %d from %+v", cfg.Port, o)
			}
		})
	}
	t.Run("all four set", func(t *testing.T) {
		f := newFixture(t)
		var flags []Flag
		for i, s := range setters {
			flags = append(flags, s.set(t, f, 5000+i)...)
		}
		cfg, _ := mustLoad(t, f, flags...)
		if cfg.Port != 5003 {
			t.Errorf("port = %d, want the flag's 5003", cfg.Port)
		}
	})
}

// The three precedence scenarios of the configuration spec, verbatim.
func TestPrecedenceSpecScenarios(t *testing.T) {
	t.Run("flag beats project file", func(t *testing.T) {
		f := newFixture(t)
		f.writeProject(t, "port: 5000\n")
		cfg, _ := mustLoad(t, f, Flag{Key: KeyPort, Name: "--port", Value: "6000"})
		if cfg.Port != 6000 {
			t.Errorf("port = %d", cfg.Port)
		}
	})
	t.Run("project file beats user file", func(t *testing.T) {
		f := newFixture(t)
		f.writeUser(t, "interaction:\n  steer: true\n")
		f.writeProject(t, "interaction.steer: false\n")
		cfg, _ := mustLoad(t, f)
		if cfg.Interaction.Steer {
			t.Error("steering enabled")
		}
		if o, _ := cfg.Origin(KeyInteractionSteer); o.Source != SourceProject || o.Line != 1 {
			t.Errorf("origin %+v", o)
		}
	})
	t.Run("environment beats files", func(t *testing.T) {
		f := newFixture(t, ev("OPENSPEC_POLL_SECONDS=10"))
		f.writeProject(t, "openspec:\n  poll_seconds: 3\n")
		cfg, _ := mustLoad(t, f)
		if cfg.OpenSpec.PollSeconds != 10 {
			t.Errorf("poll = %d", cfg.OpenSpec.PollSeconds)
		}
		if o, _ := cfg.Origin(KeyOpenSpecPollSeconds); o != (Origin{Source: SourceEnv, Name: ev("OPENSPEC_POLL_SECONDS")}) {
			t.Errorf("origin %+v", o)
		}
	})
	t.Run("lower layers fill keys the higher ones leave unset", func(t *testing.T) {
		f := newFixture(t, ev("UI_LANGUAGE=id"))
		f.writeUser(t, "store:\n  keep: true\n")
		f.writeProject(t, "export.redact: false\n")
		cfg, _ := mustLoad(t, f, Flag{Key: KeyPort, Name: "--port", Value: "0"})
		if !cfg.Store.Keep || cfg.Export.Redact || cfg.UI.Language != "id" || cfg.Port != 0 || cfg.Approval.HoldSeconds != 120 {
			t.Errorf("merged %+v", cfg)
		}
	})
}

// sample is a valid non-default value per key, as file YAML and as env text.
var sample = map[string]struct {
	yaml, env string
	check     func(Config) bool
}{
	KeyPort:                       {"5000", "5000", func(c Config) bool { return c.Port == 5000 }},
	KeyOpenBrowser:                {"false", "false", func(c Config) bool { return !c.OpenBrowser }},
	KeyApprovalHoldSeconds:        {"60", "60", func(c Config) bool { return c.Approval.HoldSeconds == 60 }},
	KeyInteractionSteer:           {"true", "1", func(c Config) bool { return c.Interaction.Steer }},
	KeyInteractionPauseMaxSeconds: {"30", "30", func(c Config) bool { return c.Interaction.PauseMaxSeconds == 30 }},
	KeyOpenSpecPollSeconds:        {"2", "2", func(c Config) bool { return c.OpenSpec.PollSeconds == 2 }},
	KeyStoreDir:                   {"/tmp/sw", "/tmp/sw", func(c Config) bool { return c.Store.Dir == "/tmp/sw" }},
	KeyStoreCaptureContent:        {"false", "FALSE", func(c Config) bool { return !c.Store.CaptureContent }},
	KeyStoreKeep:                  {"true", "true", func(c Config) bool { return c.Store.Keep }},
	KeyExportRedact:               {"false", "0", func(c Config) bool { return !c.Export.Redact }},
	KeyUILanguage:                 {"en", "en", func(c Config) bool { return c.UI.Language == "en" }},
}

func TestEveryKeyThroughEverySource(t *testing.T) {
	if len(sample) != len(Keys()) {
		t.Fatalf("sample covers %d keys, Keys() has %d", len(sample), len(Keys()))
	}
	envNames := map[string]string{}
	for _, key := range Keys() {
		s, ok := sample[key]
		if !ok {
			t.Fatalf("no sample for %s", key)
		}
		env := EnvName(key)
		if other, dup := envNames[env]; dup {
			t.Errorf("%s and %s share %s", key, other, env)
		}
		envNames[env] = key
		if !strings.HasPrefix(env, envPrefix) || strings.Contains(env, ".") || env != strings.ToUpper(env) {
			t.Errorf("EnvName(%s) = %s", key, env)
		}
		cases := map[string]func(*testing.T, *fixture) []Flag{
			"dotted project key": func(t *testing.T, f *fixture) []Flag { f.writeProject(t, key+": "+s.yaml+"\n"); return nil },
			"nested user key":    func(t *testing.T, f *fixture) []Flag { f.writeUser(t, nested(key, s.yaml)); return nil },
			"environment": func(_ *testing.T, f *fixture) []Flag {
				f.environ = append(f.environ, env+"="+s.env)
				return nil
			},
			"flag": func(*testing.T, *fixture) []Flag { return []Flag{{Key: key, Name: "--x", Value: s.env}} },
		}
		for name, set := range cases {
			t.Run(key+"/"+name, func(t *testing.T) {
				f := newFixture(t)
				cfg, warns := mustLoad(t, f, set(t, f)...)
				if !s.check(cfg) {
					t.Errorf("value not applied: %+v", cfg)
				}
				if len(warns) != 0 {
					t.Errorf("warnings %v", warns)
				}
				if o, _ := cfg.Origin(key); o.Source == SourceDefault {
					t.Error("origin still default")
				}
			})
		}
	}
}

// nested writes "a.b: v" as "a:\n  b: v\n".
func nested(key, value string) string {
	parts := strings.Split(key, ".")
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(strings.Repeat("  ", i) + p + ":")
		if i == len(parts)-1 {
			b.WriteString(" " + value)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		project string
		env     []string
		flags   []Flag
		want    []string // substrings of the error
		count   int      // number of problems; 0 means 1
	}{
		// Spec: "Invalid language".
		{name: "ui.language fr", project: "ui:\n  language: fr\n",
			want: []string{"ui.language", `"fr"`, "project file ", "config.yaml, line 2", "en, id, auto"}},
		// Spec: "Hold window too long".
		{name: "hold 200", project: "approval:\n  hold_seconds: 200\n",
			want: []string{"approval.hold_seconds: 200", "at most 140 s", "hook timeout is 150 s", "1-140"}},
		{name: "hold 141 from env", env: []string{ev("APPROVAL_HOLD_SECONDS=141")},
			want: []string{"approval.hold_seconds: 141", "environment variable " + ev("APPROVAL_HOLD_SECONDS"), "at most 140 s"}},
		{name: "hold 0", project: "approval.hold_seconds: 0\n", want: []string{"approval.hold_seconds: 0", "out of range", "1-140"}},
		{name: "port from flag", flags: []Flag{{Key: KeyPort, Name: "--port", Value: "70000"}},
			want: []string{"port: 70000 (from flag --port) is out of range", "0-65535"}},
		{name: "negative port", project: "port: -1\n", want: []string{"port: -1", "out of range"}},
		{name: "pause zero", env: []string{ev("INTERACTION_PAUSE_MAX_SECONDS=0")}, want: []string{"interaction.pause_max_seconds", "1-86400"}},
		{name: "poll too long", project: "openspec.poll_seconds: 3601\n", want: []string{"openspec.poll_seconds", "1-3600"}},
		{name: "port not a number in env", env: []string{ev("PORT=abc")},
			want: []string{`port: "abc"`, "must be a whole number", ev("PORT")}},
		{name: "quoted port in yaml", project: "port: \"5000\"\n", want: []string{`port: "5000"`, "must be a whole number"}},
		{name: "float port", project: "port: 4777.5\n", want: []string{"port: 4777.5", "must be a whole number"}},
		{name: "huge port", project: "port: 99999999999999999999\n", want: []string{"port", "must be a whole number"}},
		{name: "yes is not a bool in YAML 1.2", project: "interaction:\n  steer: yes\n",
			want: []string{`interaction.steer: "yes"`, "must be true or false", "true, false"}},
		{name: "bool env", env: []string{ev("EXPORT_REDACT=maybe")}, want: []string{"export.redact", "must be true or false"}},
		{name: "number as language", project: "ui.language: 7\n", want: []string{"ui.language: 7", "must be a string"}},
		{name: "empty store dir", project: "store:\n  dir: \"\"\n", want: []string{"store.dir", "not a usable path"}},
		{name: "store dir with NUL from flag", flags: []Flag{{Key: KeyStoreDir, Name: "--store-dir", Value: "a\x00b"}},
			want: []string{"store.dir", "flag --store-dir"}},
		{name: "mapping for a value", project: "port:\n  a: 1\n", want: []string{"port: a mapping", "must be a whole number"}},
		{name: "list for a value", project: "ui.language: [en]\n", want: []string{"ui.language: a list"}},
		{name: "every problem reported", project: "port: x\nui.language: fr\napproval.hold_seconds: 999\n",
			want: []string{"port", "ui.language", "approval.hold_seconds"}, count: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, tt.env...)
			if tt.project != "" {
				f.writeProject(t, tt.project)
			}
			cfg, _, err := f.load(tt.flags...)
			if err == nil {
				t.Fatalf("no error; config %+v", cfg)
			}
			if !reflect.DeepEqual(cfg, Config{}) {
				t.Errorf("config not zero on error: %+v", cfg)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
			var fe *FieldError
			if !errors.As(err, &fe) {
				t.Errorf("no FieldError in %v", err)
			}
			want := max(tt.count, 1)
			if n := len(strings.Split(err.Error(), "\n")); n != want {
				t.Errorf("%d problems, want %d: %v", n, want, err)
			}
		})
	}
}

func TestValidateDirect(t *testing.T) {
	c := Default()
	c.Approval.HoldSeconds = 200
	c.UI.Language = "fr"
	err := c.Validate()
	if err == nil {
		t.Fatal("want error")
	}
	for _, w := range []string{"approval.hold_seconds: 200 (from default)", "at most 140 s", `ui.language: "fr" (from default) is not allowed`} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not contain %q", err, w)
		}
	}
}

// Spec: "Hold window at the limit".
func TestHoldAtLimit(t *testing.T) {
	f := newFixture(t)
	f.writeProject(t, "approval:\n  hold_seconds: 140\n")
	cfg, _ := mustLoad(t, f)
	if cfg.Approval.HoldSeconds != 140 {
		t.Errorf("hold = %d, want 140 unchanged", cfg.Approval.HoldSeconds)
	}
}

// A type error in a lower layer does not matter when a higher one wins.
func TestOnlyWinnerIsDecoded(t *testing.T) {
	f := newFixture(t, ev("PORT=5000"))
	f.writeProject(t, "port: not-a-port\n")
	cfg, _ := mustLoad(t, f)
	if cfg.Port != 5000 {
		t.Errorf("port = %d", cfg.Port)
	}
}

func TestUnknownKeysWarn(t *testing.T) {
	tests := []struct {
		name    string
		project string
		env     []string
		want    []Warning
	}{
		// Spec: "Typo in a key".
		{name: "dotted typo", project: "aproval.hold_seconds: 60\n",
			want: []Warning{{Key: "aproval.hold_seconds", Origin: Origin{Source: SourceProject, Line: 1}, Suggest: "approval.hold_seconds"}}},
		{name: "nested typo", project: "approval:\n  hold_secs: 60\n",
			want: []Warning{{Key: "approval.hold_secs", Origin: Origin{Source: SourceProject, Line: 2}}}},
		{name: "unknown section", project: "telemetry:\n  enabled: true\n  url: x\n",
			want: []Warning{
				{Key: "telemetry.enabled", Origin: Origin{Source: SourceProject, Line: 2}},
				{Key: "telemetry.url", Origin: Origin{Source: SourceProject, Line: 3}},
			}},
		// add-steering-queue task 2.3: the user decided on 2026-12-01
		// that there is no steer.delivery key; the delivery mode is
		// hard-wired direct (internal/steer, ADR-016, ADR-050), so the
		// name warns as unknown and cannot select relay.
		{name: "steer.delivery is not a key", project: "steer:\n  delivery: relay\n",
			want: []Warning{{Key: "steer.delivery", Origin: Origin{Source: SourceProject, Line: 2}}}},
		{name: "unknown key with null value", project: "colour:\n",
			want: []Warning{{Key: "colour", Origin: Origin{Source: SourceProject, Line: 1}}}},
		{name: "unknown env", env: []string{ev("PROT=1"), ev("NOTHING_LIKE_IT=1")},
			want: []Warning{
				{Key: ev("PROT"), Origin: Origin{Source: SourceEnv, Name: ev("PROT")}, Suggest: ev("PORT")},
				{Key: ev("NOTHING_LIKE_IT"), Origin: Origin{Source: SourceEnv, Name: ev("NOTHING_LIKE_IT")}},
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, tt.env...)
			if tt.project != "" {
				f.writeProject(t, tt.project)
			}
			cfg, warns := mustLoad(t, f)
			if !reflect.DeepEqual(cfg, Default()) {
				t.Errorf("config %+v, want defaults", cfg)
			}
			for i := range tt.want {
				if tt.want[i].Origin.Source == SourceProject {
					tt.want[i].Origin.Name = ProjectFile(f.dir)
				}
			}
			if !reflect.DeepEqual(warns, tt.want) {
				t.Errorf("warnings\n got %+v\nwant %+v", warns, tt.want)
			}
		})
	}
}

// TestReservedEnvIgnored: the forwarder's and launchers' own SPECWAVE_*
// variables are not configuration keys and must not warn, because any
// warning makes the forwarder drop a configured approval.hold_seconds.
func TestReservedEnvIgnored(t *testing.T) {
	want := []string{ev("DEBUG"), ev("LAUNCHER_PROBE"), ev("RELEASE_BASE_URL")}
	if got := ReservedEnv(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ReservedEnv() = %v, want %v", got, want)
	}
	env := []string{ev("APPROVAL_HOLD_SECONDS=90")}
	for _, name := range want {
		env = append(env, name+"=1")
	}
	f := newFixture(t, env...)
	f.writeProject(t, "port: 5000\n")
	cfg, warns := mustLoad(t, f)
	if len(warns) != 0 {
		t.Errorf("warnings %v, want none for reserved variables", warns)
	}
	if cfg.Approval.HoldSeconds != 90 || cfg.Port != 5000 {
		t.Errorf("hold %d port %d, want 90 and 5000", cfg.Approval.HoldSeconds, cfg.Port)
	}

	// Only the exact names are reserved; a near miss still warns.
	f = newFixture(t, ev("DEBUGG=1"))
	if _, warns := mustLoad(t, f); len(warns) != 1 || warns[0].Key != ev("DEBUGG") {
		t.Errorf("warnings %v, want one for %s", warns, ev("DEBUGG"))
	}

	// A reserved name can never shadow a configuration key.
	for _, k := range Keys() {
		if reservedEnv[EnvName(k)] {
			t.Errorf("key %s maps to reserved variable %s", k, EnvName(k))
		}
	}

	// docs/CONFIG.md lists every reserved name.
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "CONFIG.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range want {
		if !strings.Contains(string(doc), "`"+name+"`") {
			t.Errorf("docs/CONFIG.md does not list %s", name)
		}
	}
}

func TestWarningString(t *testing.T) {
	w := Warning{Key: "aproval.hold_seconds", Origin: Origin{Source: SourceProject, Name: "/p/c.yaml", Line: 1}, Suggest: "approval.hold_seconds"}
	want := `unknown key "aproval.hold_seconds" in project file /p/c.yaml, line 1 is ignored; did you mean "approval.hold_seconds"?`
	if w.String() != want {
		t.Errorf("got %q", w.String())
	}
	w.Suggest = ""
	if strings.Contains(w.String(), "did you mean") {
		t.Errorf("got %q", w.String())
	}
}

func TestFileShapes(t *testing.T) {
	tests := []struct {
		name    string
		content string
		check   func(Config) bool
		wantErr string
	}{
		{name: "empty file", content: "", check: func(c Config) bool { return reflect.DeepEqual(c, Default()) }},
		{name: "comments only", content: "# nothing\n", check: func(c Config) bool { return reflect.DeepEqual(c, Default()) }},
		{name: "explicit null document", content: "~\n", check: func(c Config) bool { return reflect.DeepEqual(c, Default()) }},
		{name: "null value is unset", content: "port:\napproval:\n", check: func(c Config) bool { return c.Port == 4777 }},
		{name: "scalar alias", content: "ui:\n  language: &l id\nexport:\n  redact: false\n",
			check: func(c Config) bool { return c.UI.Language == "id" && !c.Export.Redact }},
		{name: "alias reuse", content: "openspec:\n  poll_seconds: &n 7\ninteraction:\n  pause_max_seconds: *n\n",
			check: func(c Config) bool { return c.Interaction.PauseMaxSeconds == 7 }},
		{name: "full example", content: strings.Join([]string{
			"port: 4800", "open_browser: false", "approval:", "  hold_seconds: 90", "interaction:", "  steer: true",
			"  pause_max_seconds: 300", "openspec:", "  poll_seconds: 10", "store:", "  dir: ./data", "  capture_content: false",
			"  keep: true", "export:", "  redact: false", "ui:", "  language: id", ""}, "\n"),
			check: func(c Config) bool {
				return c.Port == 4800 && !c.OpenBrowser && c.Approval.HoldSeconds == 90 && c.Interaction.Steer &&
					c.Interaction.PauseMaxSeconds == 300 && c.OpenSpec.PollSeconds == 10 && c.Store.Dir == "./data" &&
					!c.Store.CaptureContent && c.Store.Keep && !c.Export.Redact && c.UI.Language == "id"
			}},
		{name: "not YAML", content: "port: [\n", wantErr: "parse project file"},
		{name: "top level list", content: "- port\n", wantErr: "top level must be a mapping"},
		{name: "top level scalar", content: "hello\n", wantErr: "top level must be a mapping"},
		{name: "duplicate via dotted and nested", content: "approval.hold_seconds: 60\napproval:\n  hold_seconds: 70\n",
			wantErr: "approval.hold_seconds is already set on line 1"},
		{name: "duplicate plain key", content: "port: 1\nport: 2\n", wantErr: "already set"},
		{name: "section as a value", content: "approval: 60\n", wantErr: "approval must be a mapping of its keys, e.g. approval.hold_seconds"},
		{name: "alias of a mapping", content: "base: &b\n  steer: true\ninteraction: *b\n", wantErr: "only aliases of plain values"},
		{name: "complex key", content: "? [a, b]\n: 1\n", wantErr: "keys must be plain names"},
		{name: "too large", content: "# " + strings.Repeat("x", maxFileSize) + "\n", wantErr: "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.writeProject(t, tt.content)
			cfg, _, err := f.load()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				if !strings.Contains(err.Error(), ProjectFile(f.dir)) {
					t.Errorf("error does not name the file: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !tt.check(cfg) {
				t.Errorf("config %+v", cfg)
			}
		})
	}
}

func TestUnreadableFiles(t *testing.T) {
	t.Run("directory in place of the file", func(t *testing.T) {
		f := newFixture(t)
		if err := os.MkdirAll(ProjectFile(f.dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.load(); err == nil || !strings.Contains(err.Error(), "read project file") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("no read permission", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("permission bits not enforced")
		}
		f := newFixture(t)
		f.writeUser(t, "port: 1\n")
		if err := os.Chmod(f.userPath(), 0); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.load(); err == nil || !strings.Contains(err.Error(), "read user file "+f.userPath()) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("errors from both files are reported", func(t *testing.T) {
		f := newFixture(t)
		f.writeUser(t, "[\n")
		f.writeProject(t, "- x\n")
		_, _, err := f.load()
		if err == nil || !strings.Contains(err.Error(), "user file") || !strings.Contains(err.Error(), "project file") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestEmptyEnvIsUnset(t *testing.T) {
	f := newFixture(t, ev("PORT=5000"), ev("PORT="))
	f.writeProject(t, "port: 4000\n")
	cfg, _ := mustLoad(t, f)
	if cfg.Port != 4000 {
		t.Errorf("port = %d, want the project file's 4000", cfg.Port)
	}
}

func TestFlagForUnknownKey(t *testing.T) {
	_, _, err := Load(Options{Flags: []Flag{{Key: "nope", Name: "--nope", Value: "1"}}})
	if err == nil || !strings.Contains(err.Error(), `--nope maps to unknown configuration key "nope"`) {
		t.Errorf("err = %v", err)
	}
}

func TestUserFile(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
		want    string
	}{
		{"xdg wins", []string{"HOME=/h", "XDG_CONFIG_HOME=/x"}, filepath.Join("/x", brand.Name, "config.yaml")},
		{"relative xdg ignored", []string{"HOME=/h", "XDG_CONFIG_HOME=rel"}, filepath.Join("/h", ".config", brand.Name, "config.yaml")},
		{"home only", []string{"HOME=/h"}, filepath.Join("/h", ".config", brand.Name, "config.yaml")},
		{"last value wins", []string{"HOME=/a", "HOME=/h"}, filepath.Join("/h", ".config", brand.Name, "config.yaml")},
		{"nothing", nil, ""},
	}
	if runtime.GOOS == "windows" {
		tests = append(tests, struct {
			name    string
			environ []string
			want    string
		}{"userprofile", []string{`USERPROFILE=C:\u`}, filepath.Join(`C:\u`, ".config", brand.Name, "config.yaml")})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.HasPrefix(tt.name, "xdg") {
				t.Skip("POSIX absolute path")
			}
			if got := UserFile(tt.environ); got != tt.want {
				t.Errorf("UserFile = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOrigin(t *testing.T) {
	tests := []struct {
		o    Origin
		want string
	}{
		{Origin{Source: SourceDefault}, "default"},
		{Origin{}, "default"},
		{Origin{Source: SourceUser, Name: "/u.yaml"}, "user file /u.yaml"},
		{Origin{Source: SourceProject, Name: "/p.yaml", Line: 4}, "project file /p.yaml, line 4"},
		{Origin{Source: SourceEnv, Name: ev("PORT")}, "environment variable " + ev("PORT")},
		{Origin{Source: SourceFlag, Name: "--port"}, "flag --port"},
	}
	for _, tt := range tests {
		if got := tt.o.String(); got != tt.want {
			t.Errorf("%+v.String() = %q, want %q", tt.o, got, tt.want)
		}
	}
	if _, ok := Default().Origin("no.such.key"); ok {
		t.Error("unknown key reported as known")
	}
}

func TestKeysAndEnvNames(t *testing.T) {
	want := []string{"port", "open_browser", "approval.hold_seconds", "interaction.steer", "interaction.pause_max_seconds",
		"openspec.poll_seconds", "store.dir", "store.capture_content", "store.keep", "export.redact", "ui.language"}
	if got := Keys(); !reflect.DeepEqual(got, want) {
		t.Errorf("Keys() = %v", got)
	}
	if got := EnvName(KeyStoreCaptureContent); got != ev("STORE_CAPTURE_CONTENT") {
		t.Errorf("EnvName = %s", got)
	}
	if got := EnvName(KeyOpenBrowser); got != ev("OPEN_BROWSER") {
		t.Errorf("EnvName = %s", got)
	}
}

func TestEditDistance(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"", "", 0}, {"abc", "", 3}, {"", "ab", 2}, {"port", "prot", 2}, {"aproval", "approval", 1}, {"kitten", "sitting", 3},
	}
	for _, tt := range tests {
		if got := editDistance(tt.a, tt.b); got != tt.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
