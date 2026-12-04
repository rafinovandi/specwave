package releasecheck

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The sharded browser checks of ci.yml (change speed-up-browser-checks;
// release-artifacts: "UI checks gate the release", "Browser checks run as
// shards behind one check", "Chromium is cached by Playwright version",
// "Failure reports are uploaded per shard"). The aggregate is the one place a
// failed shard could read as a pass, so its wiring is checked field by field.

var e2eParts = []string{"e2e-changes", "e2e-plan", "e2e-build", "e2e-shard", "e2e-coverage"}

func jobNeeds(job map[string]any) []string {
	var out []string
	switch v := job["needs"].(type) {
	case string:
		out = []string{v}
	case []any:
		for _, e := range v {
			s, _ := e.(string)
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func stepEnv(st map[string]any) map[string]any {
	env, _ := st["env"].(map[string]any)
	return env
}

func stepWith(st map[string]any) map[string]any {
	with, _ := st["with"].(map[string]any)
	return with
}

func stepUses(st map[string]any) string {
	u, _ := st["uses"].(string)
	return u
}

// findStep returns the first step whose run block contains text, or nil.
func findStep(steps []map[string]any, text string) map[string]any {
	for _, st := range steps {
		if strings.Contains(stepRun(st), text) {
			return st
		}
	}
	return nil
}

func TestBrowserChecksWorkflow(t *testing.T) {
	jobs := ciJobs(t)
	steps := map[string][]map[string]any{}
	for key, job := range jobs {
		steps[key] = jobSteps(t, key, job)
	}
	need := func(key string) map[string]any {
		t.Helper()
		job, ok := jobs[key]
		if !ok {
			t.Fatalf("ci.yml: no job %s", key)
		}
		return job
	}

	// Exactly one job reports as "browser checks": the aggregate.
	var named []string
	for key, job := range jobs {
		if job["name"] == "browser checks" {
			named = append(named, key)
		}
	}
	if !slices.Equal(named, []string{"e2e"}) {
		t.Errorf("jobs named \"browser checks\" = %v, want exactly [e2e] (the merge script and release.yml wait for that name)", named)
	}

	// The aggregate: always reports, needs every part, and passes the five
	// results and the filter output to scripts/e2e-gate.sh by name.
	agg := need("e2e")
	if got, _ := agg["if"].(string); stripExpr(got) != "always()" {
		t.Errorf("job e2e: if = %q, want always() (a failed part must not skip the check)", got)
	}
	wantNeeds := slices.Clone(e2eParts)
	sort.Strings(wantNeeds)
	if got := jobNeeds(agg); !slices.Equal(got, wantNeeds) {
		t.Errorf("job e2e: needs = %v, want exactly %v", got, wantNeeds)
	}
	if gate := findStep(steps["e2e"], "scripts/e2e-gate.sh"); gate == nil {
		t.Error("job e2e: no step runs scripts/e2e-gate.sh")
	} else {
		env := stepEnv(gate)
		want := map[string]string{
			"E2E_RUN":      "${{ needs.e2e-changes.outputs.run }}",
			"E2E_CHANGES":  "${{ needs.e2e-changes.result }}",
			"E2E_PLAN":     "${{ needs.e2e-plan.result }}",
			"E2E_BUILD":    "${{ needs.e2e-build.result }}",
			"E2E_SHARD":    "${{ needs.e2e-shard.result }}",
			"E2E_COVERAGE": "${{ needs.e2e-coverage.result }}",
		}
		for k, v := range want {
			if env[k] != v {
				t.Errorf("job e2e: gate env %s = %v, want %s", k, env[k], v)
			}
		}
		if len(env) != len(want) {
			t.Errorf("job e2e: gate env has %d values, want %d", len(env), len(want))
		}
	}

	// The filter always runs and has the pull request's merge commit and
	// both parents.
	ch := need("e2e-changes")
	if _, ok := ch["if"]; ok {
		t.Error("job e2e-changes: has an if, want it to always run")
	}
	if len(jobNeeds(ch)) != 0 {
		t.Errorf("job e2e-changes: needs %v, want none", jobNeeds(ch))
	}
	if out := asMap(t, ch["outputs"], "e2e-changes outputs"); out["run"] != "${{ steps.filter.outputs.run }}" {
		t.Errorf("job e2e-changes: outputs.run = %v, want ${{ steps.filter.outputs.run }}", out["run"])
	}
	depth := false
	for _, st := range steps["e2e-changes"] {
		if strings.HasPrefix(stepUses(st), "actions/checkout@") && stepWith(st)["fetch-depth"] == 2 {
			depth = true
		}
	}
	if !depth {
		t.Error("job e2e-changes: checkout without fetch-depth: 2 (git diff HEAD^1 HEAD needs both parents)")
	}
	if f := findStep(steps["e2e-changes"], "scripts/e2e-paths.sh"); f == nil {
		t.Error("job e2e-changes: no step runs scripts/e2e-paths.sh")
	} else if f["id"] != "filter" || stepEnv(f)["EVENT_NAME"] != "${{ github.event_name }}" {
		t.Errorf("job e2e-changes: filter step id = %v, EVENT_NAME = %v; want filter and ${{ github.event_name }}", f["id"], stepEnv(f)["EVENT_NAME"])
	}

	// Plan and build run only when the filter says so; coverage and the
	// shards follow them.
	for _, key := range []string{"e2e-plan", "e2e-build"} {
		job := need(key)
		if got, _ := job["if"].(string); stripExpr(got) != "needs.e2e-changes.outputs.run == 'true'" {
			t.Errorf("job %s: if = %q, want needs.e2e-changes.outputs.run == 'true'", key, got)
		}
		if got := jobNeeds(job); !slices.Equal(got, []string{"e2e-changes"}) {
			t.Errorf("job %s: needs = %v, want [e2e-changes]", key, got)
		}
	}
	if got := jobNeeds(need("e2e-coverage")); !slices.Equal(got, []string{"e2e-plan"}) {
		t.Errorf("job e2e-coverage: needs = %v, want [e2e-plan]", got)
	}
	if findStep(steps["e2e-coverage"], "web/scripts/e2e-shard.mjs coverage") == nil {
		t.Error("job e2e-coverage: no step runs web/scripts/e2e-shard.mjs coverage")
	}

	// One shard count, in the plan job.
	plan := need("e2e-plan")
	if env, _ := plan["env"].(map[string]any); env == nil {
		t.Error("job e2e-plan: no env with E2E_SHARDS")
	} else if n, ok := env["E2E_SHARDS"].(int); !ok || n < 1 {
		t.Errorf("job e2e-plan: E2E_SHARDS = %v, want a positive number", env["E2E_SHARDS"])
	}
	if findStep(steps["e2e-plan"], `web/scripts/e2e-shard.mjs plan --shards "$E2E_SHARDS"`) == nil {
		t.Error(`job e2e-plan: no step runs web/scripts/e2e-shard.mjs plan --shards "$E2E_SHARDS"`)
	}

	// The shards: every one runs to the end, from the plan's list, against
	// the shared binary, and uploads under its own name.
	shard := need("e2e-shard")
	if got := jobNeeds(shard); !slices.Equal(got, []string{"e2e-build", "e2e-plan"}) {
		t.Errorf("job e2e-shard: needs = %v, want [e2e-build e2e-plan]", got)
	}
	if _, ok := shard["if"]; ok {
		t.Error("job e2e-shard: has an if; it runs whenever plan and build succeeded")
	}
	strategy := asMap(t, shard["strategy"], "e2e-shard strategy")
	if ff, ok := strategy["fail-fast"].(bool); !ok || ff {
		t.Errorf("job e2e-shard: fail-fast = %v, want false (every shard reports)", strategy["fail-fast"])
	}
	matrix := asMap(t, strategy["matrix"], "e2e-shard matrix")
	if matrix["shard"] != "${{ fromJSON(needs.e2e-plan.outputs.shards) }}" || len(matrix) != 1 {
		t.Errorf("job e2e-shard: matrix = %v, want only shard: ${{ fromJSON(needs.e2e-plan.outputs.shards) }}", matrix)
	}
	if r := findStep(steps["e2e-shard"], "web/scripts/e2e-shard.mjs run"); r == nil {
		t.Error("job e2e-shard: no step runs web/scripts/e2e-shard.mjs run")
	} else if env := stepEnv(r); env["SW_E2E_SKIP_BUILD"] != "1" || env["SHARD"] != "${{ matrix.shard }}" || env["PLAN"] != "${{ needs.e2e-plan.outputs.plan }}" {
		t.Errorf("job e2e-shard: run step env = %v, want SW_E2E_SKIP_BUILD '1', SHARD from matrix.shard, PLAN from the plan output", env)
	}
	var reports, timings string
	downloaded := false
	for _, st := range steps["e2e-shard"] {
		u := stepUses(st)
		name, _ := stepWith(st)["name"].(string)
		cond, _ := st["if"].(string)
		switch {
		case strings.HasPrefix(u, "actions/upload-artifact@") && stripExpr(cond) == "failure()":
			reports = name
		case strings.HasPrefix(u, "actions/upload-artifact@") && stripExpr(cond) == "always()":
			timings = name
		case strings.HasPrefix(u, "actions/download-artifact@") && name == "e2e-binary":
			downloaded = true
		}
	}
	if reports != "e2e-reports-shard-${{ matrix.shard }}" {
		t.Errorf("job e2e-shard: failure report artifact %q, want e2e-reports-shard-${{ matrix.shard }}", reports)
	}
	if timings != "e2e-timings-${{ matrix.shard }}" {
		t.Errorf("job e2e-shard: timings artifact %q, want e2e-timings-${{ matrix.shard }}", timings)
	}
	if !downloaded {
		t.Error("job e2e-shard: does not download the e2e-binary artifact")
	}
	if findStep(steps["e2e-shard"], "chmod +x dist/") == nil {
		t.Error("job e2e-shard: no chmod +x dist/* after the download (artifacts lose the mode)")
	}

	// The build uploads the binary the shards download.
	uploaded := false
	for _, st := range steps["e2e-build"] {
		w := stepWith(st)
		if strings.HasPrefix(stepUses(st), "actions/upload-artifact@") && w["name"] == "e2e-binary" &&
			w["if-no-files-found"] == "error" && w["retention-days"] == 1 {
			uploaded = true
		}
	}
	if !uploaded {
		t.Error("job e2e-build: no upload of e2e-binary with if-no-files-found: error and retention-days: 1")
	}
	if findStep(steps["e2e-build"], "make build") == nil {
		t.Error("job e2e-build: no make build")
	}

	// Chromium cache: one writer (the build job, actions/cache), the shards
	// only restore, both on the Playwright-version key.
	const cacheDir = "~/.cache/ms-playwright"
	var writers []string
	for key, ss := range steps {
		for _, st := range ss {
			if strings.HasPrefix(stepUses(st), "actions/cache@") {
				writers = append(writers, key)
			}
		}
	}
	if !slices.Equal(writers, []string{"e2e-build"}) {
		t.Errorf("jobs using actions/cache (restore and save) = %v, want only e2e-build", writers)
	}
	for _, c := range []struct{ job, uses, key string }{
		{"e2e-build", "actions/cache@", "${{ steps.playwright.outputs.key }}"},
		{"e2e-shard", "actions/cache/restore@", "${{ needs.e2e-build.outputs.chromium-key }}"},
	} {
		found := false
		for _, st := range steps[c.job] {
			if strings.HasPrefix(stepUses(st), c.uses) {
				found = true
				if w := stepWith(st); w["path"] != cacheDir || w["key"] != c.key {
					t.Errorf("job %s: %s with %v, want path %s and key %s", c.job, c.uses, w, cacheDir, c.key)
				}
			}
		}
		if !found {
			t.Errorf("job %s: no %s step", c.job, strings.TrimSuffix(c.uses, "@"))
		}
	}
	if out, _ := need("e2e-build")["outputs"].(map[string]any); out["chromium-key"] != "${{ steps.playwright.outputs.key }}" {
		t.Errorf("job e2e-build: outputs.chromium-key = %v, want ${{ steps.playwright.outputs.key }}", out["chromium-key"])
	}
	if v := findStep(steps["e2e-build"], "playwright --version"); v == nil || v["id"] != "playwright" {
		t.Error("job e2e-build: no step with id playwright that reads playwright --version for the cache key")
	}

	// Pins and permissions: every action of these jobs by full commit SHA;
	// nothing beyond the workflow's contents: read.
	for _, key := range append(slices.Clone(e2eParts), "e2e") {
		for i, st := range steps[key] {
			if u := stepUses(st); u != "" && !strings.HasPrefix(u, "./") && !pinnedRef.MatchString(u) {
				t.Errorf("job %s step %d: %s is not pinned to a full commit SHA", key, i, u)
			}
		}
	}
	ci := yamlMap(t, ".github/workflows/ci.yml")
	if p := asMap(t, ci["permissions"], "ci.yml permissions"); len(p) != 1 || p["contents"] != "read" {
		t.Errorf("ci.yml permissions = %v, want contents: read only", p)
	}
	for key, job := range jobs {
		if p, ok := job["permissions"]; ok {
			if m, _ := p.(map[string]any); len(m) != 1 || m["contents"] != "read" {
				t.Errorf("job %s: permissions = %v, want none beyond contents: read", key, p)
			}
		}
	}

	// The old serial loop is gone, and nothing names port 4777.
	for key := range jobs {
		for i, st := range steps[key] {
			run := stepRun(st)
			if strings.Contains(run, "playwright test") {
				t.Errorf("job %s step %d runs playwright test directly; the shards run it through web/scripts/e2e-shard.mjs", key, i)
			}
			if strings.Contains(run, "4777") || strings.Contains(fmt.Sprint(stepEnv(st)), "4777") {
				t.Errorf("job %s step %d names port 4777", key, i)
			}
		}
	}
}
