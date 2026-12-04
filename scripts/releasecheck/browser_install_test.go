package releasecheck

import (
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The Chromium install of the browser checks is time-boxed (change
// harden-ci-timing-flakes; FR-84, TRD §11, NFR-12): a slow apt mirror once ate
// 27 of the job's 60 minutes. Every job that runs `playwright install` must
// let apt retry downloads, then run the install as a first attempt that has a
// short time box and may fail, then a second attempt with its own time box
// that runs only when the first did not succeed and fails the job when it
// fails. The `browser checks` job must be one of them. When the job is split
// into shards, each shard is checked the same way.

const (
	maxAttempt1Minutes = 10
	maxAttempt2Minutes = 15
)

func TestBrowserChecksInstallBounded(t *testing.T) {
	var ci map[string]any
	if err := yaml.Unmarshal(readFile(t, ".github/workflows/ci.yml"), &ci); err != nil {
		t.Fatalf("ci.yml: %v", err)
	}
	jobs := asMap(t, ci["jobs"], "ci.yml jobs")
	browser := 0
	for key, v := range jobs {
		job := asMap(t, v, "ci.yml jobs."+key)
		name, _ := job["name"].(string)
		if strings.HasPrefix(name, "browser checks") {
			browser++
		}
		var steps []map[string]any
		if raw, ok := job["steps"]; ok {
			for i, st := range asList(t, raw, "ci.yml jobs."+key+".steps") {
				steps = append(steps, asMap(t, st, fmt.Sprintf("ci.yml jobs.%s.steps[%d]", key, i)))
			}
		}
		installs := 0
		for _, st := range steps {
			if runsPlaywrightInstall(st) {
				installs++
			}
		}
		if installs == 0 {
			if strings.HasPrefix(name, "browser checks") {
				t.Errorf("ci.yml job %s (%s): no step runs playwright install", key, name)
			}
			continue
		}
		for _, msg := range checkBoundedInstall(steps) {
			t.Errorf("ci.yml job %s (%s): %s", key, name, msg)
		}
	}
	if browser == 0 {
		t.Error("ci.yml: no job named \"browser checks\"")
	}
}

// TestBrowserInstallDetector feeds checkBoundedInstall the shapes a workflow
// edit could take, so the check above cannot pass by accident.
func TestBrowserInstallDetector(t *testing.T) {
	const good = `
- name: Install web dependencies
  run: pnpm --dir web install --frozen-lockfile
- name: Let apt retry downloads
  run: echo 'Acquire::Retries "3";' | sudo tee /etc/apt/apt.conf.d/80-specwave-ci
- name: Install Chromium for Playwright (attempt 1)
  id: chromium1
  timeout-minutes: 8
  continue-on-error: true
  run: pnpm --dir web exec playwright install --with-deps chromium
- name: Install Chromium for Playwright (attempt 2)
  if: steps.chromium1.outcome != 'success'
  timeout-minutes: 12
  run: pnpm --dir web exec playwright install --with-deps chromium
- name: Build static binary
  run: make build
`
	cases := []struct {
		name, old, new, want string
	}{
		{"good", "", "", ""},
		{"if wrapped in an expression", "if: steps.chromium1.outcome != 'success'", "if: ${{ steps.chromium1.outcome != 'success' }}", ""},
		{"no if on attempt 2", "  if: steps.chromium1.outcome != 'success'\n", "", `step "Install Chromium for Playwright (attempt 2)": if = "", want "steps.chromium1.outcome != 'success'"`},
		{"if on another step", "steps.chromium1.outcome", "steps.other.outcome", `step "Install Chromium for Playwright (attempt 2)": if = "steps.other.outcome != 'success'", want "steps.chromium1.outcome != 'success'"`},
		{"attempt 2 may fail", "  timeout-minutes: 12\n", "  timeout-minutes: 12\n  continue-on-error: true\n", `step "Install Chromium for Playwright (attempt 2)": continue-on-error is set, want none (the last attempt fails the job)`},
		{"attempt 1 cannot fail", "  continue-on-error: true\n", "", `step "Install Chromium for Playwright (attempt 1)": continue-on-error = <nil>, want true`},
		{"attempt 1 no time box", "  timeout-minutes: 8\n", "", `step "Install Chromium for Playwright (attempt 1)": timeout-minutes = <nil>, want 1 to 10`},
		{"attempt 2 no time box", "  timeout-minutes: 12\n", "", `step "Install Chromium for Playwright (attempt 2)": timeout-minutes = <nil>, want 1 to 15`},
		{"attempt 1 too long", "timeout-minutes: 8", "timeout-minutes: 30", `step "Install Chromium for Playwright (attempt 1)": timeout-minutes = 30, want 1 to 10`},
		{"attempt 2 too long", "timeout-minutes: 12", "timeout-minutes: 45", `step "Install Chromium for Playwright (attempt 2)": timeout-minutes = 45, want 1 to 15`},
		{"attempt 1 no id", "  id: chromium1\n", "", `step "Install Chromium for Playwright (attempt 1)": id = "", want "chromium1"`},
		{"no apt retries", "- name: Let apt retry downloads\n  run: echo 'Acquire::Retries \"3\";' | sudo tee /etc/apt/apt.conf.d/80-specwave-ci\n", "", "no step before attempt 1 writes Acquire::Retries to /etc/apt/apt.conf.d"},
		{"one attempt only", "- name: Install Chromium for Playwright (attempt 2)\n  if: steps.chromium1.outcome != 'success'\n  timeout-minutes: 12\n  run: pnpm --dir web exec playwright install --with-deps chromium\n", "", "1 steps run playwright install, want exactly 2 (attempt 1 and attempt 2)"},
		{"different command", "  timeout-minutes: 12\n  run: pnpm --dir web exec playwright install --with-deps chromium", "  timeout-minutes: 12\n  run: pnpm --dir web exec playwright install chromium", `attempt 2 runs "pnpm --dir web exec playwright install chromium", want the same command as attempt 1 ("pnpm --dir web exec playwright install --with-deps chromium")`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := good
			if tc.old != "" {
				if !strings.Contains(src, tc.old) {
					t.Fatalf("fixture lacks %q", tc.old)
				}
				src = strings.Replace(src, tc.old, tc.new, 1)
			}
			var raw []map[string]any
			if err := yaml.Unmarshal([]byte(src), &raw); err != nil {
				t.Fatal(err)
			}
			got := strings.Join(checkBoundedInstall(raw), "\n")
			if tc.want == "" {
				if got != "" {
					t.Errorf("want no finding, got:\n%s", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("want a finding containing\n  %s\ngot:\n%s", tc.want, got)
			}
		})
	}
}

func stepRun(st map[string]any) string {
	run, _ := st["run"].(string)
	return run
}

func stepName(st map[string]any) string {
	if n, ok := st["name"].(string); ok && n != "" {
		return n
	}
	return stepRun(st)
}

func runsPlaywrightInstall(st map[string]any) bool {
	for _, line := range strings.Split(stepRun(st), "\n") {
		f := strings.Fields(line)
		for i := 0; i+1 < len(f); i++ {
			if f[i] == "playwright" && f[i+1] == "install" {
				return true
			}
		}
	}
	return false
}

// stripExpr removes an optional `${{ … }}` around a step condition.
func stripExpr(s string) string {
	s = strings.TrimSpace(s)
	if inner, ok := strings.CutPrefix(s, "${{"); ok {
		if inner, ok = strings.CutSuffix(inner, "}}"); ok {
			return strings.TrimSpace(inner)
		}
	}
	return s
}

// checkBoundedInstall returns one message per rule the steps of one job break.
func checkBoundedInstall(steps []map[string]any) []string {
	var msgs []string
	var idx []int
	for i, st := range steps {
		if runsPlaywrightInstall(st) {
			idx = append(idx, i)
		}
	}
	if len(idx) != 2 {
		return []string{fmt.Sprintf("%d steps run playwright install, want exactly 2 (attempt 1 and attempt 2)", len(idx))}
	}
	a1, a2 := steps[idx[0]], steps[idx[1]]
	n1, n2 := stepName(a1), stepName(a2)

	apt := false
	for _, st := range steps[:idx[0]] {
		run := stepRun(st)
		if strings.Contains(run, "Acquire::Retries") && strings.Contains(run, "/etc/apt/apt.conf.d/") {
			apt = true
		}
	}
	if !apt {
		msgs = append(msgs, "no step before attempt 1 writes Acquire::Retries to /etc/apt/apt.conf.d")
	}

	minutes := func(st map[string]any, name string, limit int) {
		v, ok := st["timeout-minutes"].(int)
		if !ok || v < 1 || v > limit {
			msgs = append(msgs, fmt.Sprintf("step %q: timeout-minutes = %v, want 1 to %d", name, st["timeout-minutes"], limit))
		}
	}
	minutes(a1, n1, maxAttempt1Minutes)
	minutes(a2, n2, maxAttempt2Minutes)

	if v, ok := a1["continue-on-error"].(bool); !ok || !v {
		msgs = append(msgs, fmt.Sprintf("step %q: continue-on-error = %v, want true", n1, a1["continue-on-error"]))
	}
	if _, set := a1["if"]; set {
		msgs = append(msgs, fmt.Sprintf("step %q: has an if, want attempt 1 to always run", n1))
	}
	if _, set := a2["continue-on-error"]; set {
		msgs = append(msgs, fmt.Sprintf("step %q: continue-on-error is set, want none (the last attempt fails the job)", n2))
	}

	const id = "chromium1"
	if got, _ := a1["id"].(string); got != id {
		msgs = append(msgs, fmt.Sprintf("step %q: id = %q, want %q", n1, got, id))
	}
	wantIf := "steps." + id + ".outcome != 'success'"
	gotIf, _ := a2["if"].(string)
	if stripExpr(gotIf) != wantIf {
		msgs = append(msgs, fmt.Sprintf("step %q: if = %q, want %q", n2, gotIf, wantIf))
	}

	if r1, r2 := strings.TrimSpace(stepRun(a1)), strings.TrimSpace(stepRun(a2)); r1 != r2 {
		msgs = append(msgs, fmt.Sprintf("attempt 2 runs %q, want the same command as attempt 1 (%q)", r2, r1))
	}
	return msgs
}
