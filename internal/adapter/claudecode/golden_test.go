package claudecode

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// update rewrites the golden files: go test ./internal/adapter/claudecode -run Golden -update
var update = flag.Bool("update", false, "rewrite golden files under testdata/hooks/claude-code/<version>/golden")

// golden is the expected output for one fixture, with capture on and off.
type golden struct {
	CaptureOn  []event.Event `json:"capture_on"`
	CaptureOff []event.Event `json:"capture_off"`
}

// TestGolden normalizes every recorded fixture with capture on and off and
// compares the events, as parsed JSON, to <version>/golden/<name>.golden.json.
func TestGolden(t *testing.T) {
	for _, f := range versionFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			got := golden{
				CaptureOn:  mustNormalize(t, newTest(true), f.data, metaFor(f)),
				CaptureOff: mustNormalize(t, newTest(false), f.data, metaFor(f)),
			}
			gotJSON, err := json.MarshalIndent(got, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			version, file, _ := strings.Cut(f.name, "/")
			if got.CaptureOn[0].HarnessVersion != version {
				t.Errorf("harness_version %q, want the directory version %q", got.CaptureOn[0].HarnessVersion, version)
			}
			path := filepath.Join(hooksRoot, version, "golden", strings.TrimSuffix(file, ".json")+".golden.json")
			if *update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(gotJSON, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			var g, w any
			if err := json.Unmarshal(gotJSON, &g); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(want, &w); err != nil {
				t.Fatalf("golden %s: %v", path, err)
			}
			if !reflect.DeepEqual(g, w) {
				t.Errorf("output differs from %s (rerun with -update after checking the change)\ngot:\n%s", path, gotJSON)
			}
		})
	}
}

// TestGoldenFilesHaveFixtures catches a golden left behind by a renamed or
// deleted fixture.
func TestGoldenFilesHaveFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(hooksRoot, "*", "golden", "*.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		src := filepath.Join(filepath.Dir(filepath.Dir(p)), strings.TrimSuffix(filepath.Base(p), ".golden.json")+".json")
		if _, err := os.Stat(src); err != nil {
			t.Errorf("golden %s has no fixture %s", p, src)
		}
	}
}

// TestFixturesCoverFR10 is task 2.2: every version directory has one
// recorded fixture per FR-10 event, and every fixture is anonymised.
func TestFixturesCoverFR10(t *testing.T) {
	seen := map[string]map[string]bool{}
	for _, f := range versionFixtures(t) {
		version, _, _ := strings.Cut(f.name, "/")
		if seen[version] == nil {
			seen[version] = map[string]bool{}
		}
		seen[version][HookEventName(f.data)] = true
		for _, bad := range [][]byte{[]byte("/Users/"), []byte("/home/"), []byte("sk-ant-"), []byte("/private/var/"), []byte("/private/tmp/")} {
			if bytes.Contains(f.data, bad) {
				t.Errorf("%s: contains %q; anonymise it (testdata/hooks/README.md)", f.name, bad)
			}
		}
	}
	for version, events := range seen {
		if _, ok := parseVersion(version); !ok {
			t.Errorf("fixture directory %q is not a Claude Code version", version)
		}
		for _, e := range fr10Events {
			if !events[e] {
				t.Errorf("%s: no recorded fixture for FR-10 event %s", version, e)
			}
		}
	}
}
