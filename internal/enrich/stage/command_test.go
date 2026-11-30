package stage

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseCommand checks the command -> stage table (FR-21, ARCHITECTURE
// §7.1): spec "Stage progress from openspec commands".
func TestParseCommand(t *testing.T) {
	arch := func(change string) invocation {
		return invocation{sub: "archive", stage: "archive", change: change, exitOnSuccess: true}
	}
	verify := func(change string) invocation { return invocation{sub: "validate", stage: "verify", change: change} }
	tests := []struct {
		name string
		cmd  string
		want []invocation
	}{
		{"validate", "openspec validate add-auth", []invocation{verify("add-auth")}},
		{"validate strict flag", "openspec validate add-auth --strict", []invocation{verify("add-auth")}},
		{"validate flag first", "openspec validate --strict add-auth", []invocation{verify("add-auth")}},
		{"validate no change", "openspec validate", []invocation{verify("")}},
		{"validate all", "openspec validate --all", []invocation{{sub: "validate"}}},
		{"validate specs", "openspec validate --specs --json", []invocation{{sub: "validate"}}},
		{"validate type spec", "openspec validate auth --type spec", []invocation{{sub: "validate"}}},
		{"validate type value flag", "openspec validate --type change add-auth", []invocation{verify("add-auth")}},
		{"archive", "openspec archive add-auth", []invocation{arch("add-auth")}},
		{"archive yes", "openspec archive -y add-auth --skip-specs", []invocation{arch("add-auth")}},
		{"archive bare", "openspec archive", []invocation{arch("")}},
		{"new change", "openspec new change add-auth", []invocation{{sub: "new", stage: "propose", change: "add-auth"}}},
		{"new other", "openspec new thing add-auth", nil},
		{"instructions proposal", "openspec instructions proposal --change add-auth", []invocation{{sub: "instructions", stage: "propose", change: "add-auth"}}},
		{"instructions specs", "openspec instructions specs --change=add-auth --json", []invocation{{sub: "instructions", stage: "specs", change: "add-auth"}}},
		{"instructions design", "openspec instructions design --change add-auth", []invocation{{sub: "instructions", stage: "design", change: "add-auth"}}},
		{"instructions tasks", "openspec instructions tasks --change add-auth", []invocation{{sub: "instructions", stage: "tasks", change: "add-auth"}}},
		{"instructions apply", "openspec instructions apply --change add-auth --json", []invocation{{sub: "instructions", stage: "apply", change: "add-auth"}}},
		{"instructions archive", "openspec instructions archive --change add-auth", []invocation{{sub: "instructions", stage: "archive", change: "add-auth"}}},
		{"instructions custom artifact", "openspec instructions review --change add-auth", []invocation{{sub: "instructions", change: "add-auth"}}},
		{"status change", "openspec status --change add-auth --json", []invocation{{sub: "status", change: "add-auth"}}},
		{"status all", "openspec status --all --json", []invocation{{sub: "status"}}},
		{"list", "openspec list --json", []invocation{{sub: "list"}}},
		{"show", "openspec show add-auth", []invocation{{sub: "show", change: "add-auth"}}},
		{"init ignored", "openspec init --tools claude", nil},
		{"help ignored", "openspec archive --help", nil},
		{"bare openspec", "openspec", nil},
		{"global flag first", "openspec --no-color validate add-auth", []invocation{verify("add-auth")}},
		{"not kebab", "openspec validate Add_Auth", []invocation{verify("")}},
		{"flag looking id", "openspec archive --yes", []invocation{arch("")}},

		// Wrappers and shells.
		{"cd and", "cd repo && openspec validate add-auth --strict", []invocation{verify("add-auth")}},
		{"semicolon", "echo hi; openspec archive add-auth", []invocation{arch("add-auth")}},
		{"or", "openspec validate add-auth || echo failed", []invocation{verify("add-auth")}},
		{"pipeline", "openspec status --change add-auth --json | jq .", []invocation{{sub: "status", change: "add-auth"}}},
		{"pipeline into", "echo go | openspec validate add-auth", []invocation{verify("add-auth")}},
		{"subshell", "(cd repo && openspec archive add-auth)", []invocation{arch("add-auth")}},
		{"command substitution", "x=$(openspec validate add-auth)", []invocation{verify("add-auth")}},
		{"newline", "cd repo\nopenspec validate add-auth\nls", []invocation{verify("add-auth")}},
		{"background", "openspec validate add-auth &", []invocation{verify("add-auth")}},
		{"redirect", "openspec validate add-auth > out.txt 2>&1", []invocation{verify("add-auth")}},
		{"two invocations", "openspec validate add-auth && openspec archive add-auth", []invocation{verify("add-auth"), arch("add-auth")}},
		{"env assign", "OPENSPEC_TELEMETRY=0 openspec validate add-auth", []invocation{verify("add-auth")}},
		{"env wrapper", "env FOO=1 openspec validate add-auth", []invocation{verify("add-auth")}},
		{"npx", "npx openspec validate add-auth", []invocation{verify("add-auth")}},
		{"npx yes scoped version", "npx -y @fission-ai/openspec@1.17.0 archive add-auth", []invocation{arch("add-auth")}},
		{"npx package flag", "npx -p @fission-ai/openspec openspec validate add-auth", []invocation{verify("add-auth")}},
		{"pnpm", "pnpm openspec validate add-auth", []invocation{verify("add-auth")}},
		{"pnpm exec", "pnpm exec openspec archive add-auth", []invocation{arch("add-auth")}},
		{"pnpm dlx", "pnpm dlx @fission-ai/openspec validate add-auth", []invocation{verify("add-auth")}},
		{"npm run dashdash", "npm run openspec -- archive add-auth", []invocation{arch("add-auth")}},
		{"yarn", "yarn openspec validate add-auth", []invocation{verify("add-auth")}},
		{"absolute path", "/usr/local/bin/openspec validate add-auth", []invocation{verify("add-auth")}},
		{"home path", "~/.local/bin/openspec archive add-auth", []invocation{arch("add-auth")}},
		{"relative node_modules", "./node_modules/.bin/openspec validate add-auth", []invocation{verify("add-auth")}},
		{"bash -c", `bash -c "cd repo && openspec validate add-auth"`, []invocation{verify("add-auth")}},
		{"sh -lc", `sh -lc 'openspec archive add-auth'`, []invocation{arch("add-auth")}},
		{"nested shell", `bash -c "bash -c 'openspec archive add-auth'"`, []invocation{arch("add-auth")}},
		{"too deep shell", `bash -c "bash -c \"bash -c 'openspec archive add-auth'\""`, nil},
		{"quoted id", `openspec validate "add-auth"`, []invocation{verify("add-auth")}},

		// Things that only mention openspec.
		{"echo mention", `echo "openspec archive add-auth"`, nil},
		{"grep mention", "grep openspec archive.log", nil},
		{"git commit message", `git commit -m "run openspec validate"`, nil},
		{"comment", "ls # openspec archive add-auth", nil},
		{"other binary", "myopenspec validate add-auth", nil},
		{"npx other", "npx prettier --write x", nil},
		{"cat file", "cat openspec/changes/add-auth/proposal.md", nil},
		{"pnpm test", "pnpm test openspec", nil},
		{"empty", "", nil},
		{"only spaces", "   \t", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseCommand(tt.cmd)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseCommand(%q)\n got  %+v\n want %+v", tt.cmd, got, tt.want)
			}
		})
	}
}

func TestParseCommandBounds(t *testing.T) {
	long := strings.Repeat("echo x && ", 200) + "openspec archive add-auth"
	if got := parseCommand(long); got != nil {
		t.Errorf("segments past the cap were read: %+v", got)
	}
	huge := strings.Repeat("a", maxCommand+10) + " && openspec archive add-auth"
	if got := parseCommand(huge); got != nil {
		t.Errorf("text past maxCommand was read: %+v", got)
	}
	if got := parseCommand("openspec validate " + strings.Repeat("a", 500)); len(got) != 1 || got[0].change != "" {
		t.Errorf("over-long id attributed: %+v", got)
	}
}

func FuzzParseCommand(f *testing.F) {
	for _, s := range []string{
		"openspec archive add-auth", `bash -c "openspec validate x"`, "npx -y @a/openspec@1 x", "'", `"\`,
		"$(((", "a && b || c | d ; e &", "\\", "openspec --", "env env env",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, inv := range parseCommand(s) {
			if inv.change != "" && !validChange(inv.change) {
				t.Fatalf("invalid change %q from %q", inv.change, s)
			}
			if inv.stage == "" && inv.exitOnSuccess {
				t.Fatalf("exit without stage from %q", s)
			}
		}
	})
}
