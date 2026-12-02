package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

// skillCommand is one invocation of the binary that the /specwave skill names.
type skillCommand struct {
	cmd   string
	flags []string
}

// skillCommands reads the commands the skill names: every
// "${CLAUDE_PLUGIN_ROOT}/bin/<name>" call up to the end of its shell
// command, and every inline code span that starts with the binary name
// (`specwave doctor`). It also returns the flags written on their own in
// inline code (`--include-content`).
func skillCommands(t *testing.T, text string) (cmds []skillCommand, loose []string) {
	t.Helper()
	launcher := regexp.MustCompile(`"\$\{CLAUDE_PLUGIN_ROOT\}/bin/` + regexp.QuoteMeta(brand.Name) + `" ([^;&|\x60\n]*)`)
	for _, m := range launcher.FindAllStringSubmatch(text, -1) {
		cmds = append(cmds, parseSkillCommand(m[1]))
	}
	span := regexp.MustCompile("\x60([^\x60\n]+)\x60")
	// A command span is the name, a subcommand, then flags and plain values;
	// output quoted from the binary ("specwave dashboard: http://…") is not.
	named := regexp.MustCompile(`^` + regexp.QuoteMeta(brand.Name) + ` [a-z]+( (--?[a-z][a-z-]*(=\S+)?|[A-Za-z0-9._-]+))*$`)
	for _, m := range span.FindAllStringSubmatch(text, -1) {
		s := strings.TrimSpace(m[1])
		switch {
		case named.MatchString(s):
			cmds = append(cmds, parseSkillCommand(strings.TrimPrefix(s, brand.Name+" ")))
		case regexp.MustCompile(`^--?[a-z][a-z-]*$`).MatchString(s):
			loose = append(loose, strings.TrimLeft(s, "-"))
		}
	}
	if len(cmds) == 0 {
		t.Fatal("SKILL.md names no command")
	}
	return cmds, loose
}

func parseSkillCommand(s string) skillCommand {
	f := strings.Fields(s)
	c := skillCommand{cmd: f[0]}
	for _, w := range f[1:] {
		if strings.HasPrefix(w, "-") {
			name, _, _ := strings.Cut(strings.TrimLeft(w, "-"), "=")
			c.flags = append(c.flags, name)
		}
	}
	return c
}

// helpCommands lists the commands of `<name> help`.
func helpCommands(t *testing.T) map[string]bool {
	t.Helper()
	var out, errb bytes.Buffer
	if code := run(context.Background(), env{dir: t.TempDir(), stdout: &out, stderr: &errb}, []string{"help"}); code != exitOK {
		t.Fatalf("help exited %d: %s", code, errb.String())
	}
	cmds := map[string]bool{}
	in := false
	for _, line := range strings.Split(out.String(), "\n") {
		switch {
		case line == "Commands:":
			in = true
		case in && strings.HasPrefix(line, "  "):
			cmds[strings.Fields(line)[0]] = true
		case in && line == "":
			in = false
		}
	}
	if len(cmds) == 0 {
		t.Fatalf("no commands in help output:\n%s", out.String())
	}
	return cmds
}

// helpFlags lists the flags of `<name> <cmd> -h` (flag.PrintDefaults lines).
func helpFlags(t *testing.T, cmd string) map[string]bool {
	t.Helper()
	var out, errb bytes.Buffer
	if code := run(context.Background(), env{dir: t.TempDir(), stdout: &out, stderr: &errb}, []string{cmd, "-h"}); code != exitOK {
		t.Fatalf("%s -h exited %d: %s", cmd, code, errb.String())
	}
	flags := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^  -([a-z][a-z-]*)`).FindAllStringSubmatch(out.String()+errb.String(), -1) {
		flags[m[1]] = true
	}
	return flags
}

// TestSkillNamesOnlyRealCommands checks FR-90…FR-92 at the CLI seam: every
// command and flag the /specwave skill tells the agent to run exists in
// this binary's help, so the skill cannot drift from the CLI
// (add-specwave-skill task 3.1).
func TestSkillNamesOnlyRealCommands(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "skills", brand.Name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	cmds, loose := skillCommands(t, string(b))
	known := helpCommands(t)
	all := map[string]bool{}
	checked := map[string]bool{}
	for _, c := range cmds {
		if !known[c.cmd] {
			t.Errorf("SKILL.md names %q, which is not a command of %s help", brand.Name+" "+c.cmd, brand.Name)
			continue
		}
		flags := helpFlags(t, c.cmd)
		for f := range flags {
			all[f] = true
		}
		for _, f := range c.flags {
			if !flags[f] {
				t.Errorf("SKILL.md passes --%s to %s %s, which has no such flag", f, brand.Name, c.cmd)
			}
			checked[c.cmd+" --"+f] = true
		}
		checked[c.cmd] = true
	}
	for _, f := range loose {
		if !all[f] {
			t.Errorf("SKILL.md names --%s, which no command it runs accepts", f)
		}
		checked["--"+f] = true
	}
	names := make([]string, 0, len(checked))
	for k := range checked {
		names = append(names, k)
	}
	sort.Strings(names)
	t.Logf("checked %d names: %s", len(names), strings.Join(names, ", "))
}

// TestSkillNamesOnlyStatusJSONFields checks the skill's other seam with the
// CLI (FR-90; design: branch on status --json fields, not on text): every
// field Step 1 names for the status object is a key of `status --json`, its
// session, or one of its changes, so a renamed field cannot leave the skill
// describing one the binary no longer prints.
func TestSkillNamesOnlyStatusJSONFields(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "skills", brand.Name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, step1, _ := strings.Cut(string(b), "## Step 1")
	step1, _, _ = strings.Cut(step1, "\n## ")
	keys := map[string]bool{}
	for _, v := range []any{statusReport{}, statusSession{}, statusChange{}} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		for k := range m {
			keys[k] = true
		}
	}
	// A field span is a bare name (`running`) or a key list
	// (`{"id","events"}`, `[{"id","stage","status"}]`).
	span := regexp.MustCompile("\x60(\\[?\\{\"[a-z_]+\"(?:,\"[a-z_]+\")*\\}\\]?|[a-z_]+)\x60")
	word := regexp.MustCompile(`[a-z_]+`)
	var named []string
	for _, m := range span.FindAllStringSubmatch(step1, -1) {
		for _, k := range word.FindAllString(m[1], -1) {
			if k == "null" || k == "true" || k == "false" {
				continue
			}
			named = append(named, k)
			if !keys[k] {
				t.Errorf("SKILL.md Step 1 names the field %q, which %s status --json does not print", k, brand.Name)
			}
		}
	}
	if len(named) < 4 {
		t.Fatalf("SKILL.md Step 1 names %d status fields (%v), want running, url, session, changes and their keys", len(named), named)
	}
	t.Logf("checked %d field names: %s", len(named), strings.Join(named, ", "))
}
